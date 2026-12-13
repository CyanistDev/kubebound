package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"k8s.io/client-go/kubernetes"

	"kubebound/internal/cluster"
	"kubebound/internal/deploy"
)

// ClusterSource gives the health cache the clusters to poll.
type ClusterSource interface {
	Names(ctx context.Context) ([]string, error)
	Typed(ctx context.Context, name string) (kubernetes.Interface, error)
}

// registrySource adapts the cluster registry to ClusterSource.
type registrySource struct{ r *cluster.Registry }

func (s registrySource) Names(ctx context.Context) ([]string, error) { return s.r.Names(ctx) }

func (s registrySource) Typed(ctx context.Context, name string) (kubernetes.Interface, error) {
	c, err := s.r.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	return c.Typed, nil
}

// HealthCache keeps the live health of every app, refreshed in the background,
// so the app list can show it without calling the clusters.
type HealthCache struct {
	source   ClusterSource
	interval time.Duration

	mu       sync.RWMutex
	apps     map[string]map[string]deploy.AppHealth // cluster → app id → health
	clusters map[string]clusterCheck
}

type clusterCheck struct {
	ok        bool
	checkedAt time.Time
	err       string
}

// NewHealthCache creates a cache; call Run to keep it fresh.
func NewHealthCache(source ClusterSource, interval time.Duration) *HealthCache {
	return &HealthCache{source: source, interval: interval,
		apps: map[string]map[string]deploy.AppHealth{}, clusters: map[string]clusterCheck{}}
}

// Run refreshes at once and then every interval until ctx ends.
func (h *HealthCache) Run(ctx context.Context) {
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()
	for {
		h.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// refresh polls every cluster in parallel, each with its own timeout.
func (h *HealthCache) refresh(ctx context.Context) {
	names, err := h.source.Names(ctx)
	if err != nil {
		slog.Warn("health cache: list clusters", "error", err)
		return
	}
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.poll(ctx, name)
		}()
	}
	wg.Wait()
}

func (h *HealthCache) poll(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	apps, err := func() (map[string]deploy.AppHealth, error) {
		client, err := h.source.Typed(ctx, name)
		if err != nil {
			return nil, err
		}
		return deploy.HealthByApp(ctx, client)
	}()
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		delete(h.apps, name)
		h.clusters[name] = clusterCheck{ok: false, checkedAt: time.Now(), err: err.Error()}
		return
	}
	h.apps[name] = apps
	h.clusters[name] = clusterCheck{ok: true, checkedAt: time.Now()}
}

// Get returns the cached health of one app.
func (h *HealthCache) Get(cluster, appID string) (deploy.AppHealth, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	health, ok := h.apps[cluster][appID]
	return health, ok
}

// Reachable reports the last poll of a cluster (zero time = not polled yet).
func (h *HealthCache) Reachable(cluster string) (ok bool, checkedAt time.Time, err string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	c := h.clusters[cluster]
	return c.ok, c.checkedAt, c.err
}

// KnownDown returns why a cluster failed its last health check, or "" when it
// answered, was never checked, or there is no cache. Callers use it to skip
// calls that would only wait for a timeout.
func (h *HealthCache) KnownDown(cluster string) string {
	if h == nil {
		return ""
	}
	ok, checkedAt, err := h.Reachable(cluster)
	if ok || checkedAt.IsZero() {
		return ""
	}
	return "cluster " + cluster + " is not reachable: " + err
}
