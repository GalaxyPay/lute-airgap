"""Draws the documentation site's graphics from the signer itself.

usage: python draw.py FRAME BANNER_GO DRAWABLES VERSION PUBLIC_DIR OG_HTML

FRAME is a frame of the unlock screen as the signer writes it to the
console (see TestDocsUnlockFrame), BANNER_GO the signer's banner.go, which
holds the triskelion's ASCII art, DRAWABLES the Android app's drawable
folder, with Lute's mark and wordmark, and VERSION the release version, as
the app shows it. Writes to PUBLIC_DIR:

  devices.svg     the unlock screen on both devices: the stick's, in a
                  monitor, and the phone app's, drawn as the app lays it out
  icon.svg        the triskelion in asterisks, for the home page
  logo.svg        the same as solid cells, legible when small (nav bar)
  favicon.svg     the logo on a tile, for browser tabs

and writes OG_HTML, the link-preview card, for build.sh to photograph as
og-image.png. Run build.sh rather than this directly.
"""

import re
import sys
from html import escape

frame_path, banner_path, drawables, version, out, og_path = sys.argv[1:7]

FONT = "ui-monospace, 'Cascadia Mono', Consolas, 'DejaVu Sans Mono', Menlo, monospace"
SANS = "Roboto, 'Segoe UI', system-ui, -apple-system, sans-serif"
# Lute's magenta: as the console paints it (terminal.go's brandPalette),
# and a lighter shade that holds up on both light and dark pages.
MAGENTA = "#7e4a94"
MAGENTA_LIGHT = "#9b5fb5"

# ----------------------------------------------------------- lock screen ----

# newline="" keeps the console's \r\n, which separate the rows.
raw = open(frame_path, encoding="utf-8", newline="").read()
raw = raw.replace("\x1b[H", "").replace("\x1b[J", "")
rows = raw.split("\x1b[K\r\n")
rows[-1] = rows[-1].replace("\x1b[K", "")
COLS = 100

# The Linux console's VGA colours.
FG, BOLD, DIM = "#aaaaaa", "#ffffff", "#6e6e6e"
GREEN, RED, BG = "#55ff55", "#ff5555", "#000000"


def cells(line):
    """Returns (char, fg, bg, bold) for each column of a styled line."""
    bold = dim = rev = False
    color = None
    out_cells = []
    for tok in re.split(r"(\x1b\[[0-9;]*m)", line):
        m = re.fullmatch(r"\x1b\[([0-9;]*)m", tok)
        if m:
            for code in (m.group(1) or "0").split(";"):
                if code == "0":
                    bold = dim = rev = False
                    color = None
                elif code == "1":
                    bold = True
                elif code == "2":
                    dim = True
                elif code == "7":
                    rev = True
                elif code == "31":
                    color = RED
                elif code == "32":
                    color = GREEN
                elif code == "35":
                    color = MAGENTA
            continue
        for ch in tok:
            fg = color or (BOLD if bold else DIM if dim else FG)
            out_cells.append((ch, BG, fg, bold) if rev else (ch, fg, None, bold))
    while len(out_cells) < COLS:
        out_cells.append((" ", FG, None, False))
    return out_cells[:COLS]


CW, CH, PAD = 10, 20, 28  # cell size and margin, in px
W, H = COLS * CW + 2 * PAD, len(rows) * CH + 2 * PAD
parts = []
for r, line in enumerate(rows):
    cs = cells(line)
    y = PAD + r * CH
    c = 0
    while c < COLS:  # backgrounds, merged into runs
        bg = cs[c][2]
        if bg is None:
            c += 1
            continue
        start = c
        while c < COLS and cs[c][2] == bg:
            c += 1
        parts.append(f'<rect x="{PAD + start * CW}" y="{y}" width="{(c - start) * CW}" height="{CH}" fill="{bg}"/>')
    # Text: one element per run of same-styled characters, each placed at
    # its own column and stretched to fit, so any monospace font lines up.
    c = 0
    while c < COLS:
        ch, fg, bg, bold = cs[c]
        if ch == " ":
            c += 1
            continue
        start, text = c, ""
        while c < COLS and cs[c][0] != " " and cs[c][1:] == (fg, bg, bold):
            text += cs[c][0]
            c += 1
        weight = ' font-weight="700"' if bold else ""
        parts.append(
            f'<text x="{PAD + start * CW}" y="{y + 15}" fill="{fg}"{weight} '
            f'textLength="{len(text) * CW}" lengthAdjust="spacingAndGlyphs">{escape(text)}</text>'
        )


def write(name, text):
    open(f"{out}/{name}", "w", encoding="utf-8", newline="\n").write(text)


stick_screen = f"""<rect width="{W}" height="{H}" rx="14" fill="{BG}"/>
  <g font-family="{FONT}" font-size="16.5" xml:space="preserve">
    {(chr(10) + '    ').join(parts)}
  </g>"""

# ----------------------------------------------------------- phone screen ----

