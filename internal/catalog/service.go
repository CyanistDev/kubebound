// Package catalog is the service behind templates, SKUs, the user catalog,
// previews and admin examples. HTTP handlers call it; it checks permissions
// with internal/authz and stores data with internal/store.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"unicode/utf8"

	"kubebound/internal/authz"
	"kubebound/internal/helmengine"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// ErrForbidden means the subject may not do this.
var ErrForbidden = errors.New("you do not have permission for this")

// ValidationError is a problem the admin or user can fix; Fields maps a
// variable to a message for the UI.
type ValidationError struct {
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *ValidationError) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

// Longest free text, in characters: a name fits a list column, a description a short paragraph.
const (
	MaxNameLength        = 64
	MaxDescriptionLength = 500
)

// CheckLength refuses text longer than max characters (not bytes: ü and emoji count once).
func CheckLength(field, value string, limit int) error {
	if utf8.RuneCountInString(value) > limit {
		return invalid("%s: at most %d characters", field, limit)
	}
	return nil
}

// checkInfo caps the display name and description of a template or catalog item.
func checkInfo(displayName, description string) error {
	if err := CheckLength("display name", displayName, MaxNameLength); err != nil {
		return err
	}
	return CheckLength("description", description, MaxDescriptionLength)
}

// Auditor records audit events.
type Auditor func(ctx context.Context, action, object, result, detail string)

// Service implements the catalog.
type Service struct {
	store *store.Store
	helm  *helmengine.Renderer
	audit Auditor
}

// New creates the service.
func New(s *store.Store, helm *helmengine.Renderer, audit Auditor) *Service {
	return &Service{store: s, helm: helm, audit: audit}
}

// subjectKey is the context key for the logged-in subject.
type subjectKey struct{}

// WithSubject stores the logged-in subject in ctx (done by the auth middleware).
func WithSubject(ctx context.Context, s authz.Subject) context.Context {
	return context.WithValue(ctx, subjectKey{}, s)
}

// SubjectFrom returns the logged-in subject.
func SubjectFrom(ctx context.Context) authz.Subject {
	s, _ := ctx.Value(subjectKey{}).(authz.Subject)
	return s
}

// charsets loads admin-defined charsets.
func (s *Service) charsets(ctx context.Context) (map[string]string, error) {
	charsets := map[string]string{}
	err := s.store.GetSetting(ctx, "charsets", &charsets)
	return charsets, err
}

// Charsets returns admin-defined charsets.
func (s *Service) Charsets(ctx context.Context) (map[string]string, error) {
	return s.charsets(ctx)
}

// SetCharsets replaces admin-defined charsets (admins only).
func (s *Service) SetCharsets(ctx context.Context, charsets map[string]string) error {
	if !SubjectFrom(ctx).Admin {
		return ErrForbidden
	}
	if err := template.ValidateCharsets(charsets); err != nil {
		return invalid("%v", err)
	}
	if err := s.store.PutSetting(ctx, "charsets", charsets); err != nil {
		return err
	}
	s.audit(ctx, "settings.charsets", "", "ok", fmt.Sprintf("%d charsets", len(charsets)))
	return nil
}

// decodeSpec reads a stored template spec.
func decodeSpec(raw json.RawMessage) (template.Template, error) {
	var t template.Template
	if err := json.Unmarshal(raw, &t); err != nil {
		return t, fmt.Errorf("stored template is damaged: %w", err)
	}
	return t, nil
}

func decodeForm(raw json.RawMessage) (template.Form, error) {
	var f template.Form
	if len(raw) == 0 {
		return f, nil
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return f, fmt.Errorf("stored form is damaged: %w", err)
	}
	return f, nil
}
