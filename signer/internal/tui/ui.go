package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// Full-screen widgets. Every screen is redrawn whole from a list of lines,
// which is plenty fast on a console and leaves no stale text behind.

const esc = "\x1b["

func sgr(code string) func(string) string {
	return func(s string) string { return esc + code + "m" + s + esc + "0m" }
}

// Styles. Apply them to whole lines after wrapping.
var (
	Bold    = sgr("1")
	Dim     = sgr("2")
	Reverse = sgr("7")
	Red     = sgr("1;31")
	Yellow  = sgr("1;33")
	Green   = sgr("1;32")
	Cyan    = sgr("36")
	// Magenta is plain, not bold: bold would pick the bright entry, which
	// Console does not recolor.
	Magenta = sgr("35")
)

var (
	ansiRE     = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	leadingSGR = regexp.MustCompile(`^\x1b\[[0-9;]*m`)
)

// Plain strips styling.
func Plain(s string) string { return ansiRE.ReplaceAllString(s, "") }

// Cells is how many screen columns unstyled text takes on the stick's
// console. Text is measured this way, not by counting runes, wherever it is
// wrapped, cut or padded, so that a line from a request cannot run past the
// edge of the screen and push the lines below it, or the prompt, off the
// bottom.
//
// The measure is the Linux console's own (drivers/tty/vt in the kernel the
// image ships), not Unicode's: the console has no combining, so a combining
// mark is drawn in a cell of its own, as a replacement glyph, like any
// other character its font lacks. Where another terminal would draw less
// (a development terminal joins marks to their letter), the count is too
// high, which only makes a line shorter than it had to be. It must never be
// too low.
func Cells(s string) int {
	n := 0
	for _, r := range s {
		n += runeCells(r)
	}
	return n
}

// consoleWide are the ranges the Linux console gives two cells
// (is_double_width in vt.c). Unassigned code points and combining marks
// inside them count too, as they do there.
var consoleWide = [...][2]rune{
	{0x1100, 0x115F}, {0x2329, 0x232A}, {0x2E80, 0x303E},
	{0x3040, 0xA4CF}, {0xAC00, 0xD7A3}, {0xF900, 0xFAFF},
	{0xFE10, 0xFE19}, {0xFE30, 0xFE6F}, {0xFF00, 0xFF60},
	{0xFFE0, 0xFFE6}, {0x20000, 0x2FFFD}, {0x30000, 0x3FFFD},
}

func runeCells(r rune) int {
	// The only characters the console draws nothing for (conv_uni_to_pc in
	// consolemap.c).
	if r == 0xfeff || (r >= 0x200b && r <= 0x200f) {
		return 0
	}
	for _, w := range consoleWide {
		if r >= w[0] && r <= w[1] {
			return 2
		}
	}
	// Wide by Unicode's tables but not the console's (emoji, say): two, so
	// that the count is not too low on a terminal that follows Unicode.
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// Cut shortens unstyled text to at most n cells, ending it with "..." when
// anything was left out.
func Cut(s string, n int) string {
	if Cells(s) <= n {
		return s
	}
	if n <= 3 {
		return strings.Repeat(".", max(n, 0))
	}
	head, _ := cutCells(s, n-3)
	if Cells(head) > n-3 {
		head = ""
	}
	return head + "..."
}

// tailCells is the end of s that fits in n cells.
func tailCells(s string, n int) string {
	used := 0
	for i := len(s); i > 0; {
		r, size := utf8.DecodeLastRuneInString(s[:i])
		if used += runeCells(r); used > n {
			return s[i:]
		}
		i -= size
	}
	return s
}

// clip cuts a styled line to cols cells, keeping its SGR sequences, so that
// no line drawn can reach past the right edge, whatever built it. Lines are
// made to fit before they get here; this is the backstop.
func clip(line string, cols int) string {
	used := 0
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			if m := leadingSGR.FindStringIndex(line[i:]); m != nil {
				i += m[1]
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		if used += runeCells(r); used > cols {
			return line[:i] + esc + "0m"
		}
		i += size
	}
	return line
}

// cutCells splits s after at most n cells, and after at least one rune, so
// a caller that loops on it always makes progress.
func cutCells(s string, n int) (string, string) {
	used := 0
	for i, r := range s {
		w := runeCells(r)
		if used+w > n && i > 0 {
			return s[:i], s[i:]
		}
		used += w
	}
	return s, ""
}

// Wrap word-wraps unstyled text to cols. Text is unstyled by definition
// here, so any control character but a newline, ESC included, becomes "?":
// an error message can carry a file's name or bytes.
func Wrap(text string, cols int, indent string) []string {
	text = strings.Map(func(r rune) rune {
		if r != '\n' && isControl(r) {
			return '?'
		}
		return r
	}, text)
	var out []string
	room := cols - len(indent)
	if room < 8 {
		room = 8
	}
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Split(para, " ") {
			w := word
			// A token longer than the line (a hash, a key, a run of text
			// with no spaces) is cut to fit.
			for Cells(w) > room {
				if line != "" {
					out = append(out, line)
					line = ""
				}
				var head string
				head, w = cutCells(w, room)
				out = append(out, indent+head)
			}
			candidate := indent + w
			if line != "" {
				candidate = line + " " + w
			}
			if Cells(candidate) > cols && line != "" {
				out = append(out, line)
				line = indent + w
			} else {
				line = candidate
			}
		}
		out = append(out, line)
	}
	return out
}

