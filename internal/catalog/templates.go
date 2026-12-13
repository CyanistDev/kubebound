package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"kubebound/internal/authz"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// TemplateInput is what an admin sends to create or save a template.
type TemplateInput struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Description string            `json:"description"`
	Tags        []string          `json:"tags"`
	Spec        template.Template `json:"spec"`
}

// TemplateDetail is a template with its versions and the variables of its newest version.
type TemplateDetail struct {
	store.Template
	Versions  []store.TemplateVersion `json:"versions"`
	Variables []string                `json:"variables"`
	SKUs      []store.SKUUsage        `json:"catalogItems"`       // catalog items built on this template, with app counts
	Grants    []authz.Grant           `json:"grants"`             // who else may edit it
	Problems  string                  `json:"problems,omitempty"` // validation errors of the newest version
}

func (s *Service) templateObject(ctx context.Context, t store.Template) (authz.Object, error) {
	grants, err := s.store.ListGrants(ctx, "template", t.ID)
	return authz.Object{OwnerID: t.CreatedBy, Grants: grants}, err
}

// ListTemplates lists templates for admins and template authors.
func (s *Service) ListTemplates(ctx context.Context) ([]store.Template, error) {
	if !authz.CanTemplate(SubjectFrom(ctx), authz.Object{}, authz.TemplateView) {
		return nil, ErrForbidden
	}
	return s.store.ListTemplates(ctx)
}

