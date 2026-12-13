package app

// Drives the real screens with a scripted keyboard, end to end: first run,
// a new Falcon account, the export to Lute, and signing round trips.

import (
	"archive/tar"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/platform"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/testutil"
	"github.com/GalaxyPay/lute-airgap/signer/internal/tui"
)

const (
	enter = "\r"
	esc   = "\x1b"
	down  = "\x1b[B"
	right = "\x1b[C"
	left  = "\x1b[D"
	home  = "\x1b[H"
	f2    = "\x1b[[B" // as the Linux console sends it
	f9    = "\x1b[20~"
	f10   = "\x1b[21~"
	// quit leaves from any screen.
	quit = f10
	pass = "correct horse battery"
	// idle is a step's answer meaning: press nothing until the device
	// gives up waiting.
	idle = "<idle>"
)

var fastKDF = keystore.KDF{Name: "argon2id", M: 1024, T: 1, P: 1}

// step answers one screen. when must be on screen for it to act.
type step struct {
	when   string
	keys   func(screen string) string
	repeat bool // keep answering while the screen matches, then move on
}

func typed(s string) func(string) string { return func(string) string { return s } }

// pick presses Down until the highlighted menu line contains label, then
// Enter.
func pick(label string) func(string) string {
	return func(screen string) string {
		for _, line := range strings.Split(screen, "\n") {
			if strings.HasPrefix(strings.TrimLeft(line, " "), ">  ") {
				if strings.Contains(line, label) {
					return enter
				}
				break
			}
		}
		return down
	}
}

var controlRE = regexp.MustCompile(`\x1b\[[HJK]|\r`)

// scripted is a terminal whose keyboard reacts to what is on screen.
type scripted struct {
	raw     string
	steps   []step
	at      int
	fired   bool
	pending []tui.Key
	clock   int64
	screens []string
	// fonts records every font asked for; cols and rows override the size.
	fonts      []string
	cols, rows int
	// waits records how long each read was allowed to wait; 0 is forever.
	waits []time.Duration
	// within is the limit of the read in progress.
	within time.Duration
	// discards counts the times keys typed ahead were thrown away.
	discards int
}

func (s *scripted) ReadKeyWithin(d time.Duration) (tui.Key, error) {
	s.within = d
	defer func() { s.within = 0 }()
	return s.ReadKey()
}

func (s *scripted) Size() (int, int) {
	if s.cols > 0 {
		return s.cols, s.rows
	}
	return 100, 60
}

func (s *scripted) SetFont(name string) error {
	s.fonts = append(s.fonts, name)
	return nil
}
func (s *scripted) Close() {}

func (s *scripted) Write(text string) {
	if strings.HasPrefix(text, "\x1b[H") {
		s.raw = ""
	}
	s.raw += text
}

func (s *scripted) screen() string { return controlRE.ReplaceAllString(tui.Plain(s.raw), "") }

func (s *scripted) ReadKey() (tui.Key, error) {
	for len(s.pending) == 0 {
		screen := s.screen()
		s.screens = append(s.screens, screen)
		if s.at >= len(s.steps) {
			return tui.Key{}, fmt.Errorf("script ended but the app wants a key at:\n%s", screen)
		}
		st := s.steps[s.at]
		switch {
		case strings.Contains(screen, st.when):
			s.waits = append(s.waits, s.within)
			answer := st.keys(screen)
			if answer == idle {
				s.at++
				s.fired = false
				if s.within == 0 {
					return tui.Key{}, fmt.Errorf("left idle at a screen that waits forever:\n%s", screen)
				}
				return tui.Key{}, tui.ErrIdle
			}
			// Uneven gaps, as real typing has.
			s.clock += 90_000_000 + int64(len(s.screens)*7919%100_000_000)
			s.pending = append(s.pending, tui.ParseKeys([]byte(answer), s.clock)...)
			s.fired = true
			if !st.repeat {
				s.at++
				s.fired = false
			}
		case st.repeat && s.fired:
			s.at++
			s.fired = false
		default:
			return tui.Key{}, fmt.Errorf("expected a screen with %q (step %d) but got:\n%s", st.when, s.at, screen)
		}
	}
	k := s.pending[0]
	s.pending = s.pending[1:]
	return k, nil
}

// Discard drops the keys of an answer not yet read, as the console drops
// keys typed ahead.
func (s *scripted) Discard(time.Duration) {
	s.discards++
	s.pending = nil
}

func (s *scripted) done() bool {
	return s.at >= len(s.steps) || (s.at == len(s.steps)-1 && s.fired)
}

func (s *scripted) shown() string { return strings.Join(s.screens, "\n") }

// testPlatform is a development platform that counts ejects and can claim
// that the keyboard is not to be trusted.
type testPlatform struct {
	*platform.Dev
	released int
	trusted  int
	suspect  string
	// late is a doubt that appears after the first look: a keyboard that
	// came and typed once the last screen was on view.
	late  string
	looks int
	// keysErr, when set, is what CheckKeys says: another stick with a key
	// partition appeared.
	keysErr error
}

func (p *testPlatform) CheckKeys() error { return p.keysErr }

func (p *testPlatform) ReleaseTransfer() { p.released++ }
func (p *testPlatform) TrustKeyboards()  { p.trusted++ }
func (p *testPlatform) KeyboardSuspect() string {
	p.looks++
	if p.suspect == "" && p.looks > 1 {
		return p.late
	}
	return p.suspect
}

func run(t *testing.T, root string, steps []step) (*scripted, *testPlatform) {
	t.Helper()
	return runWith(t, root, steps, "")
}

// runWith is run with a reason to distrust the keyboard.
func runWith(t *testing.T, root string, steps []step, suspect string) (*scripted, *testPlatform) {
	t.Helper()
	return runOpts(t, root, steps, runOptions{suspect: suspect})
}

type runOptions struct {
	// cols and rows set the screen size; 0 is the default.
	cols, rows int
	keysErr    error
	suspect    string
	late       string
	keys       []release.PublicKey
	want       Exit
}

func runOpts(t *testing.T, root string, steps []step, o runOptions) (*scripted, *testPlatform) {
	t.Helper()
	term := &scripted{steps: steps, cols: o.cols, rows: o.rows}
	p := &testPlatform{Dev: &platform.Dev{Root: root}, suspect: o.suspect, late: o.late, keysErr: o.keysErr}
	keys := o.keys
	if keys == nil {
		keys = []release.PublicKey{}
	}
	exit, err := Run(term, p, Options{KDF: &fastKDF, ReleaseKeys: keys})
	if err != nil {
		t.Fatal(err)
	}
	if exit != o.want {
		t.Fatalf("exit = %v, want %v", exit, o.want)
	}
	if !term.done() {
		t.Fatalf("script stopped at step %d of %d", term.at, len(steps))
	}
	return term, p
}

var (
	wordRE     = regexp.MustCompile(`(\d+)\. ([a-z]+)`)
	wordNumRE  = regexp.MustCompile(`Word number (\d+):`)
	wordOfRE   = regexp.MustCompile(`Word (\d+) of 2[45]:`)
	codeRE     = regexp.MustCompile(`type this code:\s+(\d{3}) (\d{3})`)
	addressRE  = regexp.MustCompile(`Address\s*\n\s+((?:[A-Z2-7]{2,4} ?)+)`)
	firstSetup = []step{
		{when: "Welcome", keys: typed(enter)},
		{when: "Before you start", keys: typed(enter)},
	}
)

func readCode(screen string) string {
	m := codeRE.FindStringSubmatch(screen)
	return m[1] + m[2] + enter
}

func lutePath(root string, name string) string {
	return filepath.Join(root, "transfer", "lute-airgap", name)
}

