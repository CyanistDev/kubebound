package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"kubebound/internal/authz"
	"kubebound/internal/lifecycle"
	"kubebound/internal/placeholder"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// DecodeSettings reads a SKU's settings JSON.
func DecodeSettings(raw []byte) SKUSettings {
	var settings SKUSettings
	_ = json.Unmarshal(raw, &settings)
	return settings
}

// TTL reads the SKU's lifetime; ok=false when it has none.
func (s SKUSettings) Lifetime() (lifecycle.TTL, bool) {
	if s.TTL == nil {
		return lifecycle.TTL{}, false
	}
	ttl, ok, err := lifecycle.ParseTTL(s.TTL.Default, s.TTL.Max, s.TTL.OnExpiry)
	return ttl, ok && err == nil
}

// SKUSettings holds the non-form SKU options (stored as JSON).
type SKUSettings struct {
	Clusters []string `json:"clusters,omitempty"`
	// Catalog look: an emoji or short text as icon, and a category to group by.
	Icon     string    `json:"icon,omitempty"`
	Category string    `json:"category,omitempty"`
	TTL      *TTL      `json:"ttl,omitempty"`
	Approval *Approval `json:"approval,omitempty"`
	// PublicURL: KubeBound adds an Ingress <namespace>.<cluster app domain> → Service:Port.
	PublicURL *PublicURL `json:"publicUrl,omitempty"`
}

// TTL is a SKU's app lifetime: default and maximum (e.g. 7d, 30d) and what happens at expiry.
type TTL struct {
	Default  string `json:"default,omitempty"`
	Max      string `json:"max,omitempty"`
	OnExpiry string `json:"onExpiry,omitempty"` // disable | delete
}

// PublicURL is the generated Ingress of a SKU (Settings → App URLs gives the domain per cluster).
type PublicURL struct {
	Service string `json:"service"` // Service name in the rendered objects, e.g. web or app-podinfo
	Port    int    `json:"port"`    // Service port
	Path    string `json:"path,omitempty"`
}

// Approval: deploys of this SKU wait for an approver.
type Approval struct {
	Enabled   bool     `json:"enabled"`
	Approvers []string `json:"approvers"`      // groups ("ldap:DB-Admins") or users ("user:alice"); admins always
	When      string   `json:"when,omitempty"` // only when this condition is true, e.g. var.gpu != ""; empty = always
}

// SKUInput is what an admin sends to create or save a SKU.
type SKUInput struct {
	Name            string        `json:"name"`
	DisplayName     string        `json:"displayName"`
	Description     string        `json:"description"`
	TemplateID      string        `json:"templateId"`
	TemplateVersion int           `json:"templateVersion"`
	Form            template.Form `json:"form"`
	Settings        SKUSettings   `json:"settings"`
}

// SKUDetail is a SKU with the variables of its template version, the publish
// check result and its grants.
type SKUDetail struct {
	store.SKU
	Variables []string `json:"variables"`
	Problems  string   `json:"problems,omitempty"` // block publishing
	// Warnings: a render with the form's defaults fails (users keeping them would get an error); publishing is allowed.
	Warnings string        `json:"warnings,omitempty"`
	Grants   []authz.Grant `json:"grants"`
}

func itoa(n int) string { return strconv.Itoa(n) }

func (s *Service) skuObject(ctx context.Context, sku store.SKU) (authz.Object, error) {
	grants, err := s.store.ListGrants(ctx, "sku", sku.ID)
	return authz.Object{OwnerID: sku.CreatedBy, Grants: grants}, err
}

func (s *Service) mayEditSKU(ctx context.Context, id string) (store.SKU, error) {
	sku, err := s.store.GetSKU(ctx, id)
	if err != nil {
		return sku, err
	}
	obj, err := s.skuObject(ctx, sku)
	if err != nil {
		return sku, err
	}
	if !authz.CanSKU(SubjectFrom(ctx), obj, authz.SKUEdit) {
		return sku, ErrForbidden
	}
	return sku, nil
}

