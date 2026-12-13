package files

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kubebound/internal/cluster"
)

// OwnImage returns the image KubeBound's own pod runs (in-cluster: pod name = host name, namespace from the service
// account), so helper pods use exactly that image, from the same registry, with no extra setting.
func OwnImage(ctx context.Context, c *cluster.Client) (string, error) {
	raw, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/namespace")
	if err != nil {
		return "", fmt.Errorf("own namespace: %w", err)
	}
	name, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("own pod name: %w", err)
	}
	pod, err := c.Typed.CoreV1().Pods(strings.TrimSpace(string(raw))).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("read own pod: %w", err)
	}
	for _, container := range pod.Spec.Containers {
		if container.Name == "kubebound" {
			return container.Image, nil
		}
	}
	if len(pod.Spec.Containers) == 0 {
		return "", errors.New("own pod has no containers")
	}
	return pod.Spec.Containers[0].Image, nil
}
