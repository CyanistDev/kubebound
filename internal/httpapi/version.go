package httpapi

import (
	"net/http"
	"regexp"
	"strings"

	"kubebound"
	"kubebound/internal/catalog"
)

// getVersion: which KubeBound runs, its release notes, and (admins) the database version.
func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"version": s.opts.Version,
		"notes":   releaseNotes(kubebound.Changelog, s.opts.Version),
	}
	if catalog.SubjectFrom(r.Context()).Admin {
		info, err := s.opts.Store.SchemaInfo(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out["database"] = info
	}
	writeJSON(w, http.StatusOK, out)
}

// releaseNotes returns the CHANGELOG.md section of a version ("## [x.y.z] …" up to the next "## ["). Builds
// that are not a plain release number ("dev", "e2e", "0.0.10-test3" without its own section) get the Unreleased
// section; an unknown release number gets "".
func releaseNotes(changelog, version string) string {
	heading := "## [" + version + "]"
	start := strings.Index(changelog, heading)
	if start < 0 && !releaseNumber.MatchString(version) {
		heading = "## [Unreleased]"
		start = strings.Index(changelog, heading)
	}
	if start < 0 {
		return ""
	}
	rest := changelog[start+len(heading):]
	if end := strings.Index(rest, "\n## ["); end >= 0 {
		rest = rest[:end]
	}
	return strings.TrimSpace(heading + rest)
}

// releaseNumber matches a plain release version such as 0.0.10, or 0.0.8-3 (patch releases from before the
// renumbering kept their patch as a "-P" suffix).
var releaseNumber = regexp.MustCompile(`^\d+\.\d+\.\d+(-\d+)?$`)
