package app

import (
	"context"
	"fmt"
	"time"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/deploy"
	"kubebound/internal/lifecycle"
	"kubebound/internal/store"
)

// LifeInfo is the lifecycle part of the app page.
type LifeInfo struct {
	ExpiresAt *time.Time `json:"expiresAt"`
	OnExpiry  string     `json:"onExpiry,omitempty"`  // disable | delete
	ExtendMax *time.Time `json:"extendMax,omitempty"` // latest date the owner may extend to (nil = no lifetime)
	Pinned    bool       `json:"pinned"`
	Warnings  []Warning  `json:"warnings"` // policies about to act on this app
}

// Warning says a policy will act on the app soon (grace period).
type Warning struct {
	Policy string    `json:"policy"`
	Action string    `json:"action"`
	Due    time.Time `json:"due"`
}

// ---- user actions ----

// Disable scales the app to zero and suspends its jobs (operate level).
func (s *Service) Disable(ctx context.Context, id string) (store.App, error) {
	a, _, err := s.load(ctx, id, authz.AppUpgrade)
	if err != nil {
		return store.App{}, err
	}
	return s.disable(ctx, a, "")
}

// Enable restores a disabled app (operate level). An expired app must be
// extended first, otherwise the next expiry run would disable it again.
func (s *Service) Enable(ctx context.Context, id string) (store.App, error) {
	a, _, err := s.load(ctx, id, authz.AppUpgrade)
	if err != nil {
		return store.App{}, err
	}
	if a.State != store.AppDisabled {
		return store.App{}, &catalog.ValidationError{Message: "the app is not disabled"}
	}
	if a.ExpiresAt != nil && !a.Pinned && !time.Now().Before(*a.ExpiresAt) {
		return store.App{}, &catalog.ValidationError{Message: "the app has expired; extend it first"}
	}
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return store.App{}, err
	}
	if err := deploy.Enable(ctx, client, a.Inventory, a.Paused); err != nil {
		s.audit(ctx, "app.enable", "app/"+a.Name, "failed", err.Error())
		return store.App{}, err
	}
	a.State, a.Message, a.DisabledAt, a.Paused = store.AppReady, "", nil, nil
	if err := s.store.SetAppLifecycle(ctx, a); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.enable", "app/"+a.Name, "ok", "")
	return s.store.GetApp(ctx, a.ID)
}

// Extend moves the expiry date (operate level). Owners may extend up to the
// SKU's max lifetime counted from now; admins without limit.
func (s *Service) Extend(ctx context.Context, id string, until time.Time) (store.App, error) {
	a, _, err := s.load(ctx, id, authz.AppUpgrade)
	if err != nil {
		return store.App{}, err
	}
	ttl, ok, err := s.lifetime(ctx, a)
	if err != nil {
		return store.App{}, err
	}
	if !ok || a.ExpiresAt == nil {
		return store.App{}, &catalog.ValidationError{Message: "this app has no expiry date"}
	}
	now := time.Now()
	if !until.After(now) {
		return store.App{}, &catalog.ValidationError{Message: "the new date must be in the future"}
	}
	if limit := now.Add(ttl.Max); until.After(limit) && !catalog.SubjectFrom(ctx).Admin {
		return store.App{}, &catalog.ValidationError{Message: "you can extend up to " + limit.Format("2006-01-02 15:04")}
	}
	old := a.ExpiresAt.Format(time.RFC3339)
	a.ExpiresAt = &until
	if err := s.store.SetAppLifecycle(ctx, a); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.extend", "app/"+a.Name, "ok", "expiry "+old+" → "+until.Format(time.RFC3339))
	return s.store.GetApp(ctx, a.ID)
}

// Pin excludes an app from expiry and policies (admins only).
func (s *Service) Pin(ctx context.Context, id string, pinned bool) (store.App, error) {
	if !catalog.SubjectFrom(ctx).Admin {
		return store.App{}, catalog.ErrForbidden
	}
	a, _, err := s.load(ctx, id, authz.AppView)
	if err != nil {
		return store.App{}, err
	}
	a.Pinned = pinned
	if err := s.store.SetAppLifecycle(ctx, a); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.pin", "app/"+a.Name, "ok", fmt.Sprintf("pinned: %t", pinned))
	return s.store.GetApp(ctx, a.ID)
}

