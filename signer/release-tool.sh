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
#
# Two containers, so that nothing which can reach the network ever holds
# the key. The first builds the tool (Go modules come from the network,
# checked against go.sum) and is given no key. The second runs it with the
# key, with no network, and with the repository mounted read-only: only
# the directories it must write to are writable (those of the files to
# sign, whose signatures go beside them, and of keygen's two outputs).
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

mounts=()
args=("$@")
# writable PATH: lets the tool write in PATH's directory, which must be
# inside the repository.
writable() {
	local dir
	dir=$(cd "$(dirname "$1")" && pwd)
	case "$dir/" in
	"$repo"/*) mounts+=(-v "$(host "$dir"):/repo${dir#"$repo"}") ;;
	*)
		echo "release-tool.sh: $1 must be inside the repository" >&2
		exit 2
		;;
	esac
}
# Every flag of the tool takes a value, so an argument that is neither a
# flag nor a flag's value is a file to sign or verify.
skip=false
for i in "${!args[@]}"; do
	[ "$i" -gt 0 ] || continue
	a=${args[$i]}
	if $skip; then
		skip=false
		continue
	fi
	case "$a" in
	-secret | -key-file)
		# A secret key outside the repository gets its own mount.
		path=${args[$((i + 1))]}
		dir=$(cd "$(dirname "$path")" && pwd)
		case "$dir/" in
		"$repo"/*) [ "$a" = -key-file ] || writable "$path" ;;
		*)
			mounts+=(-v "$(host "$dir"):/keydir")
			args[$((i + 1))]=/keydir/$(basename "$path")
			;;
		esac
		skip=true
		;;
	-public)
		[ "${args[0]}" != keygen ] || writable "${args[$((i + 1))]}"
		skip=true
		;;
	-*=*) ;;
	-*) skip=true ;;
	*) [ "${args[0]}" != sign ] || writable "$a" ;;
	esac
done
[ -n "${LUTE_AIRGAP_SIGNING_KEY:-}" ] && mounts+=(-e LUTE_AIRGAP_SIGNING_KEY)

# The tool is built into a directory of its own, which the second container
# gets read-only.
tool=$(mktemp -d)
trap 'rm -rf "$tool"' EXIT
docker run --rm \
	-v "$(host "$repo"):/repo:ro" \
	-v "$(host "$tool"):/tool" \
	-v lute-airgap-gomod:/go/pkg/mod \
	-v lute-airgap-gocache:/root/.cache/go-build \
	-e GOFLAGS=-tags=falcon -e CGO_ENABLED=1 \
	-w /repo/signer lute-airgap-go build -o /tool/lute-airgap-release ./cmd/lute-airgap-release

docker run --rm --network none \
	-v "$(host "$repo"):/repo:ro" \
	-v "$(host "$tool"):/tool:ro" \
	"${mounts[@]}" \
	-w "/repo$rel" \
	--entrypoint /tool/lute-airgap-release lute-airgap-go "${args[@]}"