// Creates a Falcon account through the screens and returns its address and
// recovery words.
func createAccount(t *testing.T, root string) (addr string, words []string) {
	t.Helper()
	steps := append(append([]step{}, firstSetup...), []step{
		{when: "Choose a passphrase", keys: typed("short" + enter)},
		// Too short: the same screen must come back with the reason.
		{when: "Use at least", keys: typed(strings.Repeat("\x7f", 5) + pass + enter)},
		{when: "Type it again", keys: typed(pass + enter)},
		{when: "Key storage created", keys: typed(enter)},
		{when: "Main menu", keys: pick("Create a new account"), repeat: true},
		{when: "What kind of key", keys: typed(enter)},
		{when: "Write these 25 words", keys: func(screen string) string {
			for _, m := range wordRE.FindAllStringSubmatch(screen, -1) {
				words = append(words, m[2])
			}
			return enter
		}},
		// A wrong answer sends the user back to the phrase.
		{when: "Check your copy", keys: typed("zzzz" + enter)},
		{when: "That is not word", keys: typed(enter)},
		{when: "Write these 25 words", keys: typed(enter)},
		{when: "Word number", repeat: true, keys: func(screen string) string {
			n, _ := strconv.Atoi(wordNumRE.FindStringSubmatch(screen)[1])
			return words[n-1] + enter
		}},
		{when: "Account name", keys: typed(strings.Repeat("\x7f", 9) + "Savings" + enter)},
		{when: "Account ready", keys: func(screen string) string {
			addr = strings.Join(strings.Fields(addressRE.FindStringSubmatch(screen)[1]), "")
			return enter
		}},
		{when: "Main menu", keys: pick("Accounts ("), repeat: true},
		{when: "Send accounts to Lute", keys: pick("Send accounts to Lute"), repeat: true},
		{when: "Accounts written", keys: typed(enter)},
		{when: "Main menu", keys: typed(quit)},
	}...)
	term, p := run(t, root, steps)
	if def := autoLocks[0].After; !slices.Contains(term.waits, phraseIdleLock) || !slices.Contains(term.waits, def) {
		t.Fatalf("waits %v: the new phrase must allow %v, other screens %v", term.waits, phraseIdleLock, def)
	}
	if p.released != 1 {
		t.Fatalf("transfer stick released %d times, want 1", p.released)
	}
	return addr, words
}

