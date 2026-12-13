// Package examples ships example templates and SKUs. Admins see them under
// Admin → Examples and can clone them into real templates/SKUs; they never
// appear in the user catalog. The in-app docs (docs/guide/build) explain every part.
package examples

import "embed"

// Files holds every example, one folder per example: template.yaml plus one
// or more item-*.yaml files.
//
//go:embed */*.yaml
var Files embed.FS