// GetTemplate returns one template with versions.
func (s *Service) GetTemplate(ctx context.Context, id string) (TemplateDetail, error) {
	if !authz.CanTemplate(SubjectFrom(ctx), authz.Object{}, authz.TemplateView) {
		return TemplateDetail{}, ErrForbidden
	}
	t, err := s.store.GetTemplate(ctx, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	versions, err := s.store.ListTemplateVersions(ctx, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	detail := TemplateDetail{Template: t, Versions: versions, Variables: []string{}}
	if detail.SKUs, err = s.store.TemplateUsage(ctx, id); err != nil {
		return TemplateDetail{}, err
	}
	if detail.Grants, err = s.store.ListGrants(ctx, "template", id); err != nil {
		return TemplateDetail{}, err
	}
	if len(versions) > 0 {
		spec, err := decodeSpec(versions[0].Spec)
		if err != nil {
			return TemplateDetail{}, err
		}
		if err := adminOnlyCheck(SubjectFrom(ctx), spec); err != nil {
			return TemplateDetail{}, err
		}
		if err := spec.Validate(); err != nil {
			detail.Problems = err.Error()
		} else if vars, err := template.TemplateVariables(spec); err == nil {
			detail.Variables = vars
		}
	}
	return detail, nil
}

// CreateTemplate creates a template; its first version is a draft.
func (s *Service) CreateTemplate(ctx context.Context, in TemplateInput) (store.Template, error) {
	subject := SubjectFrom(ctx)
	if !authz.CanTemplate(subject, authz.Object{}, authz.TemplateCreate) {
		return store.Template{}, ErrForbidden
	}
	if !namePattern.MatchString(in.Name) {
		return store.Template{}, invalid("name: 2-63 lowercase letters, digits or -, starting with a letter")
	}
	if in.DisplayName == "" {
		in.DisplayName = in.Name
	}
	if err := checkInfo(in.DisplayName, in.Description); err != nil {
		return store.Template{}, err
	}
	if err := adminOnlyCheck(subject, in.Spec); err != nil {
		return store.Template{}, err
	}
	spec, err := json.Marshal(in.Spec)
	if err != nil {
		return store.Template{}, err
	}
	tags, err := cleanTags(in.Tags)
	if err != nil {
		return store.Template{}, err
	}
	t, err := s.store.CreateTemplate(ctx, in.Name, in.DisplayName, in.Description, tags, subject.UserID, spec)
	if errors.Is(err, store.ErrConflict) {
		return store.Template{}, invalid("a template named %q already exists", in.Name)
	}
	if err == nil {
		s.audit(ctx, "template.create", "template/"+in.Name, "ok", "")
	}
	return t, err
}

// SaveTemplate saves name info and the draft spec. Drafts may contain
// errors (reported by GetTemplate); publishing requires a valid spec.
func (s *Service) SaveTemplate(ctx context.Context, id string, in TemplateInput) (TemplateDetail, error) {
	current, err := s.mayEditTemplate(ctx, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	if current.Builtin {
		return TemplateDetail{}, errBuiltin
	}
	if err := adminOnlyCheck(SubjectFrom(ctx), in.Spec); err != nil {
		return TemplateDetail{}, err
	}
	if err := checkInfo(in.DisplayName, in.Description); err != nil {
		return TemplateDetail{}, err
	}
	spec, err := json.Marshal(in.Spec)
	if err != nil {
		return TemplateDetail{}, err
	}
	tags, err := cleanTags(in.Tags)
	if err != nil {
		return TemplateDetail{}, err
	}
	if err := s.store.UpdateTemplateInfo(ctx, id, in.DisplayName, in.Description, tags); err != nil {
		return TemplateDetail{}, err
	}
	version, err := s.store.SaveDraft(ctx, id, spec, SubjectFrom(ctx).UserID)
	if err != nil {
		return TemplateDetail{}, err
	}
	s.audit(ctx, "template.save", "template/"+current.Name, "ok", "draft version "+itoa(version))
	return s.GetTemplate(ctx, id)
}

// PublishTemplate validates and publishes the draft.
func (s *Service) PublishTemplate(ctx context.Context, id string) (TemplateDetail, error) {
	current, err := s.mayEditTemplate(ctx, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	if current.Builtin {
		return TemplateDetail{}, errBuiltin
	}
	versions, err := s.store.ListTemplateVersions(ctx, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	if len(versions) == 0 || versions[0].PublishedAt != nil {
		return TemplateDetail{}, invalid("there is no draft to publish")
	}
	spec, err := decodeSpec(versions[0].Spec)
	if err != nil {
		return TemplateDetail{}, err
	}
	if err := spec.Validate(); err != nil {
		return TemplateDetail{}, invalid("fix these problems first: %v", err)
	}
	version, err := s.store.PublishDraft(ctx, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	s.audit(ctx, "template.publish", "template/"+current.Name, "ok", "version "+itoa(version))
	return s.GetTemplate(ctx, id)
}

// CloneTemplate copies one version of a template into a new template (draft).
func (s *Service) CloneTemplate(ctx context.Context, id string, version int, newName string) (store.Template, error) {
	if !authz.CanTemplate(SubjectFrom(ctx), authz.Object{}, authz.TemplateCreate) {
		return store.Template{}, ErrForbidden
	}
	source, err := s.store.GetTemplate(ctx, id)
	if err != nil {
		return store.Template{}, err
	}
	v, err := s.store.GetTemplateVersion(ctx, id, version)
	if err != nil {
		return store.Template{}, err
	}
	spec, err := decodeSpec(v.Spec)
	if err != nil {
		return store.Template{}, err
	}
	return s.CreateTemplate(ctx, TemplateInput{
		Name: newName, DisplayName: source.DisplayName + " (copy)", Description: source.Description, Tags: source.Tags, Spec: spec,
	})
}

func (s *Service) mayEditTemplate(ctx context.Context, id string) (store.Template, error) {
	t, err := s.store.GetTemplate(ctx, id)
	if err != nil {
		return t, err
	}
	obj, err := s.templateObject(ctx, t)
	if err != nil {
		return t, err
	}
	if !authz.CanTemplate(SubjectFrom(ctx), obj, authz.TemplateEdit) {
		return t, ErrForbidden
	}
	return t, nil
}

// errBuiltin refuses changes to the shipped templates and catalog items; Clone makes an editable copy.
var errBuiltin = invalid("built-in: it cannot be changed or deleted; clone it to make your own")

var tagPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

// cleanTags lower-cases, trims, de-duplicates, sorts and checks tags.
func cleanTags(tags []string) ([]string, error) {
	seen := map[string]bool{}
	clean := []string{}
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		if !tagPattern.MatchString(t) {
			return nil, invalid("tag %q: use lowercase letters, digits and -", t)
		}
		seen[t] = true
		clean = append(clean, t)
	}
	sort.Strings(clean)
	return clean, nil
}

// DeleteTemplate removes a template, its versions and its SKUs. It is
// refused while any of those SKUs has deployed apps.
func (s *Service) DeleteTemplate(ctx context.Context, id string) ([]string, error) {
	t, err := s.mayEditTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.Builtin {
		return nil, errBuiltin
	}
	usage, err := s.store.TemplateUsage(ctx, id)
	if err != nil {
		return nil, err
	}
	var inUse []string
	removed := []string{}
	for _, u := range usage {
		if u.Apps > 0 {
			inUse = append(inUse, fmt.Sprintf("%s (%d apps)", u.Name, u.Apps))
		}
		removed = append(removed, u.Name)
	}
	if len(inUse) > 0 {
		return nil, invalid("apps are still deployed from this template's SKUs: %s - delete those apps first", strings.Join(inUse, ", "))
	}
	if err := s.store.DeleteTemplate(ctx, id); err != nil {
		return nil, err
	}
	s.audit(ctx, "template.delete", "template/"+t.Name, "ok", fmt.Sprintf("also deleted SKUs: %v", removed))
	return removed, nil
}

// SetTemplateGrants replaces who else (users/groups) may edit a template.
func (s *Service) SetTemplateGrants(ctx context.Context, id string, grants []authz.Grant) error {
	t, err := s.mayEditTemplate(ctx, id)
	if err != nil {
		return err
	}
	for _, g := range grants {
		if (g.Kind != authz.KindUser && g.Kind != authz.KindGroup) || g.Level != authz.LevelEdit || g.SubjectID == "" {
			return invalid("template grants need kind user/group, a subject and level edit")
		}
	}
	if err := s.store.ReplaceGrants(ctx, "template", id, grants); err != nil {
		return err
	}
	s.audit(ctx, "grant.change", "template/"+t.Name, "ok", fmt.Sprintf("%d grants", len(grants)))
	return nil
}

// adminOnlyCheck refuses template settings only admins may use (Pod Security
// "privileged", an existing namespace) when a non-admin saves or publishes.
func adminOnlyCheck(subject authz.Subject, spec template.Template) error {
	if subject.Admin {
		return nil
	}
	if reasons := spec.AdminOnly(); len(reasons) > 0 {
		return invalid("only admins can use %s; ask an admin or create the namespace with the app", strings.Join(reasons, " and "))
	}
	return nil
}
