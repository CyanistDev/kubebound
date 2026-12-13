package cluster

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"kubebound/internal/store"
)

// Credentials say how to reach one cluster (plain values; encrypted when stored).
type Credentials struct {
	APIURL     string `json:"apiUrl"`
	CABundle   string `json:"caBundle"`   // PEM; empty = trust the system/extra CAs
	Token      string `json:"token"`      // bearer token, or …
	ClientCert string `json:"clientCert"` // … client certificate (PEM) …
	ClientKey  string `json:"clientKey"`  // … and its key (PEM)
}

var clusterNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

// Validate checks the fields before connecting or saving.
func (c Credentials) Validate() error {
	u, err := url.Parse(c.APIURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("API URL must look like https://host:6443")
	}
	hasToken := c.Token != ""
	hasCert := c.ClientCert != "" || c.ClientKey != ""
	switch {
	case hasToken && hasCert:
		return errors.New("use either a token or a client certificate, not both")
	case !hasToken && !hasCert:
		return errors.New("a token or a client certificate + key is required")
	case hasCert && (c.ClientCert == "" || c.ClientKey == ""):
		return errors.New("client certificate and key are both required")
	}
	if c.CABundle != "" && !strings.Contains(c.CABundle, "BEGIN CERTIFICATE") {
		return errors.New("CA bundle must be PEM (-----BEGIN CERTIFICATE-----)")
	}
	return nil
}

func (c Credentials) restConfig() *rest.Config {
	return &rest.Config{
		Host:        c.APIURL,
		BearerToken: c.Token,
		TLSClientConfig: rest.TLSClientConfig{
			CAData:   []byte(c.CABundle),
			CertData: []byte(c.ClientCert),
			KeyData:  []byte(c.ClientKey),
		},
	}
}

// ParseKubeconfig reads credentials from a kubeconfig file. contextName
// picks a context; empty = the file's current context. Only embedded data
// is accepted (no file paths, exec plugins or insecure TLS).
func ParseKubeconfig(data []byte, contextName string) (Credentials, []string, error) {
	cfg, err := clientcmd.Load(data)
	if err != nil {
		return Credentials{}, nil, fmt.Errorf("not a valid kubeconfig: %w", err)
	}
	if len(cfg.Contexts) == 0 {
		return Credentials{}, nil, errors.New("not a valid kubeconfig: it has no contexts")
	}
	var contexts []string
	for name := range cfg.Contexts {
		contexts = append(contexts, name)
	}
	if contextName == "" {
		contextName = cfg.CurrentContext
	}
	kctx, ok := cfg.Contexts[contextName]
	if !ok {
		return Credentials{}, contexts, fmt.Errorf("context %q not found in the kubeconfig", contextName)
	}
	cl, ok1 := cfg.Clusters[kctx.Cluster]
	user, ok2 := cfg.AuthInfos[kctx.AuthInfo]
	if !ok1 || !ok2 {
		return Credentials{}, contexts, errors.New("the context points to a missing cluster or user")
	}

	switch {
	case cl.InsecureSkipTLSVerify:
		return Credentials{}, contexts, errors.New("insecure-skip-tls-verify is not allowed; add the cluster CA")
	case cl.CertificateAuthority != "" || user.ClientCertificate != "" || user.ClientKey != "" || user.TokenFile != "":
		return Credentials{}, contexts, errors.New("the kubeconfig refers to files; use one with embedded data (kubectl config view --raw --flatten)")
	case user.Exec != nil || user.AuthProvider != nil:
		return Credentials{}, contexts, errors.New("exec/auth-provider logins cannot be used by a server; use a service-account token")
	}

	creds := Credentials{
		APIURL:     cl.Server,
		CABundle:   string(cl.CertificateAuthorityData),
		Token:      user.Token,
		ClientCert: string(user.ClientCertificateData),
		ClientKey:  string(user.ClientKeyData),
	}
	return creds, contexts, creds.Validate()
}

// Info is the result of a connection test.
type Info struct {
	Version              string `json:"version"`
	CanCreateNamespaces  bool   `json:"canCreateNamespaces"`
	CanCreateDeployments bool   `json:"canCreateDeployments"`
	CanReadPodLogs       bool   `json:"canReadPodLogs"`
}

