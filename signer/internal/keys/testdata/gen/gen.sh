#!/usr/bin/env bash
# Regenerates ../xhd_vectors.json and the ARC-60 vectors in a Node container
# (see gen.mjs and arc60.mjs). Running it again must leave both unchanged.
#
#   ./gen.sh          install from the lockfile and write the vectors
#   ./gen.sh --lock   first time, or after changing package.json: write the lockfile too
set -euo pipefail
repo=$(cd "$(dirname "$0")/../../../../.." && pwd)
dir=/repo/signer/internal/keys/testdata/gen
install="pnpm install --frozen-lockfile"
if [ "${1:-}" = "--lock" ]; then
	install="pnpm install --no-frozen-lockfile"
fi

# Git Bash on Windows would rewrite the container paths.
export MSYS_NO_PATHCONV=1
exec docker run --rm \
	-v "$repo:/repo" \
	-v lute-airgap-xhdgen-modules:$dir/node_modules \
	-v lute-airgap-pnpm-store:/pnpm-store \
	-w $dir \
	-e CI=true \
	node:24-bookworm-slim \
	sh -c "corepack enable >/dev/null && $install --store-dir /pnpm-store >/dev/null && node gen.mjs && node arc60.mjs"