// AddressLines shows an address unbroken, exactly as Lute shows it, so the
// two can be compared character for character. Only a screen too narrow for
// it gets it split in half.
func AddressLines(addr string, cols int) []string {
	if len(addr) <= cols {
		return []string{addr}
	}
	half := (len(addr) + 1) / 2
	return []string{addr[:half], addr[half:]}
}

// MenuItem is one choice in a menu.
type MenuItem[T any] struct {
	Label string
	Value T
	Hint  string
	// EnterOnly stops Right choosing this item, for one that does
	// something rather than open another screen.
	EnterOnly bool
}

// Status is shown at the top right of every screen.
type Status struct {
	Text string
	OK   bool
}

// Closed is the panic value used to unwind every screen when the terminal
// goes away. The app recovers it at the top.
type Closed struct{ Err error }

// Idle is the panic value used to unwind every screen when no key has been
// pressed for UI.Idle. The app recovers it and locks.
type Idle struct{}

// UI draws screens on a terminal.
type UI struct {
	Term Terminal
	// Status supplies the header's right-hand text.
	Status func() Status
	// OnKey sees every key any screen reads, in order.
	OnKey func(Key)
	// OnTextSize is told when the user picks a text size, to remember it.
	OnTextSize func(name string)
	// Idle, when not zero, is how long Key waits for a key before giving
	// up with an Idle panic. It needs a terminal that is an IdleTerminal.
	Idle time.Duration
	// Hotkeys work on every screen that reads a key, and are listed in the
	// key legend.
	Hotkeys []Hotkey

	// size indexes TextSizes; sizable is false where the terminal cannot
	// change its font.
	size    int
	sizable bool
	// inHotkey is true while a hotkey runs; the others are off meanwhile,
	// so a hotkey's own screens cannot start another.
	inHotkey bool
	// toast is the note on screen, if any.
	toast *toast
	// redraw draws the last screen again, to take a toast off it.
	redraw func()
}

// toast is a short note drawn in a box over the middle of the screen.
type toast struct {
	text  string
	paint func(string) string
	until time.Time
	// plain are parts of text drawn without paint, so they stand out.
	plain []string
}

// ToastFor is how long a toast stays on screen.
const ToastFor = 5 * time.Second

// Toast shows a note on the screens that follow, until ToastFor has passed
// or a key is pressed. It is for news that asks nothing of the user, such as
// a task done; anything they must read or act on belongs in a Message. paint
// may be nil, for bold. It is drawn as a box in the middle of the screen,
// over what is there, so it is not missed; it is short-lived, and the key
// that takes it off still works on the screen below. On a terminal that is
// not an IdleTerminal it stays until the next key.
func (u *UI) Toast(text string, paint func(string) string) {
	u.ToastLasting(text, paint, ToastFor)
}

// ToastLasting is Toast for a note that stays for d instead, such as one
// with steps to follow. Any plain parts of text are drawn without paint,
// in the console's ordinary light gray, to set them apart: a file name,
// say. A part split across lines by wrapping is painted like the rest.
func (u *UI) ToastLasting(text string, paint func(string) string, d time.Duration, plain ...string) {
	u.toast = &toast{text, paint, time.Now().Add(d), plain}
}

// paintExcept paints line except for the parts of it in plain.
func paintExcept(line string, paint func(string) string, plain []string) string {
	if line == "" {
		return ""
	}
	for _, p := range plain {
		if i := strings.Index(line, p); p != "" && i >= 0 {
			return paintExcept(line[:i], paint, plain) + p + paintExcept(line[i+len(p):], paint, plain)
		}
	}
	return paint(line)
}

