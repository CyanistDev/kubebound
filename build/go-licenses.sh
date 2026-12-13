#!/bin/sh
# Prints the license (and NOTICE) text of every Go module built into KubeBound's two binaries.
# Used by the Dockerfile: the image carries these texts, as the MIT, BSD, Apache-2.0 and MPL-2.0 licenses ask.
# Stops the build when a module has no license file, so nothing ships without its terms.
set -e
cd "$(dirname "$0")/.."

# 1. Every module the binaries are built from (not KubeBound itself), as "path@version directory".
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/... | sort -u > /tmp/go-modules.txt

# 2. For each module: its name, then its license and NOTICE files.
while read -r module dir; do
  files=$(ls "$dir" | grep -i -E '^(licen[cs]e|copying|notice)' || true)
  if [ -z "$files" ]; then
    echo "no license file in Go module $module" >&2
    exit 1
  fi
  echo "================================================================================"
  echo "$module (Go module)"
  echo "================================================================================"
  for f in $files; do
    cat "$dir/$f"
    echo
  done
done < /tmp/go-modules.txt
