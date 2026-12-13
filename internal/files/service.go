package files

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/cluster"
	"kubebound/internal/files/fileserver"
	"kubebound/internal/settings"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// Apps is the part of the app service the explorer needs: permission-checked access to apps.
type Apps interface {
	Load(ctx context.Context, id string, action authz.Action) (store.App, error)
	Visible(ctx context.Context) ([]store.App, error)
}

// Service is the storage explorer. Read access (browse, download) needs the app's view level; changes (upload,
// new folder, delete) need operate. Admins can do everything, as with apps.
type Service struct {
	store    *store.Store
	clusters *cluster.Registry
	apps     Apps
	image    string
	audit    catalog.Auditor
	starting sync.Map // helper name → *sync.Mutex: one start at a time per volume
	known    sync.Map // cluster/namespace/helper name → *helper: a helper that answered before (saves 2 API calls per click)
}

// New returns the explorer; image is the helper image (KubeBound's own image or the FILES_IMAGE mirror).
func New(s *store.Store, clusters *cluster.Registry, apps Apps, image string, audit catalog.Auditor) *Service {
	return &Service{store: s, clusters: clusters, apps: apps, image: image, audit: audit}
}

// Volume is one persistent volume claim of an app.
type Volume struct {
	AppID        string   `json:"appId"`
	AppName      string   `json:"appName"`
	AppState     string   `json:"appState"`
	OwnerName    string   `json:"ownerName"`
	Cluster      string   `json:"cluster"`
	Namespace    string   `json:"namespace"`
	Name         string   `json:"name"`
	Size         string   `json:"size"`
	StorageClass string   `json:"storageClass"`
	AccessModes  []string `json:"accessModes"`
	Phase        string   `json:"phase"`
}

// Listing is one folder of a volume.
type Listing struct {
	Path     string             `json:"path"`
	Entries  []fileserver.Entry `json:"entries"`
	RunsAs   string             `json:"runsAs"`   // "uid:gid" the helper (and so new files) uses
	CanWrite bool               `json:"canWrite"` // the caller may upload, create folders and delete
}

// Volumes lists one app's volumes.
func (s *Service) Volumes(ctx context.Context, appID string) ([]Volume, error) {
	a, err := s.apps.Load(ctx, appID, authz.AppFilesRead)
	if err != nil {
		return nil, err
	}
	if a.Namespace == "" {
		return []Volume{}, nil
	}
	c, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return nil, err
	}
	claims, err := c.Typed.CoreV1().PersistentVolumeClaims(a.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	return volumesOf(a, claims.Items), nil
}

