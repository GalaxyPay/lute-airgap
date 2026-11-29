#!/usr/bin/env bash
# Runs a Go command for the signer inside the pinned build container, so no
# Go toolchain is needed on the host. Examples:
#   ./go.sh test ./...
#   ./go.sh vet ./...
# The falcon build tag (cgo, links github.com/algorand/falcon) is always on.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
export MSYS_NO_PATHCONV=1
host() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else echo "$1"; fi; }
exec docker run --rm \
	-v "$(host "$here"):/src" \
	-v lute-airgap-gomod:/go/pkg/mod \
	-v lute-airgap-gocache:/root/.cache/go-build \
	-w /src -e GOFLAGS=-tags=falcon -e CGO_ENABLED=1 \
	lute-airgap-go "$@"