// clearToast takes the toast off the screen.
func (u *UI) clearToast() {
	u.toast = nil
	if u.redraw != nil {
		u.redraw()
	}
}

// toastLines lays the toast out as a box of at most room rows, centered in
// total columns and clear of the screen's last column: a border, a blank
// row, the text, a blank row, a border. The border is plain ASCII, which
// every console font has.
func (u *UI) toastLines(total, room int) []string {
	t := u.toast
	if t == nil || room < 5 || !time.Now().Before(t.until) {
		return nil
	}
	// The text is wrapped narrower than the screen, so the box reads as a
	// box and not a band.
	width := max(8, min(56, total-10))
	text := Wrap(t.text, width, "")
	if fit := room - 4; len(text) > fit {
		text = text[:fit]
		last, _ := cutCells(text[fit-1], width-3)
		text[fit-1] = last + "..."
	}
	block := 0
	for _, l := range text {
		block = max(block, Cells(l))
	}
	paint := t.paint
	if paint == nil {
		paint = Bold
	}
	indent := strings.Repeat(" ", max(0, (total-1-(block+6))/2))
	rule := indent + paint("+"+strings.Repeat("-", block+4)+"+")
	empty := indent + paint("|") + strings.Repeat(" ", block+4) + paint("|")
	out := []string{rule, empty}
	for _, l := range text {
		out = append(out, indent+paint("|")+"  "+paintExcept(l, paint, t.plain)+strings.Repeat(" ", block-Cells(l)+2)+paint("|"))
	}
	return append(out, empty, rule)
}

// Hint is one entry of the key legend: a key, and what it does here.
type Hint struct{ Key, Action string }

// Hotkey is a key that works on every screen. Run may panic to unwind the
// screens; when it returns, the screen that read the key carries on.
type Hotkey struct {
	Key  KeyName
	Hint Hint
	Run  func()
}

const product = "LUTE AIRGAP"

// TextSize is a console font the kernel has built in.
type TextSize struct {
	// Name is what the user sees and what is saved.
	Name string
	font string
}

// TextSizes are the choices, smallest first.
var TextSizes = []TextSize{
	{"Small", "VGA8x16"},
	{"Medium", "10x18"},
	{"Large", "TER16x32"},
}

// The smallest screen every flow is laid out for.
const minCols, minRows = 80, 24

// InitTextSize applies the saved size, or with none saved the largest that
// still leaves a usable screen. It does nothing on a terminal that cannot
// change its font.
func (u *UI) InitTextSize(saved string) {
	ft, ok := u.Term.(FontTerminal)
	if !ok {
		return
	}
	for i, s := range TextSizes {
		if s.Name == saved && ft.SetFont(s.font) == nil {
			u.size, u.sizable = i, true
			return
		}
	}
	for i := len(TextSizes) - 1; i >= 0; i-- {
		if ft.SetFont(TextSizes[i].font) != nil {
			continue
		}
		u.size, u.sizable = i, true
		if cols, rows := u.Term.Size(); cols >= minCols && rows >= minRows {
			return
		}
	}
}

// TextSizable says whether the text size can be changed here.
func (u *UI) TextSizable() bool { return u.sizable }

// TextSize is the index of the current size in TextSizes.
func (u *UI) TextSize() int { return u.size }

// SetTextSize switches to TextSizes[i] and reports the choice.
func (u *UI) SetTextSize(i int) {
	ft, ok := u.Term.(FontTerminal)
	if !ok || !u.sizable || i < 0 || i >= len(TextSizes) || ft.SetFont(TextSizes[i].font) != nil {
		return
	}
	u.size = i
	// The grid has changed under whatever was on screen.
	u.Term.Write(esc + "2J")
	if u.OnTextSize != nil {
		u.OnTextSize(TextSizes[i].Name)
	}
}

// Cols is the usable text width: the screen less its margins, capped so
// lines stay readable. It is never more than the screen has, however narrow
// (the largest text on a small display gives 40 columns); the floor is only
// what wrapping needs to make progress, for a terminal no one could use.
func (u *UI) Cols() int {
	cols, _ := u.Term.Size()
	if cols > 96 {
		cols = 96
	}
	return max(cols-4, 12)
}

// BodyRows is the number of rows between the header and the footer.
func (u *UI) BodyRows() int {
	_, rows := u.Term.Size()
	if rows-6 < 5 {
		return 5
	}
	return rows - 6
}

