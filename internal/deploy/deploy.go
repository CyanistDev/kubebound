// Package deploy applies rendered objects to a cluster and removes them
// again. It uses server-side apply (field manager "kubebound"), never takes
// over objects that belong to someone else, and records what it applied.
package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	"kubebound/internal/cluster"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

const fieldManager = "kubebound"

// Plan is one app's desired state on a cluster.
type Plan struct {
	AppID           string
	Namespace       string
	CreateNamespace bool
	Labels          map[string]string // put on the namespace too
	PodSecurity     string            // Pod Security level for a namespace KubeBound creates
	// Progress, if set, is called before each object is applied (done counts from 1).
	Progress func(done, total int, what string)
	Objects  []template.Object
}

// Apply makes the cluster match the plan: namespace first, then a dry run of
// every object, then the real apply. It returns the applied inventory.
func Apply(ctx context.Context, c *cluster.Client, p Plan) ([]store.InventoryItem, error) {
	if p.CreateNamespace {
		if err := ensureNamespace(ctx, c, p); err != nil {
			return nil, err
		}
	}
	for _, obj := range p.Objects {
		existing, err := checkOwner(ctx, c, obj, p.AppID)
		if err != nil {
			return nil, err
		}
		keepClaimTemplates(obj, existing)
	}
	// Dry run everything first, so a broken object fails before anything changes.
	for _, obj := range p.Objects {
		if err := applyOne(ctx, c, obj, true); err != nil {
			return nil, fmt.Errorf("check %s: %w", describe(obj), err)
		}
	}
	var inventory []store.InventoryItem
	for i, obj := range p.Objects {
		if p.Progress != nil {
			p.Progress(i+1, len(p.Objects), describe(obj))
		}
		if err := applyOne(ctx, c, obj, false); err != nil {
			return inventory, fmt.Errorf("apply %s: %w", describe(obj), err)
		}
		inventory = append(inventory, item(obj))
	}
	labelStatefulSetVolumes(ctx, c, p)
	return inventory, nil
}

// keepClaimTemplates: Kubernetes does not allow changing a StatefulSet's volume claim templates, so the labels
// KubeBound now puts there are left out for a StatefulSet that was created without them (its volumes are labelled
// by labelStatefulSetVolumes instead). Any other change to the templates still fails as before.
func keepClaimTemplates(obj template.Object, existing *unstructured.Unstructured) {
	if existing == nil || obj["kind"] != "StatefulSet" {
		return
	}
	old, _, _ := unstructured.NestedSlice(existing.Object, "spec", "volumeClaimTemplates")
	oldLabels := map[string]map[string]any{}
	for _, c := range old {
		if m, ok := c.(map[string]any); ok {
			name, _, _ := unstructured.NestedString(m, "metadata", "name")
			labels, _, _ := unstructured.NestedMap(m, "metadata", "labels")
			oldLabels[name] = labels
		}
	}
	spec, _ := obj["spec"].(map[string]any)
	claims, _ := spec["volumeClaimTemplates"].([]any)
	for _, c := range claims {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		meta, _ := m["metadata"].(map[string]any)
		name, _ := meta["name"].(string)
		before, found := oldLabels[name]
		if !found {
			continue
		}
		if before == nil {
			delete(meta, "labels")
		} else {
			meta["labels"] = before
		}
	}
}

// labelStatefulSetVolumes gives the volumes of the plan's StatefulSets (<claim>-<statefulset>-<n>) the app's labels
// where they lack them: volumes of StatefulSets made before their claim templates were labelled. Best effort: a
// failure here does not fail the deploy.
func labelStatefulSetVolumes(ctx context.Context, c *cluster.Client, p Plan) {
	var sets []string
	for _, obj := range p.Objects {
		if obj["kind"] == "StatefulSet" {
			sets = append(sets, (&unstructured.Unstructured{Object: obj}).GetName())
		}
	}
	if len(sets) == 0 {
		return
	}
	claims, err := c.Typed.CoreV1().PersistentVolumeClaims(p.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return
	}
	for _, pvc := range claims.Items {
		if pvc.Labels[template.LabelManagedBy] == template.ManagedByValue || !ofStatefulSet(pvc.Name, sets) {
			continue
		}
		patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"labels": p.Labels}})
		_, _ = c.Typed.CoreV1().PersistentVolumeClaims(p.Namespace).Patch(ctx, pvc.Name, types.MergePatchType, patch, metav1.PatchOptions{FieldManager: fieldManager})
	}
}