func TestCreateAccountAndExport(t *testing.T) {
	root := t.TempDir()
	addr, words := createAccount(t, root)
	if len(words) != 25 {
		t.Fatalf("read %d words", len(words))
	}
	seed, err := keys.MnemonicToSeed(keys.Falcon25, strings.Join(words, " "))
	if err != nil {
		t.Fatal(err)
	}
	wantAddr, wantPK, _ := keys.PublicInfo(keys.Falcon25, seed, keys.Path{})
	if addr != wantAddr {
		t.Fatalf("screen showed %s, phrase gives %s", addr, wantAddr)
	}

	var file struct {
		Format   string
		Accounts []map[string]string
	}
	raw, err := os.ReadFile(lutePath(root, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(raw, &file)
	want := map[string]string{"addr": addr, "type": "falcon25", "name": "Savings", "falconPk": base64.StdEncoding.EncodeToString(wantPK)}
	if file.Format != "lute-airgap/accounts" || len(file.Accounts) != 1 || fmt.Sprint(file.Accounts[0]) != fmt.Sprint(want) {
		t.Fatalf("accounts file: %s", raw)
	}

	// Nothing secret may sit in the keystore in clear.
	ks, _ := os.ReadFile(filepath.Join(root, "data", "keystore.json"))
	for _, w := range words {
		if len(w) > 5 && strings.Contains(string(ks), w) {
			t.Fatalf("recovery word %q is in the keystore file", w)
		}
	}
}

// Esc or Left on the recovery phrase goes back to the choice of key at
// once, and nothing is saved.
func TestCancelCreateAccount(t *testing.T) {
	root := t.TempDir()
	var first []string
	steps := append(append([]step{}, firstSetup...), []step{
		{when: "Choose a passphrase", keys: typed(pass + enter)},
		{when: "Type it again", keys: typed(pass + enter)},
		{when: "Key storage created", keys: typed(enter)},
		{when: "Main menu", keys: pick("Create a new account"), repeat: true},
		{when: "What kind of key", keys: typed(enter)},
		// Left goes back a screen, to the choice of key, saying the key
		// is gone; going on makes a fresh one.
		{when: "Write these 25 words", keys: func(screen string) string {
			first = wordRE.FindAllString(screen, -1)
			return left
		}},
		{when: "What kind of key", keys: func(screen string) string {
			if !strings.Contains(strings.Join(strings.Fields(screen), " "), "Account not created") {
				t.Errorf("no word that the account was not created:\n%s", screen)
			}
			return enter
		}},
		{when: "Write these 25 words", keys: func(screen string) string {
			if strings.Join(wordRE.FindAllString(screen, -1), " ") == strings.Join(first, " ") {
				t.Error("going back and on again showed the same words")
			}
			return esc
		}},
		{when: "What kind of key", keys: typed(esc)},
		{when: "Main menu", keys: func(screen string) string {
			if strings.Contains(screen, "Accounts (") {
				t.Errorf("an account was saved after cancelling:\n%s", screen)
			}
			return quit
		}},
	}...)
	run(t, root, steps)
}

// F9 locks from any screen of the session; F10 powers off from any screen,
// without asking. Neither is in the main menu.
func TestLockAndPowerOffKeys(t *testing.T) {
	root := t.TempDir()
	createAccount(t, root)
	var menu string
	term, _ := run(t, root, []step{
		// At the lock screen F9 does nothing: the keys are not open.
		{when: "Unlock", keys: typed(f9 + pass + enter)},
		{when: "Main menu", keys: func(screen string) string {
			menu = screen
			return pick("Accounts (")(screen)
		}, repeat: true},
		// Deep in a menu, F9 locks, and F10 quits straight away.
		{when: "Send accounts to Lute", keys: typed(f9)},
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Accounts ("), repeat: true},
		{when: "Send accounts to Lute", keys: typed(quit)},
	})
	for _, gone := range []string{"Lock", "Quit", "Power off"} {
		for _, line := range strings.Split(menu, "\n") {
			if item := strings.TrimLeft(line, " >"); item == gone {
				t.Errorf("%q is still in the main menu", gone)
			}
		}
	}
	if !strings.Contains(menu, "F2  Text size") || !strings.Contains(menu, "F9  Lock") || !strings.Contains(menu, "F10  Quit") {
		t.Errorf("the legend lacks a global key:\n%s", menu)
	}
	// The unlock screen offers power off but not lock.
	for _, screen := range term.screens {
		if strings.Contains(screen, "\n  Unlock\n") && strings.Contains(screen, "F9  Lock") {
			t.Fatalf("lock offered on the lock screen:\n%s", screen)
		}
	}
}

func TestReviewAndSign(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	other := testutil.RandomAddress()
	g := testutil.Group(testutil.Pay(addr, other, 2_500_000), testutil.Pay(other, addr, 1))
	os.WriteFile(lutePath(root, "lute-testreq001.json"), testutil.Unsigned("testreq001",
		[]testutil.Item{{Txn: g[0], Signer: addr}, {Txn: g[1]}}, map[string]any{"origin": "Lute test"}), 0o644)

	steps := []step{
		{when: "Unlock", keys: typed("not the passphrase" + enter)},
		{when: "not right", keys: typed(pass + enter)},
		// Right and Left move between transactions, but Right never signs,
		// and Esc on the last rejects.
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "Transaction 1 of 2: Payment", keys: typed(right)},
		{when: "Transaction 2 of 2: Payment", keys: typed(left)},
		{when: "Transaction 1 of 2: Payment", keys: typed(right)},
		{when: "Transaction 2 of 2: Payment", keys: typed(right)},
		{when: "Transaction 2 of 2: Payment", keys: typed(esc)},
		// Nothing unusual about this request: Enter on the last signs.
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "Transaction 1 of 2: Payment", keys: typed(enter), repeat: true},
		{when: "Transaction 2 of 2: Payment", keys: typed(enter), repeat: true},
		{when: "1 transaction signed", keys: typed(quit)},
	}
	term, p := run(t, root, steps)
	if p.trusted != 1 {
		t.Fatalf("keyboards trusted %d times, want once, after the passphrase", p.trusted)
	}
	if strings.Contains(term.shown(), "type this code") || strings.Contains(term.shown(), "Type yes") || strings.Contains(term.shown(), "Sign?") {
		t.Fatal("a plain request asked for more than Enter")
	}

	shown := term.shown()
	for _, want := range []string{
		"Send 2.5 ALGO to", "Algorand MainNet", `"Savings", an account on this device`,
		"Shown for context only", "Part 1 of 2 in an atomic group",
	} {
		if !strings.Contains(shown, want) {
			t.Errorf("never shown: %q", want)
		}
	}
	// Nothing vouches for the origin, so it is kept in the file but not shown.
	if strings.Contains(shown, "Lute test") {
		t.Error("the origin was shown")
	}

	// The request is renamed, with the signatures added: one file is left.
	if _, err := os.Stat(lutePath(root, "lute-testreq001.json")); err == nil {
		t.Fatal("the unsigned file was left beside the signed one")
	}
	var signed struct {
		Format, ID, Origin string
		Txns               []struct {
			Txn  string
			Stxn *string
		}
	}
	raw, err := os.ReadFile(lutePath(root, "lute-testreq001.signed.json"))
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(raw, &signed)
	if signed.Format != "lute-airgap/txns" || signed.ID != "testreq001" || signed.Origin != "Lute test" ||
		len(signed.Txns) != 2 || signed.Txns[0].Stxn == nil || signed.Txns[1].Stxn != nil || signed.Txns[1].Txn == "" {
		t.Fatalf("signed file: %s", raw)
	}
	blob, _ := base64.StdEncoding.DecodeString(*signed.Txns[0].Stxn)
	var stx types.SignedTxn
	if err := msgpack.Decode(blob, &stx); err != nil {
		t.Fatal(err)
	}
	if crypto.GetTxID(stx.Txn) != crypto.GetTxID(g[0]) {
		t.Fatal("signed a different transaction")
	}
	if crypto.PQAddressFromSig(stx.PQsig).String() != addr || !crypto.VerifyPQSig(crypto.TransactionBytesToSign(g[0]), stx.PQsig) {
		t.Fatal("signature is not a valid Falcon signature from the account")
	}
}

// A sign-in has a screen of its own, with the raw message a Tab away; Esc
// rejects it, and Enter signs it into a file of the same format, with the
// signature added. One that does not suit the key is refused before review.
func TestSignIn(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	path := lutePath(root, "lute-signin0001.json")
	os.WriteFile(path, testutil.SignIn("signin0001", addr, addr, "example.com", "falcon-1024-det"), 0o644)
	os.WriteFile(lutePath(root, "lute-signin0002.json"), testutil.SignIn("signin0002", addr, addr, "example.com", "ed25519"), 0o644)

	choose := func(name string) func(string) string {
		return func(screen string) string {
			if strings.Contains(screen, "Choose a request") {
				return pick(name)(screen)
			}
			return pick("Sign a request")(screen)
		}
	}
	steps := []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: choose("lute-signin0002.json"), repeat: true},
		{when: "Choose a request", keys: pick("lute-signin0002.json"), repeat: true},
		{when: "Something went wrong", keys: typed(enter)},
		{when: "Main menu", keys: choose("lute-signin0001.json"), repeat: true},
		{when: "Choose a request", keys: pick("lute-signin0001.json"), repeat: true},
		{when: "Sign in to example.com", keys: typed("\t")},
		{when: `"statement": "Sign in to the example site"`, keys: typed("\t")},
		{when: "Sign in to example.com", keys: typed(esc)},
		{when: "Main menu", keys: choose("lute-signin0001.json"), repeat: true},
		{when: "Choose a request", keys: pick("lute-signin0001.json"), repeat: true},
		{when: "Sign in to example.com", keys: typed(enter), repeat: true},
		{when: "Sign-in to example.com signed", keys: typed(quit)},
	}
	term, _ := run(t, root, steps)
	shown := term.shown()
	for _, want := range []string{
		"It moves no funds", "cannot see which site asked", "no clock it can trust", "A sign-in",
		"Algorand MainNet", `"Savings", an account on this device`, "falcon-1024-det",
		`asks for the "ed25519" signature scheme`,
	} {
		if !strings.Contains(shown, want) {
			t.Errorf("never shown: %q", want)
		}
	}
	if strings.Contains(shown, "Type yes") {
		t.Error("a sign-in asked for yes")
	}
	raw, err := os.ReadFile(strings.TrimSuffix(path, ".json") + ".signed.json")
	if err != nil {
		t.Fatal(err)
	}
	signed, err := format.ParseData(raw)
	if err != nil {
		t.Fatal(err)
	}
	if signed.ID != "signin0001" || signed.Signer != addr || len(signed.Signature) < 600 {
		t.Fatalf("signed file: %s", raw)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the unsigned file was left beside the signed one")
	}
}

// TestWideTextStaysOnScreen shows sign-ins whose text is made to run off
// the screen, on the screen sizes of the stick's three text sizes: a
// statement of fullwidth and CJK text with no spaces to wrap at, and a
// statement and address of combining marks, which the stick's console
// draws in a cell (or two) each although Unicode gives them no width.
// Lines are measured as that console draws them (testutil.ConsoleCells),
// not with the signer's own measure. Every line must fit the screen, so
// nothing wraps and scrolls the top away; the sign-in's first screen must
// show whom it signs in to, the account and the cautions; and the last
// question must show the code to type and the prompt, however much is
// above it.
func TestWideTextStaysOnScreen(t *testing.T) {
	marks := strings.Repeat("\u3099", 330)
	for name, change := range map[string]func(msg string) string{
		"wide": func(msg string) string {
			return strings.Replace(msg, "Sign in to the example site", "Ｓｉｇｎ ｉｎ ｔｏ ｔｈｅ ｅｘａｍｐｌｅ ｓｉｔｅ "+strings.Repeat("署名", 70), 1)
		},
		"marks": func(msg string) string {
			msg = strings.Replace(msg, "Sign in to the example site", marks, 1)
			return strings.Replace(msg, "/login", "/"+strings.Repeat("\u3099", 300)+strings.Repeat("\u0301\u20dd", 150), 1)
		},
	} {
		for _, size := range [][2]int{{80, 25}, {102, 42}, {136, 42}, {40, 25}} {
			t.Run(fmt.Sprintf("%s %dx%d", name, size[0], size[1]), func(t *testing.T) {
				root := t.TempDir()
				addr, _ := createAccount(t, root)
				var file map[string]any
				json.Unmarshal(testutil.SignIn("signinwide", addr, addr, "example.com", "falcon-1024-det"), &file)
				msg, _ := base64.StdEncoding.DecodeString(file["data"].(string))
				file["data"] = base64.StdEncoding.EncodeToString([]byte(change(string(msg))))
				raw, _ := json.Marshal(file)
				os.WriteFile(lutePath(root, "lute-signinwide.json"), raw, 0o644)

				first := ""
				steps := []step{
					{when: "Unlock", keys: typed(pass + enter)},
					{when: "Main menu", keys: pick("Sign a request"), repeat: true},
					// Enter through the sign-in to the code; reject there.
					{when: "", repeat: true, keys: func(screen string) string {
						switch {
						case strings.Contains(screen, "Main menu"):
							return quit
						case strings.Contains(screen, "type this code"):
							return esc
						}
						if first == "" {
							first = screen
						}
						return enter
					}},
				}
				term, _ := runOpts(t, root, steps, runOptions{cols: size[0], rows: size[1], suspect: "A second keyboard was plugged in."})
				for _, screen := range term.screens {
					lines := strings.Split(strings.TrimSuffix(screen, "\n"), "\n")
					if len(lines) > size[1] {
						t.Fatalf("%d lines on a %d-row screen:\n%s", len(lines), size[1], screen)
					}
					for _, l := range lines {
						if n := testutil.ConsoleCells(l); n > size[0] {
							t.Fatalf("line of %d cells on a %d-column screen: %q", n, size[0], l)
						}
					}
				}
				if name == "wide" && !strings.Contains(term.shown(), "署名署名") {
					t.Fatal("the statement was never shown")
				}
				// The narrowest screen has no room for the address on the
				// first page; it is on the next, which must be read.
				wants := []string{"LUTE AIRGAP", "Sign in to example.com", "CHECK", "Domain: example.com", "Account"}
				if size[0] >= 80 {
					wants = append(wants, addr[:20])
				}
				for _, want := range wants {
					if !strings.Contains(first, want) {
						t.Errorf("%q not on the sign-in's first screen:\n%s", want, first)
					}
				}
				var sign string
				for _, screen := range term.screens {
					if strings.Contains(screen, "Sign?") {
						sign = screen
					}
				}
				for _, want := range []string{"LUTE AIRGAP", "Sign?", "type this code", "Code:", "Enter  Confirm"} {
					if !strings.Contains(sign, want) {
						t.Errorf("%q not on the last question:\n%s", want, sign)
					}
				}
			})
		}
	}
}

