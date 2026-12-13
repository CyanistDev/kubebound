package files

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"

	"kubebound/internal/cluster"
	"kubebound/internal/files/fileserver"
	"kubebound/internal/template"
)

const (
	helperPort      = 8080
	labelHelper     = "kubebound.io/files"
	annotationToken = "kubebound.io/files-token"
	annotationPVC   = "kubebound.io/files-volume"
	fallbackUser    = int64(65532) // used until the volume's owner is known
	readyTimeout    = 90 * time.Second
)

// HelperCommand is the helper's program in the KubeBound image: small, so the pod starts fast and uses little memory.
const HelperCommand = "/usr/local/bin/kubebound-files"

// identity is who the helper runs as and where: the same user, group and fsGroup as the app's own pod, on the
// same node when the app runs (so a ReadWriteOnce volume can be mounted twice).
type identity struct {
	UID, GID int64
	FSGroup  *int64
	Policy   *corev1.PodFSGroupChangePolicy
	Node     string
	Known    bool // false: the app's user is unknown; the helper starts as fallbackUser and adopts the owner
	GIDKnown bool // false: the app sets no group; the helper adopts the top folder's group when that folder is the app user's
}

// helperName is stable per app and volume, so every user of the same volume shares one helper.
func helperName(appID, volume string) string {
	sum := sha256.Sum256([]byte(appID + "/" + volume))
	return "kb-temp-fileexplorer-" + hex.EncodeToString(sum[:5])
}

// identityFor finds a pod of the app that mounts the volume and copies its user settings (container over pod).
func identityFor(pods []corev1.Pod, volume string) identity {
	for _, pod := range pods {
		if pod.DeletionTimestamp != nil || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed ||
			pod.Labels[labelHelper] == "true" {
			continue
		}
		id, ok := identityFromSpec(pod.Spec, volume)
		if !ok {
			continue
		}
		if pod.Status.Phase == corev1.PodRunning {
			id.Node = pod.Spec.NodeName
		}
		return id
	}
	return identity{UID: fallbackUser, GID: fallbackUser}
}

// identityFromSpec reads the user of the first container that mounts the volume's claim.
func identityFromSpec(spec corev1.PodSpec, claim string) (identity, bool) {
	volumeName := ""
	for _, v := range spec.Volumes {
		if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == claim {
			volumeName = v.Name
		}
	}
	if volumeName == "" {
		return identity{}, false
	}
	id := identity{UID: fallbackUser, GID: fallbackUser}
	if sc := spec.SecurityContext; sc != nil {
		id.FSGroup, id.Policy = sc.FSGroup, sc.FSGroupChangePolicy
		if sc.RunAsUser != nil {
			id.UID, id.Known = *sc.RunAsUser, true
		}
		if sc.RunAsGroup != nil {
			id.GID, id.GIDKnown = *sc.RunAsGroup, true
		}
	}
	for _, c := range append(append([]corev1.Container{}, spec.InitContainers...), spec.Containers...) {
		for _, m := range c.VolumeMounts {
			if m.Name != volumeName || c.SecurityContext == nil {
				continue
			}
			if c.SecurityContext.RunAsUser != nil {
				id.UID, id.Known = *c.SecurityContext.RunAsUser, true
			}
			if c.SecurityContext.RunAsGroup != nil {
				id.GID, id.GIDKnown = *c.SecurityContext.RunAsGroup, true
			}
			return withFSGroup(id), true
		}
	}
	return withFSGroup(id), true
}

// withFSGroup: an app that sets an fsGroup but no group gets its volume files in the fsGroup (Kubernetes adds it to
// every container and marks the volume's folders with it), so the helper uses it as its own group too.
func withFSGroup(id identity) identity {
	if !id.GIDKnown && id.FSGroup != nil {
		id.GID, id.GIDKnown = *id.FSGroup, true
	}
	return id
}

