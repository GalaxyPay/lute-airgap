#!/usr/bin/env bash
# Type-checks, tests and builds the npm package in a Node container, so the
# repository needs only Docker. Its tests read the Go signer's golden files,
# so the whole repository is mounted. node_modules and the pnpm store live
# in volumes of their own, apart from any made on the host.
#
#   js/test.sh            typecheck, tests, build
#   js/test.sh <cmd...>   run a command in js/ instead, e.g. js/test.sh pnpm make-request
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)

if [ $# -eq 0 ]; then
	set -- sh -c "pnpm typecheck && pnpm test && pnpm build"
fi

# Git Bash on Windows would rewrite the container paths.
export MSYS_NO_PATHCONV=1
exec docker run --rm \
	-v "$here:/repo" \
	-v lute-airgap-js-modules:/repo/js/node_modules \
	-v lute-airgap-pnpm-store:/pnpm-store \
	-w /repo/js \
	-e CI=true \
	node:24-bookworm-slim \
	sh -c 'corepack enable >/dev/null && pnpm install --frozen-lockfile --store-dir /pnpm-store >/dev/null && "$@"' sh "$@"