// AllVolumes lists the volumes of every app the caller may see: one cluster-wide list per cluster.
func (s *Service) AllVolumes(ctx context.Context) ([]Volume, error) {
	apps, err := s.apps.Visible(ctx)
	if err != nil {
		return nil, err
	}
	byCluster := map[string][]store.App{}
	for _, a := range apps {
		if a.Namespace != "" && a.State != store.AppPending && a.State != store.AppRejected {
			byCluster[a.Cluster] = append(byCluster[a.Cluster], a)
		}
	}
	out := []Volume{}
	for name, list := range byCluster {
		c, err := s.clusters.Get(ctx, name)
		if err != nil {
			continue // an unreachable cluster hides its volumes; the app page says why
		}
		claims, err := c.Typed.CoreV1().PersistentVolumeClaims("").List(ctx, metav1.ListOptions{})
		if err != nil {
			continue
		}
		byNamespace := map[string][]corev1.PersistentVolumeClaim{}
		for _, pvc := range claims.Items {
			byNamespace[pvc.Namespace] = append(byNamespace[pvc.Namespace], pvc)
		}
		for _, a := range list {
			out = append(out, volumesOf(a, byNamespace[a.Namespace])...)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AppName != out[j].AppName {
			return out[i].AppName < out[j].AppName
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// volumesOf picks the claims that belong to the app: rendered by it (inventory), labelled with its id, or made by
// one of its StatefulSets (<template>-<statefulset>-<n>, which carry no labels of ours).
func volumesOf(a store.App, claims []corev1.PersistentVolumeClaim) []Volume {
	own := map[string]bool{}
	var sets []*regexp.Regexp
	for _, it := range a.Inventory {
		switch it.Kind {
		case "PersistentVolumeClaim":
			own[it.Name] = true
		case "StatefulSet":
			sets = append(sets, regexp.MustCompile(`^[a-z0-9.-]+-`+regexp.QuoteMeta(it.Name)+`-[0-9]+$`))
		}
	}
	out := []Volume{}
	for _, pvc := range claims {
		if pvc.Namespace != a.Namespace {
			continue
		}
		match := own[pvc.Name] || pvc.Labels[template.LabelAppID] == a.ID
		for _, re := range sets {
			match = match || re.MatchString(pvc.Name)
		}
		if !match {
			continue
		}
		v := Volume{AppID: a.ID, AppName: a.Name, AppState: a.State, OwnerName: a.OwnerName, Cluster: a.Cluster,
			Namespace: a.Namespace, Name: pvc.Name, Phase: string(pvc.Status.Phase), AccessModes: []string{}}
		if size, ok := pvc.Status.Capacity[corev1.ResourceStorage]; ok {
			v.Size = size.String()
		} else if size, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
			v.Size = size.String()
		}
		if pvc.Spec.StorageClassName != nil {
			v.StorageClass = *pvc.Spec.StorageClassName
		}
		for _, m := range pvc.Spec.AccessModes {
			v.AccessModes = append(v.AccessModes, string(m))
		}
		out = append(out, v)
	}
	return out
}

// open checks the permission and that the volume is the app's, then returns its running helper.
func (s *Service) open(ctx context.Context, appID, volume string, action authz.Action) (store.App, *helper, error) {
	a, err := s.apps.Load(ctx, appID, action)
	if err != nil {
		return a, nil, err
	}
	if a.Namespace == "" {
		return a, nil, store.ErrNotFound
	}
	// Fast path: the helper this replica used before still answers (one call through the API server). Its answer is
	// the check that it is not stopping; anything else (gone, stopped, another replica's new key) takes the full path.
	key := a.Cluster + "/" + a.Namespace + "/" + helperName(a.ID, volume)
	if v, ok := s.known.Load(key); ok {
		h := *v.(*helper)
		if h.who, err = h.info(ctx); err == nil {
			return a, &h, nil
		}
		s.known.Delete(key)
	}
	c, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return a, nil, err
	}
	claim, err := c.Typed.CoreV1().PersistentVolumeClaims(a.Namespace).Get(ctx, volume, metav1.GetOptions{})
	if err != nil || len(volumesOf(a, []corev1.PersistentVolumeClaim{*claim})) == 0 {
		return a, nil, store.ErrNotFound
	}
	lock, _ := s.starting.LoadOrStore(helperName(a.ID, volume), &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	h, err := s.liveHelper(ctx, c, a, volume)
	if err != nil {
		return a, nil, &catalog.ValidationError{Message: err.Error()}
	}
	s.known.Store(key, h)
	return a, h, nil
}

// liveHelper returns a helper that just answered, so the action that follows cannot meet a stopping one: the call
// counts as use, and a helper stops only after IdleTime without use. A helper that stopped, is stopping or is gone
// (the page stayed open longer than IdleTime) is replaced, so the user's click still works, a second or two later.
func (s *Service) liveHelper(ctx context.Context, c *cluster.Client, a store.App, volume string) (*helper, error) {
	h, err := startHelper(ctx, c, a.Namespace, a.ID, volume, s.image)
	if err != nil {
		return nil, err
	}
	if h.who, err = h.info(ctx); err == nil || !replaceable(err) {
		return h, err
	}
	if err := deleteHelper(ctx, c, a.Namespace, h.name); err != nil {
		return nil, err
	}
	if h, err = startHelper(ctx, c, a.Namespace, a.ID, volume, s.image); err != nil {
		return nil, err
	}
	h.who, err = h.info(ctx)
	return h, err
}

// replaceable: the helper did not answer (gone, stopped, not reachable), is stopping, or does not know our key.
// Its own refusals (not found, permission) are answers and are passed on.
func replaceable(err error) bool {
	var he *HelperError
	if !errors.As(err, &he) {
		return true
	}
	return he.Status >= 500 || he.Status == http.StatusUnauthorized
}

// List returns one folder.
func (s *Service) List(ctx context.Context, appID, volume, folder string) (Listing, error) {
	_, h, err := s.open(ctx, appID, volume, authz.AppFilesRead)
	if err != nil {
		return Listing{}, err
	}
	out := Listing{Path: fileserver.Clean(folder), Entries: []fileserver.Entry{}}
	resp, err := h.do(ctx, http.MethodGet, "list", url.Values{"path": {out.Path}}, nil, 0)
	if err != nil {
		return out, mapErr(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&out.Entries); err != nil {
		return out, fmt.Errorf("read the folder listing: %w", err)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		if out.Entries[i].Dir != out.Entries[j].Dir {
			return out.Entries[i].Dir
		}
		return strings.ToLower(out.Entries[i].Name) < strings.ToLower(out.Entries[j].Name)
	})
	out.RunsAs = fmt.Sprintf("%d:%d", h.who.UID, h.who.GID)
	_, err = s.apps.Load(ctx, appID, authz.AppFilesWrite)
	out.CanWrite = err == nil
	return out, nil
}

// Download streams a file, or a folder as .zip. The caller closes the reader. name is the file name to offer.
func (s *Service) Download(ctx context.Context, appID, volume, file string) (body io.ReadCloser, name string, err error) {
	a, h, err := s.open(ctx, appID, volume, authz.AppFilesRead)
	if err != nil {
		return nil, "", err
	}
	p := fileserver.Clean(file)
	resp, err := h.do(ctx, http.MethodGet, "download", url.Values{"path": {p}}, nil, 0)
	if err != nil {
		return nil, "", mapErr(err)
	}
	name = path.Base(p)
	if p == "." {
		name = volume
	}
	if resp.Header.Get("Content-Type") == "application/zip" {
		name += ".zip"
	}
	s.audit(ctx, "files.download", "app/"+a.Name, "ok", volume+":/"+strings.TrimPrefix(p, "."))
	return resp.Body, name, nil
}

// Upload writes one file (size bytes from body). overwrite replaces an existing file.
func (s *Service) Upload(ctx context.Context, appID, volume, file string, body io.Reader, size int64, overwrite bool) error {
	limit, err := s.maxUpload(ctx)
	if err != nil {
		return err
	}
	if limit > 0 && size > limit {
		return &catalog.ValidationError{Message: fmt.Sprintf("the file is larger than the upload limit (%d MiB; Admin → Settings)", limit>>20)}
	}
	a, h, err := s.open(ctx, appID, volume, authz.AppFilesWrite)
	if err != nil {
		return err
	}
	p := fileserver.Clean(file)
	query := url.Values{"path": {p}, "overwrite": {fmt.Sprint(overwrite)}}
	return s.change(ctx, a, h, "upload", http.MethodPut, query, body, size, volume, p)
}

// Mkdir creates a folder.
func (s *Service) Mkdir(ctx context.Context, appID, volume, folder string) error {
	a, h, err := s.open(ctx, appID, volume, authz.AppFilesWrite)
	if err != nil {
		return err
	}
	p := fileserver.Clean(folder)
	return s.change(ctx, a, h, "mkdir", http.MethodPost, url.Values{"path": {p}}, nil, 0, volume, p)
}

// Delete removes a file, or a folder (with recursive, also when it is not empty).
func (s *Service) Delete(ctx context.Context, appID, volume, file string, recursive bool) error {
	a, h, err := s.open(ctx, appID, volume, authz.AppFilesWrite)
	if err != nil {
		return err
	}
	p := fileserver.Clean(file)
	return s.change(ctx, a, h, "delete", http.MethodPost, url.Values{"path": {p}, "recursive": {fmt.Sprint(recursive)}}, nil, 0, volume, p)
}

// change runs a write on the helper and audits it, also when it fails.
func (s *Service) change(ctx context.Context, a store.App, h *helper, op, method string, query url.Values, body io.Reader, size int64, volume, p string) error {
	start := time.Now()
	resp, err := h.do(ctx, method, op, query, body, size)
	object, detail := "app/"+a.Name, volume+":/"+strings.TrimPrefix(p, ".")
	if err != nil {
		s.audit(ctx, "files."+op, object, "failed", detail+": "+err.Error())
		return mapErr(err)
	}
	resp.Body.Close()
	if op == "upload" {
		detail += fmt.Sprintf(" (%d bytes, %s)", size, time.Since(start).Round(time.Millisecond))
	}
	s.audit(ctx, "files."+op, object, "ok", detail)
	return nil
}

func (s *Service) maxUpload(ctx context.Context) (int64, error) {
	g, err := settings.Load(ctx, s.store)
	if err != nil {
		return 0, err
	}
	return int64(g.MaxUploadMB) << 20, nil
}

// mapErr turns helper refusals into the API's errors: not found → 404, exists/not empty → 409 (HelperError),
// others → 400 with the helper's text.
func mapErr(err error) error {
	var he *HelperError
	if errors.As(err, &he) {
		if he.Status == http.StatusNotFound {
			return store.ErrNotFound
		}
		if he.Status == http.StatusConflict {
			return he // the API answers 409, so the UI can offer to overwrite
		}
		return &catalog.ValidationError{Message: he.Message}
	}
	return err
}
