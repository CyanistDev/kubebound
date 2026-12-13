// Package fileserver is the storage explorer's helper: the small program (cmd/kubebound-files) a short-lived pod
// runs to serve one volume over HTTP. It imports nothing else of KubeBound, so the helper starts fast and stays
// small. KubeBound's side (starting the pod, reaching it, permissions) is package files.
package fileserver

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"syscall"
	"time"
)

// IdleTime: the helper stops after this long without a request (no pod should stay because
// someone opened Storage once); KubeBound then deletes the stopped pod.
const IdleTime = 2 * time.Minute

// TokenHeader carries the helper's token: only KubeBound (which put it on the pod) knows it.
const TokenHeader = "X-Kubebound-Files-Token"

// Entry is one file or folder in a listing.
type Entry struct {
	Name    string    `json:"name"`
	Dir     bool      `json:"dir"`
	Link    bool      `json:"link,omitempty"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Mode    string    `json:"mode"`
}

// Info says who the helper runs as and who owns the volume's top folder.
type Info struct {
	UID      int `json:"uid"`
	GID      int `json:"gid"`
	OwnerUID int `json:"ownerUid"`
	OwnerGID int `json:"ownerGid"`
}

// Serve runs the helper's HTTP server for the volume mounted at root until ctx ends or no request came for idle.
func Serve(ctx context.Context, addr, root, token string, idle time.Duration) error {
	if token == "" {
		return errors.New("no token: refusing to serve files without one")
	}
	volume, err := os.OpenRoot(root)
	if err != nil {
		return fmt.Errorf("open %s: %w", root, err)
	}
	defer func() { _ = volume.Close() }()

	removeLeftovers(volume)
	use := &usage{last: time.Now()}
	h := &handler{root: volume, rootPath: root, free: freeSpace(root)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /info", h.info)
	mux.HandleFunc("GET /list", h.list)
	mux.HandleFunc("GET /download", h.download)
	mux.HandleFunc("PUT /upload", h.upload)
	mux.HandleFunc("POST /mkdir", h.mkdir)
	mux.HandleFunc("POST /delete", h.remove)

	server := &http.Server{Addr: addr, ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The readiness probe (/healthz, every second) is not use: counting it kept idle helpers alive.
		if r.URL.Path == "/healthz" {
			mux.ServeHTTP(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(TokenHeader)), []byte(token)) != 1 {
			writeFail(w, http.StatusUnauthorized, "missing or wrong token")
			return
		}
		if !use.begin() {
			writeFail(w, http.StatusServiceUnavailable, ClosingMessage)
			return
		}
		defer use.end()
		mux.ServeHTTP(w, r)
	})}

	// Stop after idle: the pod then ends (restartPolicy Never); KubeBound deletes it and starts a new one when needed.
	go func() {
		ticker := time.NewTicker(min(15*time.Second, max(idle/4, 50*time.Millisecond)))
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				use.close()
			case <-ticker.C:
				if !use.closeIfIdle(idle) {
					continue
				}
			}
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = server.Shutdown(shutdown)
			cancel()
			return
		}
	}()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ClosingMessage answers a request that arrives after the helper decided to stop: KubeBound then starts a new one.
const ClosingMessage = "the file helper is stopping"

// usage tracks requests in progress and the last use. Deciding to stop and accepting a request take the same lock,
// so a request is either served completely or refused with ClosingMessage — never cut off by the shutdown.
type usage struct {
	mu      sync.Mutex
	active  int
	last    time.Time
	closing bool
}

func (u *usage) begin() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closing {
		return false
	}
	u.active++
	return true
}

func (u *usage) end() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.active--
	u.last = time.Now()
}

func (u *usage) closeIfIdle(idle time.Duration) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.active > 0 || time.Since(u.last) < idle {
		return false
	}
	u.closing = true
	return true
}

func (u *usage) close() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.closing = true
}

// uploadPrefix names an upload in progress. Only one helper serves a volume, so at its start such files in the top
// folder are leftovers of a helper that was killed mid-upload.
const uploadPrefix = ".kb-upload-"

// removeLeftovers deletes parts of uploads a killed helper left in the top folder (they can be as big as the upload).
func removeLeftovers(volume *os.Root) {
	top, err := volume.Open(".")
	if err != nil {
		return
	}
	names, _ := top.Readdirnames(-1)
	_ = top.Close()
	for _, n := range names {
		if strings.HasPrefix(n, uploadPrefix) {
			_ = volume.Remove(n)
		}
	}
}

type handler struct {
	root     *os.Root
	rootPath string
	free     func() (uint64, bool) // space left on the volume, if known
}

// freeSpace reads the space left on the volume (for users without root: what the app itself could still write).
func freeSpace(dir string) func() (uint64, bool) {
	return func() (uint64, bool) {
		var st syscall.Statfs_t
		if err := syscall.Statfs(dir, &st); err != nil {
			return 0, false
		}
		return st.Bavail * uint64(st.Bsize), true //nolint:gosec // block size is positive
	}
}

// spaceMargin is kept free on top of the new file when the old one is kept during an overwrite.
const spaceMargin = 16 << 20

// clean turns a request path into a path inside the volume ("." = the top folder). os.Root keeps every access,
// symlinks included, inside the volume.
func Clean(raw string) string {
	p := strings.TrimPrefix(path.Clean("/"+raw), "/")
	if p == "" {
		return "."
	}
	return p
}

func (h *handler) info(w http.ResponseWriter, _ *http.Request) {
	out := Info{UID: os.Getuid(), GID: os.Getgid(), OwnerUID: -1, OwnerGID: -1}
	if st, err := os.Stat(h.rootPath); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			out.OwnerUID, out.OwnerGID = int(sys.Uid), int(sys.Gid)
		}
	}
	writeJSON(w, out)
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	dir, err := h.root.Open(Clean(r.URL.Query().Get("path")))
	if err != nil {
		fail(w, err)
		return
	}
	defer dir.Close()
	items, err := dir.ReadDir(-1)
	if err != nil {
		fail(w, err)
		return
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		if strings.HasPrefix(item.Name(), uploadPrefix) {
			continue // an upload in progress
		}
		info, err := item.Info()
		if err != nil {
			continue // removed meanwhile
		}
		entries = append(entries, Entry{Name: item.Name(), Dir: item.IsDir(), Link: info.Mode()&fs.ModeSymlink != 0,
			Size: info.Size(), ModTime: info.ModTime().UTC(), Mode: info.Mode().String()})
	}
	writeJSON(w, entries)
}

func (h *handler) download(w http.ResponseWriter, r *http.Request) {
	name := Clean(r.URL.Query().Get("path"))
	st, err := h.root.Stat(name)
	if err != nil {
		fail(w, err)
		return
	}
	if !st.IsDir() {
		f, err := h.root.Open(name)
		if err != nil {
			fail(w, err)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprint(st.Size()))
		_, _ = io.Copy(w, f)
		return
	}
	// A folder streams as a zip; files that cannot be read are skipped (the zip stays valid).
	w.Header().Set("Content-Type", "application/zip")
	zw := zip.NewWriter(w)
	// Fastest compression: about 8× faster than the standard level on the helper's small CPU share,
	// text-heavy zips about a third bigger.
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestSpeed)
	})
	volume := h.root.FS()
	_ = fs.WalkDir(volume, name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return nil
		}
		header.Name = p // inside the zip: the folder's own name first, e.g. logs/2026/app.log
		if name != "." {
			header.Name = path.Join(path.Base(name), strings.TrimPrefix(p, name+"/"))
		}
		header.Method = zip.Deflate
		src, err := volume.Open(p)
		if err != nil {
			return nil
		}
		defer func() { _ = src.Close() }()
		dst, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, src)
		return err
	})
	_ = zw.Close()
}

// upload writes the body to a temporary file next to the target and renames it, so a broken upload never leaves
// half a file under the real name.
func (h *handler) upload(w http.ResponseWriter, r *http.Request) {
	name := Clean(r.URL.Query().Get("path"))
	if name == "." {
		writeFail(w, http.StatusBadRequest, "path: name the file to write")
		return
	}
	old, err := h.root.Lstat(name)
	if err == nil && r.URL.Query().Get("overwrite") != "true" {
		writeFail(w, http.StatusConflict, path.Base(name)+" already exists")
		return
	}
	// Replacing a file: the new one is written next to it and renamed, so a failed upload keeps the old file. When
	// the volume has no room for both, the old file is removed first, so the file is never stored twice.
	if err == nil && old.Mode().IsRegular() {
		if free, known := h.free(); known && r.ContentLength >= 0 && free < uint64(r.ContentLength)+spaceMargin {
			if err := h.root.Remove(name); err != nil {
				fail(w, err)
				return
			}
		}
	}
	// The upload is written in the top folder and then moved, so a helper that is killed mid-upload leaves its part
	// where the next helper finds and removes it (removeLeftovers). Where the top folder is not writable, next to
	// the file.
	temp := fmt.Sprintf("%s%d", uploadPrefix, time.Now().UnixNano())
	f, err := h.root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o664)
	if err != nil {
		temp = path.Join(path.Dir(name), temp)
		if f, err = h.root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o664); err != nil {
			fail(w, err)
			return
		}
	}
	_, copyErr := io.Copy(f, r.Body)
	closeErr := f.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		_ = h.root.Remove(temp)
		fail(w, err)
		return
	}
	if err := h.root.Rename(temp, name); err != nil {
		_ = h.root.Remove(temp)
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) mkdir(w http.ResponseWriter, r *http.Request) {
	if err := h.root.Mkdir(Clean(r.URL.Query().Get("path")), 0o775); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	name := Clean(r.URL.Query().Get("path"))
	if name == "." {
		writeFail(w, http.StatusBadRequest, "the top folder of a volume cannot be deleted")
		return
	}
	var err error
	if r.URL.Query().Get("recursive") == "true" {
		err = h.root.RemoveAll(name)
	} else {
		err = h.root.Remove(name)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fail answers with a short message and a status KubeBound passes on (no paths outside the volume are named).
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		writeFail(w, http.StatusNotFound, "not found")
	case errors.Is(err, fs.ErrExist):
		writeFail(w, http.StatusConflict, "already exists")
	case errors.Is(err, fs.ErrPermission):
		writeFail(w, http.StatusForbidden, "permission denied on the volume (the app's user may not do this)")
	case errors.Is(err, syscall.ENOTEMPTY):
		writeFail(w, http.StatusConflict, "the folder is not empty")
	case errors.Is(err, syscall.ENOSPC):
		writeFail(w, http.StatusInsufficientStorage, "the volume is full")
	case errors.Is(err, syscall.ENOTDIR):
		writeFail(w, http.StatusBadRequest, "not a folder")
	default:
		writeFail(w, http.StatusBadRequest, err.Error())
	}
}

func writeFail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
