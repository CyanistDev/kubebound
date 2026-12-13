// Package gitsync fetches the GitOps repository (templates and SKUs in the
// examples format) with a shallow, in-memory clone (pure Go, no git binary).
package gitsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"kubebound/internal/config"
	"path"
	"strings"
	"testing/fstest"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/storage/memory"
)

// Config is the GitOps source (settings key "gitops"). The token is stored
// encrypted (TokenEnc) and never returned by the API.
type Config struct {
	URL             string     `json:"url"`    // https://… (git:// / http:// only with GITOPS_ALLOW_INSECURE)
	Branch          string     `json:"branch"` // default main
	Path            string     `json:"path"`   // folder with the template folders; "" = repository root
	IntervalMinutes int        `json:"intervalMinutes"`
	TokenEnc        string     `json:"tokenEnc,omitempty"`
	LastSync        *time.Time `json:"lastSync,omitempty"`
	LastCommit      string     `json:"lastCommit,omitempty"`
	LastResult      string     `json:"lastResult,omitempty"`
}

// ErrFolderMissing: the configured folder is not in the repository (treated as empty).
var ErrFolderMissing = errors.New("the folder is not in the repository (treated as empty)")

// AllowInsecure permits git:// and http:// URLs (test setups only).
var AllowInsecure = config.Env("GITOPS_ALLOW_INSECURE") == "true"

// Validate checks the URL, branch, path and interval.
func (c Config) Validate() error {
	switch {
	case c.URL == "":
		return nil // GitOps off
	case strings.HasPrefix(c.URL, "https://"):
	case (strings.HasPrefix(c.URL, "git://") || strings.HasPrefix(c.URL, "http://")) && AllowInsecure:
	default:
		return errors.New("repository URL must start with https://")
	}
	if strings.ContainsAny(c.Branch, " ~^:?*[\\") || strings.Contains(c.Path, "..") {
		return errors.New("branch or path contains characters that are not allowed")
	}
	if c.IntervalMinutes < 0 || c.IntervalMinutes > 10080 {
		return errors.New("sync interval must be 0 (manual) to 10080 minutes")
	}
	return nil
}

// limits for a fetched repository
const (
	maxFiles    = 2000
	maxFileSize = 1 << 20
)

// Fetch clones the branch (depth 1) into memory and returns the YAML files
// below Path as a file system, plus the commit id.
func Fetch(ctx context.Context, c Config, token string) (fs.FS, string, error) {
	branch := c.Branch
	if branch == "" {
		branch = "main"
	}
	opts := &git.CloneOptions{URL: c.URL, ReferenceName: plumbing.NewBranchReferenceName(branch), SingleBranch: true, Depth: 1}
	if token != "" {
		opts.Auth = &githttp.BasicAuth{Username: "kubebound", Password: token}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	worktree := memfs.New()
	repo, err := git.CloneContext(ctx, memory.NewStorage(), worktree, opts)
	if err != nil {
		return nil, "", fmt.Errorf("clone %s (%s): %w", c.URL, branch, err)
	}
	head, err := repo.Head()
	if err != nil {
		return nil, "", err
	}
	files := fstest.MapFS{}
	root := strings.Trim(c.Path, "/")
	if _, err := worktree.Stat(path.Join("/", root)); err != nil {
		// Git does not keep empty folders: no folder = no templates (reported, nothing deleted).
		return files, head.Hash().String(), ErrFolderMissing
	}
	if err := collect(worktree, root, "", files); err != nil {
		return nil, "", err
	}
	return files, head.Hash().String(), nil
}

// collect copies *.yaml files below dir into files (paths relative to the root).
func collect(w billy.Filesystem, dir, rel string, files fstest.MapFS) error {
	entries, err := w.ReadDir(path.Join("/", dir, rel))
	if err != nil {
		return fmt.Errorf("folder %q not found in the repository", path.Join(dir, rel))
	}
	for _, e := range entries {
		name := path.Join(rel, e.Name())
		if e.IsDir() {
			if e.Name() == ".git" {
				continue
			}
			if err := collect(w, dir, name, files); err != nil {
				return err
			}
			continue
		}
		if !strings.HasSuffix(e.Name(), ".yaml") || e.Size() > maxFileSize {
			continue
		}
		if len(files) >= maxFiles {
			return errors.New("too many files in the repository folder")
		}
		f, err := w.Open(path.Join("/", dir, name))
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(f, maxFileSize))
		f.Close()
		if err != nil {
			return err
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return nil
}
