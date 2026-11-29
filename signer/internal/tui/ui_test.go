package tui

import (
	"strings"
	"testing"
)

func TestF2IsParsedFromEveryTerminalKind(t *testing.T) {
	// The Linux console, xterm and older terminals each send F2 differently.
	for _, seq := range []string{"\x1b[[B", "\x1bOQ", "\x1b[12~"} {
		keys := ParseKeys([]byte("a"+seq+"b"), 0)
		if len(keys) != 3 || keys[1].Name != KeyF2 || keys[2].Ch != 'b' {
			t.Errorf("%q parsed as %+v", seq, keys)
		}
	}
}

// fontTerm is a console whose grid depends on the font, as on a real screen
// 1024 pixels wide and 768 high.
type fontTerm struct {
	font    string
	written string
}

func (f *fontTerm) Size() (int, int) {
	switch f.font {
	case "TER16x32":
		return 64, 24
	case "10x18":
		return 102, 42
	}
	return 128, 48
}
func (f *fontTerm) Write(s string)            { f.written += s }
func (f *fontTerm) ReadKey() (Key, error)     { return Key{Name: KeyF2}, nil }
func (f *fontTerm) Close()                    {}
func (f *fontTerm) SetFont(name string) error { f.font = name; return nil }

func TestTextSizeDefaultsToTheLargestUsableAndCycles(t *testing.T) {
	term := &fontTerm{}
	var saved []string
	ui := &UI{Term: term, Status: func() Status { return Status{} }, OnTextSize: func(n string) { saved = append(saved, n) }}
	ui.InitTextSize("")
	// Large would leave 64 columns, too few; Medium is the largest that fits.
	if term.font != "10x18" || len(saved) != 0 {
		t.Fatalf("default font %q, saved %v", term.font, saved)
	}
	ui.Key() // F2
	ui.Key()
	if term.font != "VGA8x16" || strings.Join(saved, " ") != "Large Small" {
		t.Fatalf("after two presses: font %q, saved %v", term.font, saved)
	}
	ui.InitTextSize("Large")
	if term.font != "TER16x32" {
		t.Fatalf("a saved size was not applied: %q", term.font)
	}

	// A terminal that cannot change its font ignores F2 and offers nothing.
	plain := &UI{Term: plainTerm{term}, Status: func() Status { return Status{} }}
	plain.InitTextSize("Large")
	plain.Key()
	if plain.TextSizable() {
		t.Fatal("text size offered on a terminal without fonts")
	}
}

// plainTerm hides SetFont.
type plainTerm struct{ t *fontTerm }

func (p plainTerm) Size() (int, int)      { return 80, 25 }
func (p plainTerm) Write(string)          {}
func (p plainTerm) ReadKey() (Key, error) { return Key{Name: KeyF2}, nil }
func (p plainTerm) Close()                {}