// ListSKUs lists the SKUs the subject may edit (admins: all). Others'
// SKUs stay hidden because they show hidden values (fixed values, settings).
func (s *Service) ListSKUs(ctx context.Context) ([]store.SKU, error) {
	subject := SubjectFrom(ctx)
	if !subject.Admin && !subject.SKUCreator && !subject.TemplateCreator {
		return nil, ErrForbidden
	}
	all, err := s.store.ListSKUs(ctx, false)
	if err != nil {
		return nil, err
	}
	grants, err := s.store.GrantsByObject(ctx, "sku") // one query instead of one per SKU
	if err != nil {
		return nil, err
	}
	visible := []store.SKU{}
	for _, sku := range all {
		obj := authz.Object{OwnerID: sku.CreatedBy, Grants: grants[sku.ID]}
		if authz.CanSKU(subject, obj, authz.SKUEdit) {
			visible = append(visible, sku)
		}
	}
	return visible, nil
}

// GetSKU returns a SKU for editing.
func (s *Service) GetSKU(ctx context.Context, id string) (SKUDetail, error) {
	sku, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return SKUDetail{}, err
	}
	detail := SKUDetail{SKU: sku, Variables: []string{}}
	if detail.Grants, err = s.store.ListGrants(ctx, "sku", id); err != nil {
		return SKUDetail{}, err
	}
	tmpl, form, err := s.skuParts(ctx, sku)
	if err != nil {
		return SKUDetail{}, err
	}
	if vars, err := template.TemplateVariables(tmpl); err == nil {
		detail.Variables = vars
	}
	if err := s.publishCheck(ctx, tmpl, form); err != nil {
		detail.Problems = err.Error()
	} else if err := s.sampleRender(ctx, sku, tmpl, form); err != nil {
		detail.Warnings = err.Error()
	}
	return detail, nil
}

// CreateSKU creates an unpublished SKU on a published template version.
func (s *Service) CreateSKU(ctx context.Context, in SKUInput) (store.SKU, error) {
	subject := SubjectFrom(ctx)
	if !authz.CanSKU(subject, authz.Object{}, authz.SKUCreate) {
		return store.SKU{}, ErrForbidden
	}
	if !namePattern.MatchString(in.Name) {
		return store.SKU{}, invalid("name: 2-63 lowercase letters, digits or -, starting with a letter")
	}
	row, err := s.skuRow(ctx, in)
	if err != nil {
		return store.SKU{}, err
	}
	sku, err := s.store.CreateSKU(ctx, row, subject.UserID)
	if errors.Is(err, store.ErrConflict) {
		return store.SKU{}, invalid("a SKU named %q already exists", in.Name)
	}
	if err == nil {
		s.audit(ctx, "sku.create", "sku/"+in.Name, "ok", "")
	}
	return sku, err
}

// SaveSKU stores changes; the SKU becomes unpublished until published again.
func (s *Service) SaveSKU(ctx context.Context, id string, in SKUInput) (SKUDetail, error) {
	current, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return SKUDetail{}, err
	}
	if current.Builtin {
		return SKUDetail{}, errBuiltin
	}
	in.TemplateID = current.TemplateID // a SKU cannot move to another template; clone instead
	row, err := s.skuRow(ctx, in)
	if err != nil {
		return SKUDetail{}, err
	}
	if _, err := s.store.UpdateSKU(ctx, id, row); err != nil {
		return SKUDetail{}, err
	}
	s.audit(ctx, "sku.save", "sku/"+current.Name, "ok", "")
	return s.GetSKU(ctx, id)
}

// PublishSKU runs the publish checks and puts the SKU in the catalog.
func (s *Service) PublishSKU(ctx context.Context, id string, published bool) (SKUDetail, error) {
	sku, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return SKUDetail{}, err
	}
	if sku.Builtin {
		return SKUDetail{}, errBuiltin
	}
	if published {
		tmpl, form, err := s.skuParts(ctx, sku)
		if err != nil {
			return SKUDetail{}, err
		}
		if err := s.publishCheck(ctx, tmpl, form); err != nil {
			return SKUDetail{}, invalid("fix these problems first: %v", err)
		}
	}
	if err := s.store.SetSKUPublished(ctx, id, published); err != nil {
		return SKUDetail{}, err
	}
	action := "sku.unpublish"
	if published {
		action = "sku.publish"
	}
	detail, err := s.GetSKU(ctx, id)
	s.audit(ctx, action, "sku/"+sku.Name, "ok", detail.Warnings)
	return detail, err
}

