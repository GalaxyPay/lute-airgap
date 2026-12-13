package tui

import (
	"strings"
	"testing"
	"time"
)

// waitTerm is an IdleTerminal whose reads each give up or return Enter, in
// order, and which keeps every frame drawn.
type waitTerm struct {
	sizedTerm
	giveUp []bool
	waits  []time.Duration
	frames []string
}

func (w *waitTerm) Write(text string) {
	w.sizedTerm.Write(text)
	w.frames = append(w.frames, strings.Join(w.lines(), "\n"))
}
func (w *waitTerm) ReadKey() (Key, error) { return w.ReadKeyWithin(0) }
func (w *waitTerm) ReadKeyWithin(d time.Duration) (Key, error) {
	w.waits = append(w.waits, d)
	g := w.giveUp[0]
	w.giveUp = w.giveUp[1:]
	if g {
		return Key{}, ErrIdle
	}
	return Key{Name: KeyEnter}, nil
}

func newWaitUI(giveUp ...bool) (*UI, *waitTerm) {
	term := &waitTerm{sizedTerm: sizedTerm{cols: 80, rows: 24}, giveUp: giveUp}
	return &UI{Term: term, Status: func() Status { return Status{} }, Idle: time.Hour}, term
}

func TestToastExpiresWithoutAKey(t *testing.T) {
	ui, term := newWaitUI(true, false)
	ui.Toast("3 transactions signed.", Green)
	ui.Draw("Main menu", []string{"Sign"}, nil, 0)
	if !strings.Contains(term.frames[0], "3 transactions signed.") {
		t.Fatalf("toast not drawn:\n%s", term.frames[0])
	}
	if k := ui.Key(); k.Name != KeyEnter {
		t.Fatalf("got %v, want the Enter after the toast went", k)
	}
	// The first wait was for the toast, then the screen was redrawn without
	// it, and the rest of the idle time was waited out.
	if len(term.waits) != 2 || term.waits[0] > ToastFor || term.waits[1] <= ToastFor || term.waits[1] > time.Hour {
		t.Fatalf("waits %v", term.waits)
	}
	if len(term.frames) != 2 || strings.Contains(term.frames[1], "signed") || !strings.Contains(term.frames[1], "Sign") {
		t.Fatalf("frames after expiry: %q", term.frames)
	}
}

func TestToastLastingWaitsLonger(t *testing.T) {
	ui, term := newWaitUI(true, false)
	const d = 20 * time.Second
	ui.ToastLasting("Signed.", Green, d)
	ui.Draw("Main menu", nil, nil, 0)
	ui.Key()
	if w := term.waits[0]; w <= ToastFor || w > d {
		t.Fatalf("waited %v for the toast, want up to %v", w, d)
	}
}

func TestToastPlainPartIsNotPainted(t *testing.T) {
	ui, term := newWaitUI()
	name := "lute-abc123.signed.json"
	ui.ToastLasting("1 transaction signed. Saved as "+name+". Unplug the stick.", Green, ToastFor, name)
	ui.Draw("Main menu", nil, nil, 0)
	raw := term.frame
	i := strings.Index(raw, name)
	if i < 0 {
		t.Fatalf("name not drawn:\n%q", raw)
	}
	// The green ends just before the name and starts again after it.
	if !strings.HasSuffix(raw[:i], esc+"0m") || !strings.HasPrefix(raw[i+len(name):], esc+"1;32m.") {
		t.Errorf("name is not set apart from the green: %q", raw[max(0, i-20):min(len(raw), i+len(name)+20)])
	}
	if !strings.Contains(raw, Green("1 transaction signed. Saved as ")) {
		t.Errorf("the rest is not green:\n%q", raw)
	}
}

func TestToastGoesOnAKey(t *testing.T) {
	ui, term := newWaitUI(false)
	ui.Toast("Done.", nil)
	ui.Draw("Main menu", nil, nil, 0)
	ui.Key()
	ui.Draw("Main menu", nil, nil, 0)
	if strings.Contains(term.frames[1], "Done.") {
		t.Fatal("the toast outlived a key press")
	}
}

func TestToastDoesNotDelayTheLock(t *testing.T) {
	ui, _ := newWaitUI(true)
	ui.Idle = ToastFor / 2
	ui.Toast("Done.", nil)
	defer func() {
		if _, ok := recover().(Idle); !ok {
			t.Fatal("the idle lock did not fire")
		}
	}()
	ui.Key()
}

func TestToastIsABoxInTheMiddle(t *testing.T) {
	ui, term := newWaitUI()
	body := make([]string, ui.BodyRows())
	for i := range body {
		body[i] = "line"
	}
	ui.Toast("Account not created. Those words will never control an account: destroy any copy of them.", nil)
	ui.Draw("Full", body, []Hint{{"Enter", "Continue"}}, 0)
	lines := term.lines()
	var box []int
	for i, l := range lines {
		if strings.Contains(l, "+--") || strings.Contains(l, "|") {
			box = append(box, i)
		}
	}
	// Two borders, two blank rows and two rows of text, in the middle of
	// the body, with the header and legend untouched.
	if len(box) != 6 {
		t.Fatalf("box rows %v:\n%s", box, strings.Join(lines, "\n"))
	}
	top, bottom := box[0], box[len(box)-1]
	if above, below := top-4, 4+ui.BodyRows()-1-bottom; above-below > 1 || below-above > 1 {
		t.Errorf("box not centered: %d rows above, %d below", above, below)
	}
	if !strings.Contains(lines[len(lines)-1], "Continue") {
		t.Errorf("legend covered: %q", lines[len(lines)-1])
	}
	for _, i := range box {
		l := lines[i]
		lead := len(l) - len(strings.TrimLeft(l, " "))
		trail := 80 - len(l)
		if len(l) >= 80 || lead-trail > 2 || trail-lead > 2 {
			t.Errorf("box row %q is not centered clear of the last column", l)
		}
	}
	if !strings.Contains(strings.Join(lines, " "), "Account not created.") {
		t.Error("toast text missing")
	}

	// Too long for the screen, the text is cut, and the box still closes.
	ui, term = newWaitUI()
	ui.Toast(strings.Repeat("word ", 400), nil)
	ui.Draw("Full", nil, nil, 0)
	lines = term.lines()
	shown := strings.Join(lines, "\n")
	if !strings.Contains(shown, "...") || strings.Count(shown, "+--") != 2 {
		t.Fatalf("long toast:\n%s", shown)
	}
}
