#!/usr/bin/env bash
# Runs, locally, the checks release.yml runs before it releases, so a merge
# into main does not fail there. Cheapest first, so it fails fast.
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
if git diff --name-only origin/main...HEAD | bash .github/version-exempt.sh >/dev/null; then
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

step "npm package: types, tests, build"
bash js/test.sh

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