# The app's Unlock screen in its dark theme, laid out in dp as Screens.kt,
# Keyboard.kt and Theme.kt lay it out. FLAG_SECURE blocks screenshots of the
# real app, and the dev build would show its red banner, so it is drawn.
P_BG, P_TEXT, P_MUTED = "#0C0B0D", "#EDECEE", "#8E8B90"
P_OUTLINE, P_PRIMARY, P_KEYS = "#646266", "#DEA5F0", "#19181A"
PW, PH = 360, 760  # the screen, in dp


def vector(name, x, y, height, fill=None):
    """An Android vector drawable from DRAWABLES as an SVG group, height dp
    tall with its top left corner at (x, y). Returns (svg, width)."""
    src = open(f"{drawables}/{name}.xml", encoding="utf-8").read()
    attr = lambda a: re.search(rf'android:{a}="([^"]*)"', src).group(1)
    vw, vh = float(attr("viewportWidth")), float(attr("viewportHeight"))
    s = height / vh
    color = fill or "#" + attr("fillColor")[-6:]
    svg = (f'<g transform="translate({x:g} {y:g}) scale({s:g}) '
           f'translate({attr("translateX")} {attr("translateY")})">'
           f'<path fill="{color}" d="{attr("pathData")}"/></g>')
    return svg, vw * s


def text(x, y, s, size, fill=P_TEXT, weight=None, family=SANS, anchor=None, spacing=None):
    extra = (f' font-weight="{weight}"' if weight else "") + \
        (f' text-anchor="{anchor}"' if anchor else "") + \
        (f' letter-spacing="{spacing}"' if spacing else "")
    return (f'<text x="{x:g}" y="{y:g}" font-family="{family}" font-size="{size}" '
            f'fill="{fill}"{extra}>{escape(s)}</text>')


ph = [f'<rect width="{PW}" height="{PH}" rx="34" fill="{P_BG}"/>']
# Status bar: the time, the camera, airplane mode and the battery.
ph.append(text(24, 22, "9:41", 13, weight=500))
ph.append(f'<circle cx="{PW / 2:g}" cy="15" r="6" fill="#000"/>')
ph.append(f'<path transform="translate(300 5) scale(0.7)" fill="{P_TEXT}" '
          'd="M21 16v-2l-8-5V3.5c0-.83-.67-1.5-1.5-1.5S10 2.67 10 3.5V9l-8 5v2l8-2.5V19l-2 1.5V22l3.5-1 3.5 1v-1.5L13 19v-5.5l8 2.5z"/>')
ph.append(f'<rect x="322" y="9" width="18" height="10" rx="2.5" fill="none" stroke="{P_TEXT}" stroke-width="1.2"/>'
          f'<rect x="324" y="11" width="12" height="6" rx="1" fill="{P_TEXT}"/>')
# Title.
ph.append(text(20, 70, "Unlock", 24, weight=700))
# LuteBanner: the mark, then the wordmark over "AIRGAP  <version>",
# centered as a row.
label = f"AIRGAP  {version}"
label_w = len(label) * 9.6  # 12sp with 3sp letter spacing
mark_w = 72 * 327.06 / 307.04
x0 = 16 + (PW - 32 - (mark_w + 18 + max(label_w, 34 * 621.56 / 265.68))) / 2
svg, _ = vector("lute_mark", x0, 116, 72)
ph.append(svg)
svg, _ = vector("lute_wordmark", x0 + mark_w + 18, 123, 34, fill=P_TEXT)
ph.append(svg)
ph.append(text(x0 + mark_w + 18, 177, label, 12, fill=P_MUTED, spacing=3))
# The passphrase field.
ph.append(text(16, 226, "Device passphrase", 12, weight=500))
ph.append(f'<rect x="16.5" y="232.5" width="{PW - 33}" height="59" rx="6" fill="none" stroke="{P_OUTLINE}"/>')
ph.append(text(28, 269, "•" * 11, 18, family=FONT))
ph.append(f'<rect x="{28 + 11 * 10.8:g}" y="253" width="2" height="22" fill="{P_TEXT}"/>')
ph.append(text(PW - 50, 267, "Show", 14, fill=P_PRIMARY, weight=500, anchor="middle"))
# The in-app keyboard: rows of weighted keys, 46dp high, 4dp apart.
rows = [
    [(c, 1) for c in "qwertyuiop"],
    [(c, 1) for c in "asdfghjkl"],
    [("⇪", 1.5)] + [(c, 1) for c in "zxcvbnm"] + [("⌫", 1.5)],
    [("?123", 1.5), ("space", 5), ("Unlock", 2)],
]
kb_top = PH - (4 + len(rows) * 46 + (len(rows) - 1) * 4 + 4)
ky = kb_top + 4
ph.append(f'<path d="M0 {kb_top} H{PW} V{PH - 34} A34 34 0 0 1 {PW - 34} {PH} H34 A34 34 0 0 1 0 {PH - 34} Z" fill="{P_KEYS}"/>')
for r, row in enumerate(rows):
    unit = (PW - 8 - 4 * (len(row) - 1)) / sum(w for _, w in row)
    x, y = 4.0, ky + r * 50
    for lab, w in row:
        kw = unit * w
        ph.append(f'<rect x="{x:.2f}" y="{y}" width="{kw:.2f}" height="46" rx="6" fill="{P_BG}"/>')
        ph.append(text(round(x + kw / 2, 2), y + (29 if len(lab) > 1 else 30), lab,
                       14 if len(lab) > 1 else 18, anchor="middle"))
        x += kw + 4

