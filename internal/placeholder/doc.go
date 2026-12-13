// Package placeholder implements the small template language used in
// KubeBound templates (docs/guide/build/placeholders.md):
//
//	${{ var.ram }}                         a variable configured in the SKU form
//	${{ random.hex(16) }}                  a one-off random value
//	${{ app.namespace }}                   a built-in value
//	${{ var.name | quote }}                filters
//	${{ var.gpuLimit? }}                   optional: the whole line is dropped when empty
//	${{ if var.gpu != "none" }} … ${{ else if … }} … ${{ else }} … ${{ end }}
//	${{ for port in var.ports }} … ${{ port }} … ${{ end }}
//	${{# a comment }}
//	$${{                                   a literal "${{"
//
// Block tags (if/else/end/for/comments) on a line of their own remove that
// whole line, so templates stay valid YAML without whitespace tricks.
//
// The package only turns text + data into text. It knows nothing about
// Kubernetes, forms or storage; random values are supplied by the caller.
package placeholder
