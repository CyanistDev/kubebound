package template

// Engine selects how a template turns into Kubernetes objects.
type Engine string

const (
	// EngineManifests: plain Kubernetes YAML with ${{ }} placeholders.
	EngineManifests Engine = "manifests"
	// EngineHelm: an unchanged Helm chart; KubeBound only renders an extra values file.
	EngineHelm Engine = "helm"
)

// Template is the resource part of a catalog item: only YAML with
// placeholders. How each variable is asked for lives in the SKU's Form.
type Template struct {
	Engine    Engine    `json:"engine"`
	Namespace Namespace `json:"namespace"`
	// Files are the YAML files of an EngineManifests template, e.g.
	// deployment.yaml, service.yaml: rendered in this order and joined into
	// one manifest stream.
	Files []ManifestFile `json:"files,omitempty"`
	// Helm is used by EngineHelm.
	Helm *HelmSource `json:"helm,omitempty"`

	AllowedKinds       []string `json:"allowedKinds,omitempty"`       // namespaced kinds; empty = DefaultAllowedKinds
	AllowClusterScoped []string `json:"allowClusterScoped,omitempty"` // e.g. PersistentVolume for hostPath volumes
}

// ManifestFile is one named YAML file of a template.
type ManifestFile struct {
	Name    string `json:"name"`    // e.g. deployment.yaml
	Content string `json:"content"` // YAML with ${{ }} placeholders; may hold several documents
}

// Namespace says where the app's namespaced objects go.
type Namespace struct {
	Name   string `json:"name"`             // usually ${{ var.namespace }}
	Create bool   `json:"create,omitempty"` // KubeBound creates the namespace for the app
	// PodSecurity is the Kubernetes Pod Security level KubeBound puts on the
	// namespaces it creates: "baseline" (default), "restricted" or "privileged"
	// (privileged pods, hostPath, host network; only admins may choose it).
	PodSecurity string `json:"podSecurity,omitempty"`
}

// Pod Security levels (https://kubernetes.io/docs/concepts/security/pod-security-standards/).
const (
	PodSecurityRestricted = "restricted"
	PodSecurityBaseline   = "baseline"
	PodSecurityPrivileged = "privileged"
)

// PodSecurityLevel is the effective level ("baseline" when not set).
func (n Namespace) PodSecurityLevel() string {
	if n.PodSecurity == "" {
		return PodSecurityBaseline
	}
	return n.PodSecurity
}

// PodSecurityEnforced is false when POD_SECURITY=false: namespaces
// get no Pod Security labels and the level setting is ignored.
var PodSecurityEnforced = true

// AdminOnly lists the settings of this template that only admins may save:
// Pod Security "privileged" and using an existing namespace (which KubeBound
// cannot put Pod Security labels on).
func (t Template) AdminOnly() []string {
	var reasons []string
	if !PodSecurityEnforced {
		return nil // nothing is restricted when Pod Security is off
	}
	if t.Namespace.PodSecurityLevel() == PodSecurityPrivileged {
		reasons = append(reasons, "Pod Security \"privileged\"")
	}
	if !t.Namespace.Create {
		reasons = append(reasons, "using an existing namespace (not created by KubeBound)")
	}
	return reasons
}

// HelmSource points at an unchanged chart. Values is an extra values file
// with placeholders, layered on top of the chart's own values.yaml.
type HelmSource struct {
	Repo    string `json:"repo"` // https:// repo URL or oci:// registry
	Chart   string `json:"chart"`
	Version string `json:"version"`
	Values  string `json:"values"`
	// ReleaseName is the Helm release name used for rendering (resource names often start with it). Default "app".
	ReleaseName string `json:"releaseName,omitempty"`
}

// FieldKind is how the form creator treats one variable.
type FieldKind string

const (
	// Shown to the user.
	KindText        FieldKind = "text"
	KindTextarea    FieldKind = "textarea"
	KindNumber      FieldKind = "number"
	KindToggle      FieldKind = "toggle"
	KindDropdown    FieldKind = "dropdown"
	KindRadio       FieldKind = "radio"
	KindCheckboxes  FieldKind = "checkboxes"
	KindMultiselect FieldKind = "multiselect"
	// Hidden from the user.
	KindFixed  FieldKind = "fixed"  // admin sets the value
	KindRandom FieldKind = "random" // generated once per app
	KindUnset  FieldKind = "unset"  // deliberately empty; template must handle it (? or if isset)
)

// IsShown reports whether the user sees this kind in the form.
func (k FieldKind) IsShown() bool {
	switch k {
	case KindFixed, KindRandom, KindUnset:
		return false
	}
	return true
}

// IsChoice reports whether the kind picks from Options.
func (k FieldKind) IsChoice() bool {
	switch k {
	case KindDropdown, KindRadio, KindCheckboxes, KindMultiselect:
		return true
	}
	return false
}

// IsList reports whether the kind produces a list.
func (k FieldKind) IsList() bool { return k == KindCheckboxes || k == KindMultiselect }

// Form is what the form creator edits for one SKU: one Field per template
// variable, plus extra outputs for the app page.
type Form struct {
	Fields  []Field  `json:"fields"`
	Outputs []Output `json:"outputs,omitempty"`
}

// Field configures one template variable (var.<Variable>).
type Field struct {
	Variable string    `json:"variable"`
	Kind     FieldKind `json:"kind"`

	// Shown fields.
	Label       string   `json:"label,omitempty"`
	Help        string   `json:"help,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Group       string   `json:"group,omitempty"` // form section title
	Required    bool     `json:"required,omitempty"`
	Default     any      `json:"default,omitempty"`
	Options     []Option `json:"options,omitempty"`
	Pattern     string   `json:"pattern,omitempty"` // regex for text fields
	PatternHelp string   `json:"patternHelp,omitempty"`
	Min         *int     `json:"min,omitempty"`
	Max         *int     `json:"max,omitempty"`
	ShowIf      string   `json:"showIf,omitempty"` // condition on earlier fields, e.g. var.gpu != ""

	// Hidden fields.
	Value  any             `json:"value,omitempty"`  // KindFixed
	Random *RandomSettings `json:"random,omitempty"` // KindRandom

	// App page.
	ShowAfterDeploy bool `json:"showAfterDeploy,omitempty"`
	Sensitive       bool `json:"sensitive,omitempty"` // masked; reveal is audited
}

// Option maps what the user sees to what goes into the YAML. Value may be
// empty (counts as "not set") or a multi-line YAML snippet.
type Option struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// RandomSettings configures a KindRandom field.
type RandomSettings struct {
	Charset string `json:"charset,omitempty"` // built-in or admin charset name; default lower-alnum
	Chars   string `json:"chars,omitempty"`   // custom characters instead of a charset
	Length  int    `json:"length"`
	Prefix  string `json:"prefix,omitempty"`
	Suffix  string `json:"suffix,omitempty"`
	Unique  string `json:"unique,omitempty"` // "namespace" or a Kind: regenerate if the name is taken
}

// Output is an extra line on the app page, e.g. a URL built from placeholders.
type Output struct {
	Label     string `json:"label"`
	Value     string `json:"value"`
	Sensitive bool   `json:"sensitive,omitempty"`
}

// DefaultAllowedKinds is used when a template does not set AllowedKinds.
var DefaultAllowedKinds = []string{
	"Deployment", "StatefulSet", "Service", "Ingress", "ConfigMap", "Secret",
	"PersistentVolumeClaim", "ServiceAccount", "Role", "RoleBinding", "Job", "CronJob",
	"NetworkPolicy", "HorizontalPodAutoscaler", "PodDisruptionBudget",
}