// ---- system actions (lifecycle job; caller audits as "system") ----

// SystemDisable disables an app without a permission check.
func (s *Service) SystemDisable(ctx context.Context, a store.App, why string) error {
	_, err := s.disable(ctx, a, why)
	return err
}

// SystemDelete removes an app with everything, including volumes and the
// namespace KubeBound created (policy/expiry delete ignores keep-volumes).
func (s *Service) SystemDelete(ctx context.Context, a store.App, why string) error {
	_, err := s.remove(ctx, a, true, why+"; ")
	return err
}

// Lifetime returns the SKU lifetime of an app (ok=false: none).
func (s *Service) lifetime(ctx context.Context, a store.App) (lifecycle.TTL, bool, error) {
	sku, err := s.store.GetSKU(ctx, a.SKUID)
	if err != nil {
		return lifecycle.TTL{}, false, err
	}
	ttl, ok := catalog.DecodeSettings(sku.Settings).Lifetime()
	return ttl, ok, nil
}

// Lifetime is the exported form for the job.
func (s *Service) Lifetime(ctx context.Context, a store.App) (lifecycle.TTL, bool, error) {
	return s.lifetime(ctx, a)
}

// PolicySubject describes an app for policy matching.
func PolicySubject(a store.App, ownerGroups []string) lifecycle.Subject {
	return lifecycle.Subject{
		SKU: a.SKUName, Template: a.TemplateName, Cluster: a.Cluster, Owner: a.OwnerName, OwnerGroups: ownerGroups,
		State: a.State, Pinned: a.Pinned, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, DisabledAt: a.DisabledAt,
	}
}

// ---- helpers ----

func (s *Service) disable(ctx context.Context, a store.App, why string) (store.App, error) {
	if a.State != store.AppReady && a.State != store.AppFailed {
		return store.App{}, &catalog.ValidationError{Message: "only running apps can be disabled (state is " + a.State + ")"}
	}
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return store.App{}, err
	}
	paused, err := deploy.Disable(ctx, client, a.Inventory)
	if err != nil {
		// Keep what was already scaled down, so enable can restore it.
		a.Paused = paused
		_ = s.store.SetAppLifecycle(ctx, a)
		s.audit(ctx, "app.disable", "app/"+a.Name, "failed", why+err.Error())
		return store.App{}, err
	}
	now := time.Now()
	a.State, a.Message, a.DisabledAt, a.Paused = store.AppDisabled, "", &now, paused
	if err := s.store.SetAppLifecycle(ctx, a); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.disable", "app/"+a.Name, "ok", why)
	return s.store.GetApp(ctx, a.ID)
}

func (s *Service) lifeInfo(ctx context.Context, a store.App) (LifeInfo, error) {
	info := LifeInfo{ExpiresAt: a.ExpiresAt, Pinned: a.Pinned, Warnings: []Warning{}}
	ttl, ok, err := s.lifetime(ctx, a)
	if err != nil {
		return info, err
	}
	if ok && a.ExpiresAt != nil {
		limit := time.Now().Add(ttl.Max)
		info.ExtendMax, info.OnExpiry = &limit, ttl.OnExpiry
	}
	policies, err := s.store.ListPolicies(ctx)
	if err != nil {
		return info, err
	}
	owner, err := s.store.UserByID(ctx, a.OwnerID)
	if err != nil {
		return info, err
	}
	now := time.Now()
	for _, p := range policies {
		if !p.Enabled {
			continue
		}
		if status, due := p.Check(PolicySubject(a, owner.Groups), now); status == lifecycle.Warning || status == lifecycle.Act {
			info.Warnings = append(info.Warnings, Warning{Policy: p.Name, Action: p.Action, Due: due})
		}
	}
	return info, nil
}