func TestDangerousRequestWarnsAndEscSignsNothing(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	thief := testutil.RandomAddress()
	tx := testutil.Pay(addr, thief, 0)
	tx.RekeyTo = testutil.Addr(thief)
	path := lutePath(root, "lute-rekeyreq01.json")
	os.WriteFile(path, testutil.Unsigned("rekeyreq01", []testutil.Item{{Txn: tx, Signer: addr}}, nil), 0o644)

	signedPath := strings.TrimSuffix(path, ".json") + ".signed.json"
	open := []step{
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "REKEY: hands ALL control", keys: typed(enter), repeat: true},
	}
	steps := []step{{when: "Unlock", keys: typed(pass + enter)}}
	steps = append(steps, open...)
	steps = append(steps, step{when: "raised 1 warning", keys: typed(esc)})
	// Enter alone must not sign a request with warnings: anything but yes
	// rejects it, with no second try.
	steps = append(steps, open...)
	steps = append(steps,
		step{when: "Type yes to sign", keys: typed(enter)},
		step{when: "You did not type yes", keys: typed(enter)},
		step{when: "Main menu", keys: typed(quit)})
	run(t, root, steps)
	if _, err := os.Stat(signedPath); err == nil {
		t.Fatal("a signed file was written")
	}

	steps = []step{{when: "Unlock", keys: typed(pass + enter)}}
	steps = append(steps, open...)
	steps = append(steps,
		step{when: "Type yes to sign", keys: typed("Yes" + enter)},
		step{when: "1 transaction signed", keys: typed(quit)})
	run(t, root, steps)
	if _, err := os.Stat(signedPath); err != nil {
		t.Fatal("typing yes did not sign")
	}

	// Once signed, it is no longer offered for signing...
	os.WriteFile(signedPath, testutil.Unsigned("rekeyreq01", []testutil.Item{{Txn: tx, Signer: addr}}, nil), 0o644)
	steps = []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "The stick holds 1 signed request", keys: typed(enter)},
		{when: "Main menu", keys: typed(quit)},
	}
	run(t, root, steps)
	// ...but can be reviewed and signed again from there, from its one file.
	steps = []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Device"), repeat: true},
		{when: "Device", keys: pick("Signed requests"), repeat: true},
		{when: "Signed requests", keys: pick("lute-rekeyreq01.signed.json"), repeat: true},
		{when: "REKEY: hands ALL control", keys: typed(enter), repeat: true},
		{when: "Type yes to sign", keys: typed("yes" + enter)},
		{when: "1 transaction signed", keys: typed(quit)},
	}
	run(t, root, steps)
	raw, _ := os.ReadFile(signedPath)
	if !strings.Contains(string(raw), `"stxn"`) {
		t.Fatalf("signing again did not add the signature:\n%s", raw)
	}
	if left, _ := os.ReadDir(filepath.Dir(signedPath)); len(left) != 2 {
		t.Fatalf("expected the accounts file and one request, found %d files", len(left))
	}
}

func TestSignedRequestsCanBeDeleted(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	write := func(id string, unsigned, signed bool) {
		content := testutil.Unsigned(id,
			[]testutil.Item{{Txn: testutil.Pay(addr, testutil.RandomAddress(), 1), Signer: addr}}, nil)
		if unsigned {
			os.WriteFile(lutePath(root, "lute-"+id+".json"), content, 0o644)
		}
		if signed {
			os.WriteFile(lutePath(root, "lute-"+id+".signed.json"), content, 0o644)
		}
	}
	write("oldreq0001", false, true)
	// An interrupted signing can leave both names: they are one request.
	write("oldreq0002", true, true)
	write("newreq0001", true, false)

	steps := []step{
		{when: "Unlock", keys: typed(pass + enter)},
		// The signed requests are not in the way: the one left to sign opens
		// without a menu.
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "Transaction 1 of 1: Payment", keys: typed(esc)},
		{when: "Main menu", keys: pick("Device"), repeat: true},
		{when: "Device", keys: pick("Signed requests"), repeat: true},
		// Keeping them is the first answer, and changes nothing.
		{when: "Signed requests", keys: pick("Delete the 2 signed requests"), repeat: true},
		{when: "Delete signed requests?", keys: typed(enter)},
		{when: "Signed requests", keys: pick("Delete the 2 signed requests"), repeat: true},
		{when: "Delete signed requests?", keys: pick("Delete"), repeat: true},
		{when: "2 signed requests deleted", keys: typed(quit)},
	}
	term, _ := run(t, root, steps)
	if strings.Contains(term.shown(), "Choose a request") {
		t.Fatal("a menu was shown for a single request to sign")
	}
	left, _ := os.ReadDir(filepath.Dir(lutePath(root, "x")))
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, " "); got != "accounts.json lute-newreq0001.json" {
		t.Fatalf("left on the stick: %s", got)
	}
}

func TestSuspectKeyboardNeedsTheCode(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	path := lutePath(root, "lute-codereq001.json")
	os.WriteFile(path, testutil.Unsigned("codereq001",
		[]testutil.Item{{Txn: testutil.Pay(addr, testutil.RandomAddress(), 1), Signer: addr}}, nil), 0o644)
	signedPath := strings.TrimSuffix(path, ".json") + ".signed.json"
	const reason = "A keyboard was connected after you typed your passphrase."

	open := []step{
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "Transaction 1 of 1: Payment", keys: typed(enter), repeat: true},
	}
	steps := []step{{when: "Unlock", keys: typed(pass + enter)}}
	steps = append(steps, open...)
	// The word yes will not do, and a wrong code gets no second try.
	steps = append(steps,
		step{when: "type this code", keys: typed("yes" + enter)},
		step{when: "That was not the code", keys: typed(enter)},
		step{when: "Main menu", keys: typed(quit)})
	term, _ := runWith(t, root, steps, reason)
	if !strings.Contains(strings.Join(strings.Fields(term.shown()), " "), reason) {
		t.Fatal("the reason for the code was never shown")
	}
	if _, err := os.Stat(signedPath); err == nil {
		t.Fatal("a signed file was written without the code")
	}

	steps = []step{{when: "Unlock", keys: typed(pass + enter)}}
	steps = append(steps, open...)
	steps = append(steps,
		step{when: "type this code", keys: readCode},
		step{when: "1 transaction signed", keys: typed(quit)})
	runWith(t, root, steps, reason)
	if _, err := os.Stat(signedPath); err != nil {
		t.Fatal("the right code did not sign")
	}
}

