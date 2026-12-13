package settings

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// AppURL is how apps on one cluster get a public address: <namespace>.<Domain>,
// served by an Ingress of IngressClass. A wildcard DNS record *.<Domain> must
// point at the cluster's ingress controller.
type AppURL struct {
	Domain       string `json:"domain"`       // e.g. apps.example.com
	IngressClass string `json:"ingressClass"` // e.g. nginx; empty = cluster default
	// TLS: "none" (http), "default" (the ingress controller's default certificate,
	// e.g. a wildcard) or "issuer" (cert-manager ClusterIssuer below).
	TLS    string `json:"tls"`
	Issuer string `json:"issuer,omitempty"`
}

// Scheme is http or https.
func (u AppURL) Scheme() string {
	if u.TLS == "none" || u.TLS == "" {
		return "http"
	}
	return "https"
}

// Host for an app namespace ("" when no domain is set).
func (u AppURL) Host(namespace string) string {
	if u.Domain == "" || namespace == "" {
		return ""
	}
	return namespace + "." + u.Domain
}

// URL for an app namespace ("" when no domain is set).
func (u AppURL) URL(namespace string) string {
	if h := u.Host(namespace); h != "" {
		return u.Scheme() + "://" + h
	}
	return ""
}

var domainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var dnsName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// Validate checks one cluster's settings.
func (u AppURL) Validate() error {
	switch {
	case u.Domain != "" && !domainPattern.MatchString(u.Domain):
		return fmt.Errorf("domain %q is not a DNS domain (e.g. apps.example.com)", u.Domain)
	case u.IngressClass != "" && !dnsName.MatchString(u.IngressClass):
		return fmt.Errorf("ingress class %q is not a valid name", u.IngressClass)
	case u.TLS != "" && u.TLS != "none" && u.TLS != "default" && u.TLS != "issuer":
		return fmt.Errorf("TLS must be none, default or issuer")
	case u.TLS == "issuer" && !dnsName.MatchString(u.Issuer):
		return fmt.Errorf("TLS issuer: give the cert-manager ClusterIssuer name")
	}
	return nil
}

const appURLKey = "app_urls"

// LoadAppURLs returns the per-cluster app URL settings (cluster name → settings).
func LoadAppURLs(ctx context.Context, s Store) (map[string]AppURL, error) {
	m := map[string]AppURL{}
	err := s.GetSetting(ctx, appURLKey, &m)
	return m, err
}

// SaveAppURLs validates and stores the settings; clusters without a domain are dropped.
func SaveAppURLs(ctx context.Context, s Store, m map[string]AppURL) error {
	clean := map[string]AppURL{}
	for cluster, u := range m {
		u.Domain = strings.ToLower(strings.TrimSpace(u.Domain))
		u.IngressClass = strings.TrimSpace(u.IngressClass)
		if u.Domain == "" {
			continue
		}
		if u.TLS == "" {
			u.TLS = "none"
		}
		if err := u.Validate(); err != nil {
			return fmt.Errorf("%s: %w", cluster, err)
		}
		clean[cluster] = u
	}
	return s.PutSetting(ctx, appURLKey, clean)
}
