"""Draws a frame of the signer's console as SVG.

A frame is what the signer writes to the console for one screen (see
UI.draw in signer/internal/tui/ui.go): ESC[H, then the rows, each ended by
ESC[K and CRLF, then ESC[J. Styles are SGR codes. draw.py uses this for the
unlock screen in devices.svg, and docs/demo for every frame of the demo.
"""

import re
from html import escape

FONT = "ui-monospace, 'Cascadia Mono', Consolas, 'DejaVu Sans Mono', Menlo, monospace"
# Lute's magenta, as the console paints it (terminal.go's brandPalette).
MAGENTA = "#7e4a94"
# The Linux console's VGA colors.
FG, BOLD, DIM = "#aaaaaa", "#ffffff", "#6e6e6e"
GREEN, RED, YELLOW, CYAN, BG = "#55ff55", "#ff5555", "#ffff55", "#00aaaa", "#000000"
COLORS = {"31": RED, "32": GREEN, "33": YELLOW, "35": MAGENTA, "36": CYAN}

CW, CH, PAD = 10, 20, 28  # cell size and margin, in px


def rows(frame):
    """The styled rows of a frame."""
    raw = frame.replace("\x1b[H", "").replace("\x1b[J", "")
    out = raw.split("\x1b[K\r\n")
    out[-1] = out[-1].replace("\x1b[K", "")
    return out


def cells(line, cols):
    """Returns (char, fg, bg, bold) for each column of a styled line."""
    bold = dim = rev = False
    color = None
    out = []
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
                elif code in COLORS:
                    color = COLORS[code]
            continue
        for ch in tok:
            fg = color or (BOLD if bold else DIM if dim else FG)
            out.append((ch, BG, fg, bold) if rev else (ch, fg, None, bold))
    while len(out) < cols:
        out.append((" ", FG, None, False))
    return out[:cols]


def screen(frame, cols=100):
    """The frame as SVG elements on a black rounded rectangle, and its
    width and height in px."""
    lines = rows(frame)
    w, h = cols * CW + 2 * PAD, len(lines) * CH + 2 * PAD
    parts = []
    for r, line in enumerate(lines):
        cs = cells(line, cols)
        y = PAD + r * CH
        c = 0
        while c < cols:  # backgrounds, merged into runs
            bg = cs[c][2]
            if bg is None:
                c += 1
                continue
            start = c
            while c < cols and cs[c][2] == bg:
                c += 1
            parts.append(f'<rect x="{PAD + start * CW}" y="{y}" width="{(c - start) * CW}" height="{CH}" fill="{bg}"/>')
        # Text: one element per run of same-styled characters, each placed
        # at its own column and stretched to fit, so any monospace font
        # lines up.
        c = 0
        while c < cols:
            ch, fg, bg, bold = cs[c]
            if ch == " ":
                c += 1
                continue
            start, text = c, ""
            while c < cols and cs[c][0] != " " and cs[c][1:] == (fg, bg, bold):
                text += cs[c][0]
                c += 1
            weight = ' font-weight="700"' if bold else ""
            parts.append(
                f'<text x="{PAD + start * CW}" y="{y + 15}" fill="{fg}"{weight} '
                f'textLength="{len(text) * CW}" lengthAdjust="spacingAndGlyphs">{escape(text)}</text>'
            )
    svg = f"""<rect width="{w}" height="{h}" rx="14" fill="{BG}"/>
  <g font-family="{FONT}" font-size="16.5" xml:space="preserve">
    {(chr(10) + '    ').join(parts)}
  </g>"""
    return svg, w, h
