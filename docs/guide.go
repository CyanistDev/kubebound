package docs

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"sigs.k8s.io/yaml"
)

// The in-app documentation (Docs in the menu): docs/guide/index.yaml lists the groups and pages in order,
// each page a Markdown file under docs/guide/. Pages are readable on a Git host too: links between pages are
// relative .md paths, screenshots are ../../images/<name>.png.

//go:embed guide
var guideFiles embed.FS

// Audience says who may read a page.
type Audience string

// Audiences, from widest to narrowest.
const (
	Everyone Audience = "everyone" // every signed-in user
	Authors  Audience = "authors"  // template or catalog-item creators, and admins
	Admins   Audience = "admins"   // full admins
)

// Page is one page of the guide.
type Page struct {
	Slug     string   `json:"slug"`
	Title    string   `json:"title"`
	File     string   `json:"file"`
	Audience Audience `json:"audience"`
}

// Group is a section of the guide's page list.
type Group struct {
	Title string `json:"title"`
	Pages []Page `json:"pages"`
}

// Reader is what decides which pages someone may read.
type Reader struct{ Admin, Author bool }

// May says whether the reader may read pages of this audience.
func (r Reader) May(a Audience) bool {
	switch a {
	case Everyone:
		return true
	case Authors:
		return r.Admin || r.Author
	default:
		return r.Admin
	}
}

// Rank orders audiences: a page may only link to pages of the same or a wider audience.
func (a Audience) Rank() int {
	switch a {
	case Everyone:
		return 0
	case Authors:
		return 1
	case Admins:
		return 2
	}
	return -1
}

// Guide loads the index. It never fails at run time: the tests check the embedded files.
func Guide() ([]Group, error) {
	raw, err := guideFiles.ReadFile("guide/index.yaml")
	if err != nil {
		return nil, err
	}
	var index struct {
		Groups []Group `json:"groups"`
	}
	if err := yaml.Unmarshal(raw, &index); err != nil {
		return nil, fmt.Errorf("docs/guide/index.yaml: %w", err)
	}
	return index.Groups, nil
}

// GuideFor returns the groups with only the pages the reader may read (empty groups left out).
func GuideFor(r Reader) []Group {
	groups, err := Guide()
	if err != nil {
		return nil
	}
	var out []Group
	for _, g := range groups {
		var pages []Page
		for _, p := range g.Pages {
			if r.May(p.Audience) {
				pages = append(pages, p)
			}
		}
		if len(pages) > 0 {
			out = append(out, Group{Title: g.Title, Pages: pages})
		}
	}
	return out
}

// GuidePage returns a page's Markdown if the reader may read it.
func GuidePage(r Reader, slug string) (Page, string, bool) {
	for _, g := range GuideFor(r) {
		for _, p := range g.Pages {
			if p.Slug == slug {
				text, err := guideFiles.ReadFile("guide/" + p.File)
				return p, string(text), err == nil
			}
		}
	}
	return Page{}, "", false
}

// GuideFS is the embedded guide folder (for tests).
func GuideFS() fs.FS {
	sub, _ := fs.Sub(guideFiles, "guide")
	return sub
}

var slugStrip = regexp.MustCompile(`[^\p{L}\p{N} _-]`)

// HeadingID is the anchor of a heading: lower case, punctuation removed, spaces to "-".
// web/src/components/docs/markdown.ts has the same rule.
func HeadingID(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.NewReplacer("`", "", "*", "").Replace(text)
	return strings.ReplaceAll(slugStrip.ReplaceAllString(text, ""), " ", "-")
}
