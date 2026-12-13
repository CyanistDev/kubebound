package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"kubebound/internal/catalog"
	"kubebound/internal/cluster"
	"kubebound/internal/deploy"
	"kubebound/internal/helmengine"
	generalsettings "kubebound/internal/settings"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

type renderInput struct {
	appID   string
	appName string
	sku     store.SKU
	tmpl    template.Template
	form    template.Form
	answers map[string]any
	stored  map[string]template.StoredValue // nil for a new app
	client  *cluster.Client
}

// render turns a SKU + answers into a deploy plan, using the target cluster
// for name checks and for the guard's namespaced/cluster-scoped lookup.
func (s *Service) render(ctx context.Context, in renderInput) (deploy.Plan, template.Result, error) {
	subject := catalog.SubjectFrom(ctx)
	user, err := s.store.UserByID(ctx, subject.UserID)
	if err != nil {
		return deploy.Plan{}, template.Result{}, err
	}
	charsets, err := s.catalog.Charsets(ctx)
	if err != nil {
		return deploy.Plan{}, template.Result{}, err
	}

	appURL, err := s.appURL(ctx, in.client.Name)
	if err != nil {
		return deploy.Plan{}, template.Result{}, err
	}
	publicURL := catalog.DecodeSettings(in.sku.Settings).PublicURL
	if publicURL != nil && appURL.Domain == "" {
		return deploy.Plan{}, template.Result{}, &catalog.ValidationError{Message: "this item has a public URL, but cluster " + in.client.Name + " has no app domain (System → Settings → App URLs)"}
	}

	result, err := template.Render(ctx, template.Input{
		Template: in.tmpl, Form: in.form, Answers: in.answers, Stored: in.stored, Charsets: charsets,
		Builtins: template.Builtins{
			AppID: in.appID, AppName: in.appName, UserName: user.Username, UserEmail: user.Email,
			ClusterName: in.client.Name, SKUName: in.sku.Name,
			AppDomain: appURL.Domain, AppScheme: appURL.Scheme(), OpenShift: in.client.OpenShift(),
		},
		NameTaken: deploy.NamespaceTaken(in.client),
	})
	if err != nil {
		return deploy.Plan{}, template.Result{}, asValidation(err)
	}

	// Helm templates: render the unchanged chart with the extra values file.
	if in.tmpl.Engine == template.EngineHelm {
		version, err := in.client.Typed.Discovery().ServerVersion()
		if err != nil {
			return deploy.Plan{}, template.Result{}, fmt.Errorf("read Kubernetes version: %w", err)
		}
		result.Manifests, err = s.helm.Render(ctx, helmengine.Input{
			Source: *in.tmpl.Helm, Values: result.HelmValues, ReleaseName: helmReleaseName(in.tmpl),
			Namespace: result.Namespace, KubeVersion: version.GitVersion,
		})
		if err != nil {
			return deploy.Plan{}, template.Result{}, &catalog.ValidationError{Message: err.Error()}
		}
	}

	if publicURL != nil {
		result.Manifests += "\n---\n" + ingressFor(*publicURL, appURL, result.Namespace)
	}

	labels := map[string]string{
		template.LabelManagedBy: template.ManagedByValue,
		template.LabelAppID:     in.appID,
		template.LabelSKU:       in.sku.Name,
	}
	for k, v := range s.extraLabels {
		labels[k] = v
	}
	objects, err := template.Guard(template.GuardInput{
		Manifests: result.Manifests, Namespace: result.Namespace, Labels: labels,
		AllowedKinds: in.tmpl.AllowedKinds, AllowClusterScoped: in.tmpl.AllowClusterScoped,
		IsNamespaced: in.client.IsNamespaced,
	})
	if err != nil {
		return deploy.Plan{}, template.Result{}, &catalog.ValidationError{Message: err.Error()}
	}

	// Random values that ended up in a Secret are sensitive; outputs showing them get masked too.
	template.MarkSecretValues(objects, result.Randoms)
	for i := range result.Outputs {
		for _, v := range result.Randoms {
			if v.Sensitive && v.Value != "" && strings.Contains(result.Outputs[i].Value, v.Value) {
				result.Outputs[i].Sensitive = true
			}
		}
	}

	plan := deploy.Plan{
		AppID: in.appID, Namespace: result.Namespace, CreateNamespace: in.tmpl.Namespace.Create,
		Labels: labels, PodSecurity: podSecurityFor(in.tmpl), Objects: objects,
	}
	return plan, result, nil
}

