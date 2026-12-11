#!/usr/bin/env bash
# Redraws the documentation site's graphics in docs/public from the signer
# and the Android app: the two devices' unlock screens, the triskelion icons
# and the link-preview image. Run it after changing either unlock screen,
# banner.go, the app's logo drawables or the version, then commit the
# results.
#
# Needs Docker with the lute-airgap-go image (docker build -t lute-airgap-go
# signer), Python 3, and Chrome or Chromium (set CHROME to its path if it is
# not found).
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd)
public=$repo/docs/public
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"; rm -f "$repo/signer/.docs-frame"' EXIT
win() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else echo "$1"; fi; }

# A real frame of the unlock screen. go.sh mounts signer/ at /src.
"$repo/signer/go.sh" test ./internal/app -run '^TestDocsUnlockFrame$' -count=1 \
	-args -docs-frame=/src/.docs-frame >/dev/null
mv "$repo/signer/.docs-frame" "$tmp/frame"

# The first Python that runs: on Windows, python3 may be a Store stub.
python=
for p in python3 python; do
	if "$p" -c "" >/dev/null 2>&1; then python=$p; break; fi
done
[ -n "$python" ] || { echo "Python 3 not found" >&2; exit 1; }
"$python" "$repo/docs/graphics/draw.py" "$tmp/frame" \
	"$repo/signer/internal/app/banner.go" "$repo/android/app/src/main/res/drawable" \
	"$(cat "$repo/signer/VERSION")" "$public" "$tmp/og.html"

# The link-preview card, photographed at the size previews expect.
chrome=${CHROME:-}
if [ -z "$chrome" ]; then
	for c in google-chrome chromium chromium-browser brave-browser \
		"/c/Program Files/Google/Chrome/Application/chrome.exe" \
		"/c/Program Files (x86)/Microsoft/Edge/Application/msedge.exe" \
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"; do
		if command -v "$c" >/dev/null 2>&1 || [ -x "$c" ]; then chrome=$c; break; fi
	done
fi
[ -n "$chrome" ] || { echo "Chrome not found; set CHROME" >&2; exit 1; }
cp "$public/icon.svg" "$tmp/"
"$chrome" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=1 \
	--window-size=1200,630 --screenshot="$(win "$public/og-image.png")" \
	"file:///$(win "$tmp/og.html")" 2>/dev/null

echo "Drew devices.svg, icon.svg, logo.svg, favicon.svg and og-image.png in docs/public."
