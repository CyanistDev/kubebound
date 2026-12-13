package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"kubebound/internal/authz"
	"kubebound/internal/helmengine"
	"kubebound/internal/placeholder"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// CatalogItem is a SKU as users see it in the catalog.
type CatalogItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	Icon        string `json:"icon,omitempty"`
	Category    string `json:"category,omitempty"`
	Uses        int    `json:"uses"` // apps currently running from it (for "Most used")
	// NeedsApproval: "always" (approval on), "maybe" (approval on with a condition), "" (none).
	NeedsApproval string `json:"needsApproval,omitempty"`
	TTL           *TTL   `json:"ttl,omitempty"` // app lifetime, when the item has one
}

// PublicField is a form field as users see it: only shown fields, and no
// fixed values or random settings.
type PublicField struct {
	Variable    string             `json:"variable"`
	Kind        template.FieldKind `json:"kind"`
	Label       string             `json:"label"`
	Help        string             `json:"help,omitempty"`
	Placeholder string             `json:"placeholder,omitempty"`
	Group       string             `json:"group,omitempty"`
	Required    bool               `json:"required,omitempty"`
	Default     any                `json:"default,omitempty"`
	Options     []template.Option  `json:"options,omitempty"`
	Pattern     string             `json:"pattern,omitempty"`
	PatternHelp string             `json:"patternHelp,omitempty"`
	Min         *int               `json:"min,omitempty"`
	Max         *int               `json:"max,omitempty"`
	ShowIf      string             `json:"showIf,omitempty"`
}

// CatalogDetail is the form a user fills out.
type CatalogDetail struct {
	CatalogItem
	Fields    []PublicField `json:"fields"`
	Approvers []string      `json:"approvers,omitempty"` // who decides requests (display names, groups)
}

// CheckResult is what a user sees after "Check" (a dry run without a cluster).
type CheckResult struct {
	OK      bool                      `json:"ok"`
	Fields  map[string]string         `json:"fields,omitempty"`
	Outputs []template.RenderedOutput `json:"outputs,omitempty"`
}

