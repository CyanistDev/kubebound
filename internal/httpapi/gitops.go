package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/gitsync"
)

const gitopsKey = "gitops"

// gitopsView is the config as the admin page sees it (never the token).
type gitopsView struct {
	gitsync.Config
	TokenEnc string `json:"tokenEnc,omitempty"` // shadowed: always empty
	HasToken bool   `json:"hasToken"`
}

func (s *Server) loadGitops(ctx context.Context) (gitsync.Config, error) {
	var c gitsync.Config
	err := s.opts.Store.GetSetting(ctx, gitopsKey, &c)
	return c, err
}

func (s *Server) getGitops(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	c, err := s.loadGitops(r.Context())
	s.respond(w, r, gitopsView{Config: c, HasToken: c.TokenEnc != ""}, err)
}

func (s *Server) saveGitops(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in struct {
		URL             string  `json:"url"`
		Branch          string  `json:"branch"`
		Path            string  `json:"path"`
		IntervalMinutes int     `json:"intervalMinutes"`
		Token           *string `json:"token"` // nil = keep, "" = remove
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := s.loadGitops(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c.URL, c.Branch, c.Path, c.IntervalMinutes = strings.TrimSpace(in.URL), strings.TrimSpace(in.Branch), strings.TrimSpace(in.Path), in.IntervalMinutes
	if err := c.Validate(); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	if in.Token != nil {
		c.TokenEnc = ""
		if *in.Token != "" {
			if c.TokenEnc, err = s.opts.Keys.Encrypt([]byte(*in.Token), "gitops/token"); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	if err := s.opts.Store.PutSetting(r.Context(), gitopsKey, c); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r.Context(), "gitops.save", "settings/gitops", "ok", c.URL+" "+c.Branch+" "+c.Path)
	s.respond(w, r, map[string]bool{"ok": true}, nil)
}

// syncGitopsNow runs a sync from the admin page.
func (s *Server) syncGitopsNow(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	res, err := s.runGitSync(r.Context())
	s.respond(w, r, res, err)
}

// runGitSync fetches the repository and applies it (also called by the cleanup job).
func (s *Server) runGitSync(ctx context.Context) (catalog.SyncResult, error) {
	c, err := s.loadGitops(ctx)
	if err != nil || c.URL == "" {
		return catalog.SyncResult{}, err
	}
	token := ""
	if c.TokenEnc != "" {
		raw, err := s.opts.Keys.Decrypt(c.TokenEnc, "gitops/token")
		if err != nil {
			return catalog.SyncResult{}, err
		}
		token = string(raw)
	}
	userID, err := s.opts.Store.EnsureSystemUser(ctx, "_gitops", "GitOps sync")
	if err != nil {
		return catalog.SyncResult{}, err
	}
	sys := catalog.WithSubject(ctx, authz.Subject{UserID: userID, Name: "gitops", Admin: true})

	res := catalog.SyncResult{}
	files, commit, err := gitsync.Fetch(ctx, c, token)
	missing := errors.Is(err, gitsync.ErrFolderMissing)
	if missing {
		err = nil
	}
	if err == nil {
		var list []catalog.Example
		if list, err = catalog.ParseCatalogDir(files); err == nil {
			res, err = s.catalog.ApplyFromGit(sys, list)
			res.Commit = commit
			if missing {
				res.Errors = append(res.Errors, "folder "+c.Path+": "+gitsync.ErrFolderMissing.Error())
			}
		}
	}
	now := time.Now()
	c.LastSync, c.LastCommit = &now, commit
	if err != nil {
		c.LastResult = "failed: " + err.Error()
		s.audit(sys, "gitops.sync", "settings/gitops", "failed", err.Error())
	} else {
		c.LastResult = fmt.Sprintf("%d created, %d updated, %d unchanged, %d errors", len(res.Created), len(res.Updated), len(res.Unchanged), len(res.Errors))
		s.audit(sys, "gitops.sync", "settings/gitops", map[bool]string{true: "ok", false: "failed"}[len(res.Errors) == 0], "commit "+short(commit)+": "+c.LastResult)
	}
	if perr := s.opts.Store.PutSetting(ctx, gitopsKey, c); perr != nil && err == nil {
		err = perr
	}
	return res, err
}

// gitSyncDue is the cleanup job hook: sync when the interval has passed.
func (s *Server) gitSyncDue(ctx context.Context, now time.Time) (string, error) {
	c, err := s.loadGitops(ctx)
	if err != nil || c.URL == "" || c.IntervalMinutes == 0 {
		return "", err
	}
	if c.LastSync != nil && now.Sub(*c.LastSync) < time.Duration(c.IntervalMinutes)*time.Minute {
		return "", nil
	}
	res, err := s.runGitSync(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("gitops: %d created, %d updated", len(res.Created), len(res.Updated)), nil
}

func short(commit string) string {
	if len(commit) > 10 {
		return commit[:10]
	}
	return commit
}
