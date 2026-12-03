#!/usr/bin/env bash
# Whether a change can go into main without a new signer/VERSION: true when
# every file it touches is the npm package (released on its own by npm.yml)
# or documentation, which ship nothing on the stick or the phone.
#
#   git diff --name-only origin/main...HEAD | .github/version-exempt.sh
#
# Exits 0 if exempt, 1 if the change needs a new signer/VERSION. An empty
# change is not exempt.
set -euo pipefail

any=false
while IFS= read -r f; do
	[ -n "$f" ] || continue
	any=true
	case "$f" in
	js/* | docs/* | *.md | .github/workflows/npm.yml | .github/workflows/docs.yml) ;;
	*)
		echo "needs a new signer/VERSION: $f"
		exit 1
		;;
	esac
done
$any