// Catalog lists published SKUs the subject may deploy.
func (s *Service) Catalog(ctx context.Context) ([]CatalogItem, error) {
	skus, err := s.store.ListSKUs(ctx, true)
	if err != nil {
		return nil, err
	}
	uses, err := s.store.AppCountsBySKU(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := s.store.GrantsByObject(ctx, "sku") // one query instead of one per SKU
	if err != nil {
		return nil, err
	}
	subject := SubjectFrom(ctx)
	items := []CatalogItem{}
	for _, sku := range skus {
		obj := authz.Object{OwnerID: sku.CreatedBy, Grants: grants[sku.ID]}
		if authz.CanSKU(subject, obj, authz.SKUDeploy) {
			item := catalogItem(sku)
			item.Uses = uses[sku.ID]
			items = append(items, item)
		}
	}
	return items, nil
}

// CatalogForm returns the user-facing form of a SKU.
func (s *Service) CatalogForm(ctx context.Context, id string) (CatalogDetail, error) {
	sku, err := s.deployableSKU(ctx, id)
	if err != nil {
		return CatalogDetail{}, err
	}
	form, err := decodeForm(sku.Form)
	if err != nil {
		return CatalogDetail{}, err
	}
	detail := CatalogDetail{CatalogItem: catalogItem(sku), Fields: []PublicField{}}
	if detail.NeedsApproval != "" {
		detail.Approvers = s.ApproverNames(ctx, DecodeSettings(sku.Settings))
	}
	for _, f := range form.Fields {
		if !f.Kind.IsShown() {
			continue
		}
		detail.Fields = append(detail.Fields, PublicField{
			Variable: f.Variable, Kind: f.Kind, Label: f.Label, Help: f.Help, Placeholder: f.Placeholder,
			Group: f.Group, Required: f.Required, Default: f.Default, Options: f.Options,
			Pattern: f.Pattern, PatternHelp: f.PatternHelp, Min: f.Min, Max: f.Max, ShowIf: f.ShowIf,
		})
	}
	return detail, nil
}

// CheckAnswers validates a user's answers by rendering without a cluster.
// Random values are throwaway here; sensitive outputs are masked.
func (s *Service) CheckAnswers(ctx context.Context, id string, answers map[string]any) (CheckResult, error) {
	sku, err := s.deployableSKU(ctx, id)
	if err != nil {
		return CheckResult{}, err
	}
	result, err := s.render(ctx, sku, nil, answers)
	var fieldErrs template.FieldErrors
	if errors.As(err, &fieldErrs) {
		return CheckResult{OK: false, Fields: fieldErrs}, nil
	}
	if err != nil {
		return CheckResult{}, err
	}
	for i := range result.Outputs {
		if result.Outputs[i].Sensitive {
			result.Outputs[i].Value = strings.Repeat("•", 12)
		}
	}
	return CheckResult{OK: true, Outputs: result.Outputs}, nil
}

// DeployableSKU loads a published SKU the subject may deploy, with its
// template version and form (used by the app service).
func (s *Service) DeployableSKU(ctx context.Context, id string) (store.SKU, template.Template, template.Form, error) {
	sku, err := s.deployableSKU(ctx, id)
	if err != nil {
		return sku, template.Template{}, template.Form{}, err
	}
	tmpl, form, err := s.skuParts(ctx, sku)
	return sku, tmpl, form, err
}

// SKUForApp loads a SKU and its current template version without the
// catalog permission check; app owners may upgrade even if the SKU was unpublished.
func (s *Service) SKUForApp(ctx context.Context, id string) (store.SKU, template.Template, template.Form, error) {
	sku, err := s.store.GetSKU(ctx, id)
	if err != nil {
		return sku, template.Template{}, template.Form{}, err
	}
	tmpl, form, err := s.skuParts(ctx, sku)
	return sku, tmpl, form, err
}

func (s *Service) deployableSKU(ctx context.Context, id string) (store.SKU, error) {
	sku, err := s.store.GetSKU(ctx, id)
	if err != nil {
		return sku, err
	}
	ok, err := s.mayDeploy(ctx, sku)
	if err != nil {
		return sku, err
	}
	if !sku.Published || !ok {
		return sku, store.ErrNotFound // do not reveal SKUs the user cannot use
	}
	return sku, nil
}

func (s *Service) mayDeploy(ctx context.Context, sku store.SKU) (bool, error) {
	obj, err := s.skuObject(ctx, sku)
	if err != nil {
		return false, err
	}
	return authz.CanSKU(SubjectFrom(ctx), obj, authz.SKUDeploy), nil
}

func catalogItem(sku store.SKU) CatalogItem {
	settings := DecodeSettings(sku.Settings)
	item := CatalogItem{ID: sku.ID, Name: sku.Name, DisplayName: sku.DisplayName, Description: sku.Description,
		Icon: settings.Icon, Category: settings.Category, TTL: settings.TTL}
	if a := settings.Approval; a != nil && a.Enabled {
		item.NeedsApproval = "always"
		if strings.TrimSpace(a.When) != "" {
			item.NeedsApproval = "maybe"
		}
	}
	return item
}

// NeedsApproval says whether these answers need approval on a SKU with these settings.
func NeedsApproval(settings SKUSettings, answers map[string]any) (bool, error) {
	a := settings.Approval
	if a == nil || !a.Enabled {
		return false, nil
	}
	if strings.TrimSpace(a.When) == "" {
		return true, nil
	}
	names, err := placeholder.ConditionVariables(a.When)
	if err != nil {
		return false, fmt.Errorf("approval condition: %w", err)
	}
	vars := map[string]any{}
	for _, n := range names {
		vars[n] = answers[n] // missing answers count as not set
	}
	return placeholder.EvalCondition(a.When, vars)
}

// ApproverNames turns the approver list into readable names: "user:carol" →
// Carol's display name (or username), "ldap:DB-Admins" → "DB-Admins (group)".
func (s *Service) ApproverNames(ctx context.Context, settings SKUSettings) []string {
	if settings.Approval == nil {
		return nil
	}
	display := map[string]string{}
	if users, err := s.store.UserLabels(ctx); err == nil {
		for _, u := range users {
			display[u.Username] = u.DisplayName
		}
	}
	names := []string{}
	for _, who := range settings.Approval.Approvers {
		if username, ok := strings.CutPrefix(who, "user:"); ok {
			if d := display[username]; d != "" {
				username = d
			}
			names = append(names, username)
			continue
		}
		if _, group, ok := strings.Cut(who, ":"); ok {
			names = append(names, group+" (group)")
			continue
		}
		names = append(names, who)
	}
	return names
}

// PreviewInput lets the form creator preview unsaved changes.
type PreviewInput struct {
	Answers map[string]any `json:"answers"`
	Form    *template.Form `json:"form,omitempty"` // nil = the saved form
}

// PreviewResult is the rendered output for admins.
type PreviewResult struct {
	Namespace  string                    `json:"namespace"`
	Manifests  string                    `json:"manifests,omitempty"`
	HelmValues string                    `json:"helmValues,omitempty"`
	Outputs    []template.RenderedOutput `json:"outputs"`
	Objects    int                       `json:"objects"`
	Fields     map[string]string         `json:"fields,omitempty"`   // answer problems
	Problems   string                    `json:"problems,omitempty"` // render or guard problems
	// ClusterCheck says how the cluster answered: "accepted by cluster local", "refused by cluster local" or why it
	// was not asked. Empty when the offline checks already found a problem.
	ClusterCheck string `json:"clusterCheck,omitempty"`
}

// PreviewSKU renders a SKU (or unsaved form) with sample answers and runs the
// offline guard. Editors only, because it shows hidden values.
func (s *Service) PreviewSKU(ctx context.Context, id string, in PreviewInput) (PreviewResult, error) {
	sku, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return PreviewResult{}, err
	}
	result, err := s.render(ctx, sku, in.Form, in.Answers)
	var fieldErrs template.FieldErrors
	if errors.As(err, &fieldErrs) {
		return PreviewResult{Fields: fieldErrs, Outputs: []template.RenderedOutput{}}, nil
	}
	if err != nil {
		return PreviewResult{Problems: err.Error(), Outputs: []template.RenderedOutput{}}, nil //nolint:nilerr // shown as a problem
	}

	preview := PreviewResult{Namespace: result.Namespace, Manifests: result.Manifests, HelmValues: result.HelmValues, Outputs: result.Outputs}
	if preview.Outputs == nil {
		preview.Outputs = []template.RenderedOutput{} // a list in JSON, also without outputs
	}
	tmpl, _, _ := s.skuParts(ctx, sku)
	if tmpl.Engine == template.EngineHelm && tmpl.Helm != nil {
		release := tmpl.Helm.ReleaseName
		if release == "" {
			release = "app"
		}
		preview.Manifests, err = s.helm.Render(ctx, helmengine.Input{Source: *tmpl.Helm, Values: result.HelmValues, ReleaseName: release, Namespace: result.Namespace})
		if err != nil {
			preview.Problems = err.Error()
			return preview, nil //nolint:nilerr // shown as a problem
		}
	}
	if preview.Manifests != "" {
		objects, err := template.Guard(template.GuardInput{
			Manifests: preview.Manifests, Namespace: result.Namespace,
			AllowedKinds: tmpl.AllowedKinds, AllowClusterScoped: tmpl.AllowClusterScoped,
			IsNamespaced: offlineScope,
		})
		if err != nil {
			preview.Problems = err.Error()
		}
		preview.Objects = len(objects)
	}
	return preview, nil
}