// Keys pressed before a request is on screen are not an answer to it:
// Enter pressed several times on the menu, or a device that types a whole
// approval ahead, signs nothing.
func TestKeysTypedAheadDoNotSign(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	path := lutePath(root, "lute-aheadreq01.json")
	os.WriteFile(path, testutil.Unsigned("aheadreq01",
		[]testutil.Item{{Txn: testutil.Pay(addr, testutil.RandomAddress(), 1), Signer: addr}}, nil), 0o644)
	ahead := func(screen string) string {
		if pick("Sign a request")(screen) == enter {
			return strings.Repeat(enter, 4) + "yes" + enter + enter
		}
		return down
	}
	steps := []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: ahead, repeat: true},
		{when: "Transaction 1 of 1: Payment", keys: typed(esc)},
		{when: "Main menu", keys: typed(quit)},
	}
	term, _ := run(t, root, steps)
	if _, err := os.Stat(strings.TrimSuffix(path, ".json") + ".signed.json"); err == nil {
		t.Fatal("keys typed ahead signed the request")
	}
	if term.discards == 0 {
		t.Fatal("nothing was discarded")
	}
}

// A doubt about the keyboard that arises while the last screen is on view
// (a keyboard came, pressed Enter and went) turns that Enter into a request
// for the code.
func TestLateDoubtNeedsTheCode(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	path := lutePath(root, "lute-latereq001.json")
	os.WriteFile(path, testutil.Unsigned("latereq001",
		[]testutil.Item{{Txn: testutil.Pay(addr, testutil.RandomAddress(), 1), Signer: addr}}, nil), 0o644)
	steps := []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		{when: "Enter signs 1 transaction", keys: typed(enter)},
		{when: "type this code", keys: typed("000000" + enter)},
		{when: "That was not the code", keys: typed(enter)},
		{when: "Main menu", keys: typed(quit)},
	}
	runOpts(t, root, steps, runOptions{late: "A keyboard was connected after you typed your passphrase."})
	if _, err := os.Stat(strings.TrimSuffix(path, ".json") + ".signed.json"); err == nil {
		t.Fatal("signed on Enter after a doubt arose")
	}
}

