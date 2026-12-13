// Package tui is the full-screen, keyboard-driven interface.
//
// terminal.go is the only file that touches the real terminal. Everything
// above it works against the Terminal interface, which the tests drive with
// scripted keys.
package tui

import (
	"errors"
	"os"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// KeyName identifies a key press.
type KeyName int

const (
	KeyChar KeyName = iota
	KeyEnter
	KeyEscape
	KeyBackspace
	KeyDelete
	KeyTab
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyPageUp
	KeyPageDown
	KeyHome
	KeyEnd
	KeyCtrlC
	// KeyF2 changes the text size. UI.Key acts on it before any screen
	// sees it, so it works everywhere.
	KeyF2
	// KeyF9 and KeyF10 are free for UI.Hotkeys.
	KeyF9
	KeyF10
	KeyUnknown
)

// Key is one key press.
type Key struct {
	Name KeyName
	// Ch is the character, for KeyChar.
	Ch rune
	// Time is a monotonic clock reading in nanoseconds, taken when the key
	// arrived. It feeds the entropy pool.
	Time int64
}

// Terminal is a screen and a keyboard.
type Terminal interface {
	Size() (cols, rows int)
	Write(text string)
	// ReadKey blocks for the next key. It returns an error when the
	// terminal is gone.
	ReadKey() (Key, error)
	Close()
}

var csi = map[string]KeyName{
	"A": KeyUp, "B": KeyDown, "C": KeyRight, "D": KeyLeft,
	"H": KeyHome, "F": KeyEnd,
	"1~": KeyHome, "3~": KeyDelete, "4~": KeyEnd,
	"5~": KeyPageUp, "6~": KeyPageDown, "7~": KeyHome, "8~": KeyEnd,
	// F2 as sent by the Linux console, by xterm, and by older terminals.
	"[B": KeyF2, "Q": KeyF2, "12~": KeyF2,
	// F9 and F10 are the same on all of them.
	"20~": KeyF9, "21~": KeyF10,
}

// ErrIdle is returned by ReadKeyWithin when no key came in time.
var ErrIdle = errors.New("no key pressed in time")

// IdleTerminal can give up waiting for a key, which the UI needs to lock
// itself when the device is left alone.
type IdleTerminal interface {
	// ReadKeyWithin is ReadKey, but returns ErrIdle after d with no key.
	ReadKeyWithin(d time.Duration) (Key, error)
}

// Discarder is a terminal that can throw away keys typed ahead. A screen
// that decides something must be answered by keys pressed after it was
// shown, not by keys that were waiting: someone pressing Enter twice, or a
// device typing a whole answer before the question appears.
type Discarder interface {
	// Discard throws away every key typed so far, and any that arrive
	// within settle from now.
	Discard(settle time.Duration)
}

// FontTerminal is a terminal whose text size can be changed. The Linux
// console is one; a serial line or a terminal window is not.
type FontTerminal interface {
	// SetFont switches to a font built into the kernel, by name.
	SetFont(name string) error
}

// ParseKeys splits one chunk of raw input into keys; a paste gives several.
func ParseKeys(data []byte, at int64) []Key {
	var keys []Key
	push := func(name KeyName, ch rune) { keys = append(keys, Key{Name: name, Ch: ch, Time: at}) }
	for i := 0; i < len(data); {
		c := data[i]
		switch {
		case c == 0x1b && i+1 < len(data) && (data[i+1] == '[' || data[i+1] == 'O'):
			// Parameter bytes, then one final byte.
			j := i + 2
			// The Linux console sends F1-F5 as ESC [ [ A..E.
			if j < len(data) && data[j] == '[' {
				j++
			}
			for j < len(data) && ((data[j] >= '0' && data[j] <= '9') || data[j] == ';' || data[j] == '?') {
				j++
			}
			if j >= len(data) {
				push(KeyUnknown, 0)
				i = len(data)
				continue
			}
			if name, ok := csi[string(data[i+2:j+1])]; ok {
				push(name, 0)
			} else {
				push(KeyUnknown, 0)
			}
			i = j + 1
		case c == 0x1b:
			push(KeyEscape, 0)
			i++
		case c == '\r' || c == '\n':
			push(KeyEnter, 0)
			i++
		case c == 0x7f || c == '\b':
			push(KeyBackspace, 0)
			i++
		case c == '\t':
			push(KeyTab, 0)
			i++
		case c == 0x03:
			push(KeyCtrlC, 0)
			i++
		case c >= 0x20:
			r, size := utf8.DecodeRune(data[i:])
			if r == utf8.RuneError {
				push(KeyUnknown, 0)
			} else {
				push(KeyChar, r)
			}
			i += size
		default:
			push(KeyUnknown, 0)
			i++
		}
	}
	return keys
}

// Console is the real terminal: standard input in raw mode, standard output.
type Console struct {
	in, out *os.File
	state   *term.State
	keys    chan Key
	start   time.Time
	// vt is true on a Linux virtual console, which takes palette changes.
	vt bool
	// arrived, if set, is called as input comes in, before its keys are
	// passed on: the platform looks then at which keyboards are attached.
	arrived func()
	// discardBefore is a Key.Time: keys that arrived earlier are dropped.
	discardBefore atomic.Int64
}

// brandPalette makes the console's plain magenta (palette entry 5) a muted
// Lute purple for the banner; the standard one is too loud. The sequence is
// the Linux console's own, so it is only sent there. ESC ] R in Close puts
// the default palette back.
const brandPalette = "\x1b]P57e4a94"

// isVirtualConsole asks for the keyboard type, which only a Linux virtual
// console can answer.
func isVirtualConsole(f *os.File) bool {
	const kdGKBType = 0x4B33
	var kind byte
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), kdGKBType, uintptr(unsafe.Pointer(&kind)))
	return errno == 0
}

