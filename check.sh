#!/usr/bin/env bash
# Runs, locally, the checks release.yml runs before it releases, and those
# ci.yml and docs.yml run on a pull request, so a merge into main does not
# fail there. Cheapest first, so it fails fast.
#
#   ./check.sh          everything, ending with the image boot test (slow)
#   ./check.sh --quick  everything but the image boot test
#
# It skips the release image build (os/build.sh release): it uses the same
# build as the test image and only leaves out the test key.
#
# On Windows, run from Git Bash or WSL.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cd "$here"

quick=false
case "${1:-}" in
"") ;;
--quick) quick=true ;;
*)
	echo "usage: $0 [--quick]" >&2
	exit 2
	;;
esac

step() { printf '\n>> %s\n' "$*"; }

step "signer/VERSION is not released yet"
v=$(tr -d ' \r\n' <signer/VERSION)
# A change to only the npm package or documentation releases no image or
# app, so it needs no new version (.github/version-exempt.sh).
git fetch -q origin main
if git diff --name-only --no-renames origin/main...HEAD | bash .github/version-exempt.sh >/dev/null; then
	echo "v$v (no new version needed: only the npm package or documentation changed)"
else
	if git ls-remote --exit-code --tags origin "refs/tags/v$v" >/dev/null; then
		echo "check.sh: v$v is already released; bump signer/VERSION." >&2
		exit 1
	fi
	# A draft release has no tag yet.
	if command -v gh >/dev/null && gh release view "v$v" >/dev/null 2>&1; then
		echo "check.sh: v$v already has a (draft) release; bump signer/VERSION." >&2
		exit 1
	fi
	echo "v$v"
fi

step "npm package version"
# npm.yml stages js/package.json's version only if it is new; it does not
# fail on one already out, so a change to the package would not ship.
if git diff --name-only origin/main...HEAD | grep -qE '^(js/|signer/internal/(interop|qrstream)/testdata/)'; then
	jsv=$(sed -n 's/^  "version": "\(.*\)",$/\1/p' js/package.json)
	if git ls-remote --exit-code --tags origin "refs/tags/js-v$jsv" >/dev/null ||
		curl -fsS -o /dev/null "https://registry.npmjs.org/@galaxypay%2flute-airgap/$jsv" 2>/dev/null; then
		echo "check.sh: warning: @galaxypay/lute-airgap $jsv is already released; bump js/package.json for this change to reach npm." >&2
	else
		echo "js $jsv"
	fi
else
	echo "no npm package changes"
fi

step "Building the Go container"
docker build -q -t lute-airgap-go signer >/dev/null

step "Signer formatting"
unformatted=$(bash signer/go.sh run cmd/gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "$unformatted" >&2
	echo "check.sh: these files need gofmt." >&2
	exit 1
fi

step "Signer vet"
bash signer/go.sh vet ./...

step "Signer tests"
bash signer/go.sh test ./...

step "Signer build"
bash signer/build.sh >/dev/null

step "npm package: types, tests, build"
bash js/test.sh

step "Docs site build"
# As docs.yml builds it; VitePress fails on a dead link. The full Node image
# has git, for each page's "last updated" time, so the whole repository is
# mounted, read-only outside docs/ (as js/test.sh mounts it, and pinned by
# digest in the same way). node_modules and the pnpm store live in volumes,
# apart from any made on the host.
MSYS_NO_PATHCONV=1 docker run --rm \
	-v "$here:/repo:ro" \
	-v "$here/docs:/repo/docs" \
	-v lute-airgap-docs-modules:/repo/docs/node_modules \
	-v lute-airgap-pnpm-store:/pnpm-store \
	-w /repo/docs -e CI=true \
	-e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' \
	node:24-bookworm@sha256:9a870218441ce75f25e49dff2ab2a8eefd47004b77da810b4b51986adf4cffcc \
	sh -c 'corepack enable >/dev/null && pnpm install --frozen-lockfile --store-dir /pnpm-store >/dev/null && pnpm build >/dev/null 2>&1 || pnpm build'

step "App tests"
bash android/build.sh app-test

step "Release APK"
bash android/build.sh release

if $quick; then
	printf '\n>> Skipped the image boot test (--quick)\n'
else
	step "Test image boots, signs and updates"
	bash os/build.sh test
fi

printf '\ncheck.sh: all checks passed for v%s\n' "$v"