// CloneSKU copies a SKU (form and settings) under a new name, unpublished.
func (s *Service) CloneSKU(ctx context.Context, id, newName string) (store.SKU, error) {
	sku, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return store.SKU{}, err
	}
	form, err := decodeForm(sku.Form)
	if err != nil {
		return store.SKU{}, err
	}
	var settings SKUSettings
	_ = json.Unmarshal(sku.Settings, &settings)
	return s.CreateSKU(ctx, SKUInput{
		Name: newName, DisplayName: sku.DisplayName + " (copy)", Description: sku.Description,
		TemplateID: sku.TemplateID, TemplateVersion: sku.TemplateVersion, Form: form, Settings: settings,
	})
}

// SetSKUGrants replaces who may deploy/edit a SKU.
func (s *Service) SetSKUGrants(ctx context.Context, id string, grants []authz.Grant) error {
	sku, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return err
	}
	for _, g := range grants {
		validKind := g.Kind == authz.KindUser || g.Kind == authz.KindGroup
		validLevel := g.Level == authz.LevelDeploy || g.Level == authz.LevelEdit
		if !validKind || !validLevel || g.SubjectID == "" {
			return invalid("grants need kind user/group, a subject and level deploy/edit")
		}
	}
	if err := s.store.ReplaceGrants(ctx, "sku", id, grants); err != nil {
		return err
	}
	s.audit(ctx, "grant.change", "sku/"+sku.Name, "ok", itoa(len(grants))+" grants")
	return nil
}

// skuRow checks the template version and encodes form and settings.
func (s *Service) skuRow(ctx context.Context, in SKUInput) (store.SKUInput, error) {
	v, err := s.store.GetTemplateVersion(ctx, in.TemplateID, in.TemplateVersion)
	if errors.Is(err, store.ErrNotFound) {
		return store.SKUInput{}, invalid("template version %d does not exist", in.TemplateVersion)
	}
	if err != nil {
		return store.SKUInput{}, err
	}
	if v.PublishedAt == nil {
		return store.SKUInput{}, invalid("template version %d is a draft; publish it first", in.TemplateVersion)
	}
	if in.DisplayName == "" {
		in.DisplayName = in.Name
	}
	if err := checkInfo(in.DisplayName, in.Description); err != nil {
		return store.SKUInput{}, err
	}
	if in.Form.Fields == nil {
		in.Form.Fields = []template.Field{}
	}
	form, err := json.Marshal(in.Form)
	if err != nil {
		return store.SKUInput{}, err
	}
	if in.Settings.Approval != nil && strings.TrimSpace(in.Settings.Approval.When) != "" {
		if _, err := placeholder.ConditionVariables(in.Settings.Approval.When); err != nil {
			return store.SKUInput{}, invalid("approval condition: %s", err.Error())
		}
	}
	if u := in.Settings.PublicURL; u != nil && (u.Service != "" || u.Port != 0) {
		if !serviceNamePattern.MatchString(u.Service) || u.Port < 1 || u.Port > 65535 {
			return store.SKUInput{}, invalid("public URL: give the Service name (as rendered) and its port 1-65535")
		}
		if u.Path != "" && !strings.HasPrefix(u.Path, "/") {
			return store.SKUInput{}, invalid("public URL path must start with /")
		}
	} else {
		in.Settings.PublicURL = nil
	}
	in.Settings.Icon = strings.TrimSpace(in.Settings.Icon)
	in.Settings.Category = strings.TrimSpace(in.Settings.Category)
	if len([]rune(in.Settings.Icon)) > 4 || len(in.Settings.Category) > 40 {
		return store.SKUInput{}, invalid("icon: up to 4 characters (an emoji works well); category: up to 40")
	}
	if in.Settings.TTL != nil {
		if _, _, err := lifecycle.ParseTTL(in.Settings.TTL.Default, in.Settings.TTL.Max, in.Settings.TTL.OnExpiry); err != nil {
			return store.SKUInput{}, invalid("%s", err.Error())
		}
	}
	settings, err := json.Marshal(in.Settings)
	if err != nil {
		return store.SKUInput{}, err
	}
	return store.SKUInput{
		Name: in.Name, DisplayName: in.DisplayName, Description: in.Description,
		TemplateID: in.TemplateID, TemplateVersion: in.TemplateVersion, Form: form, Settings: settings,
	}, nil
}

