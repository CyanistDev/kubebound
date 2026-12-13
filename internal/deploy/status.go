package deploy

import (
	"context"
	"fmt"
	"io"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"

	"kubebound/internal/cluster"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// Health summarises an app as seen live in the cluster.
type Health struct {
	State     string           `json:"state"` // Ready | Progressing | Degraded | Missing
	Workloads []WorkloadStatus `json:"workloads"`
	Pods      []PodStatus      `json:"pods"`
}

// WorkloadStatus is one Deployment/StatefulSet.
type WorkloadStatus struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Ready   int32  `json:"ready"`
	Desired int32  `json:"desired"`
}

// PodStatus is one pod of the app.
type PodStatus struct {
	Name       string   `json:"name"`
	Phase      string   `json:"phase"`
	Ready      bool     `json:"ready"`
	Restarts   int32    `json:"restarts"`
	Reason     string   `json:"reason,omitempty"`
	Containers []string `json:"containers"`
}

// Event is a Kubernetes event in the app's namespace.
type Event struct {
	Time    time.Time `json:"time"`
	Type    string    `json:"type"`
	Reason  string    `json:"reason"`
	Object  string    `json:"object"`
	Message string    `json:"message"`
}

// Status reads the live health of an app's workloads and pods.
func Status(ctx context.Context, c *cluster.Client, namespace, appID string, inventory []store.InventoryItem) (Health, error) {
	h := Health{State: "Ready", Workloads: []WorkloadStatus{}, Pods: []PodStatus{}}
	for _, it := range inventory {
		var ws *WorkloadStatus
		switch it.Kind {
		case "Deployment":
			d, err := c.Typed.AppsV1().Deployments(it.Namespace).Get(ctx, it.Name, metav1.GetOptions{})
			if err != nil {
				h.State = "Missing"
				continue
			}
			ws = &WorkloadStatus{Kind: it.Kind, Name: it.Name, Ready: d.Status.ReadyReplicas, Desired: valueOr(d.Spec.Replicas, 1)}
		case "StatefulSet":
			s, err := c.Typed.AppsV1().StatefulSets(it.Namespace).Get(ctx, it.Name, metav1.GetOptions{})
			if err != nil {
				h.State = "Missing"
				continue
			}
			ws = &WorkloadStatus{Kind: it.Kind, Name: it.Name, Ready: s.Status.ReadyReplicas, Desired: valueOr(s.Spec.Replicas, 1)}
		default:
			continue
		}
		h.Workloads = append(h.Workloads, *ws)
		if ws.Ready < ws.Desired && h.State == "Ready" {
			h.State = "Progressing"
		}
	}

	// The app's pods (labelled through their templates), not the Storage helpers.
	pods, err := c.Typed.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: template.LabelAppID + "=" + appID + ",kubebound.io/files!=true"})
	if err != nil {
		return h, err
	}
	// Pods of apps deployed before pod templates were labelled carry no labels; list the namespace when it is the app's own.
	if len(pods.Items) == 0 {
		pods, err = c.Typed.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: "kubebound.io/files!=true"})
		if err != nil {
			return h, err
		}
	}
	for _, p := range pods.Items {
		ps := podStatus(p)
		if ps.Reason != "" && (ps.Reason == "CrashLoopBackOff" || ps.Reason == "ImagePullBackOff" || ps.Reason == "ErrImagePull") {
			h.State = "Degraded"
		}
		h.Pods = append(h.Pods, ps)
	}
	return h, nil
}

// AppHealth is the short live health of one app, as the app list shows it.
type AppHealth struct {
	State  string `json:"state"`            // Ready | Progressing | Degraded
	Reason string `json:"reason,omitempty"` // first problem pod reason, e.g. ImagePullBackOff
}

// problemReasons are pod reasons that make an app Degraded (not just starting).
var problemReasons = map[string]bool{
	"ImagePullBackOff": true, "ErrImagePull": true, "CrashLoopBackOff": true,
	"Unschedulable": true, "OOMKilled": true, "CreateContainerConfigError": true,
}

