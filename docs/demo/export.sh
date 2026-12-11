#!/usr/bin/env bash
# Records the docs site's animated demo as videos, for posting where the
# site's page cannot go: docs/demo/out/airgap-phone.mp4 and airgap-stick.mp4,
# 1920x1080 at 30 frames a second. They are made from what
# docs/demo/build.sh drew, so run that first if the screens changed. The
# videos are not committed.
#
#   docs/demo/export.sh                    both videos
#   docs/demo/export.sh --stills 0,9000    PNGs of those moments (ms), to check
#
# Needs Docker, and docs/node_modules (pnpm install in docs/).
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd)
"$repo/docs/demo/image.sh"
mkdir -p "$repo/docs/demo/out"
docker run --rm --init --ipc=host -v "$repo:/repo" lute-airgap-demo sh -c '
	set -e
	cd /repo/docs
	node node_modules/vitepress/bin/vitepress.js build --outDir /tmp/site >/dev/null 2>&1
	cp /repo/docs/demo/export.mjs /pw/export.mjs
	node /pw/export.mjs /tmp/site /repo/docs/demo/out "$@"
	chown -R '"$(id -u):$(id -g)"' /repo/docs/demo/out
' sh "$@"