# ---------------------------------------------------------------- devices ----

# The monitor's bezel, then the phone beside it at the same height, its
# body a little wider than the screen.
BEZ, GAP = 10, 56
MW, MH = W + 2 * BEZ, H + 2 * BEZ
pscale = (MH - 2 * BEZ) / (PH + 24)
pw, phh = (PW + 24) * pscale, (PH + 24) * pscale
DW, DH = MW + GAP + pw, MH
write("devices.svg", f"""<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {DW:g} {DH:g}" width="{DW:g}" height="{DH:g}" role="img" aria-label="The Lute Airgap unlock screen on a computer started from the stick, and in the phone app">
  <!-- Generated by docs/graphics/build.sh from the signer's unlock screen and the app's layout. -->
  <rect width="{MW}" height="{MH}" rx="22" fill="#1b1b1f"/>
  <g transform="translate({BEZ} {BEZ})">
  {stick_screen}
  </g>
  <g transform="translate({MW + GAP:g} {(DH - phh) / 2:g}) scale({pscale:g})">
    <rect width="{PW + 24}" height="{PH + 24}" rx="46" fill="#1b1b1f"/>
    <g transform="translate(12 12)">
    {(chr(10) + '    ').join(ph)}
    </g>
  </g>
</svg>
""")

# ------------------------------------------------------------ triskelion ----

src = open(banner_path, encoding="utf-8").read()
icon = re.search(r"const iconArt = `\n(.*?)`", src, re.S).group(1).split("\n")
IW = max(len(l) for l in icon)


def art(cw, ch, color, rx=0, pad=0, bg=None, cells=False):
    """The triskelion as an SVG, in asterisks or (cells) solid blocks."""
    w, h = IW * cw + 2 * pad, len(icon) * ch + 2 * pad
    els = []
    for r, line in enumerate(icon):
        for c, mark in enumerate(line):
            if mark != "*":
                continue
            x, y = pad + c * cw, pad + r * ch
            if cells:
                els.append(f'<rect x="{x + 0.5:g}" y="{y + 0.5:g}" width="{cw - 1:g}" height="{ch - 1:g}" rx="{min(cw, ch) * 0.3:g}"/>')
            else:
                els.append(f'<text x="{x + cw / 2:g}" y="{y + ch * 0.78:g}">*</text>')
    back = f'<rect width="{w}" height="{h}" rx="{rx}" fill="{bg}"/>\n  ' if bg else ""
    group = (f'<g fill="{color}">' if cells else
             f'<g fill="{color}" font-family="{FONT}" font-weight="700" font-size="{ch * 1.35:g}" text-anchor="middle">')
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w:g} {h:g}" role="img" aria-label="Lute Airgap">\n'
            f"  <!-- Generated by docs/graphics/build.sh from the lock screen's banner. -->\n"
            f"  {back}{group}\n    " + "\n    ".join(els) + "\n  </g>\n</svg>\n")


write("icon.svg", art(12, 22, MAGENTA_LIGHT))
write("logo.svg", art(6, 11, MAGENTA_LIGHT, cells=True))
write("favicon.svg", art(6, 11, "#ffffff", rx=40, pad=14, bg=MAGENTA, cells=True))

# ------------------------------------------------------------- og image ----

# 1200x630, the size link previews expect. Photographed by build.sh.
og = f"""<!doctype html>
<html><head><meta charset="utf-8"><style>
  html, body {{ margin: 0; width: 1200px; height: 630px; overflow: hidden; }}
  body {{
    background:
      radial-gradient(circle at 300px 315px, rgba(155, 95, 181, 0.2), transparent 340px),
      #120d16;
    font-family: Inter, 'Segoe UI', system-ui, -apple-system, sans-serif;
    display: flex; align-items: center; gap: 64px; padding: 0 80px;
    box-sizing: border-box; color: #fff;
  }}
  img {{ width: 440px; flex: none; }}
  h1 {{ font-size: 88px; line-height: 1; margin: 0 0 24px; letter-spacing: -2px; }}
  h2 {{ font-size: 40px; line-height: 1.2; margin: 0 0 28px; color: #c08ad8; font-weight: 600; }}
  p {{ font-size: 27px; line-height: 1.4; margin: 0; color: #b8b0bd; }}
  code {{ display: inline-block; margin-top: 36px; font: 700 22px {FONT};
          color: #000; background: #55ff55; padding: 4px 12px; }}
</style></head><body>
  <img src="icon.svg" alt="">
  <div>
    <h1>Lute Airgap</h1>
    <h2>Cold storage for your Algorand keys</h2>
    <p>Keep the keys to your accounts offline: on a computer started from a
       USB stick, or on a phone kept for nothing else.</p>
  </div>
</body></html>
"""
open(og_path, "w", encoding="utf-8", newline="\n").write(og)