// HealthByApp reads the health of every KubeBound app on one cluster: two list
// calls for labelled Deployments and StatefulSets, then the pods of each
// namespace that holds them. Pods carry no app-id label, so a pod belongs to the
// app whose workload selector matches it (apps may share a namespace).
func HealthByApp(ctx context.Context, c kubernetes.Interface) (map[string]AppHealth, error) {
	selector := metav1.ListOptions{LabelSelector: template.LabelManagedBy + "=" + template.ManagedByValue}
	result := map[string]AppHealth{}
	// Workloads per namespace with their pod selector: a pod belongs to the app whose
	// workload selects it, so apps sharing a namespace (or foreign pods there) don't mix.
	type workload struct {
		app      string
		selector labels.Selector
	}
	byNamespace := map[string][]workload{}
	note := func(objLabels map[string]string, namespace string, podSelector *metav1.LabelSelector, ready, desired int32) {
		id := objLabels[template.LabelAppID]
		if id == "" {
			return
		}
		h, seen := result[id]
		if !seen {
			h = AppHealth{State: "Ready"}
		}
		if ready < desired {
			h.State = "Progressing"
		}
		result[id] = h
		if sel, err := metav1.LabelSelectorAsSelector(podSelector); err == nil && podSelector != nil && !sel.Empty() {
			byNamespace[namespace] = append(byNamespace[namespace], workload{app: id, selector: sel})
		}
	}
	deployments, err := c.AppsV1().Deployments("").List(ctx, selector)
	if err != nil {
		return nil, err
	}
	for _, d := range deployments.Items {
		note(d.Labels, d.Namespace, d.Spec.Selector, d.Status.ReadyReplicas, valueOr(d.Spec.Replicas, 1))
	}
	statefulSets, err := c.AppsV1().StatefulSets("").List(ctx, selector)
	if err != nil {
		return nil, err
	}
	for _, s := range statefulSets.Items {
		note(s.Labels, s.Namespace, s.Spec.Selector, s.Status.ReadyReplicas, valueOr(s.Spec.Replicas, 1))
	}
	// Pods only in namespaces that hold KubeBound workloads.
	for namespace, workloads := range byNamespace {
		pods, err := c.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		for _, p := range pods.Items {
			reason := problemReason(p)
			if reason == "" {
				continue
			}
			for _, w := range workloads {
				if !w.selector.Matches(labels.Set(p.Labels)) {
					continue
				}
				if h := result[w.app]; h.Reason == "" {
					result[w.app] = AppHealth{State: "Degraded", Reason: reason}
				}
			}
		}
	}
	return result, nil
}

// problemReason returns why a pod is broken (not merely starting), or "".
func problemReason(p corev1.Pod) string {
	for _, cond := range p.Status.Conditions {
		if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse && cond.Reason == "Unschedulable" {
			return "Unschedulable"
		}
	}
	for _, cs := range p.Status.ContainerStatuses {
		if w := cs.State.Waiting; w != nil && problemReasons[w.Reason] {
			return w.Reason
		}
		if t := cs.LastTerminationState.Terminated; t != nil && t.Reason == "OOMKilled" && !cs.Ready {
			return "OOMKilled"
		}
	}
	return ""
}

func podStatus(p corev1.Pod) PodStatus {
	ps := PodStatus{Name: p.Name, Phase: string(p.Status.Phase), Ready: true, Containers: []string{}}
	for _, c := range p.Spec.Containers {
		ps.Containers = append(ps.Containers, c.Name)
	}
	for _, cs := range p.Status.ContainerStatuses {
		ps.Restarts += cs.RestartCount
		if !cs.Ready {
			ps.Ready = false
		}
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			ps.Reason = cs.State.Waiting.Reason
		}
	}
	if len(p.Status.ContainerStatuses) == 0 {
		ps.Ready = false
	}
	return ps
}

// Events returns the newest events in the namespace (at most 100).
func Events(ctx context.Context, c *cluster.Client, namespace string) ([]Event, error) {
	list, err := c.Typed.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	events := []Event{}
	for _, e := range list.Items {
		t := e.LastTimestamp.Time
		if t.IsZero() {
			t = e.EventTime.Time
		}
		events = append(events, Event{Time: t, Type: e.Type, Reason: e.Reason,
			Object: e.InvolvedObject.Kind + "/" + e.InvolvedObject.Name, Message: e.Message})
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Time.After(events[j].Time) })
	if len(events) > 100 {
		events = events[:100]
	}
	return events, nil
}

// Logs returns the last lines of one container's log. The pod must be in the namespace.
func Logs(ctx context.Context, c *cluster.Client, namespace, pod, container string, tailLines int64) (string, error) {
	req := c.Typed.CoreV1().Pods(namespace).GetLogs(pod, &corev1.PodLogOptions{Container: container, TailLines: &tailLines})
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("logs of %s: %w", pod, err)
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, 1<<20))
	return string(data), err
}

func valueOr(p *int32, fallback int32) int32 {
	if p == nil {
		return fallback
	}
	return *p
}