// render renders a SKU without a cluster: name checks always pass here and
// random values are not stored.
func (s *Service) render(ctx context.Context, sku store.SKU, formOverride *template.Form, answers map[string]any) (template.Result, error) {
	tmpl, form, err := s.skuParts(ctx, sku)
	if err != nil {
		return template.Result{}, err
	}
	if formOverride != nil {
		form = *formOverride
	}
	charsets, err := s.charsets(ctx)
	if err != nil {
		return template.Result{}, err
	}
	subject := SubjectFrom(ctx)
	user, _ := s.store.UserByID(ctx, subject.UserID)
	return template.Render(ctx, template.Input{
		Template: tmpl, Form: form, Answers: answers, Charsets: charsets,
		Builtins:  template.Builtins{AppID: "preview", AppName: "preview", UserName: user.Username, UserEmail: user.Email, SKUName: sku.Name, ClusterName: "preview"},
		NameTaken: func(context.Context, string, string) (bool, error) { return false, nil },
	})
}

// clusterScopedKinds is the offline stand-in for a cluster's RESTMapper,
// used only by previews. Real deploys ask the target cluster.
var clusterScopedKinds = map[string]bool{
	"Namespace": true, "PersistentVolume": true, "StorageClass": true, "ClusterRole": true,
	"ClusterRoleBinding": true, "CustomResourceDefinition": true, "PriorityClass": true, "IngressClass": true,
	"Node": true, "ValidatingWebhookConfiguration": true, "MutatingWebhookConfiguration": true,
	"RuntimeClass": true, "VolumeSnapshotClass": true, "CSIDriver": true, "GatewayClass": true,
}

func offlineScope(_, kind string) (bool, error) { return !clusterScopedKinds[kind], nil }