// helperPod is the helper's spec: Pod Security "restricted" (non-root, no privilege escalation, no capabilities,
// RuntimeDefault seccomp, read-only root filesystem), no service-account token, small resources. fsGroup is set
// only when the app's pod sets it, with the app's change policy: the helper never re-owns the app's files.
func helperPod(name, namespace, appID, volume, image, token string, id identity) *corev1.Pod {
	no, yes := false, true
	nonRoot := id.UID != 0
	deadline := int64(24 * 3600) // a safety net only (24 h, so a 1 TB transfer fits); idle helpers stop after 2 minutes
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: namespace,
			Labels:      map[string]string{labelHelper: "true", template.LabelAppID: appID, template.LabelManagedBy: template.ManagedByValue},
			Annotations: map[string]string{annotationToken: token, annotationPVC: volume},
		},
		Spec: corev1.PodSpec{
			RestartPolicy:                 corev1.RestartPolicyNever,
			AutomountServiceAccountToken:  &no,
			NodeName:                      id.Node,
			ActiveDeadlineSeconds:         &deadline,
			TerminationGracePeriodSeconds: new(int64),
			SecurityContext: &corev1.PodSecurityContext{
				RunAsUser: &id.UID, RunAsGroup: &id.GID, RunAsNonRoot: &nonRoot, FSGroup: id.FSGroup, FSGroupChangePolicy: id.Policy,
				SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
			},
			Volumes: []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: volume}}}},
			Containers: []corev1.Container{{
				Name: "files", Image: image, Command: []string{HelperCommand},
				Env: []corev1.EnvVar{{Name: "FILES_TOKEN", ValueFrom: &corev1.EnvVarSource{
					FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.annotations['" + annotationToken + "']"}}}},
				Ports:        []corev1.ContainerPort{{Name: "http", ContainerPort: helperPort}},
				VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
				ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{
					Path: "/healthz", Port: intstr.FromInt32(helperPort)}}, PeriodSeconds: 1},
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m"), corev1.ResourceMemory: resource.MustParse("16Mi")},
					Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m"), corev1.ResourceMemory: resource.MustParse("256Mi")},
				},
				SecurityContext: &corev1.SecurityContext{
					AllowPrivilegeEscalation: &no, ReadOnlyRootFilesystem: &yes, RunAsNonRoot: &nonRoot,
					Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
				},
			}},
		},
	}
}

// helper is a running helper pod and how to reach it.
type helper struct {
	client    *cluster.Client
	namespace string
	name      string
	token     string
	who       fileserver.Info // filled by Service.liveHelper
}

// startHelper returns the running helper for the volume, starting one if needed. A finished helper (idle exit)
// is replaced. When the app's user is unknown, the helper first starts as fallbackUser, then is replaced by one
// running as the owner of the volume's top folder, so new files belong to the same user as the existing ones.
func startHelper(ctx context.Context, c *cluster.Client, namespace, appID, volume, image string) (*helper, error) {
	name := helperName(appID, volume)
	pods := c.Typed.CoreV1().Pods(namespace)
	if pod, err := pods.Get(ctx, name, metav1.GetOptions{}); err == nil {
		if ready(pod) {
			return &helper{client: c, namespace: namespace, name: name, token: pod.Annotations[annotationToken]}, nil
		}
		if pod.DeletionTimestamp == nil && pod.Status.Phase == corev1.PodPending {
			return waitReady(ctx, c, namespace, name)
		}
		if err := deleteHelper(ctx, c, namespace, name); err != nil {
			return nil, err
		}
	} else if !apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("read helper pod: %w", err)
	}

	list, err := pods.List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list pods: %w", err)
	}
	id := identityFor(list.Items, volume)
	h, err := createHelper(ctx, c, namespace, appID, volume, image, id)
	if err != nil || (id.Known && id.GIDKnown) {
		return h, err
	}
	info, infoErr := h.info(ctx)
	better, changed := adopt(id, info)
	if infoErr != nil || !changed {
		return h, nil //nolint:nilerr // the helper works; only a better user or group is unknown
	}
	if err := deleteHelper(ctx, c, namespace, name); err != nil {
		return nil, err
	}
	return createHelper(ctx, c, namespace, appID, volume, image, better)
}

// adopt fills in what the app's pod does not say from the owner of the volume's top folder: an unknown user
// becomes that owner (with its group), and an unknown group becomes the folder's group when the folder belongs to
// the app's user. A root-owned folder tells nothing (often a fresh volume open to everyone): keep what we have.
func adopt(id identity, info fileserver.Info) (identity, bool) {
	if info.OwnerUID <= 0 {
		return id, false
	}
	switch {
	case !id.Known && int64(info.OwnerUID) != id.UID:
		id.UID, id.Known = int64(info.OwnerUID), true
		if !id.GIDKnown && info.OwnerGID >= 0 {
			id.GID, id.GIDKnown = int64(info.OwnerGID), true
		}
		return id, true
	case !id.GIDKnown && int64(info.OwnerUID) == id.UID && info.OwnerGID >= 0 && int64(info.OwnerGID) != id.GID:
		id.GID, id.GIDKnown = int64(info.OwnerGID), true
		return id, true
	}
	return id, false
}

func createHelper(ctx context.Context, c *cluster.Client, namespace, appID, volume, image string, id identity) (*helper, error) {
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	name := helperName(appID, volume)
	pod := helperPod(name, namespace, appID, volume, image, token, id)
	if _, err := c.Typed.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{FieldManager: "kubebound"}); err != nil {
		return nil, fmt.Errorf("start the file helper: %w", err)
	}
	return waitReady(ctx, c, namespace, name)
}