// OpenConsole puts the terminal in raw mode. Close restores it. arrived,
// which may be nil, is called each time input comes in, before its keys
// can be read.
func OpenConsole(arrived func()) (*Console, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, errors.New("The signer needs an interactive terminal")
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	c := &Console{in: os.Stdin, out: os.Stdout, state: state, keys: make(chan Key, 256), start: time.Now(), arrived: arrived}
	c.vt = isVirtualConsole(c.out)
	// Alternate screen where there is one, no cursor, and no wrapping at the
	// right edge: a line too long for the screen is cut there by the
	// terminal, where wrapping would scroll the top of the screen away. The
	// UI cuts its lines to fit as well; this holds if it ever counts wrong.
	c.Write("\x1b[?1049h\x1b[?25l\x1b[?7l")
	if c.vt {
		c.Write(brandPalette)
	}
	go c.read()
	return c, nil
}

func (c *Console) read() {
	buf := make([]byte, 256)
	for {
		n, err := c.in.Read(buf)
		if n > 0 {
			at := int64(time.Since(c.start))
			if c.arrived != nil {
				c.arrived()
			}
			for _, k := range ParseKeys(buf[:n], at) {
				select {
				case c.keys <- k:
				default: // a full buffer means nobody is reading; drop
				}
			}
		}
		if err != nil {
			close(c.keys)
			return
		}
	}
}

func (c *Console) Size() (int, int) {
	cols, rows, err := term.GetSize(int(c.out.Fd()))
	// A serial line reports no size.
	if err != nil || cols <= 0 || rows <= 0 {
		return 80, 25
	}
	return cols, rows
}

// consoleFontOp mirrors struct console_font_op in <linux/kd.h>.
type consoleFontOp struct {
	op, flags, width, height, charcount uint32
	data                                *byte
}

const (
	kdFontOp           = 0x4B72
	kdFontOpSetDefault = 2
)

// SetFont asks the kernel console for one of its built-in fonts. It fails
// anywhere but on a Linux virtual console, which is how the UI learns that
// text size cannot be changed.
func (c *Console) SetFont(name string) error {
	raw := append([]byte(name), 0)
	op := consoleFontOp{op: kdFontOpSetDefault, data: &raw[0]}
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, c.out.Fd(), kdFontOp, uintptr(unsafe.Pointer(&op)))
	if errno != 0 {
		return errno
	}
	return nil
}

func (c *Console) Write(text string) { c.out.WriteString(text) }

func (c *Console) ReadKey() (Key, error) {
	for {
		k, ok := <-c.keys
		if !ok {
			return Key{}, errors.New("terminal closed")
		}
		if k.Time >= c.discardBefore.Load() {
			return k, nil
		}
	}
}

func (c *Console) ReadKeyWithin(d time.Duration) (Key, error) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case k, ok := <-c.keys:
			if !ok {
				return Key{}, errors.New("terminal closed")
			}
			if k.Time >= c.discardBefore.Load() {
				return k, nil
			}
		case <-timer.C:
			return Key{}, ErrIdle
		}
	}
}

// Discard drops the keys waiting, those the kernel holds that the reader
// has not taken yet, and those still to arrive within settle. Keys are
// dropped by arrival time, so one the reader is passing on at this moment
// is dropped too.
func (c *Console) Discard(settle time.Duration) {
	c.discardBefore.Store(int64(time.Since(c.start) + settle))
	if c.in != nil {
		_ = unix.IoctlSetInt(int(c.in.Fd()), unix.TCFLSH, unix.TCIFLUSH)
	}
	for {
		select {
		case _, ok := <-c.keys:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func (c *Console) Close() {
	if c.vt {
		c.Write("\x1b]R")
	}
	c.Write("\x1b[0m\x1b[2J\x1b[H\x1b[?7h\x1b[?25h\x1b[?1049l")
	term.Restore(int(c.in.Fd()), c.state)
}