func TestTextSizeIsChosenRememberedAndRestored(t *testing.T) {
	root := t.TempDir()
	createAccount(t, root)
	// With nothing saved, the largest font that leaves a usable screen.
	// F2 works on every screen, the passphrase prompt included: from Large
	// it goes round to Small, then Medium.
	term, _ := run(t, root, []step{
		{when: "Unlock", keys: typed(f2 + pass + enter)},
		{when: "Main menu", keys: typed(f2)},
		{when: "Main menu", keys: typed(quit)},
	})
	if got := strings.Join(term.fonts, " "); got != "TER16x32 VGA8x16 10x18" {
		t.Fatalf("fonts set: %s", got)
	}
	for _, line := range strings.Split(term.shown(), "\n") {
		if strings.Contains(line, "Text size") && !strings.Contains(line, "F2  Text size") {
			t.Fatalf("text size is still in a menu; F2 is the way to change it:\n%s", line)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(root, "data", "settings.json"))
	if string(raw) != `{"textSize":"Medium"}` {
		t.Fatalf("settings file: %s", raw)
	}
	// Esc at the lock screen leaves too, without asking.
	term, _ = run(t, root, []step{{when: "Unlock", keys: typed(esc)}})
	if got := strings.Join(term.fonts, " "); got != "10x18" {
		t.Fatalf("fonts set on the next start: %s", got)
	}
}

func TestBannerFitsOrIsLeftOut(t *testing.T) {
	width := func(lines []string) int {
		w := 0
		for _, l := range lines {
			if n := len([]rune(tui.Plain(l))); n > w {
				w = n
			}
		}
		return w
	}
	full := banner(92, 40)
	if len(full) != 16 || !strings.Contains(strings.Join(full, "\n"), "A I R G A P") {
		t.Fatalf("full banner has %d lines", len(full))
	}
	if w := width(full); w > 92 {
		t.Fatalf("full banner is %d wide", w)
	}
	word := banner(60, 14)
	if len(word) != 13 || width(word) > 60 {
		t.Fatalf("wordmark banner: %d lines, %d wide", len(word), width(word))
	}
	if banner(92, 8) != nil || banner(30, 40) != nil {
		t.Fatal("a banner was drawn where it does not fit")
	}
	for _, l := range append(full, word...) {
		for _, r := range tui.Plain(l) {
			if r > 0x7e {
				t.Fatalf("banner uses %q: keep it to ASCII, which every console font has", r)
			}
		}
	}
}

func TestRestoreEd25519FromTypedWords(t *testing.T) {
	root := t.TempDir()
	seed := []byte("an ed25519 seed of 32 bytes.....")
	mn, _ := mnemonic.FromKey(seed)
	words := strings.Fields(mn)
	want, _, _ := keys.PublicInfo(keys.Algo25, seed, keys.Path{})

	term, _ := run(t, root, append(append([]step{}, firstSetup...), []step{
		{when: "Choose a passphrase", keys: typed(pass + enter)},
		{when: "Type it again", keys: typed(pass + enter)},
		{when: "Key storage created", keys: typed(enter)},
		{when: "Main menu", keys: pick("Restore an account"), repeat: true},
		// Esc on the words goes back to the choice of kind, which says
		// what restoring is for.
		{when: "Which kind of account", keys: func(screen string) string {
			if !strings.Contains(strings.Join(strings.Fields(screen), ""), "RestoreonlyaphrasethatLuteAirgapmade") {
				t.Error("restoring does not say it is for Lute Airgap's own phrases")
			}
			return enter
		}},
		{when: "Word 1 of 25", keys: typed(esc)},
		{when: "Which kind of account", keys: pick("Algo25"), repeat: true},
		{when: "Word ", repeat: true, keys: func(screen string) string {
			// Four letters identify a word; shorter words are typed whole.
			n, _ := strconv.Atoi(wordOfRE.FindStringSubmatch(screen)[1])
			w := words[n-1]
			if len(w) > 4 {
				w = w[:4]
			}
			return w + " "
		}},
		{when: "All words entered", keys: typed(enter)},
		// Saving is first here, so Enter carries on after the typing.
		{when: "Save this account?", keys: typed(enter)},
		{when: "Type your passphrase again", keys: typed(pass + enter)},
		{when: "Account name", keys: typed(enter)},
		{when: "Account ready", keys: typed(enter)},
		{when: "Main menu", keys: typed(quit)},
	}...))
	if !strings.Contains(strings.Join(strings.Fields(term.shown()), ""), want) {
		t.Fatal("restored address never shown")
	}
	ks, err := keystore.Open(filepath.Join(root, "data"), pass)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ks.Get(want); !ok {
		t.Fatal("restored account not in the keystore")
	}
}

// An HD phrase restores its first account; "Add an account from this
// phrase" offers the next account number and saves that account, with no
// words typed again, and the accounts file says where each lies.
func TestRestoreXHDAndAddAnAccount(t *testing.T) {
	root := t.TempDir()
	const phrase = "salon zoo engage submit smile frost later decide wing sight chaos renew lizard rely canal coral scene hobby scare step bus leaf tobacco slice"
	words := strings.Fields(phrase)
	seed, err := keys.MnemonicToSeed(keys.XHD, phrase)
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := keys.PublicInfo(keys.XHD, seed, keys.Path{})
	second, _, _ := keys.PublicInfo(keys.XHD, seed, keys.Path{Account: 1})
	// Shown only by the path picker, beside account 2's path.
	third, _, _ := keys.PublicInfo(keys.XHD, seed, keys.Path{Account: 2})

	term, _ := run(t, root, append(append([]step{}, firstSetup...), []step{
		{when: "Choose a passphrase", keys: typed(pass + enter)},
		{when: "Type it again", keys: typed(pass + enter)},
		{when: "Key storage created", keys: typed(enter)},
		{when: "Main menu", keys: pick("Restore an account"), repeat: true},
		{when: "Which kind of account", keys: pick("HD"), repeat: true},
		{when: "Word ", repeat: true, keys: func(screen string) string {
			n, _ := strconv.Atoi(wordOfRE.FindStringSubmatch(screen)[1])
			w := words[n-1]
			if len(w) > 4 {
				w = w[:4]
			}
			return w + " "
		}},
		{when: "All words entered", keys: typed(enter)},
		// Typing an HD phrase leads to the path picker: Esc there asks
		// first, so the words are not lost to a stray key.
		{when: "Choose the account of this phrase", keys: typed(esc)},
		{when: "Leave without saving?", keys: typed(enter)},
		{when: "Choose the account of this phrase", keys: pick("Use this account"), repeat: true},
		{when: "Type your passphrase again", keys: typed(pass + enter)},
		{when: "Account name", keys: typed(enter)},
		{when: "Account ready", keys: typed(enter)},
		{when: "Main menu", keys: pick("Accounts (1)"), repeat: true},
		{when: "Create a new account", keys: pick("Account 1"), repeat: true},
		{when: "Remove from this device", keys: pick("Add an account from this phrase"), repeat: true},
		// Down to account 0, already here, which cannot be used: Enter
		// moves the highlight to Next account, back to 1.
		{when: "Account 1 is the next one", keys: typed(home + down + enter)},
		{when: "Already on this device", keys: func(screen string) string {
			if strings.Contains(screen, "Use this account") {
				t.Error("an account already here can be used")
			}
			return enter
		}},
		// Up to account 2 and back to 1 with the buttons, then use it.
		{when: "Account 1 is the next one", keys: typed(home + enter)},
		{when: "m/44'/283'/2'/0/0", keys: typed(down + enter)},
		{when: "Account 1 is the next one", keys: pick("Use this account"), repeat: true},
		{when: "Account name", keys: typed(enter)},
		{when: "Account ready", keys: typed(enter)},
		{when: "Remove from this device", keys: typed(esc)},
		{when: "Create a new account", keys: pick("Send accounts to Lute"), repeat: true},
		{when: "Accounts written", keys: typed(enter)},
		{when: "Main menu", keys: typed(quit)},
	}...))
	shown := strings.Join(strings.Fields(term.shown()), "")
	for _, want := range []string{first, second, third, "m/44'/283'/1'/0/0", "m/44'/283'/2'/0/0", "Formoreaccountsofthesame24words"} {
		if !strings.Contains(shown, want) {
			t.Fatalf("%s never shown", want)
		}
	}
	raw, err := os.ReadFile(lutePath(root, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Accounts []format.Account
	}
	json.Unmarshal(raw, &file)
	if len(file.Accounts) != 2 || file.Accounts[0].Addr != first || file.Accounts[1].Addr != second ||
		file.Accounts[1].Type != "xhd" || *file.Accounts[1].Account != 1 || *file.Accounts[1].Index != 0 {
		t.Fatalf("accounts file: %s", raw)
	}
}

func TestEveryKeyPressFeedsThePool(t *testing.T) {
	// The timing pool must see every key any screen reads, with no screen
	// having to ask for it.
	term := &scripted{steps: []step{
		{when: "Welcome", keys: typed(enter)},
		{when: "Before you start", keys: typed(enter)},
		{when: "Choose a passphrase", keys: typed("abc" + esc)},
		{when: "Welcome", keys: typed(quit)},
	}}
	a := newApp(term, &testPlatform{Dev: &platform.Dev{Root: t.TempDir()}}, Options{KDF: &fastKDF})
	if exit, err := a.start(); err != nil || exit != Quit {
		t.Fatalf("exit %v, err %v", exit, err)
	}
	if got := a.timings.Count(); got != 7 {
		t.Fatalf("pool saw %d keys, the screens read 7", got)
	}
}

// A first start greets with the banner, then a page to read to the end
// before the passphrase. Left goes back a page, and so does Esc on the
// passphrase.
func TestFirstStartWelcomes(t *testing.T) {
	for _, size := range [][2]int{{100, 60}, {80, 24}} {
		var welcome string
		term := &scripted{cols: size[0], rows: size[1], steps: []step{
			{when: "Welcome to Lute Airgap", keys: func(screen string) string {
				welcome = screen
				return right
			}},
			{when: "Before you start", keys: typed(left)},
			{when: "Welcome to Lute Airgap", keys: typed(enter)},
			// Enter pages down until the end has been on screen.
			{when: "Before you start", keys: typed(enter), repeat: true},
			{when: "Choose a passphrase", keys: typed(esc)},
			{when: "Welcome to Lute Airgap", keys: typed(quit)},
		}}
		a := newApp(term, &testPlatform{Dev: &platform.Dev{Root: t.TempDir()}}, Options{KDF: &fastKDF})
		if exit, err := a.start(); err != nil || exit != Quit {
			t.Fatalf("%v: exit %v, err %v", size, exit, err)
		}
		if !term.done() {
			t.Fatalf("%v: script stopped at step %d", size, term.at)
		}
		if !strings.Contains(welcome, "A I R G A P") {
			t.Errorf("%v: no banner on the welcome screen:\n%s", size, welcome)
		}
		if !strings.Contains(strings.Join(strings.Fields(term.shown()), " "), "make a fresh stick") {
			t.Errorf("%v: the tamper warning was never on screen", size)
		}
	}
}

func TestIdleSessionLocksItself(t *testing.T) {
	root := t.TempDir()
	createAccount(t, root)
	term, _ := run(t, root, []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Accounts ("), repeat: true},
		// Left alone, even deep in a menu, the device locks.
		{when: "Send accounts to Lute", keys: typed(idle)},
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: typed(quit)},
	})
	if term.waits[0] != 0 {
		t.Fatalf("the unlock screen gave up waiting after %v", term.waits[0])
	}
	if strings.Contains(term.shown(), "Locked after") {
		t.Fatal("the lock screen still says why it locked")
	}
	// The art marks the lock screen, and only the lock screen.
	for _, screen := range term.screens {
		art := strings.Contains(screen, "A I R G A P")
		if locked := strings.Contains(screen, "\n  Unlock\n"); art != locked {
			t.Fatalf("art shown: %v, on the lock screen: %v, at:\n%s", art, locked, screen)
		}
	}
	if !strings.Contains(term.shown(), "A I R G A P") {
		t.Fatal("no art on the lock screen")
	}
}

// The auto-lock time is chosen under Device, applies at once, is kept
// beside the text size, and can be turned off.
func TestAutoLockIsChosenAndRemembered(t *testing.T) {
	root := t.TempDir()
	createAccount(t, root)
	os.WriteFile(filepath.Join(root, "data", "settings.json"), []byte(`{"textSize":"Medium"}`), 0o644)
	var device string
	term, _ := run(t, root, []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Device"), repeat: true},
		{when: "Update Lute Airgap", keys: func(screen string) string {
			device = screen
			return pick("Auto-lock")(screen)
		}, repeat: true},
		// The current choice is highlighted; Esc changes nothing.
		{when: "How long the device waits", keys: typed(esc)},
		{when: "Update Lute Airgap", keys: pick("Auto-lock"), repeat: true},
		{when: "How long the device waits", keys: pick("30 minutes"), repeat: true},
		{when: "Type your passphrase again", keys: typed(pass + enter)},
		{when: "Update Lute Airgap", keys: typed(esc)},
		{when: "Main menu", keys: typed(quit)},
	})
	if !strings.Contains(device, "Locks after 5 minutes") {
		t.Errorf("the default is not 5 minutes:\n%s", device)
	}
	if !slices.Contains(term.waits, 30*time.Minute) {
		t.Errorf("waits %v: the new choice did not apply at once", term.waits)
	}
	raw, _ := os.ReadFile(filepath.Join(root, "data", "settings.json"))
	if string(raw) != `{"textSize":"Medium","autoLock":"30m"}` {
		t.Fatalf("settings file: %s", raw)
	}

	// The next start uses it, and Disabled never gives up waiting.
	term, _ = run(t, root, []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Device"), repeat: true},
		{when: "Locks after 30 minutes", keys: pick("Auto-lock"), repeat: true},
		{when: "How long the device waits", keys: pick("Disabled"), repeat: true},
		{when: "Type your passphrase again", keys: typed(pass + enter)},
		{when: "Disabled: lock with F9", keys: typed(esc)},
		{when: "Main menu", keys: typed(quit)},
	})
	if term.waits[1] != 30*time.Minute || term.waits[len(term.waits)-1] != 0 {
		t.Fatalf("waits %v: want 30m from the saved setting, then none once disabled", term.waits)
	}
	if loadSettings(filepath.Join(root, "data")).AutoLock != "off" {
		t.Fatal("Disabled was not saved")
	}
}