// waitReady waits for the helper by watching its pod (it is used the moment it is ready); on a timeout it reports
// why the pod did not start and removes it.
func waitReady(ctx context.Context, c *cluster.Client, namespace, name string) (*helper, error) {
	wait, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	pods := c.Typed.CoreV1().Pods(namespace)
	for {
		pod, err := pods.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("read helper pod: %w", err)
		}
		for {
			if ready(pod) {
				return &helper{client: c, namespace: namespace, name: name, token: pod.Annotations[annotationToken]}, nil
			}
			if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded || wait.Err() != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				reason := whyNotReady(pod)
				_ = deleteHelper(context.WithoutCancel(ctx), c, namespace, name)
				return nil, fmt.Errorf("the file helper did not start: %s", reason)
			}
			if pod = nextPodState(wait, pods, pod); pod == nil {
				break // the watch ended or could not start: read the pod again
			}
		}
		if wait.Err() != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue // one more read, then the timeout report above
		}
	}
}

// nextPodState returns the pod's next change, or nil when the watch ends (timeout, closed by the API server) or
// cannot start; then waitReady reads the pod again (after a short pause, so a failing watch does not spin).
func nextPodState(ctx context.Context, pods typedcorev1.PodInterface, pod *corev1.Pod) *corev1.Pod {
	w, err := pods.Watch(ctx, metav1.ListOptions{FieldSelector: "metadata.name=" + pod.Name, ResourceVersion: pod.ResourceVersion})
	if err != nil {
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	}
	defer w.Stop()
	for ev := range w.ResultChan() {
		if next, ok := ev.Object.(*corev1.Pod); ok {
			return next
		}
	}
	return nil
}

func ready(pod *corev1.Pod) bool {
	if pod.DeletionTimestamp != nil || pod.Status.Phase != corev1.PodRunning {
		return false
	}
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}

// whyNotReady names the first reason Kubernetes gives (image pull, volume attach, scheduling).
func whyNotReady(pod *corev1.Pod) string {
	for _, s := range pod.Status.ContainerStatuses {
		if w := s.State.Waiting; w != nil && w.Reason != "" {
			return strings.TrimSpace(w.Reason + " " + w.Message)
		}
		if t := s.State.Terminated; t != nil {
			return strings.TrimSpace(t.Reason + " " + t.Message)
		}
	}
	for _, cond := range pod.Status.Conditions {
		if cond.Status != corev1.ConditionTrue && cond.Message != "" {
			return cond.Message
		}
	}
	return "still " + strings.ToLower(string(pod.Status.Phase)) + " after " + readyTimeout.String() + " (is the volume used on another node?)"
}

func deleteHelper(ctx context.Context, c *cluster.Client, namespace, name string) error {
	err := c.Typed.CoreV1().Pods(namespace).Delete(ctx, name, metav1.DeleteOptions{GracePeriodSeconds: new(int64)})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("remove the old file helper: %w", err)
	}
	// Wait until it is gone, so the new pod (same name) can be created.
	for range 60 {
		if _, err := c.Typed.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{}); apierrors.IsNotFound(err) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return errors.New("the old file helper is still stopping; try again in a minute")
}

// do calls the helper through the API server (pods/proxy) and returns the raw response; the caller closes the
// body. Both directions stream: uploads and downloads are not held in memory.
func (h *helper) do(ctx context.Context, method, op string, query url.Values, body io.Reader, size int64) (*http.Response, error) {
	rc, ok := h.client.Typed.CoreV1().RESTClient().(*rest.RESTClient)
	if !ok {
		return nil, errors.New("the cluster client cannot reach pods")
	}
	target := rc.Get().Namespace(h.namespace).Resource("pods").Name(fmt.Sprintf("%s:%d", h.name, helperPort)).
		SubResource("proxy").Suffix(op).URL()
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = size
	}
	req.Header.Set(fileserver.TokenHeader, h.token)
	resp, err := rc.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach the file helper: %w", err)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, helperError(resp)
	}
	return resp, nil
}

func (h *helper) info(ctx context.Context) (fileserver.Info, error) {
	var info fileserver.Info
	resp, err := h.do(ctx, http.MethodGet, "info", nil, nil, 0)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	return info, json.NewDecoder(resp.Body).Decode(&info)
}

// HelperError is a refusal from the helper (not found, exists, permission, full); Status is its HTTP status.
type HelperError struct {
	Status  int
	Message string
}

func (e *HelperError) Error() string { return e.Message }

func helperError(resp *http.Response) error {
	var body struct {
		Error string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if json.Unmarshal(raw, &body) != nil || body.Error == "" {
		return fmt.Errorf("file helper answered %s", resp.Status)
	}
	return &HelperError{Status: resp.StatusCode, Message: body.Error}
}

func randomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