// ofStatefulSet: name is <claim>-<set>-<n> for one of the sets.
func ofStatefulSet(name string, sets []string) bool {
	for _, set := range sets {
		i := strings.LastIndex(name, "-"+set+"-")
		if i <= 0 {
			continue
		}
		ordinal := name[i+len(set)+2:]
		if ordinal != "" && strings.Trim(ordinal, "0123456789") == "" {
			return true
		}
	}
	return false
}

// Refused is the cluster (or an existing object) saying no to a plan: the app cannot be deployed as it is.
type Refused struct{ Err error }

func (r *Refused) Error() string { return r.Err.Error() }
func (r *Refused) Unwrap() error { return r.Err }

// Check asks the cluster whether it would accept every object, without changing anything: the same dry run Apply
// does, run before an app is saved so a bad render is refused at once. Objects for a namespace that does not exist
// yet are tried in "default" instead (a dry-run create: Kubernetes validates before it looks for a name clash, so
// "already exists" there means the object passed). A refusal is *Refused; other errors mean the cluster could not
// be asked. A plan without AppID (a preview) skips the "managed by this app" check.
func Check(ctx context.Context, c *cluster.Client, p Plan) error {
	for _, obj := range p.Objects {
		if p.AppID == "" {
			break
		}
		existing, err := checkOwner(ctx, c, obj, p.AppID)
		if err != nil {
			return refusal(err)
		}
		keepClaimTemplates(obj, existing)
	}
	missing := false
	if p.CreateNamespace && p.Namespace != "" {
		_, err := c.Typed.CoreV1().Namespaces().Get(ctx, p.Namespace, metav1.GetOptions{})
		switch {
		case apierrors.IsNotFound(err):
			missing = true
		case err != nil:
			return fmt.Errorf("read namespace %s: %w", p.Namespace, err)
		}
	}
	for _, obj := range p.Objects {
		var err error
		if missing && (&unstructured.Unstructured{Object: obj}).GetNamespace() == p.Namespace {
			err = createElsewhere(ctx, c, obj)
		} else {
			err = applyOne(ctx, c, obj, true)
		}
		if err != nil {
			return refusal(fmt.Errorf("%s: %w", describe(obj), err))
		}
	}
	return nil
}

// refusal marks errors that are the cluster's answer about the objects (invalid, forbidden, conflict, not managed
// by this app) as *Refused; connection and server errors stay as they are.
func refusal(err error) error {
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		switch {
		case apierrors.IsInternalError(err), apierrors.IsServiceUnavailable(err), apierrors.IsTimeout(err),
			apierrors.IsServerTimeout(err), apierrors.IsTooManyRequests(err), apierrors.IsUnauthorized(err):
			return err
		}
		return &Refused{Err: err}
	}
	if meta.IsNoMatchError(err) || strings.Contains(err.Error(), "not managed by this app") {
		return &Refused{Err: err}
	}
	return err
}

