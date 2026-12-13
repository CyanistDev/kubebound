// Package helmengine renders Helm charts in-process with the Helm SDK (no
// helm binary, no Helm release Secrets). KubeBound uses the chart unchanged
// and passes the rendered extra values file; the resulting manifests go
// through the same guard and apply path as plain YAML templates.
package helmengine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/cli"
	"helm.sh/helm/v3/pkg/registry"
	"sigs.k8s.io/yaml"

	"kubebound/internal/store"
	"kubebound/internal/template"
)

// previewKubeVersion is used when no cluster version is known (previews).
const previewKubeVersion = "v1.34.0"

// ChartStore keeps chart archives in the database (store.Store).
type ChartStore interface {
	HelmChartArchive(ctx context.Context, repo, name, version string) ([]byte, error)
	SaveHelmChart(ctx context.Context, c store.HelmChart, archive []byte) (bool, error)
}

// Renderer renders charts. Archives come from the ChartStore; a chart that is
// not stored yet is downloaded once (into a cache directory under /tmp, which
// is writable even with a read-only root filesystem) and then stored.
type Renderer struct {
	cacheDir string
	charts   ChartStore
	mu       sync.Mutex // chart downloads share one cache
}

// New creates a renderer that caches charts in cacheDir. Some Helm SDK code
// paths use Helm's default home folders instead of the settings below, so
// those are pointed into cacheDir too (the container's $HOME is read-only).
func New(cacheDir string, charts ChartStore) *Renderer {
	for env, sub := range map[string]string{"HELM_CACHE_HOME": "cache", "HELM_CONFIG_HOME": "config", "HELM_DATA_HOME": "data"} {
		if os.Getenv(env) == "" {
			_ = os.Setenv(env, filepath.Join(cacheDir, sub)) // fails only for an invalid name
		}
	}
	return &Renderer{cacheDir: cacheDir, charts: charts}
}

// Input is one render request.
type Input struct {
	Source      template.HelmSource
	Values      string // rendered extra values file (YAML)
	ReleaseName string
	Namespace   string
	KubeVersion string // e.g. "v1.36.5+rke2r1"; empty = Helm's default
}

// Render downloads (or reuses) the chart and returns the rendered manifests.
func (r *Renderer) Render(ctx context.Context, in Input) (string, error) {
	ch, err := r.chart(ctx, in.Source)
	if err != nil {
		return "", err
	}
	return renderChart(ctx, ch, in)
}

// maxChartSize limits stored and uploaded archives.
const maxChartSize = 20 << 20

// chart returns the stored chart, downloading and storing it on first use.
// Uploaded charts (repo "uploaded") are never downloaded.
func (r *Renderer) chart(ctx context.Context, src template.HelmSource) (*chart.Chart, error) {
	archive, err := r.charts.HelmChartArchive(ctx, src.Repo, src.Chart, src.Version)
	if err == nil {
		return loader.LoadArchive(bytes.NewReader(archive))
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if src.Repo == store.UploadedRepo {
		return nil, fmt.Errorf("chart %s %s has not been uploaded (Build → Helm charts)", src.Chart, src.Version)
	}
	path, err := r.download(src)
	if err != nil {
		return nil, err
	}
	archive, err = os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(archive) > maxChartSize {
		return nil, fmt.Errorf("chart %s is larger than %d MB", src.Chart, maxChartSize>>20)
	}
	ch, err := loader.LoadArchive(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("load chart %s: %w", src.Chart, err)
	}
	sum := sha256.Sum256(archive)
	if _, err := r.charts.SaveHelmChart(ctx, store.HelmChart{Repo: src.Repo, Name: src.Chart, Version: src.Version,
		Digest: hex.EncodeToString(sum[:]), Source: "fetched", CreatedBy: "system"}, archive); err != nil {
		return nil, fmt.Errorf("store chart %s: %w", src.Chart, err)
	}
	return ch, nil
}

// ParseUpload checks an uploaded .tgz and returns its chart name and version.
func ParseUpload(archive []byte) (name, version, digest string, err error) {
	if len(archive) > maxChartSize {
		return "", "", "", fmt.Errorf("chart archive is larger than %d MB", maxChartSize>>20)
	}
	ch, err := loader.LoadArchive(bytes.NewReader(archive))
	if err != nil {
		return "", "", "", fmt.Errorf("not a valid Helm chart archive (.tgz): %w", err)
	}
	if ch.Metadata == nil || ch.Metadata.Name == "" || ch.Metadata.Version == "" {
		return "", "", "", errors.New("the chart has no name or version in Chart.yaml")
	}
	sum := sha256.Sum256(archive)
	return ch.Metadata.Name, ch.Metadata.Version, hex.EncodeToString(sum[:]), nil
}

func (r *Renderer) settings() *cli.EnvSettings {
	s := cli.New()
	s.RepositoryCache = filepath.Join(r.cacheDir, "repository")
	s.RepositoryConfig = filepath.Join(r.cacheDir, "repositories.yaml")
	s.RegistryConfig = filepath.Join(r.cacheDir, "registry.json")
	return s
}

// download fetches the chart .tgz from an https repository or an OCI
// registry into the cache directory and returns its path.
func (r *Renderer) download(src template.HelmSource) (string, error) {
	if src.Repo == "" || src.Chart == "" || src.Version == "" {
		return "", fmt.Errorf("helm template needs repo, chart and version")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	settings := r.settings()
	regClient, err := registry.NewClient(registry.ClientOptCredentialsFile(settings.RegistryConfig))
	if err != nil {
		return "", err
	}
	install := action.NewInstall(&action.Configuration{RegistryClient: regClient})
	install.Version = src.Version

	ref := src.Chart
	if strings.HasPrefix(src.Repo, "oci://") {
		ref = strings.TrimSuffix(src.Repo, "/") + "/" + src.Chart
	} else {
		install.RepoURL = src.Repo
	}
	path, err := install.LocateChart(ref, settings)
	if err != nil {
		return "", fmt.Errorf("fetch chart %s %s from %s: %w", src.Chart, src.Version, src.Repo, err)
	}
	return path, nil
}

// renderChart is "helm template": client-only, no hooks (they would run
// outside KubeBound's apply/prune path), no CRDs.
func renderChart(ctx context.Context, ch *chart.Chart, in Input) (string, error) {
	values := map[string]any{}
	if err := yaml.Unmarshal([]byte(in.Values), &values); err != nil {
		return "", fmt.Errorf("extra values file is not valid YAML: %w", err)
	}
	install := action.NewInstall(&action.Configuration{})
	install.DryRun = true
	install.ClientOnly = true
	install.Replace = true
	install.DisableHooks = true
	install.IncludeCRDs = false
	install.ReleaseName = in.ReleaseName
	install.Namespace = in.Namespace
	// Without a cluster (previews) Helm would assume a very old version
	// (v1.20) and refuse many charts; assume a current one instead.
	if in.KubeVersion == "" {
		in.KubeVersion = previewKubeVersion
	}
	{
		kv, err := chartutil.ParseKubeVersion(in.KubeVersion)
		if err != nil {
			return "", fmt.Errorf("kubernetes version %q: %w", in.KubeVersion, err)
		}
		install.KubeVersion = kv
	}
	rel, err := install.RunWithContext(ctx, ch, values)
	if err != nil {
		return "", fmt.Errorf("render chart %s: %w", ch.Name(), err)
	}
	return rel.Manifest, nil
}
