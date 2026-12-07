package tui

import (
	"errors"
	"strings"
	"testing"
	"time"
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

// Keys typed before Discard, and in the moment after, are not read; keys
// typed later are.
func TestConsoleDiscardsKeysTypedAhead(t *testing.T) {
	c := &Console{keys: make(chan Key, 8), start: time.Now()}
	now := func() int64 { return int64(time.Since(c.start)) }
	c.keys <- Key{Name: KeyEnter, Time: now()}
	c.Discard(time.Hour)
	c.keys <- Key{Name: KeyEnter, Time: now()} // within the settle time
	c.keys <- Key{Name: KeyChar, Ch: 'y', Time: now() + int64(2*time.Hour)}
	if k, err := c.ReadKeyWithin(time.Second); err != nil || k.Ch != 'y' {
		t.Fatalf("read %+v, %v", k, err)
	}
	if _, err := c.ReadKeyWithin(10 * time.Millisecond); err != ErrIdle {
		t.Fatalf("a discarded key was read: %v", err)
	}
}

// enterTerm answers every screen with Enter.
type enterTerm struct{ *fontTerm }

func (enterTerm) ReadKey() (Key, error) { return Key{Name: KeyEnter}, nil }

// Text that came from a file reaches the console with no control sequence
// but the UI's own styling, by any path: a title, an error message, a body
// line drawn raw.
func TestScreensCannotCarryControlSequences(t *testing.T) {
	const (
		palette = "\x1b]P1000000" // makes red black on the Linux console
		hide    = "\x1b[30;40m"   // black on black
		cursor  = "\x1b[2;1H"
	)
	term := &fontTerm{}
	ui := &UI{Term: enterTerm{term}, Status: func() Status { return Status{} }}
	ui.Draw("Transaction 1 of 1: "+palette+cursor, []string{Red("WARNING"), "raw " + palette + "\x9b31m\x07"}, nil, 0)
	ui.Error("Something went wrong", errors.New("open /mnt/lute-"+hide+palette+".json: input/output error"))
	for _, bad := range []string{palette, hide, cursor, "\x9b", "\x07"} {
		if strings.Contains(term.written, bad) {
			t.Errorf("%q reached the terminal", bad)
		}
	}
	if !strings.Contains(term.written, Red("WARNING")) {
		t.Error("the UI's own styling was removed")
	}
}

func TestF9AndF10Parse(t *testing.T) {
	keys := ParseKeys([]byte("\x1b[20~\x1b[21~"), 0)
	if len(keys) != 2 || keys[0].Name != KeyF9 || keys[1].Name != KeyF10 {
		t.Fatalf("parsed as %+v", keys)
	}
}

// sizedTerm is a screen of a given size that remembers the last frame.
type sizedTerm struct {
	cols, rows int
	frame      string
}

func (s *sizedTerm) Size() (int, int)      { return s.cols, s.rows }
func (s *sizedTerm) Write(text string)     { s.frame = text }
func (s *sizedTerm) ReadKey() (Key, error) { return Key{}, nil }
func (s *sizedTerm) Close()                {}

func (s *sizedTerm) lines() []string {
	text := Plain(strings.NewReplacer("\x1b[H", "", "\x1b[K", "", "\x1b[J", "", "\r", "").Replace(s.frame))
	return strings.Split(text, "\n")
}

func TestLegendIsOnTheBottomRowAndFits(t *testing.T) {
	hints := []Hint{{"Enter/PgDn", "Read on"}, {"Left", "Previous"}, {"Esc", "Cancel"}}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {64, 24}, {40, 20}} {
		term := &sizedTerm{cols: size[0], rows: size[1]}
		ui := &UI{Term: term, Status: func() Status { return Status{} }, sizable: true,
			Hotkeys: []Hotkey{{Key: KeyF9, Hint: Hint{"F9", "Lock"}}, {Key: KeyF10, Hint: Hint{"F10", "Power off"}}}}
		ui.Draw("Title", []string{"body"}, hints, 0)
		lines := term.lines()
		if len(lines) != size[1] {
			t.Errorf("%dx%d: drew %d rows", size[0], size[1], len(lines))
		}
		// The header bar spans the screen on purpose; no other row may reach
		// the last column, where the console would wrap it.
		for _, l := range lines[1:] {
			if n := len([]rune(l)); n >= size[0] {
				t.Errorf("%dx%d: a line is %d wide: %q", size[0], size[1], n, l)
			}
		}
		last := lines[len(lines)-1]
		if size[0] >= 80 && !strings.Contains(last, "F10  Power off") {
			t.Errorf("%dx%d: bottom row is %q", size[0], size[1], last)
		}
		if size[0] == 120 && !strings.Contains(last, "Esc  Cancel") {
			t.Errorf("a wide screen did not fit the legend on one row: %q", last)
		}
	}
}

// plainTerm hides SetFont.
type plainTerm struct{ t *fontTerm }

func (p plainTerm) Size() (int, int)      { return 80, 25 }
func (p plainTerm) Write(string)          {}
func (p plainTerm) ReadKey() (Key, error) { return Key{Name: KeyF2}, nil }
func (p plainTerm) Close()                {}

// keysTerm types the given keys, in order.
type keysTerm struct{ keys []KeyName }

func (k *keysTerm) Size() (int, int) { return 80, 24 }
func (k *keysTerm) Write(string)     {}
func (k *keysTerm) Close()           {}
func (k *keysTerm) ReadKey() (Key, error) {
	n := k.keys[0]
	k.keys = k.keys[1:]
	return Key{Name: n}, nil
}

