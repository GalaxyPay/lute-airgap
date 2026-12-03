package app

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/tui"
)

// The documentation site's picture of the unlock screen is drawn from a real
// frame of it. docs/graphics/build.sh runs this test with -docs-frame set;
// otherwise it is skipped.
var docsFrame = flag.String("docs-frame", "", "write the unlock screen's frame here, for the docs")

// docsTerm is a 100x30 console that types a passphrase, then presses Esc,
// and keeps the last frame drawn.
type docsTerm struct {
	keys  []tui.Key
	frame string
}

func (d *docsTerm) Size() (int, int)     { return 100, 30 }
func (d *docsTerm) Write(text string)    { d.frame = text }
func (d *docsTerm) Close()               {}
func (d *docsTerm) SetFont(string) error { return nil }
func (d *docsTerm) ReadKey() (tui.Key, error) {
	k := d.keys[0]
	d.keys = d.keys[1:]
	return k, nil
}

func TestDocsUnlockFrame(t *testing.T) {
	if *docsFrame == "" {
		t.Skip("only for docs/graphics/build.sh")
	}
	defer func(v string) { Version = v }(Version)
	b, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	Version = "v" + strings.TrimSpace(string(b))

	term := &docsTerm{}
	for range 11 {
		term.keys = append(term.keys, tui.Key{Name: tui.KeyChar, Ch: 'x'})
	}
	term.keys = append(term.keys, tui.Key{Name: tui.KeyEscape})
	// As on the stick: an airgapped appliance, before the keys are open.
	ui := &tui.UI{Term: term, Status: func() tui.Status { return tui.Status{Text: "AIRGAP VERIFIED", OK: true} }}
	ui.InitTextSize("Medium")
	ui.Hotkeys = []tui.Hotkey{{Key: tui.KeyF10, Hint: tui.Hint{Key: "F10", Action: "Power off"}}}
	// Esc does not redraw, so the last frame shows the typed passphrase.
	ui.Input("Unlock", tui.InputOpts{Label: "Device passphrase", Mask: true, Intro: unlockIntro(ui, nil), Esc: "Power off"})
	if err := os.WriteFile(*docsFrame, []byte(term.frame), 0o644); err != nil {
		t.Fatal(err)
	}
}
