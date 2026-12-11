package app

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/platform"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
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

// The documentation site's animated demo of signing from a transfer stick
// is drawn from the real screens. docs/demo/build.sh runs this test with
// -docs-sign-frames set; otherwise it is skipped.
var docsSignFrames = flag.String("docs-sign-frames", "", "write every frame of signing a request here, as JSON, for the docs")

// docsFrameJSON is one frame of the demo: what the console showed, and the
// keys read while it was on screen. A frame with no keys was replaced
// without the user doing anything, as Busy screens are.
type docsFrameJSON struct {
	Frame string   `json:"frame"`
	Keys  []string `json:"keys"`
}

// recorder is a scripted terminal that keeps every frame drawn.
type recorder struct {
	*scripted
	frames []docsFrameJSON
}

func (r *recorder) Write(text string) {
	r.scripted.Write(text)
	if !strings.HasPrefix(text, "\x1b[H") {
		return
	}
	if n := len(r.frames); n > 0 && r.frames[n-1].Frame == text {
		return
	}
	r.frames = append(r.frames, docsFrameJSON{Frame: text, Keys: []string{}})
}

func (r *recorder) ReadKey() (tui.Key, error) {
	k, err := r.scripted.ReadKey()
	if err == nil && len(r.frames) > 0 {
		f := &r.frames[len(r.frames)-1]
		f.Keys = append(f.Keys, docsKeyName(k))
	}
	return k, err
}

func (r *recorder) ReadKeyWithin(time.Duration) (tui.Key, error) { return r.ReadKey() }

func docsKeyName(k tui.Key) string {
	switch k.Name {
	case tui.KeyChar:
		return "char"
	case tui.KeyEnter:
		return "Enter"
	case tui.KeyDown:
		return "Down"
	case tui.KeyF10:
		return "F10"
	}
	return fmt.Sprint(int(k.Name))
}

// docsAppliance is the booted stick, as far as the screens can tell: the
// airgap is verified and F10 powers off. The folders are a development
// platform's.
type docsAppliance struct{ *platform.Dev }

func (docsAppliance) Appliance() bool               { return true }
func (docsAppliance) Airgap() platform.AirgapReport { return platform.AirgapReport{OK: true} }

// TestDocsSignFrames unlocks a stick holding the interop test keys, signs
// the interop request (the same one the phone and Lute show in the demo),
// and writes every frame.
func TestDocsSignFrames(t *testing.T) {
	if *docsSignFrames == "" {
		t.Skip("only for docs/demo/build.sh")
	}
	defer func(v string) { Version = v }(Version)
	b, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	Version = "v" + strings.TrimSpace(string(b))

	root := t.TempDir()
	p := docsAppliance{&platform.Dev{Root: root}}
	dir, err := p.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	ks, err := keystore.Create(dir, pass, fastKDF)
	if err != nil {
		t.Fatal(err)
	}
	// The interop keys: seed bytes 1 to 32 (see interop_test.go).
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	for _, a := range []struct {
		kt   keys.Type
		name string
	}{{keys.Falcon25, "Savings"}, {keys.Algo25, "Spending"}} {
		if _, err := ks.Add(a.kt, seed, keys.Path{}, a.name); err != nil {
			t.Fatal(err)
		}
	}
	ks.Lock()
	req, err := os.ReadFile("../interop/testdata/request.unsigned.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(lutePath(root, "x")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lutePath(root, "lute-interop0001.json"), req, 0o644); err != nil {
		t.Fatal(err)
	}

	term := &recorder{scripted: &scripted{cols: 100, rows: 30, steps: []step{
		{when: "Device passphrase", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "Transaction", keys: typed(enter), repeat: true},
		{when: "signed", keys: typed(quit)},
	}}}
	exit, err := Run(term, p, Options{KDF: &fastKDF, ReleaseKeys: []release.PublicKey{}})
	if err != nil {
		t.Fatal(err)
	}
	if exit != Poweroff || !term.done() {
		t.Fatalf("exit %v, script at step %d:\n%s", exit, term.at, term.screen())
	}
	out, err := json.MarshalIndent(term.frames, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(*docsSignFrames, out, 0o644); err != nil {
		t.Fatal(err)
	}
}
