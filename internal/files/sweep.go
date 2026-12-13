package files

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kubebound/internal/cluster"
)

// SweepEvery: how often stopped helper pods are deleted. With IdleTime, a volume opened once leaves no pod after
// about three minutes.
const SweepEvery = time.Minute

// RunSweeper deletes stopped helpers in every connected cluster until ctx ends. Several KubeBound replicas may all
// run it: deleting is guarded by the pod's UID, so a helper just started again under the same name is left alone.
func (s *Service) RunSweeper(ctx context.Context, log *slog.Logger) {
	ticker := time.NewTicker(SweepEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			names, err := s.clusters.Names(ctx)
			if err != nil {
				log.Debug("storage helper sweep: list clusters", "error", err)
				continue
			}
			for _, name := range names {
				c, err := s.clusters.Get(ctx, name)
				if err == nil {
					err = sweepCluster(ctx, c)
				}
				if err != nil {
					// An unreachable cluster would repeat this every minute: debug level only.
					log.Debug("storage helper sweep", "cluster", name, "error", err)
				}
			}
		}
	}
}

// sweepCluster deletes the helper pods of one cluster that have stopped (idle exit, time limit, failure).
func sweepCluster(ctx context.Context, c *cluster.Client) error {
	list, err := c.Typed.CoreV1().Pods("").List(ctx, metav1.ListOptions{LabelSelector: labelHelper + "=true"})
	if err != nil {
		return fmt.Errorf("list helpers: %w", err)
	}
	for _, pod := range list.Items {
		if pod.DeletionTimestamp != nil || (pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed) {
			continue
		}
		uid := pod.UID
		err := c.Typed.CoreV1().Pods(pod.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{
			GracePeriodSeconds: new(int64), Preconditions: &metav1.Preconditions{UID: &uid}})
		if err != nil && !apierrors.IsNotFound(err) && !apierrors.IsConflict(err) {
			return fmt.Errorf("delete %s/%s: %w", pod.Namespace, pod.Name, err)
		}
	}
	return nil
}