// writeUpdateTar puts an update file holding files on the transfer stick.
func writeUpdateTar(t *testing.T, root, version string, files map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(files[name])), Typeflag: tar.TypeReg})
		w.Write(files[name])
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := lutePath(root, "lute-airgap-stick-update-"+version+".tar")
	os.WriteFile(path, buf.Bytes(), 0o644)
	return path
}

// writeUpdate puts a signed update on the transfer stick, as released.
func writeUpdate(t *testing.T, root string, sk release.SecretKey, version string, content []byte) string {
	t.Helper()
	sig, err := sk.Sign(content, release.KindUpdate+" "+version)
	if err != nil {
		t.Fatal(err)
	}
	efi := "lute-airgap-stick-update-" + version + ".efi"
	return writeUpdateTar(t, root, version, map[string][]byte{efi: content, efi + ".minisig": sig})
}

func installed(root string) string {
	raw, _ := os.ReadFile(filepath.Join(root, "boot", "EFI", "BOOT", "BOOTX64.EFI"))
	return string(raw)
}

func TestSignedUpdateInstallsAndRestarts(t *testing.T) {
	root := t.TempDir()
	createAccount(t, root)
	sk, _ := release.GenerateKey()
	installedPath := writeUpdate(t, root, sk, "9.0.0", []byte("version 9.0.0"))
	// A newer file whose contents were changed after signing is ignored.
	sig, _ := sk.Sign([]byte("version 9.1.0"), release.KindUpdate+" 9.1.0")
	tampered := writeUpdateTar(t, root, "9.1.0", map[string][]byte{
		"lute-airgap-stick-update-9.1.0.efi":         []byte("version 9.1.0, changed"),
		"lute-airgap-stick-update-9.1.0.efi.minisig": sig,
	})

	term, _ := runOpts(t, root, []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Device"), repeat: true},
		{when: "Update Lute Airgap", keys: pick("Update Lute Airgap"), repeat: true},
		// Cancel is first, so a stray Enter installs nothing.
		{when: "Install update?", keys: typed(enter)},
		{when: "Update Lute Airgap", keys: pick("Update Lute Airgap"), repeat: true},
		{when: "Install update?", keys: pick("Install update"), repeat: true},
		{when: "Update installed", keys: typed(enter)},
	}, runOptions{keys: []release.PublicKey{sk.Public()}, want: Restart})
	if got := installed(root); got != "version 9.0.0" {
		t.Fatalf("installed %q", got)
	}
	// The installed update is gone; the tampered one, which was not
	// installed, is left for the user to look at.
	if _, err := os.Stat(installedPath); !os.IsNotExist(err) {
		t.Errorf("%s left on the stick after installing: %v", filepath.Base(installedPath), err)
	}
	if _, err := os.Stat(tampered); err != nil {
		t.Errorf("an update that was not installed was deleted: %v", err)
	}
	shown := strings.Join(strings.Fields(term.shown()), " ")
	for _, want := range []string{"Version 9.0.0 is ready to install", sk.Public().IDString(), "accounts and passphrase stay as they are"} {
		if !strings.Contains(shown, want) {
			t.Errorf("never shown: %q", want)
		}
	}
}

func TestUnsignedOrOldUpdatesAreRefused(t *testing.T) {
	root := t.TempDir()
	createAccount(t, root)
	ours, _ := release.GenerateKey()
	theirs, _ := release.GenerateKey()
	old := Version
	Version = "1.0.0"
	defer func() { Version = old }()

	writeUpdate(t, root, theirs, "2.0.0", []byte("not ours"))
	writeUpdate(t, root, ours, "0.9.0", []byte("older"))
	writeUpdateTar(t, root, "3.0.0", map[string][]byte{"lute-airgap-stick-update-3.0.0.efi": []byte("no signature")})
	os.WriteFile(lutePath(root, "lute-airgap-stick-update-4.0.0.tar"), []byte("not a tar"), 0o644)

	term, _ := runOpts(t, root, []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Device"), repeat: true},
		{when: "Update Lute Airgap", keys: pick("Update Lute Airgap"), repeat: true},
		{when: "Nothing installed", keys: typed(enter)},
		{when: "Update Lute Airgap", keys: typed(esc)},
		{when: "Main menu", keys: typed(quit)},
	}, runOptions{keys: []release.PublicKey{ours.Public()}})
	if installed(root) != "" {
		t.Fatal("something was installed")
	}
	shown := strings.Join(strings.Fields(term.shown()), " ")
	for _, want := range []string{
		"not signed with a Lute Airgap release key",
		"version 0.9.0, and this stick already runs 1.0.0",
		"lute-airgap-stick-update-3.0.0.tar: it is not a Lute Airgap update file",
		"lute-airgap-stick-update-4.0.0.tar: it is not a Lute Airgap update file",
		"may have been changed on the computer it came from",
	} {
		if !strings.Contains(shown, want) {
			t.Errorf("never shown: %q", want)
		}
	}
}

func TestReviewShowsATransactionRaw(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	thief := testutil.RandomAddress()
	tx := testutil.Pay(addr, thief, 0)
	tx.RekeyTo = testutil.Addr(thief)
	os.WriteFile(lutePath(root, "lute-rawreq0001.json"), testutil.Unsigned("rawreq0001", []testutil.Item{{Txn: tx, Signer: addr}}, nil), 0o644)

	steps := []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Sign a request"), repeat: true},
		// Tab shows the transaction raw, with its warning still above it...
		{when: "Show raw", keys: typed("\t")},
		{when: `"rekey": "` + thief + `"`, keys: typed("\t")},
		// ...and back.
		{when: "Show raw", keys: typed(esc)},
		{when: "Main menu", keys: typed(quit)},
	}
	term, _ := run(t, root, steps)
	shown := term.shown()
	for _, want := range []string{`"snd": "` + addr + `"`, `"type": "pay"`, "Show summary", "REKEY: hands ALL control"} {
		if !strings.Contains(shown, want) {
			t.Errorf("never shown: %q", want)
		}
	}
}

