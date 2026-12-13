// Package cluster knows the Kubernetes clusters KubeBound can deploy to and
// hands out ready-to-use clients for them. The cluster KubeBound runs in is
// called "local" (mounted service account, or env override); more clusters
// are stored in the database with an encrypted token.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/tools/clientcmd"

	"kubebound/internal/crypto"
	"kubebound/internal/store"
)

// LocalName is the name of the cluster KubeBound runs in.
const LocalName = "local"

// ErrUnknownCluster is returned for a cluster name that is not configured.
var ErrUnknownCluster = errors.New("unknown cluster")

// Client bundles the clients KubeBound needs for one cluster.
type Client struct {
	Name    string
	Dynamic dynamic.Interface
	Typed   kubernetes.Interface
	Mapper  *restmapper.DeferredDiscoveryRESTMapper

	openshiftOnce sync.Once
	openshift     bool
}

// OpenShift reports whether the cluster is OpenShift (it serves the security.openshift.io API group). Asked once
// per client; a discovery error counts as "not OpenShift".
func (c *Client) OpenShift() bool {
	c.openshiftOnce.Do(func() {
		groups, err := c.Typed.Discovery().ServerGroups()
		if err != nil {
			return
		}
		for _, g := range groups.Groups {
			if g.Name == "security.openshift.io" {
				c.openshift = true
			}
		}
	})
	return c.openshift
}

// LocalConfig says how to reach the local cluster (from config.Config).
type LocalConfig struct {
	Enabled    bool   // IN_CLUSTER (default true)
	Kubeconfig string // LOCAL_CLUSTER_KUBECONFIG
	Server     string // LOCAL_CLUSTER_SERVER
	Token      string // LOCAL_CLUSTER_TOKEN
}

// Store is the part of store.Store the registry needs.
type Store interface {
	ListClusters(ctx context.Context) ([]store.Cluster, error)
	GetCluster(ctx context.Context, name string) (store.Cluster, error)
	SaveCluster(ctx context.Context, c store.Cluster) error
	DeleteCluster(ctx context.Context, name string) error
}

// Registry caches one Client per cluster.
type Registry struct {
	store Store
	keys  *crypto.KeyRing
	local *rest.Config // nil when there is no local cluster

	mu      sync.Mutex
	clients map[string]*Client
}

// NewRegistry builds the registry. A missing in-cluster service account is
// not an error: KubeBound then simply has no "local" cluster.
func NewRegistry(s Store, keys *crypto.KeyRing, local LocalConfig) (*Registry, error) {
	r := &Registry{store: s, keys: keys, clients: map[string]*Client{}}
	if !local.Enabled && local.Kubeconfig == "" && local.Server == "" {
		return r, nil
	}
	cfg, err := localConfig(local)
	if err != nil {
		return nil, err
	}
	r.local = cfg
	return r, nil
}

func localConfig(local LocalConfig) (*rest.Config, error) {
	switch {
	case local.Kubeconfig != "":
		cfg, err := clientcmd.BuildConfigFromFlags("", local.Kubeconfig)
		if err != nil {
			return nil, fmt.Errorf("LOCAL_CLUSTER_KUBECONFIG: %w", err)
		}
		return cfg, nil
	case local.Server != "":
		// The CA comes from the system/extra trust store; TLS is always verified.
		return &rest.Config{Host: local.Server, BearerToken: local.Token}, nil
	default:
		cfg, err := rest.InClusterConfig()
		if errors.Is(err, rest.ErrNotInCluster) {
			return nil, nil
		}
		return cfg, err
	}
}

// Names lists the clusters, "local" first.
func (r *Registry) Names(ctx context.Context) ([]string, error) {
	names := []string{} // [] not null in JSON when there are no clusters
	if r.local != nil {
		names = append(names, LocalName)
	}
	stored, err := r.store.ListClusters(ctx)
	if err != nil {
		return nil, err
	}
	var others []string
	for _, c := range stored {
		others = append(others, c.Name)
	}
	sort.Strings(others)
	return append(names, others...), nil
}

// Get returns the client for a cluster, creating it on first use.
func (r *Registry) Get(ctx context.Context, name string) (*Client, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.clients[name]; ok {
		return c, nil
	}

	cfg, err := r.restConfig(ctx, name)
	if err != nil {
		return nil, err
	}
	cfg.UserAgent = "kubebound"
	c, err := newClient(name, cfg)
	if err != nil {
		return nil, fmt.Errorf("cluster %s: %w", name, err)
	}
	r.clients[name] = c
	return c, nil
}

// Forget drops a cached client (after a cluster was changed or removed).
func (r *Registry) Forget(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.clients, name)
}

// ForgetAll drops every cached client (after a backup was restored).
func (r *Registry) ForgetAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clients = map[string]*Client{}
}

func (r *Registry) restConfig(ctx context.Context, name string) (*rest.Config, error) {
	if name == LocalName {
		if r.local == nil {
			return nil, ErrUnknownCluster
		}
		return rest.CopyConfig(r.local), nil
	}
	c, err := r.store.GetCluster(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnknownCluster
	}
	if err != nil {
		return nil, err
	}
	creds := Credentials{APIURL: c.APIURL, CABundle: c.CABundle, ClientCert: c.ClientCert}
	if c.TokenEnc != "" {
		token, err := r.keys.Decrypt(c.TokenEnc, "cluster/"+c.Name+"/token")
		if err != nil {
			return nil, fmt.Errorf("cluster %s: %w", name, err)
		}
		creds.Token = string(token)
	}
	if c.ClientKeyEnc != "" {
		key, err := r.keys.Decrypt(c.ClientKeyEnc, "cluster/"+c.Name+"/clientkey")
		if err != nil {
			return nil, fmt.Errorf("cluster %s: %w", name, err)
		}
		creds.ClientKey = string(key)
	}
	return creds.restConfig(), nil
}

// withLimits raises client-go's default request limit (5/s, burst 10): KubeBound reads app status for many apps
// at once (app pages, the health job), and the default made each extra request wait 200 ms.
func withLimits(cfg *rest.Config) *rest.Config {
	cfg = rest.CopyConfig(cfg)
	cfg.QPS, cfg.Burst = 50, 100
	return cfg
}

func newClient(name string, cfg *rest.Config) (*Client, error) {
	cfg = withLimits(cfg)
	typed, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	disco, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	// Discovery results are cached in memory and refreshed when a kind is unknown.
	mapper := restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(disco))
	return &Client{Name: name, Dynamic: dyn, Typed: typed, Mapper: mapper}, nil
}

// IsNamespaced reports the scope of apiVersion/kind on this cluster
// (used by the template guard).
func (c *Client) IsNamespaced(apiVersion, kind string) (bool, error) {
	mapping, err := c.mapping(apiVersion, kind)
	if err != nil {
		return false, err
	}
	return mapping.Scope.Name() == "namespace", nil
}