func TestArrowsContinueAndGoBack(t *testing.T) {
	ui := func(keys ...KeyName) *UI {
		return &UI{Term: &keysTerm{keys}, Status: func() Status { return Status{} }}
	}
	if k := ui(KeyRight).Pager("T", []string{"x"}, PagerOpts{}); k != KeyEnter {
		t.Errorf("Right ended the pager with %v, want Enter", k)
	}
	if k := ui(KeyLeft).Pager("T", []string{"x"}, PagerOpts{}); k != KeyEscape {
		t.Errorf("Left ended the pager with %v, want Esc", k)
	}
	// Where Enter must be pressed, Right does nothing.
	if k := ui(KeyRight, KeyEscape).Pager("T", []string{"x"}, PagerOpts{EnterOnly: true}); k != KeyEscape {
		t.Errorf("Right ended an Enter-only pager with %v", k)
	}
	// A pager that lists the arrows itself gets them unchanged.
	if k := ui(KeyLeft).Pager("T", []string{"x"}, PagerOpts{Keys: []KeyName{KeyEnter, KeyLeft, KeyEscape}}); k != KeyLeft {
		t.Errorf("Left was not passed through: %v", k)
	}
	items := []MenuItem[int]{{Label: "a", Value: 1}, {Label: "b", Value: 2}}
	if v, ok := Menu(ui(KeyDown, KeyRight), "T", items, MenuOpts{}); !ok || v != 2 {
		t.Errorf("Right in a menu gave %v, %v", v, ok)
	}
	if _, ok := Menu(ui(KeyLeft), "T", items, MenuOpts{}); ok {
		t.Error("Left in a menu did not go back")
	}
	// A choice that changes something takes Enter; Right does nothing.
	if v, ok := Menu(ui(KeyDown, KeyRight, KeyUp, KeyEnter), "T", items, MenuOpts{EnterOnly: true}); !ok || v != 1 {
		t.Errorf("Right chose in an Enter-only menu: %v, %v", v, ok)
	}
	acting := []MenuItem[int]{{Label: "a", Value: 1}, {Label: "b", Value: 2, EnterOnly: true}}
	if v, ok := Menu(ui(KeyDown, KeyRight, KeyUp, KeyRight), "T", acting, MenuOpts{}); !ok || v != 1 {
		t.Errorf("Right chose an Enter-only item: %v, %v", v, ok)
	}
	if ui(KeyRight, KeyEnter).Confirm("T", nil, "Yes", "No") {
		t.Error("Confirm agreed")
	}
	if ui(KeyDown, KeyRight, KeyLeft).Confirm("T", nil, "Yes", "No") {
		t.Error("Right answered a Confirm")
	}
	// A notice goes back on Left; a step and a final screen do not.
	u := ui(KeyLeft)
	u.Message("T", []string{"x"}, "")
	u = ui(KeyLeft, KeyEscape, KeyRight)
	u.Step("T", []string{"x"}, "")
	if left := len(u.Term.(*keysTerm).keys); left != 0 {
		t.Errorf("Step left %d keys unread", left)
	}
	u = ui(KeyLeft, KeyEscape, KeyRight, KeyEnter)
	u.Final("T", []string{"x"}, "Power off")
	if left := len(u.Term.(*keysTerm).keys); left != 0 {
		t.Errorf("Final left %d keys unread", left)
	}
}

// legendTerm presses keys in turn and keeps every frame drawn.
type legendTerm struct {
	keys   []KeyName
	frames []string
}

func (l *legendTerm) Size() (int, int) { return 100, 30 }
func (l *legendTerm) Write(s string)   { l.frames = append(l.frames, Plain(s)) }
func (l *legendTerm) Close()           {}
func (l *legendTerm) ReadKey() (Key, error) {
	n := l.keys[0]
	l.keys = l.keys[1:]
	return Key{Name: n}, nil
}

func TestLegendNamesTheArrows(t *testing.T) {
	ui := func(keys ...KeyName) (*UI, *legendTerm) {
		term := &legendTerm{keys: keys}
		return &UI{Term: term, Status: func() Status { return Status{} }}, term
	}
	check := func(name, frame string, want, notWant []string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(frame, w) {
				t.Errorf("%s: legend lacks %q", name, w)
			}
		}
		for _, w := range notWant {
			if strings.Contains(frame, w) {
				t.Errorf("%s: legend has %q", name, w)
			}
		}
	}
	items := []MenuItem[int]{{Label: "a", Value: 1}, {Label: "b", Value: 2, EnterOnly: true}}
	u, term := ui(KeyDown, KeyEnter)
	Menu(u, "T", items, MenuOpts{})
	check("menu", term.frames[0], []string{" Right/Enter  Open", " Left/Esc  Back"}, nil)
	check("Enter-only item", term.frames[1], []string{" Enter  Choose"}, []string{"Right/"})

	u, term = ui(KeyEnter)
	u.Confirm("T", nil, "Yes", "No")
	check("confirm", term.frames[0], []string{" Enter  Choose", " Left/Esc  Cancel"}, []string{"Right/"})

	u, term = ui(KeyEnter)
	u.Message("T", []string{"x"}, "")
	check("message", term.frames[0], []string{" Right/Enter  Continue", " Left/Esc  Back"}, nil)

	u, term = ui(KeyEnter)
	u.Step("T", []string{"x"}, "")
	check("step", term.frames[0], []string{" Right/Enter  Continue"}, []string{"Esc"})

	u, term = ui(KeyEnter)
	u.Final("T", []string{"x"}, "Power off")
	check("final", term.frames[0], []string{" Enter  Power off"}, []string{"Right/", "Esc"})
}
