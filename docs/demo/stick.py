"""Draws the stick's frames for the documentation site's animated demo.

usage: python stick.py FRAMES_JSON OUT_DIR

FRAMES_JSON is what TestDocsSignFrames (signer/internal/app/docs_test.go)
writes: every frame the signer drew while signing the demo's request, with
the keys read while each was on screen. Writes OUT_DIR/NN.svg for each
frame and OUT_DIR/stick.json, which lists them with their keys, for the
animation to time. Run docs/demo/build.sh rather than this directly.
"""

import json
import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "graphics"))
import term  # noqa: E402

frames_path, out = sys.argv[1:3]
frames = json.load(open(frames_path, encoding="utf-8"))
os.makedirs(out, exist_ok=True)
listed = []
for i, f in enumerate(frames):
    svg, w, h = term.screen(f["frame"])
    name = f"{i:02d}.svg"
    with open(os.path.join(out, name), "w", encoding="utf-8", newline="\n") as fh:
        fh.write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}" width="{w}" height="{h}">\n  {svg}\n</svg>\n')
    listed.append({"file": name, "keys": f["keys"]})
with open(os.path.join(out, "stick.json"), "w", encoding="utf-8", newline="\n") as fh:
    json.dump({"width": w, "height": h, "frames": listed}, fh, indent=1)
    fh.write("\n")
