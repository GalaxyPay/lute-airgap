#!/usr/bin/env bash
# Runs the release signing tool (cmd/lute-airgap-release) in the Go build
# container. Paths are taken relative to the current directory, which must
# be inside the repository. Examples, from the repository root:
#
#   signer/release-tool.sh keygen -public release/lute-airgap.pub -secret ../lute-airgap-release.key
#   signer/release-tool.sh sign -key-env LUTE_AIRGAP_SIGNING_KEY -kind lute-airgap-stick -version 0.4.0 os/output/lute-airgap-stick-0.4.0.img
#   signer/release-tool.sh verify -public release/lute-airgap.pub -kind lute-airgap-stick os/output/lute-airgap-stick-0.4.0.img
#
# The secret key is passed through only as $LUTE_AIRGAP_SIGNING_KEY or a
# file path; keygen's -secret path may be outside the repository, in which
# case its directory is mounted for that one write.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
export MSYS_NO_PATHCONV=1
host() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else echo "$1"; fi; }

cwd=$(pwd)
case "$cwd/" in
"$repo"/*) rel=${cwd#"$repo"} ;;
*)
	echo "release-tool.sh: run it from inside the repository" >&2
	exit 2
	;;
esac

docker build -q -t lute-airgap-go "$(host "$here")" >/dev/null
extra=()
args=("$@")
# A secret key outside the repository gets its own mount.
for i in "${!args[@]}"; do
	if [ "${args[$i]}" = "-secret" ] || [ "${args[$i]}" = "-key-file" ]; then
		path=${args[$((i + 1))]}
		dir=$(cd "$(dirname "$path")" && pwd)
		case "$dir/" in
		"$repo"/*) ;;
		*)
			extra+=(-v "$(host "$dir"):/keydir")
			args[$((i + 1))]=/keydir/$(basename "$path")
			;;
		esac
	fi
done
[ -n "${LUTE_AIRGAP_SIGNING_KEY:-}" ] && extra+=(-e LUTE_AIRGAP_SIGNING_KEY)

exec docker run --rm \
	-v "$(host "$repo"):/repo" \
	-v lute-airgap-gomod:/go/pkg/mod \
	-v lute-airgap-gocache:/root/.cache/go-build \
	"${extra[@]}" \
	-e GOFLAGS=-tags=falcon -e CGO_ENABLED=1 -e "WD=/repo$rel" \
	--entrypoint sh lute-airgap-go -c \
	'cd /repo/signer && go build -o /tmp/lute-airgap-release ./cmd/lute-airgap-release && cd "$WD" && exec /tmp/lute-airgap-release "$@"' \
	release-tool "${args[@]}"
