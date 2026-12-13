package deploy

import (
	"context"
	"encoding/json"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	"kubebound/internal/cluster"
	"kubebound/internal/store"
)

// Disabling an app: scalable workloads go to 0 replicas,
// Jobs and CronJobs are suspended (Kubernetes then stops their pods).
// Everything else (volumes, Secrets, Services, the namespace) stays.
// Paused remembers the values before, keyed "Kind/name":
//
//	Deployment/StatefulSet/ReplicaSet: previous replicas
//	Job/CronJob: 1 if it was already suspended, 0 if not
type Paused map[string]int64

var scalableKinds = map[string]bool{"Deployment": true, "StatefulSet": true, "ReplicaSet": true}
var suspendableKinds = map[string]bool{"Job": true, "CronJob": true}

// lifecycleManager is the field manager for disable/enable patches.
const lifecycleManager = "kubebound-lifecycle"

// Disable scales the app's workloads to 0 and suspends its jobs. Objects
// that no longer exist are skipped. It returns what to restore on Enable.
func Disable(ctx context.Context, c *cluster.Client, inventory []store.InventoryItem) (Paused, error) {
	paused := Paused{}
	for _, it := range inventory {
		if !scalableKinds[it.Kind] && !suspendableKinds[it.Kind] {
			continue
		}
		obj, err := getItem(ctx, c, it)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return paused, err
		}
		key := it.Kind + "/" + it.Name
		if scalableKinds[it.Kind] {
			replicas, found, _ := unstructured.NestedInt64(obj.Object, "spec", "replicas")
			if !found {
				replicas = 1 // Kubernetes default
			}
			paused[key] = replicas
			err = patchItem(ctx, c, it, map[string]any{"spec": map[string]any{"replicas": 0}})
		} else {
			suspended, _, _ := unstructured.NestedBool(obj.Object, "spec", "suspend")
			paused[key] = boolToInt(suspended)
			err = patchItem(ctx, c, it, map[string]any{"spec": map[string]any{"suspend": true}})
		}
		if err != nil {
			return paused, err
		}
	}
	return paused, nil
}

// Enable restores what Disable changed. Objects that no longer exist are skipped.
func Enable(ctx context.Context, c *cluster.Client, inventory []store.InventoryItem, paused Paused) error {
	for _, it := range inventory {
		before, ok := paused[it.Kind+"/"+it.Name]
		if !ok {
			continue
		}
		var patch map[string]any
		if scalableKinds[it.Kind] {
			patch = map[string]any{"spec": map[string]any{"replicas": before}}
		} else {
			patch = map[string]any{"spec": map[string]any{"suspend": before == 1}}
		}
		if err := patchItem(ctx, c, it, patch); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

func getItem(ctx context.Context, c *cluster.Client, it store.InventoryItem) (*unstructured.Unstructured, error) {
	res, err := c.Resource(it.APIVersion, it.Kind, it.Namespace)
	if err != nil {
		return nil, err
	}
	return res.Get(ctx, it.Name, metav1.GetOptions{})
}

func patchItem(ctx context.Context, c *cluster.Client, it store.InventoryItem, patch map[string]any) error {
	res, err := c.Resource(it.APIVersion, it.Kind, it.Namespace)
	if err != nil {
		return err
	}
	body, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = res.Patch(ctx, it.Name, types.MergePatchType, body, metav1.PatchOptions{FieldManager: lifecycleManager})
	if err != nil {
		return fmt.Errorf("%s/%s: %w", it.Kind, it.Name, err)
	}
	return nil
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
