// Package kubebound holds files from the repository root that the app embeds.
package kubebound

import _ "embed"

// Changelog is CHANGELOG.md; the app shows the section of its own version as release notes.
//
//go:embed CHANGELOG.md
var Changelog string