// Para wraps text to the screen and styles each line. paint may be nil.
func (u *UI) Para(text string, paint func(string) string) []string {
	lines := Wrap(text, u.Cols(), "")
	if paint != nil {
		for i := range lines {
			lines[i] = paint(lines[i])
		}
	}
	return lines
}

// settle is how long the keys are ignored once a screen that decides
// something appears: less than anyone takes to read it, longer than a
// double press.
const settle = 300 * time.Millisecond

// Discard throws away keys typed ahead, and those pressed in the moment
// after, so that the next screen is answered only by keys pressed while it
// was in view. Call it before drawing a screen whose answer signs.
func (u *UI) Discard() {
	if d, ok := u.Term.(Discarder); ok {
		d.Discard(settle)
	}
}

// Key waits for the next key. A toast on screen is taken off when it
// expires, without ending the wait, and when the key comes.
func (u *UI) Key() Key {
	var k Key
	var err error
	it, timed := u.Term.(IdleTerminal)
	idleLeft := u.Idle
	for {
		wait, forToast := idleLeft, false
		if !timed {
			wait = 0
		} else if t := u.toast; t != nil {
			left := time.Until(t.until)
			if left <= 0 {
				u.clearToast()
				continue
			}
			if wait == 0 || left < wait {
				wait, forToast = left, true
			}
		}
		start := time.Now()
		if wait > 0 {
			k, err = it.ReadKeyWithin(wait)
		} else {
			k, err = u.Term.ReadKey()
		}
		if forToast && errors.Is(err, ErrIdle) {
			if idleLeft > 0 {
				if idleLeft -= time.Since(start); idleLeft <= 0 {
					panic(Idle{})
				}
			}
			u.clearToast()
			continue
		}
		break
	}
	if errors.Is(err, ErrIdle) {
		panic(Idle{})
	}
	if err != nil {
		panic(Closed{err})
	}
	// Every screen redraws after a key, which takes the toast off.
	u.toast = nil
	if u.OnKey != nil {
		u.OnKey(k)
	}
	// Every screen redraws on a key it does not know, so changing the size
	// here works on all of them, the passphrase prompt included.
	if k.Name == KeyF2 && u.sizable {
		u.SetTextSize((u.size + 1) % len(TextSizes))
	}
	if !u.inHotkey {
		for _, h := range u.Hotkeys {
			if h.Key == k.Name {
				u.runHotkey(h)
				break
			}
		}
	}
	return k
}

func (u *UI) runHotkey(h Hotkey) {
	u.inHotkey = true
	defer func() { u.inHotkey = false }()
	// A lock or power-off screen is no place for news.
	u.toast = nil
	h.Run()
}

// globalHints are the legend entries for keys that work everywhere.
func (u *UI) globalHints() []Hint {
	var hints []Hint
	if u.sizable {
		hints = append(hints, Hint{"F2", "Text size"})
	}
	if !u.inHotkey {
		for _, h := range u.Hotkeys {
			hints = append(hints, h.Hint)
		}
	}
	return hints
}

func hintWidth(h Hint) int { return len(h.Key) + 3 + len(h.Action) }

// pack lays hints out on one line of width, leaving out any that do not fit.
func pack(hints []Hint, width int) (string, int) {
	line, used := "", 0
	for _, h := range hints {
		w := hintWidth(h)
		if used > 0 {
			w += 2
		}
		if used+w > width {
			continue
		}
		if used > 0 {
			line += "  "
		}
		line += Reverse(" "+h.Key+" ") + " " + h.Action
		used += w
	}
	return line, used
}

// legend is the key legend for the bottom of the screen: the screen's own
// keys on the left and the global ones on the right, or on two lines when
// both do not fit on one.
func (u *UI) legend(hints []Hint, total int) []string {
	width := total - 2
	globals := u.globalHints()
	left, lw := pack(hints, width)
	right, rw := pack(globals, width)
	if lw+2+rw <= width {
		return []string{" " + left + strings.Repeat(" ", width-lw-rw) + right}
	}
	return []string{" " + left, " " + strings.Repeat(" ", width-rw) + right}
}

// Draw shows a screen with a key legend at the bottom. A body longer than
// the screen is cut from scroll.
func (u *UI) Draw(title string, body []string, hints []Hint, scroll int) {
	total, _ := u.Term.Size()
	u.draw(title, body, u.legend(hints, total), scroll)
}

