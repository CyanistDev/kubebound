package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/deploy"
	"kubebound/internal/quota"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// Detail is an app as shown on its page.
type Detail struct {
	store.App
	Outputs []template.RenderedOutput `json:"outputs"`
	Health  *deploy.Health            `json:"health,omitempty"`
	Problem string                    `json:"problem,omitempty"` // cluster could not be read
	Grants  []authz.Grant             `json:"grants"`
	Can     map[string]bool           `json:"can"`
	Life    LifeInfo                  `json:"lifecycle"`
	URL     string                    `json:"url,omitempty"` // public URL (SKU setting + cluster app domain)
	// Approvers who can decide on a request (PendingApproval only).
	Approvers []string `json:"approvers,omitempty"`
	// OwnerDisplayName is the owner's display name (empty when not set).
	OwnerDisplayName string `json:"ownerDisplayName,omitempty"`
}

// ListItem is an app in the app list: the stored app plus live health from
// the health cache, the owner's display name, and for requests who approves.
type ListItem struct {
	store.App
	// Left out of lists (large; 4 MB for 5,000 apps): these hide the app's own fields and stay empty.
	// GET /apps/{id} has both.
	Answers          json.RawMessage       `json:"answers,omitempty"`
	Inventory        []store.InventoryItem `json:"inventory,omitempty"`
	Health           *ListHealth           `json:"health,omitempty"`
	OwnerDisplayName string                `json:"ownerDisplayName,omitempty"`
	Approvers        []string              `json:"approvers,omitempty"`
}