// Check connects with the credentials and asks the cluster what they may do.
func Check(ctx context.Context, name string, creds Credentials) (Info, error) {
	if err := creds.Validate(); err != nil {
		return Info{}, err
	}
	c, err := newClient(name, creds.restConfig())
	if err != nil {
		return Info{}, err
	}
	return check(ctx, c)
}

func check(ctx context.Context, c *Client) (Info, error) {
	version, err := c.Typed.Discovery().ServerVersion()
	if err != nil {
		return Info{}, fmt.Errorf("cannot reach the API server: %w", err)
	}
	info := Info{Version: version.GitVersion}
	can := func(group, resource, sub, verb string) bool {
		review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authorizationv1.ResourceAttributes{Group: group, Resource: resource, Subresource: sub, Verb: verb},
		}}
		res, err := c.Typed.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
		return err == nil && res.Status.Allowed
	}
	info.CanCreateNamespaces = can("", "namespaces", "", "create")
	info.CanCreateDeployments = can("apps", "deployments", "", "create")
	info.CanReadPodLogs = can("", "pods", "log", "get")
	return info, nil
}

// ClusterView is a cluster as shown in the admin UI (no secrets).
type ClusterView struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	APIURL      string `json:"apiUrl"`
	Auth        string `json:"auth"` // "token", "client certificate", "installation" (local)
	Builtin     bool   `json:"builtin"`
	Apps        int    `json:"apps"`
}

// List returns all clusters for the admin page.
func (r *Registry) List(ctx context.Context, countApps func(context.Context, string) (int, error)) ([]ClusterView, error) {
	list := []ClusterView{} // [] not null in JSON when there are no clusters
	if r.local != nil {
		n, err := countApps(ctx, LocalName)
		if err != nil {
			return nil, err
		}
		list = append(list, ClusterView{Name: LocalName, DisplayName: "This cluster", APIURL: r.local.Host, Auth: "installation", Builtin: true, Apps: n})
	}
	stored, err := r.store.ListClusters(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range stored {
		n, err := countApps(ctx, c.Name)
		if err != nil {
			return nil, err
		}
		auth := "token"
		if c.ClientCert != "" {
			auth = "client certificate"
		}
		list = append(list, ClusterView{Name: c.Name, DisplayName: c.DisplayName, APIURL: c.APIURL, Auth: auth, Apps: n})
	}
	return list, nil
}

// Save stores (or replaces) a cluster. Token and client key are encrypted;
// the cached client is dropped so the next use connects with the new data.
func (r *Registry) Save(ctx context.Context, name, displayName string, creds Credentials) error {
	if err := ValidName(name); err != nil {
		return err
	}
	if err := creds.Validate(); err != nil {
		return err
	}
	c := store.Cluster{Name: name, DisplayName: displayName, APIURL: creds.APIURL, CABundle: creds.CABundle, ClientCert: creds.ClientCert}
	var err error
	if creds.Token != "" {
		if c.TokenEnc, err = r.keys.Encrypt([]byte(creds.Token), "cluster/"+name+"/token"); err != nil {
			return err
		}
	}
	if creds.ClientKey != "" {
		if c.ClientKeyEnc, err = r.keys.Encrypt([]byte(creds.ClientKey), "cluster/"+name+"/clientkey"); err != nil {
			return err
		}
	}
	if err := r.store.SaveCluster(ctx, c); err != nil {
		return err
	}
	r.Forget(name)
	return nil
}

// Delete removes a stored cluster (the caller checks that no apps use it).
func (r *Registry) Delete(ctx context.Context, name string) error {
	if name == LocalName {
		return errors.New("the local cluster comes from the installation and cannot be removed")
	}
	if err := r.store.DeleteCluster(ctx, name); err != nil {
		return err
	}
	r.Forget(name)
	return nil
}

// CheckSaved tests an already stored (or the local) cluster.
func (r *Registry) CheckSaved(ctx context.Context, name string) (Info, error) {
	c, err := r.Get(ctx, name)
	if err != nil {
		return Info{}, err
	}
	return check(ctx, c)
}

// ValidName checks a new cluster name.
func ValidName(name string) error {
	if name == LocalName || !clusterNamePattern.MatchString(name) {
		return fmt.Errorf("cluster name: 2-41 lowercase letters, digits or -, not %q", LocalName)
	}
	return nil
}
