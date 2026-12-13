// Package template turns a Template (YAML with placeholders) plus a SKU Form
// (how each variable is asked for) and the user's answers into rendered
// manifests, Helm values and app-page outputs. It also holds the post-render
// safety guard.
//
// The placeholder language itself is in package placeholder. This package is
// pure logic: it never talks to Kubernetes or the database. Callers pass in
// stored random values and a name-collision check.
package template