func (u *UI) draw(title string, body []string, legend []string, scroll int) {
	u.redraw = func() { u.draw(title, body, legend, scroll) }
	total, _ := u.Term.Size()
	st := u.Status()
	left := " " + product + " "
	right := " " + st.Text + " "
	gap := total - len(left) - len(right)
	if gap < 1 {
		gap = 1
	}
	paint := Red
	if st.OK {
		paint = Green
	}
	rows := u.BodyRows()
	end := scroll + rows
	if end > len(body) {
		end = len(body)
	}
	// Where a long body is, at the right of the title.
	heading := "  " + Bold(title)
	if len(body) > rows {
		more := fmt.Sprintf("lines %d-%d of %d", scroll+1, end, len(body))
		if pad := total - 3 - Cells(Plain(title)) - len(more) - 1; pad >= 2 {
			heading += strings.Repeat(" ", pad) + Dim(more)
		}
	}
	lines := []string{
		Reverse(left+strings.Repeat(" ", gap)) + paint(Reverse(right)),
		"",
		heading,
		"",
	}
	for _, l := range body[scroll:end] {
		lines = append(lines, "  "+l)
	}
	for i := end - scroll; i < rows; i++ {
		lines = append(lines, "")
	}
	// The legend sits on the bottom row, and takes the one above it too
	// when it needs two.
	if len(legend) < 2 {
		lines = append(lines, "")
	}
	// A toast is a box in the middle of the body, over whatever is there,
	// until it goes.
	if toast := u.toastLines(total, rows); toast != nil {
		copy(lines[4+(rows-len(toast))/2:], toast)
	}
	lines = append(lines, legend...)
	// Nothing drawn may wrap at the right edge or run past the bottom: a
	// line that did would scroll the top of the screen away, and with it
	// what the user is asked to check.
	if _, height := u.Term.Size(); len(lines) > height && height > 0 {
		lines = lines[:height]
	}
	for i := range lines {
		lines[i] = clip(Safe(lines[i]), total)
	}
	u.Term.Write(esc + "H" + strings.Join(lines, esc+"K\r\n") + esc + "K" + esc + "J")
}

