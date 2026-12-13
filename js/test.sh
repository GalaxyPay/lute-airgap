#!/usr/bin/env bash
# Type-checks, tests and builds the npm package in a Node container, so the
# repository needs only Docker. node_modules and the pnpm store live in
# volumes of their own, apart from any made on the host.
#
#   js/test.sh            typecheck, tests, build
#   js/test.sh <cmd...>   run a command in js/ instead, e.g. js/test.sh pnpm make-request
#
# The tests read the Go signer's golden files, so the whole repository is
# mounted, but read-only outside js/: this runs the package's npm
# dependencies, which have no business changing the signer's source or the
# release keys. A command given by hand gets the repository writable, since
# some of the scripts write outside js/ (make-request writes the golden
# requests).
#
# The Node image is pinned by digest. To move to a newer one:
# docker pull node:24-bookworm-slim, then take the digest from
# docker inspect --format '{{index .RepoDigests 0}}' node:24-bookworm-slim.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
image=node:24-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f

if [ $# -eq 0 ]; then
	set -- sh -c "pnpm typecheck && pnpm test && pnpm build"
	mounts=(-v "$here:/repo:ro" -v "$here/js:/repo/js")
else
	mounts=(-v "$here:/repo")
fi

# Git Bash on Windows would rewrite the container paths.
export MSYS_NO_PATHCONV=1
exec docker run --rm \
	"${mounts[@]}" \
	-v lute-airgap-js-modules:/repo/js/node_modules \
	-v lute-airgap-pnpm-store:/pnpm-store \
	-w /repo/js \
	-e CI=true \
	"$image" \
	sh -c 'corepack enable >/dev/null && pnpm install --frozen-lockfile --store-dir /pnpm-store >/dev/null && "$@"' sh "$@"