// ListHealth is the cached live health; Unknown when the cluster did not answer.
type ListHealth struct {
	State   string `json:"state,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Unknown bool   `json:"unknown,omitempty"`
}

// List returns the apps the subject may see (admins: all), with cached health.
func (s *Service) List(ctx context.Context) ([]ListItem, error) {
	apps, err := s.visibleApps(ctx)
	if err != nil {
		return nil, err
	}
	display := s.displayNames(ctx)
	approvers := map[string][]string{} // per SKU, for requests
	items := make([]ListItem, 0, len(apps))
	for _, a := range apps {
		item := ListItem{App: a, OwnerDisplayName: display[a.OwnerID]}
		switch a.State {
		case store.AppPending:
			names, ok := approvers[a.SKUID]
			if !ok {
				if sku, err := s.store.GetSKU(ctx, a.SKUID); err == nil {
					names = s.catalog.ApproverNames(ctx, catalog.DecodeSettings(sku.Settings))
				}
				approvers[a.SKUID] = names
			}
			item.Approvers = names
		case store.AppReady:
			item.Health = s.cachedHealth(a)
		}
		items = append(items, item)
	}
	return items, nil
}

// displayNames maps user id → display name (one light query; empty on error, names are only decoration).
func (s *Service) displayNames(ctx context.Context) map[string]string {
	display := map[string]string{}
	if users, err := s.store.UserLabels(ctx); err == nil {
		for _, u := range users {
			display[u.ID] = u.DisplayName
		}
	}
	return display
}

// cachedHealth: nil while the cache has not seen the cluster yet.
func (s *Service) cachedHealth(a store.App) *ListHealth {
	if s.Health == nil {
		return nil
	}
	ok, checkedAt, _ := s.Health.Reachable(a.Cluster)
	if checkedAt.IsZero() {
		return nil
	}
	if !ok {
		return &ListHealth{Unknown: true}
	}
	if h, found := s.Health.Get(a.Cluster, a.ID); found {
		return &ListHealth{State: h.State, Reason: h.Reason}
	}
	return nil // no workloads (e.g. only a ConfigMap or a CronJob): stored state stands
}

// visibleApps returns the apps the subject may see (admins: all).
func (s *Service) visibleApps(ctx context.Context) ([]store.App, error) {
	subject := catalog.SubjectFrom(ctx)
	var all []store.App
	var err error
	if subject.Admin {
		all, err = s.store.ListApps(ctx)
	} else { // only own and shared apps come from the database; CanApp below still decides
		all, err = s.store.ListAppsVisibleTo(ctx, subject.UserID, subject.Groups)
	}
	if err != nil {
		return nil, err
	}
	grants, err := s.store.GrantsByObject(ctx, "app") // one query instead of one per app
	if err != nil {
		return nil, err
	}
	visible := []store.App{}
	for _, a := range all {
		obj := authz.Object{OwnerID: a.OwnerID, Grants: grants[a.ID]}
		if authz.CanApp(subject, obj, authz.AppView) {
			visible = append(visible, a)
		}
	}
	return visible, nil
}

// Get returns an app with live health. Sensitive outputs are masked; use
// RevealOutputs to see them.
func (s *Service) Get(ctx context.Context, id string) (Detail, error) {
	a, obj, err := s.load(ctx, id, authz.AppView)
	if err != nil {
		return Detail{}, err
	}
	subject := catalog.SubjectFrom(ctx)
	d := Detail{App: a, Grants: obj.Grants, Can: map[string]bool{}}
	for _, action := range []authz.Action{authz.AppViewSensitive, authz.AppLogs, authz.AppUpgrade, authz.AppDelete, authz.AppShare, authz.AppTransfer} {
		d.Can[strings.TrimPrefix(string(action), "app.")] = authz.CanApp(subject, obj, action)
	}

	d.Can["pin"] = subject.Admin
	if owner, err := s.store.UserByID(ctx, a.OwnerID); err == nil {
		d.OwnerDisplayName = owner.DisplayName
	}
	if sku, err := s.store.GetSKU(ctx, a.SKUID); err == nil {
		settings := catalog.DecodeSettings(sku.Settings)
		if settings.PublicURL != nil && a.Namespace != "" {
			if cfg, err := s.appURL(ctx, a.Cluster); err == nil {
				d.URL = cfg.URL(a.Namespace)
			}
		}
		if a.State == store.AppPending {
			d.Approvers = s.catalog.ApproverNames(ctx, settings)
		}
	}
	if d.Life, err = s.lifeInfo(ctx, a); err != nil {
		return Detail{}, err
	}

	if d.Outputs, err = s.openOutputs(a); err != nil {
		return Detail{}, err
	}
	for i := range d.Outputs {
		if d.Outputs[i].Sensitive {
			d.Outputs[i].Value = ""
		}
	}

	if a.State == store.AppReady || a.State == store.AppFailed {
		client, err := s.clusters.Get(ctx, a.Cluster)
		if err == nil {
			var health deploy.Health
			health, err = deploy.Status(ctx, client, a.Namespace, a.ID, a.Inventory)
			d.Health = &health
		}
		if err != nil {
			d.Problem = "cannot read the cluster: " + err.Error()
		}
	}
	return d, nil
}

// RevealOutputs returns all outputs unmasked (operate level; audited).
func (s *Service) RevealOutputs(ctx context.Context, id string) ([]template.RenderedOutput, error) {
	a, _, err := s.load(ctx, id, authz.AppViewSensitive)
	if err != nil {
		return nil, err
	}
	outputs, err := s.openOutputs(a)
	if err == nil {
		s.audit(ctx, "output.reveal", "app/"+a.Name, "ok", "")
	}
	return outputs, err
}

// Events returns the app namespace's events.
func (s *Service) Events(ctx context.Context, id string) ([]deploy.Event, error) {
	a, _, err := s.load(ctx, id, authz.AppView)
	if err != nil {
		return nil, err
	}
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return nil, err
	}
	return deploy.Events(ctx, client, a.Namespace)
}

// Logs returns the tail of a container log (operate level).
func (s *Service) Logs(ctx context.Context, id, pod, container string) (string, error) {
	a, _, err := s.load(ctx, id, authz.AppLogs)
	if err != nil {
		return "", err
	}
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return "", err
	}
	if pod == "" { // documented: empty = the app's first pod
		health, err := deploy.Status(ctx, client, a.Namespace, a.ID, a.Inventory)
		if err != nil {
			return "", err
		}
		if len(health.Pods) == 0 {
			return "", &catalog.ValidationError{Message: "pod: this app has no pods, so there are no logs"}
		}
		pod = health.Pods[0].Name
	}
	return deploy.Logs(ctx, client, a.Namespace, pod, container, 500)
}

// Upgrade re-renders the app with new answers (nil = keep) on the SKU's
// current template version, applies it and removes objects no longer rendered.
// Random values are kept.
func (s *Service) Upgrade(ctx context.Context, id string, answers map[string]any, wait bool) (store.App, error) {
	a, _, err := s.load(ctx, id, authz.AppUpgrade)
	if err != nil {
		return store.App{}, err
	}
	if err := refuseWhileDeploying(a); err != nil {
		return store.App{}, err
	}
	if a.State == store.AppDisabled {
		return store.App{}, &catalog.ValidationError{Message: "the app is disabled; enable it before changing it"}
	}
	sku, tmpl, form, err := s.catalog.SKUForApp(ctx, a.SKUID)
	if err != nil {
		return store.App{}, err
	}
	var oldAnswers map[string]any
	_ = json.Unmarshal(a.Answers, &oldAnswers)
	if answers == nil {
		answers = oldAnswers
	}
	if err := upgradeNeedsApproval(catalog.DecodeSettings(sku.Settings), oldAnswers, answers); err != nil {
		return store.App{}, err
	}
	stored, err := s.openRandoms(a)
	if err != nil {
		return store.App{}, err
	}
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return store.App{}, err
	}

	plan, rendered, err := s.render(ctx, renderInput{
		appID: a.ID, appName: a.Name, sku: sku, tmpl: tmpl, form: form, answers: answers, stored: stored, client: client,
	})
	if err != nil {
		return store.App{}, err
	}
	if rendered.Namespace != a.Namespace {
		return store.App{}, &catalog.ValidationError{Message: fmt.Sprintf("the new version renders namespace %s instead of %s; moving apps is not supported", rendered.Namespace, a.Namespace)}
	}
	if err := dryRunCheck(ctx, client, plan); err != nil {
		return store.App{}, err
	}

	// Quotas follow the owner; only resources the upgrade increases are checked.
	owner, err := s.ownerSubject(ctx, a.OwnerID)
	if err != nil {
		return store.App{}, err
	}
	need := quota.Footprint(plan.Objects)
	err = s.store.WithWaitLock(ctx, quotaLockKey(a.OwnerID), func() error {
		if err := s.checkQuota(ctx, owner, a.ID, a.Footprint, need); err != nil {
			return err
		}
		return s.store.SetAppFootprint(ctx, a.ID, need)
	})
	if err != nil {
		return store.App{}, err
	}
	a.Footprint = need

	// Save the new desired state, show Deploying, then apply (background unless wait).
	oldInventory := a.Inventory
	a.Answers, _ = json.Marshal(answers)
	a.TemplateVersion = sku.TemplateVersion
	a.State, a.Message = store.AppDeploying, "upgrading"
	if err := s.seal(&a, rendered); err != nil {
		return store.App{}, err
	}
	if err := s.store.UpdateApp(ctx, a); err != nil {
		return store.App{}, err
	}
	detail := fmt.Sprintf("template v%d", a.TemplateVersion)
	if len(rendered.Changed) > 0 {
		detail += "; kept random values whose settings changed: " + strings.Join(rendered.Changed, ", ")
	}
	s.run(ctx, wait, func(ctx context.Context) {
		plan.Progress = s.progress(ctx, a.ID)
		inventory, applyErr := deploy.Apply(ctx, client, plan)
		if applyErr == nil {
			var kept []store.InventoryItem
			kept, applyErr = deploy.Prune(ctx, client, a.ID, oldInventory, inventory)
			inventory = append(inventory, kept...)
		} else {
			inventory = mergeInventory(oldInventory, inventory)
		}
		a.Inventory = inventory
		a.State, a.Message = store.AppReady, ""
		if applyErr != nil {
			a.State, a.Message = store.AppFailed, applyErr.Error()
		}
		if err := s.store.UpdateApp(ctx, a); err != nil {
			s.audit(ctx, "app.upgrade", "app/"+a.Name, "failed", "saving the result: "+err.Error())
			return
		}
		s.audit(ctx, "app.upgrade", "app/"+a.Name, resultOf(applyErr), detail)
	})
	return s.store.GetApp(ctx, a.ID)
}

// Delete removes the app's objects. Volumes stay unless deleteVolumes; the
// app then remains in state Retained so the volumes can be deleted later.
func (s *Service) Delete(ctx context.Context, id string, deleteVolumes bool) (store.App, error) {
	a, _, err := s.load(ctx, id, authz.AppDelete)
	if err != nil {
		return store.App{}, err
	}
	if err := refuseWhileDeploying(a); err != nil {
		return store.App{}, err
	}
	return s.remove(ctx, a, deleteVolumes, "")
}

// remove deletes an app's objects (no permission check). why is added to the
// audit detail (e.g. the lifecycle policy that triggered it).
func (s *Service) remove(ctx context.Context, a store.App, deleteVolumes bool, why string) (store.App, error) {
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return store.App{}, err
	}
	result, err := deploy.Remove(ctx, client, a.ID, a.Inventory, a.Namespace, a.CreatedNamespace, deleteVolumes)
	if err != nil {
		a.State, a.Message = store.AppFailed, "delete failed: "+err.Error()
		_ = s.store.UpdateApp(ctx, a)
		s.audit(ctx, "app.delete", "app/"+a.Name, "failed", why+err.Error())
		return store.App{}, err
	}

	if len(result.Remaining) > 0 {
		a.Inventory, a.State = result.Remaining, store.AppRetained
		a.Message = fmt.Sprintf("%d volume object(s) kept in namespace %s", len(result.Remaining), a.Namespace)
		if err := s.store.UpdateApp(ctx, a); err != nil {
			return store.App{}, err
		}
	} else {
		if err := s.store.ReplaceGrants(ctx, "app", a.ID, nil); err != nil {
			return store.App{}, err
		}
		if err := s.store.DeleteApp(ctx, a.ID); err != nil {
			return store.App{}, err
		}
		a.State = "Deleted"
	}
	s.audit(ctx, "app.delete", "app/"+a.Name, "ok", why+fmt.Sprintf("volumes deleted: %t, namespace: %s", deleteVolumes, result.Namespace))
	return a, nil
}

// Share replaces who else may see or operate the app (owner or admin).
func (s *Service) Share(ctx context.Context, id string, grants []authz.Grant) error {
	a, _, err := s.load(ctx, id, authz.AppShare)
	if err != nil {
		return err
	}
	for _, g := range grants {
		validKind := g.Kind == authz.KindUser || g.Kind == authz.KindGroup
		validLevel := g.Level == authz.LevelView || g.Level == authz.LevelOperate
		if !validKind || !validLevel || g.SubjectID == "" {
			return &catalog.ValidationError{Message: "sharing needs kind user/group, a subject and level view/operate"}
		}
	}
	if err := s.store.ReplaceGrants(ctx, "app", a.ID, grants); err != nil {
		return err
	}
	s.audit(ctx, "app.share", "app/"+a.Name, "ok", fmt.Sprintf("%d grants", len(grants)))
	return nil
}

// load reads an app and checks that the subject may do action on it.
// Apps the subject may not even view look like they do not exist.
func (s *Service) load(ctx context.Context, id string, action authz.Action) (store.App, authz.Object, error) {
	a, err := s.store.GetApp(ctx, id)
	if err != nil {
		return a, authz.Object{}, err
	}
	obj, err := s.object(ctx, a)
	if err != nil {
		return a, obj, err
	}
	subject := catalog.SubjectFrom(ctx)
	if !authz.CanApp(subject, obj, authz.AppView) {
		return a, obj, store.ErrNotFound
	}
	if !authz.CanApp(subject, obj, action) {
		return a, obj, catalog.ErrForbidden
	}
	return a, obj, nil
}

func (s *Service) object(ctx context.Context, a store.App) (authz.Object, error) {
	grants, err := s.store.ListGrants(ctx, "app", a.ID)
	return authz.Object{OwnerID: a.OwnerID, Grants: grants}, err
}

// mergeInventory keeps every object that might exist after a failed apply.
func mergeInventory(old, applied []store.InventoryItem) []store.InventoryItem {
	seen := map[store.InventoryItem]bool{}
	var all []store.InventoryItem
	for _, it := range append(append([]store.InventoryItem{}, old...), applied...) {
		if !seen[it] {
			seen[it] = true
			all = append(all, it)
		}
	}
	return all
}

// PurgeRetained removes the kept volumes and namespace of a Retained app and
// the app record. Used by the cleanup job (no user permission check; the
// caller audits it as "system").
func (s *Service) PurgeRetained(ctx context.Context, a store.App) error {
	if a.State != store.AppRetained {
		return fmt.Errorf("app %s is %s, not Retained", a.Name, a.State)
	}
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return err
	}
	if _, err := deploy.Remove(ctx, client, a.ID, a.Inventory, a.Namespace, a.CreatedNamespace, true); err != nil {
		return err
	}
	if err := s.store.ReplaceGrants(ctx, "app", a.ID, nil); err != nil {
		return err
	}
	return s.store.DeleteApp(ctx, a.ID)
}

// Transfer gives an app to another user (owner or admin; quotas of the new owner are not checked).
func (s *Service) Transfer(ctx context.Context, id, newOwner string) (store.App, error) {
	a, _, err := s.load(ctx, id, authz.AppTransfer)
	if err != nil {
		return store.App{}, err
	}
	user, err := s.store.UserByID(ctx, newOwner)
	if err != nil {
		return store.App{}, &catalog.ValidationError{Message: "choose an existing user"}
	}
	if err := s.store.TransferApp(ctx, a.ID, newOwner); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.transfer", "app/"+a.Name, "ok", "new owner "+user.Source+":"+user.Username)
	return s.store.GetApp(ctx, a.ID)
}

// Load returns an app if the caller may do action on it (an app they may not see is "not found"). Other areas
// with app-level permissions (the storage explorer) use it, so the rules stay in one place.
func (s *Service) Load(ctx context.Context, id string, action authz.Action) (store.App, error) {
	a, _, err := s.load(ctx, id, action)
	return a, err
}

// Visible returns the apps the caller may see (admins: all).
func (s *Service) Visible(ctx context.Context) ([]store.App, error) {
	return s.visibleApps(ctx)
}
