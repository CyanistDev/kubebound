package quota

import (
	"k8s.io/apimachinery/pkg/api/resource"

	"kubebound/internal/template"
)

// Footprint is what one app needs, read from its rendered objects:
//   - Pods, and the pod templates of Deployment, StatefulSet, ReplicaSet,
//     ReplicationController (× replicas), Job (× parallelism), CronJob
//     (× parallelism, counted as if always running) and DaemonSet (× 1,
//     the node count is unknown).
//   - Per container the larger of request and limit; init containers count
//     like Kubernetes does (the larger of the biggest init container and the
//     sum of the normal containers).
//   - PVC sizes and StatefulSet volumeClaimTemplates (× replicas) as storage.
//   - apps = 1.
//
// Containers without requests/limits count as 0; use a LimitRange in the
// namespace or set resources in the template to make them count.
func Footprint(objects []template.Object) map[string]string {
	total := map[string]resource.Quantity{Apps: resource.MustParse("1")}
	for _, obj := range objects {
		kind, _ := obj["kind"].(string)
		spec := mapAt(obj, "spec")
		switch kind {
		case "Pod":
			addPod(total, spec, 1)
		case "Deployment", "ReplicaSet", "ReplicationController":
			addPod(total, mapAt(spec, "template", "spec"), number(spec["replicas"], 1))
		case "StatefulSet":
			replicas := number(spec["replicas"], 1)
			addPod(total, mapAt(spec, "template", "spec"), replicas)
			for _, claim := range list(spec["volumeClaimTemplates"]) {
				addScaled(total, Storage, claimSize(asMap(claim)), replicas)
			}
		case "DaemonSet":
			addPod(total, mapAt(spec, "template", "spec"), 1)
		case "Job":
			addPod(total, mapAt(spec, "template", "spec"), number(spec["parallelism"], 1))
		case "CronJob":
			job := mapAt(spec, "jobTemplate", "spec")
			addPod(total, mapAt(job, "template", "spec"), number(job["parallelism"], 1))
		case "PersistentVolumeClaim":
			addScaled(total, Storage, claimSize(obj), 1)
		}
	}
	return toStrings(total)
}

// addPod adds one pod spec's effective resources times n.
func addPod(total map[string]resource.Quantity, podSpec map[string]any, n int64) {
	if podSpec == nil || n <= 0 {
		return
	}
	sum := map[string]resource.Quantity{}
	for _, c := range list(podSpec["containers"]) {
		for name, q := range containerNeeds(asMap(c)) {
			add(sum, name, q)
		}
	}
	// Init containers run one at a time before the others.
	for _, c := range list(podSpec["initContainers"]) {
		for name, q := range containerNeeds(asMap(c)) {
			if current := sum[name]; q.Cmp(current) > 0 {
				sum[name] = q
			}
		}
	}
	for name, q := range sum {
		addScaled(total, name, q, n)
	}
}

// containerNeeds is the larger of request and limit for every resource.
func containerNeeds(c map[string]any) map[string]resource.Quantity {
	needs := map[string]resource.Quantity{}
	resources := mapAt(c, "resources")
	for _, section := range []string{"requests", "limits"} {
		for name, raw := range mapAt(resources, section) {
			q, ok := quantity(raw)
			if !ok {
				continue
			}
			if current, seen := needs[name]; !seen || q.Cmp(current) > 0 {
				needs[name] = q
			}
		}
	}
	return needs
}

func claimSize(claim map[string]any) resource.Quantity {
	q, _ := quantity(mapAt(claim, "spec", "resources", "requests")["storage"])
	return q
}

func addScaled(total map[string]resource.Quantity, name string, q resource.Quantity, n int64) {
	if q.IsZero() || n <= 0 {
		return
	}
	scaled := q.DeepCopy()
	for i := int64(1); i < n; i++ {
		scaled.Add(q)
	}
	add(total, name, scaled)
}

// ---- reading unstructured objects ----

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func mapAt(obj map[string]any, path ...string) map[string]any {
	current := obj
	for _, key := range path {
		if current == nil {
			return nil
		}
		current = asMap(current[key])
	}
	return current
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

// number reads replicas/parallelism (YAML numbers may decode as int, int64 or float64).
func number(v any, fallback int64) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return fallback
}

func quantity(v any) (resource.Quantity, bool) {
	switch x := v.(type) {
	case string:
		q, err := resource.ParseQuantity(x)
		return q, err == nil
	case int:
		return *resource.NewQuantity(int64(x), resource.DecimalSI), true
	case int64:
		return *resource.NewQuantity(x, resource.DecimalSI), true
	case float64:
		return *resource.NewMilliQuantity(int64(x*1000), resource.DecimalSI), true
	}
	return resource.Quantity{}, false
}
