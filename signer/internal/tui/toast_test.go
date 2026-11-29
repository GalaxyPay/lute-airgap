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

func TestToastNeverCoversTheScreen(t *testing.T) {
	ui, term := newWaitUI()
	body := make([]string, ui.BodyRows())
	for i := range body {
		body[i] = "line"
	}
	ui.Toast(strings.Repeat("word ", 40), Green)
	ui.Draw("Full", body, []Hint{{"Enter", "Continue"}}, 0)
	lines := term.lines()
	if n := strings.Count(strings.Join(lines, "\n"), "line"); n != len(body) {
		t.Fatalf("%d of %d body lines left:\n%s", n, len(body), strings.Join(lines, "\n"))
	}
	// Only the one blank row above the legend was free: the toast is cut
	// to it, and stays clear of the last column.
	toast := lines[len(lines)-2]
	if !strings.HasSuffix(strings.TrimSpace(toast), "...") || len([]rune(toast)) >= 80 {
		t.Fatalf("toast row %q", toast)
	}
}
