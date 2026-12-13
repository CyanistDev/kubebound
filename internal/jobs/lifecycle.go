package jobs

import (
	"context"
	"fmt"
	"time"

	"kubebound/internal/app"
	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/lifecycle"
	"kubebound/internal/store"
)

// lifecycleRun applies app expiry (SKU lifetime) and the enabled admin
// policies. Every action is audited as "system" with its reason.
func (c *Cleanup) lifecycleRun(ctx context.Context, now time.Time, res *Result) error {
	ctx = catalog.WithSubject(ctx, authz.Subject{Name: "system"}) // audit as "system"

	// Deploys interrupted by a restart would otherwise stay Deploying forever.
	stuck, err := c.Apps.FailStuck(ctx, now)
	if err != nil {
		return err
	}
	for _, name := range stuck {
		c.Audit(ctx, "app.interrupted", "app/"+name, "failed", "still deploying after 15 minutes; marked Failed")
		res.Lifecycle = append(res.Lifecycle, name+": interrupted deploy marked Failed")
	}
	apps, err := c.Store.ListApps(ctx)
	if err != nil {
		return err
	}
	policies, err := c.Store.ListPolicies(ctx)
	if err != nil {
		return err
	}
	groups, err := c.Store.GroupsByUser(ctx)
	if err != nil {
		return err
	}

	for _, a := range apps {
		action, why, err := c.decide(ctx, a, policies, groups[a.OwnerID], now)
		if err != nil {
			res.Errors = append(res.Errors, a.Name+": "+err.Error())
			continue
		}
		if action == "" {
			continue
		}
		switch action {
		case lifecycle.ActionDisable:
			err = c.Apps.SystemDisable(ctx, a, why)
		case lifecycle.ActionDelete:
			err = c.Apps.SystemDelete(ctx, a, why)
		}
		if err != nil {
			res.Errors = append(res.Errors, a.Name+": "+err.Error())
			continue
		}
		res.Lifecycle = append(res.Lifecycle, fmt.Sprintf("%s: %s (%s)", a.Name, action, why))
	}
	return nil
}

// decide returns the action due for one app now ("" = none). Delete wins
// over disable when several rules are due.
func (c *Cleanup) decide(ctx context.Context, a store.App, policies []lifecycle.Policy, ownerGroups []string, now time.Time) (string, string, error) {
	action, why := "", ""
	pick := func(act, reason string) {
		if action != lifecycle.ActionDelete {
			action, why = act, reason
		}
	}

	// 1. Expiry from the SKU lifetime.
	if a.ExpiresAt != nil && !a.Pinned && !now.Before(*a.ExpiresAt) {
		ttl, ok, err := c.Apps.Lifetime(ctx, a)
		if err != nil {
			return "", "", err
		}
		onExpiry := lifecycle.ActionDisable
		if ok {
			onExpiry = ttl.OnExpiry
		}
		running := a.State == store.AppReady || a.State == store.AppFailed
		if running || onExpiry == lifecycle.ActionDelete && a.State == store.AppDisabled {
			pick(onExpiry, "expired "+a.ExpiresAt.Format("2006-01-02 15:04"))
		}
	}

	// 2. Enabled policies.
	subject := app.PolicySubject(a, ownerGroups)
	for _, p := range policies {
		if !p.Enabled {
			continue
		}
		if status, _ := p.Check(subject, now); status == lifecycle.Act {
			pick(p.Action, "policy "+p.Name)
		}
	}
	return action, why, nil
}

// PreviewRow is one app a policy covers.
type PreviewRow struct {
	AppID  string    `json:"appId"`
	App    string    `json:"app"`
	Owner  string    `json:"owner"`
	SKU    string    `json:"catalogItem"`
	State  string    `json:"state"`
	Status string    `json:"status"` // now | warning | later
	Due    time.Time `json:"due"`
}

// Preview lists the apps a policy would act on (now, in its grace window, or later).
func (c *Cleanup) Preview(ctx context.Context, p lifecycle.Policy) ([]PreviewRow, error) {
	apps, err := c.Store.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := c.Store.GroupsByUser(ctx)
	if err != nil {
		return nil, err
	}
	now := c.now()
	names := map[lifecycle.Status]string{lifecycle.Act: "now", lifecycle.Warning: "warning", lifecycle.Waiting: "later"}
	rows := []PreviewRow{}
	for _, a := range apps {
		status, due := p.Check(app.PolicySubject(a, groups[a.OwnerID]), now)
		if status == lifecycle.NotCovered {
			continue
		}
		rows = append(rows, PreviewRow{AppID: a.ID, App: a.Name, Owner: a.OwnerName, SKU: a.SKUName, State: a.State, Status: names[status], Due: due})
	}
	return rows, nil
}
