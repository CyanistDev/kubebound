// Package docs embeds the in-app documentation (Docs in the menu): the guide pages under docs/guide
// (see guide.go) and the screenshots they show.
package docs

import "embed"

// Images are the screenshots and the poster used by the guide (docs/images/*.png, *.jpg); pages refer to
// them as ../../images/<name>, the app serves them under /api/v1/docs/images/<name>.
//
//go:embed images/*.png images/*.jpg
var Images embed.FS
