package deploy

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kubebound/internal/cluster"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// volumeKinds are kept on delete unless the user asks to delete volumes.
var volumeKinds = map[string]bool{"PersistentVolumeClaim": true, "PersistentVolume": true}

// workloadKinds are deleted first so pods stop before their config disappears.
var workloadKinds = map[string]bool{"Deployment": true, "StatefulSet": true, "DaemonSet": true, "Job": true, "CronJob": true, "ReplicaSet": true}

// Prune deletes objects that were in the old inventory but are no longer
// rendered (after an upgrade). Volumes are never pruned automatically.
func Prune(ctx context.Context, c *cluster.Client, appID string, old, current []store.InventoryItem) ([]store.InventoryItem, error) {
	keep := map[store.InventoryItem]bool{}
	for _, it := range current {
		keep[it] = true
	}
	var kept []store.InventoryItem
	for _, it := range old {
		if keep[it] {
			continue
		}
		if volumeKinds[it.Kind] {
			kept = append(kept, it) // stays in the inventory so a later delete can still remove it
			continue
		}
		if err := deleteItem(ctx, c, appID, it); err != nil {
			return kept, err
		}
	}
	return kept, nil
}

// Result of Remove.
type Result struct {
	Remaining []store.InventoryItem // kept volumes (empty when everything is gone)
	Namespace string                // "deleted", "kept" or ""
}

// Remove deletes an app's objects: workloads first, then the rest. Volumes
// are kept unless deleteVolumes is set. A namespace KubeBound created is
// deleted only when nothing is kept in it.
func Remove(ctx context.Context, c *cluster.Client, appID string, inventory []store.InventoryItem, namespace string, createdNamespace, deleteVolumes bool) (Result, error) {
	var result Result
	if err := removeFileHelpers(ctx, c, namespace, appID); err != nil {
		return result, err
	}
	ordered := append(filter(inventory, func(it store.InventoryItem) bool { return workloadKinds[it.Kind] }),
		filter(inventory, func(it store.InventoryItem) bool { return !workloadKinds[it.Kind] })...)

	for _, it := range ordered {
		if volumeKinds[it.Kind] && !deleteVolumes {
			result.Remaining = append(result.Remaining, it)
			continue
		}
		if err := deleteItem(ctx, c, appID, it); err != nil {
			return result, err
		}
	}

	if createdNamespace && namespace != "" {
		if len(result.Remaining) > 0 {
			// Keep the namespace (it holds the volumes) and mark it so admins can find it.
			patch := []byte(`{"metadata":{"labels":{"kubebound.io/retained":"true"}}}`)
			_, err := c.Typed.CoreV1().Namespaces().Patch(ctx, namespace, "application/merge-patch+json", patch, metav1.PatchOptions{FieldManager: fieldManager})
			if err != nil && !apierrors.IsNotFound(err) {
				return result, fmt.Errorf("mark namespace %s as retained: %w", namespace, err)
			}
			result.Namespace = "kept"
		} else {
			ns, err := c.Typed.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{})
			switch {
			case apierrors.IsNotFound(err):
				result.Namespace = "deleted"
			case err != nil:
				return result, fmt.Errorf("read namespace %s: %w", namespace, err)
			case ns.Labels[template.LabelAppID] != appID:
				// Not ours (any more): never delete someone else's namespace.
				result.Namespace = "kept"
			default:
				uid := ns.UID
				err = c.Typed.CoreV1().Namespaces().Delete(ctx, namespace, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}})
				if err != nil && !apierrors.IsNotFound(err) {
					return result, fmt.Errorf("delete namespace %s: %w", namespace, err)
				}
				result.Namespace = "deleted"
			}
		}
	}
	return result, nil
}

// deleteItem deletes one object, but only if it still carries this app's id
// label (and is the same object that was checked: UID precondition).
func deleteItem(ctx context.Context, c *cluster.Client, appID string, it store.InventoryItem) error {
	res, err := c.Resource(it.APIVersion, it.Kind, it.Namespace)
	if err != nil {
		return err
	}
	existing, err := res.Get(ctx, it.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s/%s: %w", it.Kind, it.Name, err)
	}
	if existing.GetLabels()[template.LabelAppID] != appID {
		return nil // not ours (any more): leave it alone
	}
	uid := existing.GetUID()
	background := metav1.DeletePropagationBackground
	err = res.Delete(ctx, it.Name, metav1.DeleteOptions{PropagationPolicy: &background, Preconditions: &metav1.Preconditions{UID: &uid}})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete %s/%s: %w", it.Kind, it.Name, err)
	}
	return nil
}

func filter(items []store.InventoryItem, keep func(store.InventoryItem) bool) []store.InventoryItem {
	var out []store.InventoryItem
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}

// removeFileHelpers deletes the app's storage explorer helper pods: they mount its volumes and would hold them until
// they stop. List + delete (not deletecollection) keeps to the approved ClusterRole verbs. A cluster without the
// storage explorer's rights is no error: there are no helpers there.
func removeFileHelpers(ctx context.Context, c *cluster.Client, namespace, appID string) error {
	if namespace == "" {
		return nil
	}
	pods := c.Typed.CoreV1().Pods(namespace)
	list, err := pods.List(ctx, metav1.ListOptions{LabelSelector: "kubebound.io/files=true," + template.LabelAppID + "=" + appID})
	if err != nil {
		return nil //nolint:nilerr // listing pods is only needed for helpers; status reads report cluster problems
	}
	for _, pod := range list.Items {
		err := pods.Delete(ctx, pod.Name, metav1.DeleteOptions{GracePeriodSeconds: new(int64)})
		if err != nil && !apierrors.IsNotFound(err) && !apierrors.IsForbidden(err) {
			return fmt.Errorf("remove file helper %s: %w", pod.Name, err)
		}
	}
	return nil
}
