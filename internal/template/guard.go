package template

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"
)

// Labels KubeBound puts on every object it manages.
const (
	LabelManagedBy = "app.kubernetes.io/managed-by"
	LabelAppID     = "kubebound.io/app-id"
	LabelSKU       = "kubebound.io/sku"
	ManagedByValue = "kubebound"
)

// Object is one rendered Kubernetes object as generic YAML data.
type Object = map[string]any

// ScopeLookup reports whether apiVersion/kind is namespaced on the target
// cluster. The deploy package backs it with the cluster's RESTMapper.
type ScopeLookup func(apiVersion, kind string) (namespaced bool, err error)

// GuardInput is everything Guard needs to check one rendered template.
type GuardInput struct {
	Manifests          string
	Namespace          string
	AllowedKinds       []string // namespaced kinds; empty = DefaultAllowedKinds
	AllowClusterScoped []string // cluster-scoped kinds the admin allowed
	Labels             map[string]string
	IsNamespaced       ScopeLookup
}

// Guard parses rendered manifests and enforces the safety rules:
// valid objects only, allowed kinds only, everything namespaced lands in the
// app's namespace, and KubeBound labels on every object. Cluster-side checks
// (collisions, dry-run) are done later by the deploy package.
func Guard(in GuardInput) ([]Object, error) {
	if in.Namespace == "" {
		return nil, fmt.Errorf("guard: app namespace is empty")
	}
	allowed := in.AllowedKinds
	if len(allowed) == 0 {
		allowed = DefaultAllowedKinds
	}

	docs, err := splitDocuments(in.Manifests)
	if err != nil {
		return nil, err
	}

	var objects []Object
	for i, doc := range docs {
		var obj Object
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			return nil, fmt.Errorf("document %d: invalid YAML: %w", i+1, err)
		}
		if obj == nil {
			continue // only comments
		}
		if err := checkObject(obj, in, allowed); err != nil {
			return nil, fmt.Errorf("document %d: %w", i+1, err)
		}
		addLabels(obj, in.Labels)
		objects = append(objects, obj)
	}
	if len(objects) == 0 {
		return nil, fmt.Errorf("guard: template rendered no objects")
	}
	return objects, nil
}

func checkObject(obj Object, in GuardInput, allowed []string) error {
	apiVersion, _ := obj["apiVersion"].(string)
	kind, _ := obj["kind"].(string)
	metadata, _ := obj["metadata"].(map[string]any)
	if apiVersion == "" || kind == "" || metadata == nil {
		return fmt.Errorf("apiVersion, kind and metadata are required")
	}
	name, _ := metadata["name"].(string)
	if name == "" {
		return fmt.Errorf("%s: metadata.name is required", kind)
	}
	where := kind + "/" + name

	namespaced, err := in.IsNamespaced(apiVersion, kind)
	if err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}

	if !namespaced {
		if !slices.Contains(in.AllowClusterScoped, kind) {
			return fmt.Errorf("%s: cluster-scoped kind %s is not allowed by this template", where, kind)
		}
		if _, set := metadata["namespace"]; set {
			return fmt.Errorf("%s: cluster-scoped object must not set metadata.namespace", where)
		}
		return nil
	}

	if !slices.Contains(allowed, kind) {
		return fmt.Errorf("%s: kind %s is not allowed by this template", where, kind)
	}
	if ns, set := metadata["namespace"]; set && ns != in.Namespace {
		return fmt.Errorf("%s: namespace %v is outside the app namespace %s", where, ns, in.Namespace)
	}
	metadata["namespace"] = in.Namespace
	return nil
}

// addLabels labels the object and what Kubernetes makes from it ("label everything"): the pod
// templates of workloads (so Pods and ReplicaSets carry the labels) and StatefulSet volume claim templates (so their
// volumes do).
func addLabels(obj Object, labels map[string]string) {
	labelMeta(obj, labels)
	spec, _ := obj["spec"].(map[string]any)
	if spec == nil {
		return
	}
	switch obj["kind"] {
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "ReplicationController":
		labelChild(spec, "template", labels)
	case "CronJob":
		if job, ok := spec["jobTemplate"].(map[string]any); ok {
			labelMeta(job, labels)
			if jobSpec, ok := job["spec"].(map[string]any); ok {
				labelChild(jobSpec, "template", labels)
			}
		}
	}
	if obj["kind"] == "StatefulSet" {
		claims, _ := spec["volumeClaimTemplates"].([]any)
		for _, claim := range claims {
			if c, ok := claim.(map[string]any); ok {
				labelMeta(c, labels)
			}
		}
	}
}

// labelChild labels parent[key] when it is there (a pod template); it never adds a template that is not there.
func labelChild(parent map[string]any, key string, labels map[string]string) {
	if child, ok := parent[key].(map[string]any); ok {
		labelMeta(child, labels)
	}
}

// labelMeta sets labels in obj.metadata.labels, adding metadata where it is missing.
func labelMeta(obj map[string]any, labels map[string]string) {
	metadata, _ := obj["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		obj["metadata"] = metadata
	}
	existing, _ := metadata["labels"].(map[string]any)
	if existing == nil {
		existing = map[string]any{}
	}
	for key, value := range labels {
		existing[key] = value
	}
	metadata["labels"] = existing
}

// splitDocuments splits multi-document YAML on "---" separator lines.
func splitDocuments(text string) ([]string, error) {
	var docs []string
	var current strings.Builder

	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "---" || strings.HasPrefix(line, "--- ") {
			docs = appendIfNotBlank(docs, current.String())
			current.Reset()
			continue
		}
		current.WriteString(line)
		current.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read manifests: %w", err)
	}
	return appendIfNotBlank(docs, current.String()), nil
}

func appendIfNotBlank(docs []string, doc string) []string {
	if strings.TrimSpace(doc) == "" {
		return docs
	}
	return append(docs, doc)
}

// MarkSecretValues flags random values as sensitive when they appear in a
// Secret's data or stringData, so the UI masks them even if the template forgot to.
func MarkSecretValues(objects []Object, values map[string]StoredValue) {
	var secretText strings.Builder
	for _, obj := range objects {
		if obj["kind"] != "Secret" {
			continue
		}
		for _, field := range []string{"data", "stringData"} {
			if data, ok := obj[field].(map[string]any); ok {
				for _, v := range data {
					fmt.Fprint(&secretText, v)
					secretText.WriteByte('\n')
				}
			}
		}
	}
	text := secretText.String()
	for id, v := range values {
		if v.Sensitive || v.Value == "" {
			continue
		}
		// `data` holds base64, `stringData` plain text — check both forms.
		encoded := base64.StdEncoding.EncodeToString([]byte(v.Value))
		if strings.Contains(text, v.Value) || strings.Contains(text, encoded) {
			v.Sensitive = true
			values[id] = v
		}
	}
}