func TestRawLinesKeepTheIndentation(t *testing.T) {
	got := rawLines("{\n  \"note\": \"0123456789abcdefghij\"\n}", 20)
	want := []string{"{", `  "note": "012345678`, `    9abcdefghij"`, "}"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

// A device posing as a keyboard can type menus, words and REMOVE, but not
// the passphrase: without it, no account is restored (so none can be
// planted under the name of the owner's own) and none is removed. Names
// are unique, so a second "Savings" is refused even with the passphrase.
func TestKeystoreChangesNeedThePassphrase(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	seed := []byte("an attacker's seed of 32 bytes..")
	mn, _ := mnemonic.FromKey(seed)
	words := strings.Fields(mn)
	planted, _, _ := keys.PublicInfo(keys.Algo25, seed, keys.Path{})
	typeWords := func(screen string) string {
		n, _ := strconv.Atoi(wordOfRE.FindStringSubmatch(screen)[1])
		return words[n-1] + " "
	}
	run(t, root, []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Accounts ("), repeat: true},
		{when: "Create a new account", keys: pick("Restore an account"), repeat: true},
		{when: "Which kind of account", keys: pick("Algo25"), repeat: true},
		{when: "Word ", repeat: true, keys: typeWords},
		{when: "All words entered", keys: typed(enter)},
		{when: "Save this account?", keys: typed(enter)},
		{when: "Type your passphrase again", keys: typed("not the passphrase" + enter)},
		{when: "not right", keys: typed(enter)},
		{when: "Try the passphrase again?", keys: pick("Cancel"), repeat: true},
		{when: "Main menu", keys: pick("Accounts ("), repeat: true},
		{when: "Create a new account", keys: pick("Savings"), repeat: true},
		{when: "Remove from this device", keys: pick("Remove from this device"), repeat: true},
		{when: "Type REMOVE", keys: typed("REMOVE" + enter)},
		{when: "Type your passphrase again", keys: typed("not the passphrase" + enter)},
		{when: "not right", keys: typed(enter)},
		{when: "Remove from this device", keys: typed(esc)},
		{when: "Create a new account", keys: typed(esc)},
		// With the passphrase, the planted phrase still cannot take the
		// name "Savings".
		{when: "Main menu", keys: pick("Accounts ("), repeat: true},
		{when: "Create a new account", keys: pick("Restore an account"), repeat: true},
		{when: "Which kind of account", keys: pick("Algo25"), repeat: true},
		{when: "Word ", repeat: true, keys: typeWords},
		{when: "All words entered", keys: typed(enter)},
		{when: "Save this account?", keys: typed(enter)},
		{when: "Type your passphrase again", keys: typed(pass + enter)},
		{when: "Account name", keys: typed(strings.Repeat("\x7f", 12) + "savings" + enter)},
		{when: "Another account has that name", keys: typed(strings.Repeat("\x7f", 7) + "Attacker" + enter)},
		{when: "Account ready", keys: typed(enter)},
		{when: "Main menu", keys: typed(quit)},
	})
	ks, err := keystore.Open(filepath.Join(root, "data"), pass)
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := ks.Get(addr); !ok || m.Name != "Savings" {
		t.Fatalf("the owner's account: %+v, %v", m, ok)
	}
	if m, ok := ks.Get(planted); !ok || m.Name != "Attacker" || len(ks.List()) != 2 {
		t.Fatalf("restored with the passphrase: %+v, %v, %d accounts", m, ok, len(ks.List()))
	}
}

// Keeping the keys open for longer, and renaming an account, take the
// passphrase too: without it the auto-lock time stays, and two of the
// owner's accounts cannot have their names changed about.
func TestAutoLockAndRenameNeedThePassphrase(t *testing.T) {
	root := t.TempDir()
	addr, _ := createAccount(t, root)
	wrong := []step{
		{when: "Type your passphrase again", keys: typed("not the passphrase" + enter)},
		{when: "not right", keys: typed(enter)},
	}
	steps := []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Main menu", keys: pick("Device"), repeat: true},
	}
	for _, longer := range []string{"30 minutes", "Disabled"} {
		steps = append(steps,
			step{when: "Locks after 5 minutes", keys: pick("Auto-lock"), repeat: true},
			step{when: "How long the device waits", keys: pick(longer), repeat: true})
		steps = append(steps, wrong...)
	}
	steps = append(steps,
		step{when: "Locks after 5 minutes", keys: typed(esc)},
		step{when: "Main menu", keys: pick("Accounts ("), repeat: true},
		step{when: "Create a new account", keys: pick("Savings"), repeat: true},
		step{when: "Remove from this device", keys: pick("Rename"), repeat: true},
		step{when: "Account name", keys: typed(strings.Repeat("\x7f", 7) + "Spending" + enter)})
	steps = append(steps, wrong...)
	steps = append(steps,
		// The same name asks for nothing and changes nothing.
		step{when: "Remove from this device", keys: pick("Rename"), repeat: true},
		step{when: "Account name", keys: typed(enter)},
		step{when: "Remove from this device", keys: pick("Rename"), repeat: true},
		step{when: "Account name", keys: typed(" 2" + enter)},
		step{when: "Type your passphrase again", keys: typed(pass + enter)},
		step{when: "Savings 2", keys: typed(esc)},
		step{when: "Create a new account", keys: typed(esc)},
		step{when: "Main menu", keys: typed(quit)})
	term, _ := run(t, root, steps)
	if slices.Contains(term.waits, 30*time.Minute) || term.waits[len(term.waits)-1] != 5*time.Minute {
		t.Errorf("waits %v: auto-lock changed without the passphrase", term.waits)
	}
	if got := loadSettings(filepath.Join(root, "data")).AutoLock; got != "" && got != "5m" {
		t.Errorf("auto-lock saved as %q without the passphrase", got)
	}
	if strings.Contains(term.shown(), "Spending") && strings.Contains(term.shown(), "Name   Spending") {
		t.Error("the account was renamed without the passphrase")
	}
	ks, err := keystore.Open(filepath.Join(root, "data"), pass)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := ks.Get(addr); m.Name != "Savings 2" {
		t.Fatalf("name %q: want the rename made with the passphrase, and only that one", m.Name)
	}
}

// When the key partition has become ambiguous since the start, no keystore
// is created or opened.
func TestNoKeystoreWhileKeyPartitionIsAmbiguous(t *testing.T) {
	two := errors.New("More than one stick with a Lute Airgap key partition is attached")
	root := t.TempDir()
	term, _ := runOpts(t, root, append(append([]step{}, firstSetup...), []step{
		{when: "Choose a passphrase", keys: typed(pass + enter)},
		{when: "Type it again", keys: typed(pass + enter)},
		{when: "Key storage could not be created", keys: typed(enter)},
	}...), runOptions{keysErr: two, want: Quit})
	if !strings.Contains(term.shown(), "More than one stick") {
		t.Fatal("the reason was not shown")
	}
	if keystore.Exists(filepath.Join(root, "data")) {
		t.Fatal("a keystore was written")
	}

	createAccount(t, root)
	runOpts(t, root, []step{
		{when: "Unlock", keys: typed(pass + enter)},
		{when: "Key storage cannot be read", keys: typed(enter)},
	}, runOptions{keysErr: two, want: Quit})
}