// skuParts loads the SKU's template version and form.
// EditableSKU returns a catalog item (drafts too) with its template and form, for its editors only.
func (s *Service) EditableSKU(ctx context.Context, id string) (store.SKU, template.Template, template.Form, error) {
	sku, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return store.SKU{}, template.Template{}, template.Form{}, err
	}
	tmpl, form, err := s.skuParts(ctx, sku)
	return sku, tmpl, form, err
}

func (s *Service) skuParts(ctx context.Context, sku store.SKU) (template.Template, template.Form, error) {
	v, err := s.store.GetTemplateVersion(ctx, sku.TemplateID, sku.TemplateVersion)
	if err != nil {
		return template.Template{}, template.Form{}, err
	}
	tmpl, err := decodeSpec(v.Spec)
	if err != nil {
		return template.Template{}, template.Form{}, err
	}
	form, err := decodeForm(sku.Form)
	return tmpl, form, err
}

func (s *Service) publishCheck(ctx context.Context, tmpl template.Template, form template.Form) error {
	charsets, err := s.charsets(ctx)
	if err != nil {
		return err
	}
	return form.Validate(tmpl, charsets)
}

// sampleRender renders the item once without a cluster, as a user who keeps every default would get it: shown fields
// use their default, required fields without one get a sample (users must fill them), optional fields without one
// stay empty (users may leave them so). A render or guard error is a warning on the item (publishing stays allowed). Answer errors
// are not: they only mean a sample did not fit the field. Helm charts are not rendered here (only their values).
func (s *Service) sampleRender(ctx context.Context, sku store.SKU, tmpl template.Template, form template.Form) error {
	answers := map[string]any{}
	for _, f := range form.Fields {
		if f.Default == nil && f.Required {
			if v, ok := sampleAnswer(f); ok {
				answers[f.Variable] = v
			}
		}
	}
	result, err := s.render(ctx, sku, &form, answers)
	var fieldErrs template.FieldErrors
	if errors.As(err, &fieldErrs) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("rendering with the form's defaults fails: %w", err)
	}
	if tmpl.Engine == template.EngineHelm || result.Manifests == "" {
		return nil
	}
	_, err = template.Guard(template.GuardInput{
		Manifests: result.Manifests, Namespace: result.Namespace,
		AllowedKinds: tmpl.AllowedKinds, AllowClusterScoped: tmpl.AllowClusterScoped, IsNamespaced: offlineScope,
	})
	if err != nil {
		return fmt.Errorf("rendering with the form's defaults fails: %w", err)
	}
	return nil
}

// sampleAnswer is a value a user could give a required field that has no default.
func sampleAnswer(f template.Field) (any, bool) {
	switch f.Kind {
	case template.KindText, template.KindTextarea:
		return fmt.Sprint(sampleValue(f.Variable)), true
	case template.KindNumber:
		if f.Min != nil {
			return *f.Min, true
		}
		return 1, true
	case template.KindDropdown, template.KindRadio:
		if len(f.Options) > 0 {
			return f.Options[0].Value, true
		}
	case template.KindCheckboxes, template.KindMultiselect:
		if len(f.Options) > 0 {
			return []any{f.Options[0].Value}, true
		}
	}
	return nil, false
}

// DeleteSKU removes a SKU; refused while apps deployed from it exist.
func (s *Service) DeleteSKU(ctx context.Context, id string) error {
	sku, err := s.mayEditSKU(ctx, id)
	if err != nil {
		return err
	}
	if sku.Builtin {
		return errBuiltin
	}
	n, err := s.store.CountAppsOfSKU(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return invalid("%d app(s) are deployed from this SKU - delete them first", n)
	}
	if err := s.store.DeleteSKU(ctx, id); err != nil {
		return err
	}
	s.audit(ctx, "sku.delete", "sku/"+sku.Name, "ok", "")
	return nil
}

var serviceNamePattern = regexp.MustCompile(`^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
