// Package web embeds the built UI (web/dist, produced by `npm run build`).
// The Docker build fills dist; locally it only holds a placeholder page.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Files returns the built UI with dist/ stripped from the paths.
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist is embedded at build time; this cannot fail
	}
	return files
}