// createElsewhere dry-runs creating a copy of obj in the "default" namespace.
func createElsewhere(ctx context.Context, c *cluster.Client, obj template.Object) error {
	u := (&unstructured.Unstructured{Object: obj}).DeepCopy()
	u.SetNamespace(metav1.NamespaceDefault)
	res, err := c.Resource(u.GetAPIVersion(), u.GetKind(), metav1.NamespaceDefault)
	if err != nil {
		return err
	}
	_, err = res.Create(ctx, u, metav1.CreateOptions{FieldManager: fieldManager, DryRun: []string{metav1.DryRunAll}})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

func applyOne(ctx context.Context, c *cluster.Client, obj template.Object, dryRun bool) error {
	u := unstructured.Unstructured{Object: obj}
	res, err := c.Resource(u.GetAPIVersion(), u.GetKind(), u.GetNamespace())
	if err != nil {
		return err
	}
	opts := metav1.ApplyOptions{FieldManager: fieldManager, Force: true}
	if dryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	_, err = res.Apply(ctx, u.GetName(), &u, opts)
	return err
}

// checkOwner refuses to touch an existing object that another app (or a
// human) created: it must carry this app's id label.
func checkOwner(ctx context.Context, c *cluster.Client, obj template.Object, appID string) (*unstructured.Unstructured, error) {
	u := unstructured.Unstructured{Object: obj}
	res, err := c.Resource(u.GetAPIVersion(), u.GetKind(), u.GetNamespace())
	if err != nil {
		return nil, err
	}
	existing, err := res.Get(ctx, u.GetName(), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", describe(obj), err)
	}
	if existing.GetLabels()[template.LabelAppID] != appID {
		return nil, fmt.Errorf("%s already exists and is not managed by this app; choose other names", describe(obj))
	}
	return existing, nil
}

func ensureNamespace(ctx context.Context, c *cluster.Client, p Plan) error {
	security := podSecurityLabels(p.PodSecurity)
	existing, err := c.Typed.CoreV1().Namespaces().Get(ctx, p.Namespace, metav1.GetOptions{})
	if err == nil {
		if existing.Labels[template.LabelAppID] != p.AppID {
			return fmt.Errorf("namespace %s already exists and is not managed by this app", p.Namespace)
		}
		// Keep the Pod Security level in step with the template (e.g. after an upgrade).
		if len(security) == 0 {
			return nil
		}
		patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"labels": security}})
		_, err = c.Typed.CoreV1().Namespaces().Patch(ctx, p.Namespace, types.MergePatchType, patch, metav1.PatchOptions{FieldManager: fieldManager})
		if err != nil {
			return fmt.Errorf("set pod security on namespace %s: %w", p.Namespace, err)
		}
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("read namespace %s: %w", p.Namespace, err)
	}
	labels := map[string]string{}
	for k, v := range p.Labels {
		labels[k] = v
	}
	for k, v := range security {
		labels[k] = v
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: p.Namespace, Labels: labels}}
	_, err = c.Typed.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{FieldManager: fieldManager})
	if err != nil {
		return fmt.Errorf("create namespace %s: %w", p.Namespace, err)
	}
	return nil
}

// podSecurityLabels are the Kubernetes Pod Security Admission labels for a
// level: enforce it, and also warn/audit at the same level.
func podSecurityLabels(level string) map[string]string {
	if level == "" {
		return nil // POD_SECURITY=false: no labels
	}
	return map[string]string{
		"pod-security.kubernetes.io/enforce":         level,
		"pod-security.kubernetes.io/enforce-version": "latest",
		"pod-security.kubernetes.io/warn":            level,
		"pod-security.kubernetes.io/audit":           level,
	}
}

// NamespaceTaken is a template.NameTaken check for "unique=namespace".
func NamespaceTaken(c *cluster.Client) template.NameTaken {
	return func(ctx context.Context, unique, name string) (bool, error) {
		if unique != "namespace" {
			return false, fmt.Errorf("unique=%s is not supported yet (only namespace)", unique)
		}
		_, err := c.Typed.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return err == nil, err
	}
}

func item(obj template.Object) store.InventoryItem {
	u := unstructured.Unstructured{Object: obj}
	return store.InventoryItem{APIVersion: u.GetAPIVersion(), Kind: u.GetKind(), Namespace: u.GetNamespace(), Name: u.GetName()}
}

func describe(obj template.Object) string {
	u := unstructured.Unstructured{Object: obj}
	return u.GetKind() + "/" + u.GetName()
}
