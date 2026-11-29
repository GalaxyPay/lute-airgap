package app

import (
	"strings"
	"unicode/utf8"

	"github.com/GalaxyPay/lute-airgap/signer/internal/tui"
)

// The lock screen's banner, which marks the device as locked: Lute's
// triskelion and wordmark, traced from the
// wallet's own artwork (assets/social/og-img.svg in the Lute repository)
// against the console fonts' real glyphs, then tidied by hand. Plain ASCII,
// so it draws the same in every console font and text size.

const iconArt = `
             *********
           *****   *****
          ***         ***
          ***  ******  ***
          ***     ***  ***
           *********   ***
                      ***
      *******      *****
   ******************
 ****         ******   *********
***   *******   ***   **      ***
***  ***   ***  ***  ***  ***  ***
***  ****   **   ***  *******  ***
 ***       ***    ***         ***
  ***********      *****    ****
     *****           *********`

const wordArt = `
*****                             **
   ***                           ***
   ***                           ***
   ***                           **
   **          *****     ***   ********    ******
   **            ***     ***    ***      **    ***
   **            ***     ***    ***     ***  ****
   **            ***     ***    ***     *****
   **         *  ***   *****    ***     ***
  ***        **  ***  ** ***    ***     ***     **
  ************   *****    ****   ******   ******`

func artLines(art string) (lines []string, width int) {
	lines = strings.Split(strings.TrimPrefix(art, "\n"), "\n")
	for _, l := range lines {
		if n := utf8.RuneCountInString(l); n > width {
			width = n
		}
	}
	return lines, width
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", width-utf8.RuneCountInString(s))
}

// banner returns the largest version of the banner that fits in cols by
// rows: icon and wordmark, the wordmark alone, or nothing.
func banner(cols, rows int) []string {
	icon, iconWidth := artLines(iconArt)
	word, wordWidth := artLines(wordArt)
	caption := "A I R G A P   " + Version
	const gap = 4

	if cols >= iconWidth+gap+wordWidth && rows >= len(icon) {
		// The wordmark sits beside the middle of the icon, with the caption
		// under it.
		top := (len(icon) - len(word) - 2) / 2
		out := make([]string, len(icon))
		for i, l := range icon {
			out[i] = tui.Magenta(pad(l, iconWidth)) + strings.Repeat(" ", gap)
			switch j := i - top; {
			case j >= 0 && j < len(word):
				out[i] += tui.Bold(word[j])
			case j == len(word)+1:
				out[i] += "  " + tui.Dim(caption)
			}
		}
		return out
	}
	if cols >= wordWidth && rows >= len(word)+2 {
		out := make([]string, 0, len(word)+2)
		for _, l := range word {
			out = append(out, tui.Bold(l))
		}
		return append(out, "", "  "+tui.Dim(caption))
	}
	return nil
}