// Safe keeps the UI's own styling (SGR sequences, ESC [ digits ; m) and
// turns every other control character into "?". Screens are drawn only
// through it, so no text that came from a file, a file name or an error
// message can move the cursor, change the palette or otherwise drive the
// console, whichever path brought it here.
func Safe(line string) string {
	var b strings.Builder
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			if m := leadingSGR.FindStringIndex(line[i:]); m != nil {
				b.WriteString(line[i : i+m[1]])
				i += m[1]
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		if isControl(r) {
			r = '?'
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

// isControl is true for C0, DEL and C1.
func isControl(r rune) bool { return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) }

// Busy shows a screen with no input, while something slow runs.
func (u *UI) Busy(title, text string) {
	// No key is read here, so the legend offers none.
	u.draw(title, u.Para(text, nil), []string{" " + Dim("Please wait...")}, 0)
	// Lets a slow terminal paint before a long computation starts.
	time.Sleep(30 * time.Millisecond)
}

// MenuOpts adjusts a menu.
type MenuOpts struct {
	Intro    []string
	Initial  int
	NoEscape bool
	// Esc says what Esc does, for the legend; default "Back".
	Esc string
	// EnterOnly stops Right choosing any item: for a menu whose choice
	// changes a setting or answers a question, rather than opening a screen.
	EnterOnly bool
}

// Menu returns the chosen value, or ok=false on Esc. Right chooses like
// Enter, unless the menu or the item is EnterOnly, and Left goes back like
// Esc.
func Menu[T any](u *UI, title string, items []MenuItem[T], opts MenuOpts) (value T, ok bool) {
	sel := opts.Initial
	if sel < 0 || sel >= len(items) {
		sel = 0
	}
	for {
		// The legend says whether Right works on the highlighted item, so
		// it shows where Enter is needed. Up/Down goes without saying in a
		// highlighted list, so it is left out to save room.
		hints := []Hint{{"Right/Enter", "Open"}}
		if opts.EnterOnly || items[sel].EnterOnly {
			hints[0] = Hint{"Enter", "Choose"}
		}
		if !opts.NoEscape {
			hints = append(hints, Hint{"Left/Esc", or(opts.Esc, "Back")})
		}
		body := append([]string{}, opts.Intro...)
		if len(opts.Intro) > 0 {
			body = append(body, "")
		}
		selLine := 0
		for i, item := range items {
			// A label is one line: a long one (a file's name) is cut.
			label := Cut(item.Label, u.Cols()-4)
			if i == sel {
				selLine = len(body)
				body = append(body, Reverse(">  "+label+" "))
			} else {
				body = append(body, "   "+label+" ")
			}
			if item.Hint != "" {
				for _, l := range Wrap(item.Hint, u.Cols()-5, "     ") {
					body = append(body, Dim(l))
				}
			}
		}
		rows := u.BodyRows()
		scroll := 0
		if selLine >= rows-2 {
			scroll = selLine - rows + 3
			if max := len(body) - rows; scroll > max {
				scroll = max
			}
			if scroll < 0 {
				scroll = 0
			}
		}
		u.Draw(title, body, hints, scroll)
		key := u.Key()
		switch key.Name {
		case KeyUp:
			sel = (sel + len(items) - 1) % len(items)
		case KeyDown, KeyTab:
			sel = (sel + 1) % len(items)
		case KeyHome:
			sel = 0
		case KeyEnd:
			sel = len(items) - 1
		case KeyEnter:
			return items[sel].Value, true
		case KeyRight:
			// Right navigates; it never makes a choice that changes something.
			if !opts.EnterOnly && !items[sel].EnterOnly {
				return items[sel].Value, true
			}
		case KeyEscape, KeyLeft:
			if !opts.NoEscape {
				return value, false
			}
		case KeyChar:
			if n := int(key.Ch - '1'); n >= 0 && n < 9 && n < len(items) {
				sel = n
			}
		}
	}
}

// InputOpts describes a text prompt.
type InputOpts struct {
	Label     string
	Intro     []string
	Mask      bool
	Initial   string
	MaxLength int
	// Validate returns a problem to show, or "".
	Validate func(string) string
	// Esc says what Esc does, for the legend; default "Back".
	Esc string
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// Input returns the typed text, or ok=false on Esc.
func (u *UI) Input(title string, opts InputOpts) (string, bool) {
	problem := ""
	limit := opts.MaxLength
	if limit == 0 {
		limit = 128
	}
	// Room for the longest value, so typing never moves it and leaves a copy
	// behind; wipe clears the whole array, backspaced runes included.
	value := append(make([]rune, 0, limit+len(opts.Initial)), []rune(opts.Initial)...)
	back := 0 // lines scrolled back from the end
	for {
		shown := string(value)
		if opts.Mask {
			shown = strings.Repeat("*", len(value))
		}
		body := append([]string{}, opts.Intro...)
		if len(body) > 0 {
			body = append(body, "")
		}
		// A value longer than the line shows its end, where the typing is.
		body = append(body, opts.Label+":", "> "+tailCells(shown, u.Cols()-3)+Reverse(" "), "")
		if problem != "" {
			body = append(body, u.Para(problem, Red)...)
		}
		// An intro longer than the screen scrolls, and starts scrolled to
		// its end, so the prompt (and a code to type, which ends the intro)
		// is always on screen; Up and Down show the rest of it.
		hints := []Hint{{"Enter", "Confirm"}, {"Esc", or(opts.Esc, "Back")}}
		maxScroll := max(0, len(body)-u.BodyRows())
		if maxScroll > 0 {
			hints = append(hints, Hint{"Up/Down", "Scroll"})
		}
		back = min(max(back, 0), maxScroll)
		u.Draw(title, body, hints, maxScroll-back)
		key := u.Key()
		switch key.Name {
		case KeyUp:
			back++
		case KeyDown:
			back--
		case KeyPageUp:
			back += u.BodyRows() - 1
		case KeyPageDown:
			back -= u.BodyRows() - 1
		default:
			// Typing brings the prompt back.
			back = 0
		}
		switch key.Name {
		case KeyChar:
			if len(value) < limit {
				value = append(value, key.Ch)
			}
		case KeyBackspace:
			if len(value) > 0 {
				value = value[:len(value)-1]
			}
		case KeyEscape:
			wipe(value)
			return "", false
		case KeyEnter:
			problem = ""
			if opts.Validate != nil {
				problem = opts.Validate(string(value))
			}
			if problem == "" {
				out := string(value)
				wipe(value)
				return out, true
			}
		}
	}
}

func wipe(r []rune) {
	r = r[:cap(r)]
	for i := range r {
		r[i] = 0
	}
}

// PagerOpts adjusts a pager.
type PagerOpts struct {
	// Hints label the keys that end the pager; default Enter to continue.
	Hints []Hint
	// Keys end the pager; default Enter and Esc.
	Keys []KeyName
	// MustReachEnd makes ending keys other than Esc page down until the
	// last line has been on screen.
	MustReachEnd bool
	// EnterOnly stops Right standing in for Enter, for an Enter that does
	// something that cannot be undone.
	EnterOnly bool
}

// Pager shows scrollable text and returns the key that ended it. Unless
// Keys lists them itself, Right does what Enter does and Left what Esc
// does, and the key returned is the one they stand in for.
func (u *UI) Pager(title string, body []string, opts PagerOpts) KeyName {
	keys := opts.Keys
	if keys == nil {
		keys = []KeyName{KeyEnter, KeyEscape}
	}
	endHints := opts.Hints
	if endHints == nil {
		endHints = []Hint{{"Enter", "Continue"}}
	}
	// The legend names the arrows wherever they stand in for Enter and Esc.
	// A pager that lists the arrows in Keys labels them itself.
	rightIsEnter := !opts.EnterOnly && !has(keys, KeyRight) && has(keys, KeyEnter)
	leftIsEsc := !has(keys, KeyLeft) && has(keys, KeyEscape)
	endHints = append([]Hint{}, endHints...)
	for i, h := range endHints {
		switch {
		case h.Key == "Enter" && rightIsEnter:
			endHints[i].Key = "Right/Enter"
		case h.Key == "Esc" && leftIsEsc:
			endHints[i].Key = "Left/Esc"
		}
	}
	scroll := 0
	for {
		rows := u.BodyRows()
		maxScroll := len(body) - rows
		if maxScroll < 0 {
			maxScroll = 0
		}
		if scroll > maxScroll {
			scroll = maxScroll
		}
		atEnd := scroll >= maxScroll
		hints := endHints
		if !atEnd {
			if opts.MustReachEnd {
				// Enter pages down here, so it is not yet what the hint says.
				hints = []Hint{{"Enter/PgDn", "Read on"}}
				for _, h := range endHints {
					if h.Key != "Enter" && h.Key != "Right/Enter" {
						hints = append(hints, h)
					}
				}
			} else {
				hints = append([]Hint{{"PgDn", "Read on"}}, endHints...)
			}
		}
		u.Draw(title, body, hints, scroll)
		key := u.Key()
		switch {
		case key.Name == KeyRight && rightIsEnter:
			key.Name = KeyEnter
		case key.Name == KeyLeft && leftIsEsc:
			key.Name = KeyEscape
		}
		page := rows - 1
		switch {
		case key.Name == KeyDown:
			scroll++
		case key.Name == KeyUp:
			scroll--
		case key.Name == KeyPageDown || (key.Name == KeyChar && key.Ch == ' '):
			scroll += page
		case key.Name == KeyPageUp:
			scroll -= page
		case key.Name == KeyHome:
			scroll = 0
		case key.Name == KeyEnd:
			scroll = maxScroll
		default:
			for _, k := range keys {
				if k != key.Name {
					continue
				}
				// Only the keys that move on page down; Esc and Left go back
				// from anywhere.
				if opts.MustReachEnd && !atEnd && (k == KeyEnter || k == KeyRight) {
					scroll += page
					break
				}
				return k
			}
		}
		if scroll < 0 {
			scroll = 0
		}
	}
}

func has(keys []KeyName, k KeyName) bool {
	for _, x := range keys {
		if x == k {
			return true
		}
	}
	return false
}

// Message shows a notice that returns to where the user came from. Enter
// (or Right) dismisses it, and so do Esc and Left, as going back is all it
// can do. enter says what Enter does, for the legend; "" is Continue.
func (u *UI) Message(title string, body []string, enter string) {
	u.Pager(title, body, PagerOpts{Hints: []Hint{{"Enter", or(enter, "Continue")}, {"Esc", "Back"}}, Keys: []KeyName{KeyEnter, KeyEscape}})
}

// Step shows one screen of a sequence that only goes forward, or the result
// of something done that cannot be gone back on: Enter (or Right) moves on,
// and Esc and Left do nothing, as there is nothing to go back to. enter says what Enter does, for the legend; "" is Continue.
func (u *UI) Step(title string, body []string, enter string) {
	u.Pager(title, body, PagerOpts{Hints: []Hint{{"Enter", or(enter, "Continue")}}, Keys: []KeyName{KeyEnter}})
}

// Final shows a screen whose Enter does something that cannot be undone,
// such as powering off: only Enter leaves it.
func (u *UI) Final(title string, body []string, enter string) {
	u.Pager(title, body, PagerOpts{Hints: []Hint{{"Enter", enter}}, Keys: []KeyName{KeyEnter}, EnterOnly: true})
}

// Error shows an error and returns to where the user came from.
func (u *UI) Error(title string, err error) {
	u.Message(title, u.Para(err.Error(), Red), "")
}

// Confirm asks a yes/no question. The safe answer is first, so a stray
// Enter never agrees to anything, and only Enter answers: Right is not an
// answer. Left and Esc cancel.
func (u *UI) Confirm(title string, intro []string, yes, no string) bool {
	if no == "" {
		no = "Cancel"
	}
	v, ok := Menu(u, title, []MenuItem[bool]{{Label: no, Value: false}, {Label: yes, Value: true}}, MenuOpts{Intro: intro, Esc: "Cancel", EnterOnly: true})
	return ok && v
}

// Offer is Confirm with the answer that goes on first, for a step that
// gives nothing away and is easily undone, such as saving an account whose
// phrase was just typed: there, after all that typing, Enter should carry
// on. Left and Esc still cancel.
func (u *UI) Offer(title string, intro []string, yes, no string) bool {
	if no == "" {
		no = "Cancel"
	}
	v, ok := Menu(u, title, []MenuItem[bool]{{Label: yes, Value: true}, {Label: no, Value: false}}, MenuOpts{Intro: intro, Esc: "Cancel", EnterOnly: true})
	return ok && v
}

// Words collects count words from wordlist, one at a time. A word is taken
// when what is typed matches exactly one entry and Space or Enter is
// pressed. It returns nil on Esc.
func (u *UI) Words(title string, count int, wordlist []string, intro []string) []string {
	var words []string
	current := ""
	note := ""
	for {
		var matches []string
		exact := false
		if current != "" {
			for _, w := range wordlist {
				if strings.HasPrefix(w, current) {
					matches = append(matches, w)
					exact = exact || w == current
				}
			}
		}
		body := append([]string{}, intro...)
		if len(body) > 0 {
			body = append(body, "")
		}
		body = append(body, u.WordGrid(words, count)...)
		body = append(body, "")
		hints := []Hint{{"Enter", "Continue"}, {"Backspace", "Correct"}, {"Esc", "Cancel"}}
		if len(words) < count {
			hints = []Hint{{"Space/Enter", "Accept word"}, {"Backspace", "Correct"}, {"Esc", "Cancel"}}
			hint := ""
			switch {
			case current != "" && len(matches) == 0:
				hint = Red("No such word in the list")
			case len(matches) > 0 && len(matches) <= 8:
				hint = Dim(strings.Join(matches, "  "))
			}
			body = append(body, fmt.Sprintf("Word %d of %d:", len(words)+1, count), "> "+current+Reverse(" "), hint)
		} else {
			body = append(body, Green("All words entered."))
		}
		if note != "" {
			body = append(body, Red(note))
		}
		u.Draw(title, body, hints, 0)
		key := u.Key()
		note = ""
		if key.Name == KeyEscape {
			return nil
		}
		if len(words) == count {
			switch key.Name {
			case KeyEnter:
				return words
			case KeyBackspace:
				current = words[len(words)-1]
				words = words[:len(words)-1]
			}
			continue
		}
		accept := key.Name == KeyEnter || key.Name == KeyTab || (key.Name == KeyChar && key.Ch == ' ')
		switch {
		case key.Name == KeyChar && unicode.IsLetter(key.Ch) && key.Ch < 0x80:
			if len(current) < 12 {
				current += string(unicode.ToLower(key.Ch))
			}
		case key.Name == KeyBackspace:
			if current != "" {
				current = current[:len(current)-1]
			} else if len(words) > 0 {
				current = words[len(words)-1]
				words = words[:len(words)-1]
			}
		case accept:
			pick := ""
			if exact {
				pick = current
			} else if len(matches) == 1 {
				pick = matches[0]
			}
			if pick != "" {
				words = append(words, pick)
				current = ""
			} else if current != "" {
				note = "Keep typing until one word matches"
			}
		}
	}
}

// WordGrid lays numbered words out in columns, with blanks for those not
// yet entered.
func (u *UI) WordGrid(words []string, count int) []string {
	// Each word takes 15 columns; a narrow screen gets fewer to a row, so
	// none is cut off.
	perRow := min(5, max(1, u.Cols()/15))
	var lines []string
	for i := 0; i < count; i += perRow {
		line := ""
		for j := i; j < count && j < i+perRow; j++ {
			word := "........"
			if j < len(words) {
				word = words[j]
			}
			line += fmt.Sprintf("%-15s", fmt.Sprintf("%2d. %s", j+1, word))
		}
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return lines
}