// seal stores random values and outputs encrypted in the app row.
func (s *Service) seal(a *store.App, r template.Result) error {
	randoms, err := json.Marshal(r.Randoms)
	if err != nil {
		return err
	}
	outputs, err := json.Marshal(r.Outputs)
	if err != nil {
		return err
	}
	if a.RandomsEnc, err = s.keys.Encrypt(randoms, "app/"+a.ID+"/randoms"); err != nil {
		return err
	}
	a.OutputsEnc, err = s.keys.Encrypt(outputs, "app/"+a.ID+"/outputs")
	return err
}

func (s *Service) openRandoms(a store.App) (map[string]template.StoredValue, error) {
	values := map[string]template.StoredValue{}
	if a.RandomsEnc == "" {
		return values, nil
	}
	raw, err := s.keys.Decrypt(a.RandomsEnc, "app/"+a.ID+"/randoms")
	if err != nil {
		return nil, fmt.Errorf("app %s: %w", a.Name, err)
	}
	return values, json.Unmarshal(raw, &values)
}

func (s *Service) openOutputs(a store.App) ([]template.RenderedOutput, error) {
	outputs := []template.RenderedOutput{}
	if a.OutputsEnc == "" {
		return outputs, nil
	}
	raw, err := s.keys.Decrypt(a.OutputsEnc, "app/"+a.ID+"/outputs")
	if err != nil {
		return nil, fmt.Errorf("app %s: %w", a.Name, err)
	}
	if err := json.Unmarshal(raw, &outputs); err != nil {
		return nil, err
	}
	if outputs == nil { // stored as JSON null when the SKU has no outputs
		outputs = []template.RenderedOutput{}
	}
	return outputs, nil
}

// asValidation turns form errors into a ValidationError with per-field messages.
func asValidation(err error) error {
	var fe template.FieldErrors
	if errors.As(err, &fe) {
		return &catalog.ValidationError{Message: "please fix the marked fields", Fields: fe}
	}
	return &catalog.ValidationError{Message: err.Error()}
}

// helmReleaseName is the template's release name, "app" by default.
func helmReleaseName(t template.Template) string {
	if t.Helm != nil && t.Helm.ReleaseName != "" {
		return t.Helm.ReleaseName
	}
	return "app"
}

// podSecurityFor is the level to label a new namespace with ("" = no labels,
// when POD_SECURITY=false).
func podSecurityFor(t template.Template) string {
	if !template.PodSecurityEnforced {
		return ""
	}
	return t.Namespace.PodSecurityLevel()
}

// ingressFor is the Ingress KubeBound adds for a SKU's public URL.
func ingressFor(u catalog.PublicURL, cfg generalsettings.AppURL, namespace string) string {
	host := cfg.Host(namespace)
	path := u.Path
	if path == "" {
		path = "/"
	}
	var b strings.Builder
	b.WriteString("apiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata:\n  name: kubebound-url\n")
	if cfg.TLS == "issuer" {
		fmt.Fprintf(&b, "  annotations:\n    cert-manager.io/cluster-issuer: %q\n", cfg.Issuer)
	}
	b.WriteString("spec:\n")
	if cfg.IngressClass != "" {
		fmt.Fprintf(&b, "  ingressClassName: %q\n", cfg.IngressClass)
	}
	if cfg.TLS == "default" || cfg.TLS == "issuer" {
		fmt.Fprintf(&b, "  tls:\n    - hosts: [%q]\n", host)
		if cfg.TLS == "issuer" {
			b.WriteString("      secretName: kubebound-url-tls\n")
		}
	}
	fmt.Fprintf(&b, "  rules:\n    - host: %q\n      http:\n        paths:\n          - path: %q\n            pathType: Prefix\n"+
		"            backend:\n              service:\n                name: %q\n                port:\n                  number: %d\n",
		host, path, u.Service, u.Port)
	return b.String()
}

// appURL returns the app URL settings of a cluster (zero value = none).
func (s *Service) appURL(ctx context.Context, cluster string) (generalsettings.AppURL, error) {
	all, err := generalsettings.LoadAppURLs(ctx, s.store)
	if err != nil {
		return generalsettings.AppURL{}, err
	}
	return all[cluster], nil
}
