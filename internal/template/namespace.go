package template

import (
	"fmt"
	"kubebound/internal/config"
	"os"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// protectedNamespaces can never hold an app: KubeBound's own namespace (set at
// startup) and every "kube-*" namespace (kube-system, kube-public, ...).
var protectedNamespaces = map[string]bool{}

// ProtectNamespace adds a namespace apps may never use (e.g. KubeBound's own).
func ProtectNamespace(name string) {
	if name = strings.TrimSpace(name); name != "" {
		protectedNamespaces[name] = true
	}
}

// ProtectOwnNamespace protects the namespace this pod runs in (in-cluster only).
func ProtectOwnNamespace() {
	if raw, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/namespace"); err == nil {
		ProtectNamespace(string(raw))
	}
	ProtectNamespace(config.Env("POD_NAMESPACE"))
}

// checkNamespace refuses invalid and protected namespace names.
func checkNamespace(name string) error {
	if errs := validation.IsDNS1123Label(name); len(errs) > 0 {
		return fmt.Errorf("namespace %q is not a valid name: %s", name, strings.Join(errs, "; "))
	}
	if strings.HasPrefix(name, "kube-") || protectedNamespaces[name] {
		return fmt.Errorf("namespace %q is reserved for the cluster or KubeBound and cannot hold apps", name)
	}
	return nil
}
