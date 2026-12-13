// Package app is the screens and the order they come in. All input and
// output goes through tui.UI and platform.Platform, so the whole program can
// be driven by a scripted terminal.
package app

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/GalaxyPay/lute-airgap/signer/internal/core"
	"github.com/GalaxyPay/lute-airgap/signer/internal/entropy"
	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/platform"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
	"github.com/GalaxyPay/lute-airgap/signer/internal/tui"
	"github.com/GalaxyPay/lute-airgap/signer/internal/wordlist"
)

// Version is set at build time.
var Version = "dev"

// Exit says how a session ended.
type Exit int

const (
	Quit Exit = iota
	Poweroff
	// Restart follows an installed update.
	Restart
	lock
)

// phraseIdleLock is the least limit while a new recovery phrase is on
// screen: writing 25 words by hand can take longer than the auto-lock, and
// the key is not saved until the phrase has been checked, so locking would
// discard it.
const phraseIdleLock = 15 * time.Minute

// Options adjust the app for tests; the appliance uses the zero value.
type Options struct {
	// KDF overrides the keystore cost. Tests lower it.
	KDF *keystore.KDF
	// ReleaseKeys overrides the keys an update must be signed with. Tests
	// use their own.
	ReleaseKeys []release.PublicKey
}

type app struct {
	ui       *tui.UI
	platform platform.Platform
	kdf      keystore.KDF
	air      platform.AirgapReport
	ks       *keystore.Keystore
	// timings records when each key of this session arrived; it is mixed
	// into every new key.
	timings *entropy.KeyTimings
	// dir is where the keystore and settings live; "" until it is known.
	dir string
	// settings are the preferences loaded from dir, kept whole so that
	// saving one does not lose the others.
	settings settings
	// releaseKeys are the keys an update must be signed with.
	releaseKeys []release.PublicKey
}

// Run shows the signer on term until the user leaves.
func Run(term tui.Terminal, p platform.Platform, opts Options) (Exit, error) {
	return newApp(term, p, opts).start()
}

func newApp(term tui.Terminal, p platform.Platform, opts Options) *app {
	a := &app{platform: p, kdf: keystore.DefaultKDF, air: p.Airgap(), timings: entropy.NewKeyTimings()}
	if opts.KDF != nil {
		a.kdf = *opts.KDF
	}
	a.releaseKeys = release.Keys()
	if opts.ReleaseKeys != nil {
		a.releaseKeys = opts.ReleaseKeys
	}
	a.ui = &tui.UI{
		Term: term,
		Status: func() tui.Status {
			switch {
			case a.air.OK:
				return tui.Status{Text: "AIRGAP VERIFIED", OK: true}
			case p.Appliance():
				return tui.Status{Text: "NETWORK DETECTED"}
			}
			return tui.Status{Text: "DEV MODE - NOT AIRGAPPED"}
		},
		OnKey: func(k tui.Key) { a.timings.Add(k.Time) },
		OnTextSize: func(name string) {
			a.settings.TextSize = name
			// A preference that fails to save is not worth a screen.
			_ = a.saveSettings()
		},
	}
	a.ui.Hotkeys = []tui.Hotkey{a.offKey()}
	return a
}

// leaving and locking are panic values that unwind every screen, so that
// whatever a flow defers (wiping a seed, ejecting the transfer stick) still
// runs. start recovers leaving and session recovers locking.
type (
	leaving struct{}
	locking struct{}
)

// offKey powers off, or quits outside the appliance, from any screen, at
// once: the keys stay encrypted on the stick, so nothing saved is lost.
func (a *app) offKey() tui.Hotkey {
	return tui.Hotkey{Key: tui.KeyF10, Hint: tui.Hint{Key: "F10", Action: a.offLabel()}, Run: func() {
		panic(leaving{})
	}}
}

func (a *app) offLabel() string {
	if a.platform.Appliance() {
		return "Power off"
	}
	return "Quit"
}

// lockKey locks the keys from any screen of the session.
func (a *app) lockKey() tui.Hotkey {
	return tui.Hotkey{Key: tui.KeyF9, Hint: tui.Hint{Key: "F9", Action: "Lock"}, Run: func() {
		panic(locking{})
	}}
}

// start runs the screens, turning a vanished terminal into an error.
func (a *app) start() (exit Exit, err error) {
	defer func() {
		if a.ks != nil {
			a.ks.Lock()
		}
		if r := recover(); r != nil {
			switch v := r.(type) {
			case tui.Closed:
				exit, err = Quit, v.Err
			case leaving:
				exit, err = a.leave(), nil
			default:
				panic(r)
			}
		}
	}()
	return a.run(), nil
}

func (a *app) leave() Exit {
	if a.platform.Appliance() {
		return Poweroff
	}
	return Quit
}

func (a *app) run() Exit {
	ui := a.ui
	// Before the first screen, so that even an error is readable.
	dir, err := a.platform.DataDir()
	if err == nil {
		a.dir = dir
		a.settings = loadSettings(dir)
		ui.InitTextSize(a.settings.TextSize)
	} else {
		ui.InitTextSize("")
	}
	if a.platform.Appliance() && !a.air.OK {
		// The one promise this system makes has failed; holding keys in
		// memory here would be worse than refusing to start.
		intro := ui.Para("Lute Airgap found working network hardware, which should be impossible on this system. It will not open your keys.", tui.Red)
		intro = append(intro, "")
		for _, f := range a.air.Findings {
			intro = append(intro, ui.Para("- "+f, nil)...)
		}
		intro = append(intro, "")
		intro = append(intro, ui.Para("The stick may have been tampered with. Do not use it. Create a new one from the official image on a computer you trust.", nil)...)
		tui.Menu(ui, "This computer is not airgapped",
			[]tui.MenuItem[bool]{{Label: "Power off", Value: true}},
			tui.MenuOpts{NoEscape: true, Intro: intro, EnterOnly: true})
		return Poweroff
	}

	if err != nil {
		ui.Final("Key storage is unavailable", ui.Para(err.Error(), tui.Red), a.offLabel())
		return Poweroff
	}

	for {
		var opened bool
		if keystore.Exists(dir) {
			opened = a.unlock(dir)
		} else {
			opened = a.setup(dir)
		}
		if !opened {
			return a.leave()
		}
		// Whoever typed the passphrase is at a real keyboard.
		a.platform.TrustKeyboards()
		next := a.session()
		a.ks.Lock()
		a.ks = nil
		if next != lock {
			return next
		}
	}
}

// ----- first run and unlock ------------------------------------------------

func join(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var blank = []string{""}

const tamperWarning = "This is not a hardware wallet. A USB stick can be tampered with, so keep this one under your control. If you have reason to believe it has been tampered with, stop using it: make a fresh stick and restore your accounts on it from their recovery phrases."

func (a *app) setup(dir string) bool {
	ui := a.ui
	var pass string
	for {
		a.welcome()
		// Esc on the passphrase goes back to what came before it.
		var ok bool
		if pass, ok = a.newPassphrase("Choose a passphrase"); ok {
			break
		}
	}
	ui.Busy("Setting up", "Creating the encrypted key storage...")
	// The key partition is checked again here, after the welcome pages:
	// a stick enumerated late is seen before any keystore is written.
	err := a.platform.CheckKeys()
	var ks *keystore.Keystore
	if err == nil {
		ks, err = keystore.Create(dir, pass, a.kdf)
	}
	if err != nil {
		ui.Final("Key storage could not be created", ui.Para(err.Error(), tui.Red), a.offLabel())
		return false
	}
	ks.SetWriteGuard(a.platform.CheckKeys)
	a.ks = ks
	ui.Step("Key storage created", ui.Para("Next, create your first account, or restore one from a recovery phrase you already have.", nil), "")
	return true
}

// welcome greets a first start with the banner, then says what to know
// before setting up, a page the user must read to the end. Left and Esc on
// that page go back to the greeting.
func (a *app) welcome() {
	ui := a.ui
	for {
		greeting := join(
			ui.Para("Welcome! This computer is now an offline signing device for Lute Airgap accounts.", nil),
			blank,
			ui.Para("There are a few things to know before you set it up. It only takes a minute.", nil),
		)
		if art := banner(ui.Cols(), ui.BodyRows()-len(greeting)-1); art != nil {
			greeting = join(art, blank, greeting)
		}
		ui.Step("Welcome to Lute Airgap", greeting, "Get started")

		key := ui.Pager("Before you start", join(
			[]string{tui.Bold("It stays offline")},
			ui.Para("This computer has no way to reach a network, and Lute Airgap never touches the computer's internal drives.", nil),
			blank,
			[]string{tui.Bold("Your device passphrase")},
			ui.Para("Your keys are kept on this USB stick, encrypted with a device passphrase you choose next and type at every start. It protects them if the stick is lost or stolen.", nil),
			blank,
			[]string{tui.Bold("Your recovery phrases")},
			ui.Para("The passphrase is NOT a backup. Each account has a recovery phrase of 24 or 25 words, which you will write on paper. Those words are how you get an account back if this stick is lost or broken.", nil),
			blank,
			[]string{tui.Yellow("Keep the stick safe")},
			ui.Para(tamperWarning, tui.Yellow),
		), tui.PagerOpts{
			Hints:        []tui.Hint{{Key: "Enter", Action: "Continue"}, {Key: "Esc", Action: "Back"}},
			MustReachEnd: true,
		})
		if key == tui.KeyEnter {
			return
		}
	}
}

func (a *app) newPassphrase(title string) (string, bool) {
	ui := a.ui
	for {
		first, ok := ui.Input(title, tui.InputOpts{
			Label:    "Device passphrase",
			Mask:     true,
			Intro:    ui.Para("Several unrelated words make a good passphrase: long, and easy to type. It is not a recovery phrase: choose something new. If you forget it, the keys on this stick can only be recovered from their recovery phrases.", nil),
			Validate: keystore.PassphraseProblem,
		})
		if !ok {
			return "", false
		}
		second, ok := ui.Input(title, tui.InputOpts{Label: "Type it again", Mask: true})
		if !ok {
			continue
		}
		if first == second {
			return first, true
		}
		ui.Message(title, ui.Para("The two did not match. Try again.", tui.Red), "")
	}
}

// unlockIntro is the text above the unlock screen's passphrase input: the
// banner, where it fits, then the note, if any. The input's own label says
// what to type.
func unlockIntro(ui *tui.UI, note []string) []string {
	body := note
	// The input below the text takes four lines, and the art a blank.
	if art := banner(ui.Cols(), ui.BodyRows()-len(body)-6); art != nil {
		body = join(art, blank, body)
	}
	return body
}

func (a *app) unlock(dir string) bool {
	ui := a.ui
	var note []string
	for {
		pass, ok := ui.Input("Unlock", tui.InputOpts{Label: "Device passphrase", Mask: true, Intro: unlockIntro(ui, note), Esc: a.offLabel()})
		if !ok {
			return false
		}
		ui.Busy("Unlock", "Checking the passphrase...")
		err := a.platform.CheckKeys()
		var ks *keystore.Keystore
		if err == nil {
			ks, err = keystore.Open(dir, pass)
		}
		if err == nil {
			ks.SetWriteGuard(a.platform.CheckKeys)
			a.ks = ks
			return true
		}
		if !errors.Is(err, keystore.ErrWrongPassphrase) {
			ui.Final("Key storage cannot be read", ui.Para(err.Error(), tui.Red), a.offLabel())
			return false
		}
		note = []string{"", tui.Red("That passphrase is not right.")}
	}
}

// ----- main menu -----------------------------------------------------------

// session runs the main menu while the keys are open. Every screen in it
// locks after the chosen auto-lock time without a key press, or on F9.
func (a *app) session() (exit Exit) {
	a.ui.Idle = a.autoLock().After
	a.ui.Hotkeys = []tui.Hotkey{a.lockKey(), a.offKey()}
	defer func() {
		a.ui.Idle = 0
		a.ui.Hotkeys = []tui.Hotkey{a.offKey()}
		if r := recover(); r != nil {
			switch r.(type) {
			case tui.Idle, locking:
				exit = lock
			default:
				panic(r)
			}
		}
	}()
	return a.mainMenu()
}

func (a *app) mainMenu() Exit {
	ui := a.ui
	last := ""
	for {
		count := len(a.ks.List())
		var items []tui.MenuItem[string]
		add := func(value, label, hint string) {
			items = append(items, tui.MenuItem[string]{Label: label, Value: value, Hint: hint})
		}
		if count > 0 {
			add("sign", "Sign a request", "Review and sign transactions or a sign-in brought over from Lute on a USB stick")
			add("accounts", fmt.Sprintf("Accounts (%d)", count), "Your accounts, new accounts, and sending addresses to Lute")
		} else {
			// Until there is an account, making one is the only thing to do.
			add("new", "Create a new account", "Generate a fresh key on this device")
			add("restore", "Restore an account", "From a 24- or 25-word recovery phrase")
		}
		// Lock and power off are F9 and F10, from any screen.
		add("device", "Device", "Updates, signed requests, passphrase and system details")
		initial := 0
		for i, it := range items {
			if it.Value == last {
				initial = i
			}
		}
		choice, _ := tui.Menu(ui, "Main menu", items, tui.MenuOpts{Initial: initial, NoEscape: true})
		last = choice
		var err error
		switch choice {
		case "sign":
			err = a.signFlow()
		case "accounts":
			err = a.accountsFlow()
		case "new":
			err = a.createFlow()
		case "restore":
			err = a.restoreFlow()
		case "device":
			var restart bool
			restart, err = a.deviceMenu()
			if restart {
				return Restart
			}
		}
		if err != nil {
			ui.Error("Something went wrong", err)
		}
	}
}

// deviceMenu holds what is used rarely. restart is true once an update has
// been installed.
func (a *app) deviceMenu() (restart bool, err error) {
	ui := a.ui
	items := []tui.MenuItem[string]{
		{Label: "Update Lute Airgap", Value: "update", Hint: "Install a newer version from the transfer stick"},
		{Label: "Signed requests", Value: "signed", Hint: "Sign one again, or delete them from the transfer stick"},
		{Label: "Auto-lock", Value: "autolock"},
		{Label: "Change passphrase", Value: "pass"},
		{Label: "About this device", Value: "about"},
	}
	last := 0
	for {
		items[2].Hint = autoLockHint(a.autoLock())
		choice, ok := tui.Menu(ui, "Device", items, tui.MenuOpts{Initial: last})
		if !ok {
			return false, nil
		}
		for i, it := range items {
			if it.Value == choice {
				last = i
			}
		}
		switch choice {
		case "update":
			if restart, err := a.updateFlow(); restart || err != nil {
				return restart, err
			}
		case "signed":
			if err := a.signedFlow(); err != nil {
				return false, err
			}
		case "autolock":
			a.chooseAutoLock()
		case "pass":
			if err := a.changePassphrase(); err != nil {
				return false, err
			}
		case "about":
			a.about()
		}
	}
}

// autoLock is the chosen time the session waits for a key before locking.
func (a *app) autoLock() autoLock { return findAutoLock(a.settings.AutoLock) }

func autoLockHint(c autoLock) string {
	if c.After == 0 {
		return "Disabled: lock with F9"
	}
	return "Locks after " + c.Label + " without a key press"
}

// chooseAutoLock lets the user pick how long an untouched session stays
// open, and applies it at once.
func (a *app) chooseAutoLock() {
	ui := a.ui
	current := a.autoLock()
	items := make([]tui.MenuItem[string], len(autoLocks))
	initial := 0
	for i, c := range autoLocks {
		items[i] = tui.MenuItem[string]{Label: c.Label, Value: c.Name}
		if c.Name == current.Name {
			initial = i
		}
	}
	items[len(items)-1].Hint = "The keys stay open until you press F9 or power off"
	// Choosing changes the setting, so it takes Enter: Right is not enough.
	choice, ok := tui.Menu(ui, "Auto-lock", items, tui.MenuOpts{
		Initial:   initial,
		EnterOnly: true,
		Intro:     ui.Para("How long the device waits without a key press before it locks the keys and asks for the passphrase again.", nil),
	})
	if !ok || choice == current.Name {
		return
	}
	// Keeping the keys open for longer takes the passphrase, so a device
	// posing as a keyboard cannot turn auto-lock off and wait.
	next := findAutoLock(choice)
	if (next.After == 0 || next.After > current.After) && current.After != 0 && !a.reauth("Auto-lock") {
		return
	}
	a.settings.AutoLock = choice
	ui.Idle = a.autoLock().After
	if err := a.saveSettings(); err != nil {
		ui.Error("The setting could not be saved", err)
	}
}

// saveSettings writes a.settings beside the keystore, once its place is
// known.
func (a *app) saveSettings() error {
	if a.dir == "" {
		return nil
	}
	return saveSettings(a.dir, a.settings)
}

func (a *app) about() {
	ui := a.ui
	paint := tui.Yellow
	if a.air.OK {
		paint = tui.Green
	}
	body := []string{"Lute Airgap signer " + Version, "", tui.Bold("Airgap")}
	for _, f := range a.air.Findings {
		body = append(body, ui.Para("- "+f, paint)...)
	}
	body = join(body, blank, []string{tui.Bold("Keys")},
		ui.Para("Stored on this stick, encrypted with AES-256-GCM under a key derived from your passphrase with Argon2id. They are never written anywhere else.", nil),
		blank, []string{tui.Bold("Transfer")},
		ui.Para(fmt.Sprintf("Requests are read from, and signatures written to, the %q folder of a second USB stick. Only signatures and public addresses ever leave this device.", format.TransferDir), nil),
		blank, []string{tui.Bold("Updates")}, ui.Para(a.trustedKeys(), nil))
	ui.Message("About this device", body, "")
}

// trustedKeys says which release keys an update must be signed with.
func (a *app) trustedKeys() string {
	if len(a.releaseKeys) == 0 {
		return "This version trusts no release key, so it cannot install updates."
	}
	ids := make([]string, len(a.releaseKeys))
	for i, k := range a.releaseKeys {
		ids[i] = k.IDString()
	}
	return fmt.Sprintf("Installed only when signed with the Lute Airgap release %s %s.", plural(len(ids), "key", "keys"), strings.Join(ids, ", "))
}

// ----- transfer stick ------------------------------------------------------

// withTransfer runs fn with a transfer volume mounted, then flushes and
// unmounts it whatever happened. done is false if the user gave up.
func (a *app) withTransfer(purpose string, fn func(platform.Volume) (bool, error)) (done bool, err error) {
	ui := a.ui
	defer a.platform.ReleaseTransfer()
	ui.Busy("Looking for the stick", "Reading USB drives...")
	volumes := a.platform.MountTransfer()
	for len(volumes) == 0 {
		retry := ui.Confirm("Insert the transfer stick", join(
			ui.Para(fmt.Sprintf("Plug in the USB stick you use to carry files to and from Lute (%s). It must be formatted as FAT32 or exFAT, which is how sticks are sold.", purpose), nil),
			blank,
			ui.Para("No such stick was found.", tui.Yellow),
		), "Look again", "Cancel")
		if !retry {
			return false, nil
		}
		ui.Busy("Looking for the stick", "Reading USB drives...")
		volumes = a.platform.MountTransfer()
	}
	volume := volumes[0]
	if len(volumes) > 1 {
		items := make([]tui.MenuItem[platform.Volume], len(volumes))
		for i, v := range volumes {
			items[i] = tui.MenuItem[platform.Volume]{Label: v.Label, Value: v}
		}
		pick, ok := tui.Menu(ui, "Which stick?", items, tui.MenuOpts{Intro: ui.Para("More than one drive is attached.", nil), EnterOnly: true})
		if !ok {
			return false, nil
		}
		volume = pick
	}
	return fn(volume)
}

func (a *app) removeNote() []string {
	if !a.platform.Appliance() {
		return nil
	}
	return a.ui.Para("The stick has been safely ejected. You can unplug it now.", tui.Bold)
}

func writeDurable(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(content); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// ----- signing -------------------------------------------------------------

// request is one transaction file on the stick. lute-<id>.json is renamed
// lute-<id>.signed.json when it is signed; both names are kept track of,
// as an interrupted signing can leave the two side by side.
type request struct {
	// stem is the path without its suffix.
	stem, name string
	// unsigned and signed say which of the two files exist.
	unsigned, signed bool
	// clean marks the menu choice that deletes the signed requests.
	clean bool
}

func (r request) unsignedPath() string { return r.stem + format.UnsignedSuffix }
func (r request) signedPath() string   { return r.stem + format.SignedSuffix }

// path is the file to read. Either holds the same transactions; the
// unsigned one is the original, if it is still there.
func (r request) path() string {
	if r.unsigned {
		return r.unsignedPath()
	}
	return r.signedPath()
}

func findRequests(volume platform.Volume) []request {
	var found []request
	for _, dir := range []string{filepath.Join(volume.Path, format.TransferDir), volume.Path} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		byStem := map[string]int{}
		for _, e := range entries {
			lower := strings.ToLower(e.Name())
			var suffix string
			// The signed suffix ends in the unsigned one, so it is tried
			// first. The prefix keeps the accounts file and others out.
			switch {
			case e.IsDir() || !strings.HasPrefix(lower, format.RequestPrefix):
				continue
			case strings.HasSuffix(lower, format.SignedSuffix):
				suffix = format.SignedSuffix
			case strings.HasSuffix(lower, format.UnsignedSuffix):
				suffix = format.UnsignedSuffix
			default:
				continue
			}
			stemName := e.Name()[:len(e.Name())-len(suffix)]
			i, ok := byStem[stemName]
			if !ok {
				i = len(found)
				byStem[stemName] = i
				found = append(found, request{stem: filepath.Join(dir, stemName)})
			}
			if suffix == format.SignedSuffix {
				found[i].signed, found[i].name = true, e.Name()
			} else {
				found[i].unsigned = true
				if found[i].name == "" {
					found[i].name = e.Name()
				}
			}
		}
	}
	// Unsigned requests first: they are what the user came for.
	sort.SliceStable(found, func(i, j int) bool { return !found[i].signed && found[j].signed })
	return found
}

// saveSigned writes the signed file and then removes the unsigned one, so
// that one file is left for the request. The signed file is written beside
// and renamed into place: when signing again, it replaces the only copy.
func saveSigned(r request, content []byte) error {
	tmp := r.signedPath() + ".tmp"
	if err := writeDurable(tmp, content); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, r.signedPath()); err != nil {
		os.Remove(tmp)
		return err
	}
	// Left behind, it would only be listed as signed with the other.
	_ = os.Remove(r.unsignedPath())
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// readRequest reads the file of a request, whether signed or not.
func readRequest(r request) ([]byte, error) {
	info, err := os.Stat(r.path())
	if err != nil {
		return nil, err
	}
	if info.Size() > format.MaxFileBytes {
		return nil, fmt.Errorf("%s is too big to be a signing request", review.Printable(r.name, 70))
	}
	return os.ReadFile(r.path())
}

// kindHint says what a request asks for, from the format its file declares.
func kindHint(r request) string {
	raw, err := readRequest(r)
	if err != nil {
		return ""
	}
	switch format.Kind(raw) {
	case format.DataFormat:
		return "A sign-in"
	case format.TxnsFormat:
		return "Transactions"
	}
	return ""
}

// signedResult is what the closing message of a signing needs.
type signedResult struct {
	count int
	name  string
	// signIn is the domain of a sign-in, "" for transactions.
	signIn string
}

// signRequest reviews a request and, on an explicit yes, signs it and saves
// it as the signed file. done is false if the user rejected it. The file's
// contents say whether it holds transactions or a sign-in.
func (a *app) signRequest(r request) (res signedResult, done bool, err error) {
	raw, err := readRequest(r)
	if err != nil {
		return res, false, err
	}
	if format.Kind(raw) == format.DataFormat {
		return a.signDataRequest(r, raw)
	}
	req, err := format.ParseRequest(raw)
	if err != nil {
		return res, false, err
	}
	own := map[string]string{}
	for _, k := range a.ks.List() {
		own[k.Addr] = k.Name
	}
	rv := review.Review(req, review.Context{Own: own})
	if !a.reviewScreens(r.name, rv) {
		return res, false, nil
	}
	a.ui.Busy("Signing", "Signing with your keys. Falcon keys take a few seconds...")
	stxns, err := core.Sign(a.ks, req, rv)
	if err != nil {
		return res, false, err
	}
	if err := saveSigned(r, format.BuildSigned(req, stxns)); err != nil {
		return res, false, err
	}
	return signedResult{count: rv.SignCount, name: review.Printable(filepath.Base(r.signedPath()), 70)}, true, nil
}

// signDataRequest is signRequest for a sign-in (an ARC-60 data request).
func (a *app) signDataRequest(r request, raw []byte) (res signedResult, done bool, err error) {
	req, err := format.ParseData(raw)
	if err != nil {
		return res, false, err
	}
	m, rv, err := core.ReviewData(a.ks, req)
	if err != nil {
		return res, false, err
	}
	if !a.dataScreen(r.name, rv) {
		return res, false, nil
	}
	a.ui.Busy("Signing", "Signing with your key. Falcon keys take a few seconds...")
	sig, err := core.SignData(a.ks, m, rv)
	if err != nil {
		return res, false, err
	}
	if err := saveSigned(r, format.BuildSignedData(req, sig)); err != nil {
		return res, false, err
	}
	return signedResult{count: 1, name: review.Printable(filepath.Base(r.signedPath()), 70), signIn: review.Printable(req.Domain, 255)}, true, nil
}

// signedNote says where the signatures are, that the stick can come out,
// and what to do with it in Lute.
func (a *app) signedNote(res signedResult) {
	note := fmt.Sprintf("%d %s signed. The request on the transfer stick is now %s, with %s.",
		res.count, plural(res.count, "transaction", "transactions"),
		res.name, plural(res.count, "its signature", "their signatures"))
	if res.signIn != "" {
		note = fmt.Sprintf("Sign-in to %s signed. The request on the transfer stick is now %s, with its signature.", res.signIn, res.name)
	}
	if a.platform.Appliance() {
		note += " The stick has been safely ejected: unplug it and take it to Lute."
	}
	if res.signIn != "" {
		note += " In Lute, click \"Load signed file\" to finish signing in."
	} else {
		note += fmt.Sprintf(" In Lute, click \"Load signed file\" to send %s.", plural(res.count, "it", "them"))
	}
	// It says what to do next, so it stays long enough to be read.
	// The file name is in plain light gray, apart from the green: it is
	// all that someone who knows the way needs.
	a.ui.ToastLasting(note, tui.Green, 20*time.Second, res.name)
}

// signFlow signs a request brought over from Lute. Requests already signed
// are left out: signing one again, and deleting them, are in signedFlow.
// With one request to sign there is nothing to choose, and it opens at once.
func (a *app) signFlow() error {
	ui := a.ui
	var res signedResult
	done, err := a.withTransfer("with the request to sign", func(volume platform.Volume) (bool, error) {
		_ = os.MkdirAll(filepath.Join(volume.Path, format.TransferDir), 0o755)
		var todo []request
		nSigned := 0
		for _, r := range findRequests(volume) {
			if r.signed {
				nSigned++
			} else {
				todo = append(todo, r)
			}
		}
		if len(todo) == 0 {
			body := join(
				ui.Para(fmt.Sprintf("There is no request to sign on %s.", volume.Label), nil),
				blank,
				ui.Para(fmt.Sprintf("In Lute, start the transaction or sign-in from your Airgap account, choose \"Save request\", and save it into the %q folder on the stick. Its name is like %s.", format.TransferDir, format.RequestPrefix+"k3m9x2pq7h"+format.UnsignedSuffix), nil),
			)
			if nSigned > 0 {
				body = join(body, blank, ui.Para(fmt.Sprintf("The stick holds %d signed %s. To sign one again, or to delete them, choose Device, then Signed requests.", nSigned, plural(nSigned, "request", "requests")), nil))
			}
			ui.Message("No requests to sign", body, "")
			return false, nil
		}
		pick := todo[0]
		if len(todo) > 1 {
			items := make([]tui.MenuItem[request], len(todo))
			for i, r := range todo {
				items[i] = tui.MenuItem[request]{Label: review.Printable(r.name, 70), Value: r, Hint: kindHint(r)}
			}
			var ok bool
			if pick, ok = tui.Menu(ui, "Choose a request", items, tui.MenuOpts{}); !ok {
				return false, nil
			}
		}
		var signed bool
		var err error
		res, signed, err = a.signRequest(pick)
		return signed, err
	})
	if err != nil || !done {
		return err
	}
	a.signedNote(res)
	return nil
}

// signedFlow is for the requests already signed: signing one again, which
// is rarely needed, or deleting them all from the stick.
func (a *app) signedFlow() error {
	ui := a.ui
	var res signedResult
	resigned := false
	_, err := a.withTransfer("with the signed requests", func(volume platform.Volume) (bool, error) {
		for {
			var signed []request
			for _, r := range findRequests(volume) {
				if r.signed {
					signed = append(signed, r)
				}
			}
			if len(signed) == 0 {
				ui.Message("No signed requests", ui.Para(fmt.Sprintf("There are no signed requests on %s.", volume.Label), nil), "")
				return false, nil
			}
			n := len(signed)
			items := []tui.MenuItem[request]{{
				Label: fmt.Sprintf("Delete the %d signed %s from the stick", n, plural(n, "request", "requests")),
				Value: request{clean: true},
			}}
			for _, r := range signed {
				items = append(items, tui.MenuItem[request]{Label: review.Printable(r.name, 70), Value: r, Hint: "Review and sign again"})
			}
			pick, ok := tui.Menu(ui, "Signed requests", items, tui.MenuOpts{})
			if !ok {
				return false, nil
			}
			if pick.clean {
				if a.deleteSigned(signed) {
					return true, nil
				}
				continue
			}
			var err error
			res, resigned, err = a.signRequest(pick)
			return resigned, err
		}
	})
	if err == nil && resigned {
		a.signedNote(res)
	}
	return err
}

// deleteSigned removes signed requests, signatures and all, from the
// transfer stick, once the user agrees. It is true once all are gone. A
// signature that has not been sent yet can be sent by whoever holds the
// stick until it expires, and the rest is a record of the user's
// transactions, so neither should be carried around.
func (a *app) deleteSigned(signed []request) bool {
	ui := a.ui
	n := len(signed)
	if !ui.Confirm("Delete signed requests?", join(
		ui.Para(fmt.Sprintf("This deletes %d signed %s from the transfer stick.", n, plural(n, "request", "requests")), nil),
		blank,
		ui.Para("Once Lute has sent a transaction, its file is of no further use. Until then, anyone holding the stick could send it, and afterwards the file is still a record of your transactions.", nil),
		blank,
		ui.Para("If you have not sent one of them yet, deleting it means starting that transaction again in Lute.", tui.Yellow),
	), "Delete", "Keep them") {
		return false
	}
	failed := 0
	for _, r := range signed {
		for _, p := range []string{r.signedPath(), r.unsignedPath()} {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				failed++
			}
		}
	}
	if failed > 0 {
		ui.Step("Not all deleted", ui.Para(fmt.Sprintf("%d %s could not be deleted. The stick may be write-protected.", failed, plural(failed, "file", "files")), tui.Yellow), "")
		return false
	}
	ui.Toast(fmt.Sprintf("%d signed %s deleted from the transfer stick.", n, plural(n, "request", "requests")), tui.Green)
	return true
}

// signCode returns six random digits.
func signCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err) // the kernel generator is gone; nothing is safe
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// reviewScreens shows the request one transaction to a screen, the first
// headed by what the request is as a whole, and takes the decision on the
// last. It is true only on an explicit yes.
func (a *app) reviewScreens(name string, rv review.File) bool {
	ui := a.ui
	n := len(rv.Txns)
	// Danger warnings need "yes" to sign; cautions are shown, in yellow,
	// and need nothing more.
	dangers := core.Dangers(rv)
	cautions := core.Flagged(rv) - dangers
	var unknown func(string) string
	if !rv.Network.Known {
		unknown = tui.Yellow
	}
	fee := review.FormatAmount(rv.FeeToSign, 6) + " " + rv.Network.Unit
	overview := join(a.labeled("Request", review.Printable(name, 60), nil),
		a.labeled("Network", rv.Network.Name, unknown))
	overview = append(overview,
		fmt.Sprintf("To sign     %d of %d %s, with keys on this device", rv.SignCount, n, plural(n, "transaction", "transactions")),
		"Total fee   "+fee,
	)
	if len(rv.Warnings) > 0 {
		overview = append(overview, "", tui.Bold("WARNINGS"))
		overview = append(overview, a.warningLines(rv.Warnings)...)
	}

	if rv.SignCount == 0 {
		overview = join(overview, blank, ui.Para("Nothing in this request can be signed by this device: none of its accounts is asked to sign.", tui.Yellow))
		ui.Message("Nothing to sign", overview, "")
		return false
	}

	var summary []string
	switch {
	case dangers > 0:
		summary = ui.Para(fmt.Sprintf("This request raised %d %s in red. Sign only if you understand and intend each one.", dangers, plural(dangers, "warning", "warnings")), tui.Red)
	case cautions > 0:
		summary = ui.Para(fmt.Sprintf("This request raised %d %s in yellow. Check %s before you sign.", cautions, plural(cautions, "caution", "cautions"), plural(cautions, "it", "them")), tui.Yellow)
	}
	rule := tui.Dim(strings.Repeat("-", ui.Cols()))
	// Tab shows a transaction raw, as Lute's "View raw" does, and back.
	raw := map[int]bool{}

	for i := 0; i < n; {
		last := i+1 == n
		body := a.txnLines(rv.Txns[i], raw[i])
		if i == 0 {
			body = join(overview, []string{"", rule, ""}, body)
		}
		// On the last screen Enter signs outright, unless the decision
		// needs more than a key: then it leads to where that is asked.
		signHere := last && dangers == 0 && a.platform.KeyboardSuspect() == ""
		if last {
			body = join(body, []string{"", rule}, summary)
			if signHere {
				body = join(body, ui.Para(fmt.Sprintf("Enter signs %d %s. Esc rejects the request.", rv.SignCount, plural(rv.SignCount, "transaction", "transactions")), tui.Bold))
			}
		}
		next := "Next transaction"
		switch {
		case signHere:
			next = "Sign"
		case last:
			next = "Continue"
		}
		// Right moves on like Enter, but never signs; Left goes to the
		// previous transaction, or out like Esc from the first.
		enterKey := "Right/Enter"
		if signHere {
			enterKey = "Enter"
		}
		hints := []tui.Hint{{Key: enterKey, Action: next}}
		escKey := "Left/Esc"
		if i > 0 {
			hints = append(hints, tui.Hint{Key: "Left", Action: "Previous"})
			escKey = "Esc"
		}
		esc := "Cancel"
		if last {
			esc = "Reject"
		}
		hints = append(hints, tui.Hint{Key: escKey, Action: esc})
		view := "Show raw"
		if raw[i] {
			view = "Show summary"
		}
		hints = append(hints, tui.Hint{Key: "Tab", Action: view})
		keys := []tui.KeyName{tui.KeyEnter, tui.KeyLeft, tui.KeyEscape, tui.KeyTab}
		if !signHere {
			// Right moves on like Enter, but never signs.
			keys = append(keys, tui.KeyRight)
		}
		if last {
			// The last screen decides: keys typed before it came are not
			// an answer to it.
			ui.Discard()
		}
		key := ui.Pager(
			fmt.Sprintf("Transaction %d of %d: %s", i+1, n, rv.Txns[i].Kind),
			body,
			tui.PagerOpts{Hints: hints, Keys: keys, MustReachEnd: true, EnterOnly: true})
		switch {
		case key == tui.KeyTab:
			raw[i] = !raw[i]
		case key == tui.KeyEscape:
			return false
		case key == tui.KeyLeft:
			// Left on the first screen goes back out, as Esc does.
			if i == 0 {
				return false
			}
			i--
		case last && signHere:
			// A keyboard that came, typed and went since the screen was
			// drawn has left a doubt: then the code decides.
			if a.platform.KeyboardSuspect() != "" {
				return a.decide(join(overview, blank, summary), false)
			}
			return true
		case last:
			return a.decide(join(overview, blank, summary), dangers > 0)
		default:
			i++
		}
	}
	return false
}

// dataScreen shows a sign-in on one screen and takes the decision, as
// reviewScreens does for transactions. It is true only on an explicit yes.
func (a *app) dataScreen(name string, rv review.Data) bool {
	ui := a.ui
	dangers := 0
	for _, w := range rv.Warnings {
		if w.Severity == review.Danger {
			dangers++
		}
	}
	overview := join(a.labeled("Request", review.Printable(name, 60), nil), blank)
	overview = append(overview, ui.Para(rv.Headline, tui.Bold)...)
	overview = append(overview, ui.Para("Signing proves to the site that you hold this account's key. It moves no funds and is not a transaction.", tui.Dim)...)
	if rv.Status != review.Sign {
		body := join(overview, blank, ui.Para("Nothing in this request can be signed by this device: it does not hold the key asked to sign.", tui.Yellow),
			blank, a.addressBlock(rv.Signer))
		ui.Message("Nothing to sign", body, "")
		return false
	}
	var summary []string
	if len(rv.Warnings) > 0 {
		summary = append(summary, tui.Bold("CHECK"))
		summary = append(summary, a.warningLines(rv.Warnings)...)
	}
	rule := tui.Dim(strings.Repeat("-", ui.Cols()))
	signHere := dangers == 0 && a.platform.KeyboardSuspect() == ""
	raw := false
	for {
		body := join(overview, blank, summary, []string{"", rule, ""})
		if raw {
			body = join(body, rawLines(rv.Raw, ui.Cols()))
		} else {
			body = join(body, a.fieldLines(rv.Fields))
		}
		body = join(body, []string{"", rule})
		next := "Continue"
		if signHere {
			next = "Sign"
			body = join(body, ui.Para("Enter signs the sign-in. Esc rejects the request.", tui.Bold))
		}
		view := "Show raw"
		if raw {
			view = "Show summary"
		}
		ui.Discard()
		key := ui.Pager("Sign-in", body, tui.PagerOpts{
			Hints:        []tui.Hint{{Key: "Enter", Action: next}, {Key: "Esc", Action: "Reject"}, {Key: "Tab", Action: view}},
			Keys:         []tui.KeyName{tui.KeyEnter, tui.KeyEscape, tui.KeyTab},
			MustReachEnd: true, EnterOnly: true})
		switch {
		case key == tui.KeyTab:
			raw = !raw
		case key == tui.KeyEscape:
			return false
		case signHere:
			if a.platform.KeyboardSuspect() != "" {
				return a.decide(join(overview, blank, summary), false)
			}
			return true
		default:
			return a.decide(join(overview, blank, summary), dangers > 0)
		}
	}
}

// decide asks for the signature when Enter on its own will not do: a
// request that raised warnings needs the word "yes", so that it cannot be
// agreed to by leaning on a key; and a keyboard that may not be the user's
// needs a code that is only on the screen, which something that can type
// but cannot see is unable to give. Each gets one try: a wrong answer
// rejects the request.
//
// Keys typed before the question appears are thrown away, and the keyboard
// is looked at again once the answer is in: a doubt raised while it was
// typed turns a yes or an Enter into a request for the code.
func (a *app) decide(summary []string, warned bool) bool {
	ui := a.ui
	ui.Discard()
	if reason := a.platform.KeyboardSuspect(); reason != "" {
		code := signCode()
		summary = join(summary, blank,
			ui.Para(reason+" To be sure it is you who is signing, a code is needed.", tui.Yellow),
			blank, []string{"To sign, type this code:   " + tui.Bold(code[:3]+" "+code[3:])})
		typed, ok := ui.Input("Sign?", tui.InputOpts{Label: "Code", Intro: summary, MaxLength: 8, Esc: "Reject"})
		if !ok {
			return false
		}
		if strings.Join(strings.Fields(typed), "") == code {
			return true
		}
		ui.Message("Not signed", ui.Para("That was not the code, so nothing was signed. Open the request again if you want to sign it.", tui.Yellow), "")
		return false
	}
	if warned {
		typed, ok := ui.Input("Sign?", tui.InputOpts{Label: "Type yes to sign", Intro: summary, MaxLength: 8, Esc: "Reject"})
		if !ok {
			return false
		}
		if strings.EqualFold(strings.TrimSpace(typed), "yes") {
			if a.platform.KeyboardSuspect() != "" {
				return a.decide(summary, warned)
			}
			return true
		}
		ui.Message("Not signed", ui.Para("You did not type yes, so nothing was signed. Open the request again if you want to sign it.", tui.Yellow), "")
		return false
	}
	// The keyboard was suspect when the last screen was drawn, and no
	// longer is: Enter there said Continue, not Sign, so ask once more.
	if ui.Pager("Sign?", summary, tui.PagerOpts{Hints: []tui.Hint{{Key: "Enter", Action: "Sign"}, {Key: "Esc", Action: "Reject"}}, EnterOnly: true}) != tui.KeyEnter {
		return false
	}
	if a.platform.KeyboardSuspect() != "" {
		return a.decide(summary, warned)
	}
	return true
}

// labeled lays out a field of the review overview: its label in a
// 12-column gutter, and its value wrapped beside it, so that a value from
// the request, however long or wide, stays on the screen.
func (a *app) labeled(label, value string, paint func(string) string) []string {
	const gutter = "            "
	lines := tui.Wrap(value, a.ui.Cols(), gutter)
	for i, l := range lines {
		l = strings.TrimPrefix(l, gutter)
		if paint != nil {
			l = paint(l)
		}
		head := gutter
		if i == 0 {
			head = label + gutter[len(label):]
		}
		lines[i] = head + l
	}
	return lines
}

// warningLines shows warnings by severity: dangers in red, cautions in
// yellow.
func (a *app) warningLines(ws []review.Warning) []string {
	var lines []string
	for _, w := range ws {
		color := tui.Yellow
		if w.Severity == review.Danger {
			color = tui.Red
		}
		lines = append(lines, a.ui.Para("! "+w.Text, color)...)
	}
	return lines
}

// txnLines shows a transaction: its headline, what this device does with
// it and its warnings, then its fields, or with raw set the transaction
// itself as JSON. The warnings stay in either view.
func (a *app) txnLines(t review.Txn, raw bool) []string {
	ui := a.ui
	lines := append(ui.Para(t.Headline, tui.Bold), "")
	switch t.Status {
	case review.Sign:
		lines = append(lines, tui.Green("This device will sign this transaction."))
	case review.NoKey:
		lines = append(lines, ui.Para("Will NOT be signed: no key on this device for its signer.", tui.Yellow)...)
	default:
		lines = append(lines, ui.Para("Shown for context only. It is part of the request but signed by someone else.", tui.Dim)...)
	}
	if t.Group != nil {
		lines = append(lines, ui.Para(fmt.Sprintf("Part %d of %d in an atomic group: all of them happen, or none.", t.Group.Position, t.Group.Size), tui.Dim)...)
	}
	if len(t.Warnings) > 0 {
		lines = append(lines, "")
		lines = append(lines, a.warningLines(t.Warnings)...)
	}
	lines = append(lines, "")
	if raw {
		return append(lines, rawLines(t.Raw, ui.Cols())...)
	}
	return append(lines, a.fieldLines(t.Fields)...)
}

// fieldLines shows labeled values, addresses whole on lines of their own.
func (a *app) fieldLines(fields []review.Field) []string {
	ui := a.ui
	var lines []string
	for _, f := range fields {
		if f.Address {
			// The name of one of this device's accounts goes beside the
			// label, wrapped like any other text: a long name must not run
			// past the edge.
			text := f.Label
			if f.Name != "" {
				text += fmt.Sprintf("  %q, an account on this device", f.Name)
			}
			label := tui.Wrap(text, ui.Cols(), "    ")
			label[0] = tui.Cyan(f.Label) + label[0][4+len(f.Label):]
			lines = append(lines, label...)
			for _, l := range tui.AddressLines(f.Value, ui.Cols()-4) {
				lines = append(lines, "    "+l)
			}
			continue
		}
		wrapped := tui.Wrap(f.Label+": "+review.Printable(f.Value, 4096), ui.Cols(), "    ")
		// The first line starts at the margin, with its label colored.
		wrapped[0] = tui.Cyan(f.Label) + wrapped[0][4+len(f.Label):]
		lines = append(lines, wrapped...)
	}
	return lines
}

// rawLines fits the raw JSON to cols, keeping its indentation: a line too
// long is cut, and goes on two spaces further in than it started.
// review.Raw is printable ASCII, so a byte is a column.
func rawLines(raw string, cols int) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		pad := strings.Repeat(" ", len(line)-len(strings.TrimLeft(line, " "))+2)
		// Every cut takes more than the pad it adds, so this ends.
		room := max(cols, len(pad)+8)
		for len(line) > room {
			out = append(out, line[:room])
			line = pad + line[room:]
		}
		out = append(out, line)
	}
	return out
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// ----- accounts ------------------------------------------------------------

func (a *app) addressBlock(addr string) []string {
	lines := []string{tui.Cyan("Address")}
	for _, l := range tui.AddressLines(addr, a.ui.Cols()-4) {
		lines = append(lines, "    "+l)
	}
	return lines
}

func (a *app) accountLines(k keystore.Meta) []string {
	lines := tui.Wrap(review.Printable(k.Name, 64), a.ui.Cols(), "       ")
	lines[0] = "Name   " + strings.TrimPrefix(lines[0], "       ")
	lines = append(lines, "Type   "+k.Type.Label())
	if k.Path != nil {
		lines = append(lines, "Path   "+k.Path.String())
	}
	return join(append(lines, ""), a.addressBlock(k.Addr))
}

// typeHint is how an account's kind is shown in a list: an HD account's
// place under its phrase as well.
func typeHint(k keystore.Meta) string {
	if k.Path != nil {
		return k.Type.Label() + " " + k.Path.String()
	}
	return k.Type.Label()
}

func (a *app) accountsFlow() error {
	ui := a.ui
	for {
		list := a.ks.List()
		if len(list) == 0 {
			return nil
		}
		items := make([]tui.MenuItem[string], len(list), len(list)+3)
		for i, k := range list {
			items[i] = tui.MenuItem[string]{
				// The name gives way, not the address: 22 columns are the
				// address's and the gap, 4 the menu's own.
				Label: fmt.Sprintf("%s   %s...%s", tui.Cut(review.Printable(k.Name, 40), ui.Cols()-26), k.Addr[:8], k.Addr[len(k.Addr)-8:]),
				Value: k.Addr,
				Hint:  typeHint(k),
			}
		}
		// After the accounts, what can be done with them. An address is
		// never one of these values.
		items = append(items,
			tui.MenuItem[string]{Label: "Create a new account", Value: "+new"},
			tui.MenuItem[string]{Label: "Restore an account", Value: "+restore"},
			// Writes at once, so it takes Enter.
			tui.MenuItem[string]{Label: "Send accounts to Lute", Value: "+export", Hint: "Writes the public addresses to the transfer stick", EnterOnly: true},
		)
		pick, ok := tui.Menu(ui, "Accounts", items, tui.MenuOpts{})
		if !ok {
			return nil
		}
		switch pick {
		case "+new":
			return a.createFlow()
		case "+restore":
			return a.restoreFlow()
		case "+export":
			return a.exportFlow()
		}
		if err := a.accountFlow(pick); err != nil {
			return err
		}
	}
}

func (a *app) accountFlow(addr string) error {
	ui := a.ui
	for {
		k, ok := a.ks.Get(addr)
		if !ok {
			return nil
		}
		actions := []tui.MenuItem[string]{
			{Label: "Back", Value: "back", EnterOnly: true},
			{Label: "Rename", Value: "rename"},
			{Label: "Show recovery phrase", Value: "phrase"},
		}
		if k.Type == keys.XHD {
			actions = append(actions, tui.MenuItem[string]{Label: "Add an account from this phrase", Value: "derive",
				Hint: "Another account of the same 24 words, with no new words to write down"})
		}
		actions = append(actions, tui.MenuItem[string]{Label: "Remove from this device", Value: "remove"})
		action, ok := tui.Menu(ui, "Account", actions, tui.MenuOpts{Intro: a.accountLines(k)})
		if !ok || action == "back" {
			return nil
		}
		switch action {
		case "rename":
			// A name is what a review shows for one of the device's own
			// accounts, so a device posing as a keyboard must not be able
			// to swap two of them: it cannot type the passphrase.
			if name, ok := a.askName(k.Name, addr); ok && name != k.Name && a.reauth("Rename account") {
				if err := a.ks.Rename(addr, name); err != nil {
					return err
				}
			}
		case "phrase":
			if !a.reauth("Show recovery phrase") {
				continue
			}
			seed, err := a.ks.Seed(addr)
			if err != nil {
				return err
			}
			mn, err := keys.SeedToMnemonic(k.Type, seed)
			wipe(seed)
			if err != nil {
				return err
			}
			a.showPhrase(strings.Fields(mn), k.Type)
		case "derive":
			if err := a.deriveFlow(k); err != nil {
				return err
			}
		case "remove":
			others, err := a.ks.SamePhrase(addr)
			if err != nil {
				return err
			}
			intro := join(a.accountLines(k), blank,
				ui.Para("This erases the key from the stick. The account and its funds stay on the blockchain, but you will only be able to sign for it again by restoring it from its "+fmt.Sprint(k.Type.Words())+"-word recovery phrase. If you do not have that phrase on paper, STOP.", tui.Red))
			if len(others) > 0 {
				intro = join(intro, blank, ui.Para(core.SamePhraseNote(others, "stick"), tui.Yellow))
			}
			_, ok := ui.Input("Remove account", tui.InputOpts{
				Label:     "Type REMOVE to confirm, or press Esc",
				Intro:     intro,
				MaxLength: 8,
				Validate: func(v string) string {
					if strings.ToUpper(strings.TrimSpace(v)) == "REMOVE" {
						return ""
					}
					return "Type the word REMOVE, or press Esc"
				},
			})
			// A device posing as a keyboard could type REMOVE; it cannot
			// type the passphrase.
			if ok && a.reauth("Remove account") {
				return a.ks.Remove(addr)
			}
		}
	}
}

// reauth asks for the passphrase again, before showing secrets or changing
// what the keystore holds.
func (a *app) reauth(title string) bool {
	ui := a.ui
	pass, ok := ui.Input(title, tui.InputOpts{Label: "Device passphrase", Mask: true, Intro: ui.Para("Type your passphrase again to continue.", nil)})
	if !ok {
		return false
	}
	ui.Busy(title, "Checking the passphrase...")
	if a.ks.Verify(pass) {
		return true
	}
	ui.Message(title, ui.Para("That passphrase is not right.", tui.Red), "")
	return false
}

// askName asks for an account's name. except is the account being renamed,
// "" for a new one: no two accounts may share a name, so that one planted
// beside another cannot pass for it in a review.
func (a *app) askName(initial, except string) (string, bool) {
	name, ok := a.ui.Input("Account name", tui.InputOpts{
		Label:     "Name",
		Initial:   initial,
		MaxLength: keystore.MaxName,
		Intro:     a.ui.Para("A name to tell your accounts apart, such as Savings. It is also shown in Lute.", nil),
		Validate: func(v string) string {
			if err := keystore.CheckName(v); err != nil {
				return err.Error()
			}
			if a.ks.NameInUse(v, except) {
				return "Another account has that name"
			}
			return ""
		},
	})
	return strings.TrimSpace(name), ok
}

// defaultName is the first "Account N" not in use, counting from the
// number of accounts.
func (a *app) defaultName() string {
	for n := len(a.ks.List()) + 1; ; n++ {
		if name := fmt.Sprintf("Account %d", n); !a.ks.NameInUse(name, "") {
			return name
		}
	}
}

func (a *app) askType(title string, restoring bool) (keys.Type, bool) {
	ui := a.ui
	intro := ui.Para("What kind of key should protect this account?", nil)
	if restoring {
		// Lute Airgap is where phrases are made, not where they are kept
		// safe after the fact: a phrase that was ever online stays exposed.
		intro = join(
			ui.Para("Restore only a phrase that Lute Airgap made, on this device or another. A phrase from an online wallet is not made safe by moving it here, as it has been online already: create a new account here and move the funds, or rekey, to it instead. Ledger recovery phrases are not supported.", tui.Yellow),
			blank,
			ui.Para("Which kind of account does the phrase belong to? HD phrases have 24 words. The same 25 words give a different address as Falcon25 and as Algo25, so pick the one you used when the account was created.", nil),
		)
	}
	return tui.Menu(ui, title, []tui.MenuItem[keys.Type]{
		{Label: keys.Falcon25.Label(), Value: keys.Falcon25,
			Hint: "A Falcon-1024 key, designed to stay secure against quantum computers. Transactions cost a little more in fees because the signatures are larger. 25 words."},
		{Label: keys.Algo25.Label(), Value: keys.Algo25,
			Hint: "The standard Algorand account, an Ed25519 key. Smallest fees, but not quantum-resistant. 25 words."},
		{Label: keys.XHD.Label(), Value: keys.XHD,
			Hint: "Like Algo25, but one phrase holds many accounts. Not quantum-resistant. 24 words."},
	}, tui.MenuOpts{Intro: intro})
}

// showPhrase shows the words to copy down. It is false when the user
// presses Esc to leave.
func (a *app) showPhrase(words []string, t keys.Type) bool {
	ui := a.ui
	k := ui.Pager("Recovery phrase", join(
		ui.Para(fmt.Sprintf("Write these %d words on paper, in order, with their numbers. Anyone who has them controls the account; if you lose them and this stick, the account is gone.", len(words)), tui.Yellow),
		ui.Para("Do not photograph them or type them into a phone or an online computer.", nil),
		blank,
		ui.WordGrid(words, len(words)),
		blank,
		ui.Para(fmt.Sprintf("Account type: %s. Note this next to the words.", t.Label()), nil),
	), tui.PagerOpts{Hints: []tui.Hint{{Key: "Enter", Action: "Written down"}, {Key: "Esc", Action: "Cancel"}}})
	return k != tui.KeyEscape
}

func randomIndex(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}
	return int(v.Int64())
}

// quizPhrase asks for three of the words back. It is true when all are right.
func (a *app) quizPhrase(words []string) bool {
	ui := a.ui
	picked := map[int]bool{}
	for len(picked) < 3 {
		picked[randomIndex(len(words))] = true
	}
	var picks []int
	for i := range picked {
		picks = append(picks, i)
	}
	sort.Ints(picks)
	for _, i := range picks {
		answer, ok := ui.Input("Check your copy", tui.InputOpts{
			Label:     fmt.Sprintf("Word number %d", i+1),
			MaxLength: 12,
			Intro:     ui.Para("To make sure the phrase on your paper is right, type the words asked for. Esc shows the phrase again.", nil),
		})
		if !ok {
			return false
		}
		if strings.ToLower(strings.TrimSpace(answer)) != words[i] {
			ui.Message("Check your copy", ui.Para(fmt.Sprintf("That is not word %d. Check your paper against the screen.", i+1), tui.Red), "")
			return false
		}
	}
	return true
}

func (a *app) created(meta keystore.Meta) {
	ui := a.ui
	// An HD phrase's first account, just created or restored: its other
	// accounts need no new words, but only the account's own menu says so.
	var more []string
	if meta.Type == keys.XHD && meta.Path != nil && *meta.Path == (keys.Path{}) {
		more = join(blank, ui.Para("For more accounts of the same 24 words, choose Accounts, pick this one, then \"Add an account from this phrase\".", nil))
	}
	ui.Step("Account ready", join(
		[]string{tui.Green("The key is saved on this stick."), ""},
		a.accountLines(meta),
		blank,
		ui.Para("To use it, choose Accounts, then \"Send accounts to Lute\", then add an Airgap account in Lute from the file it writes.", nil),
		more,
	), "")
}

func (a *app) createFlow() error {
	for {
		t, ok := a.askType("Create a new account", false)
		if !ok {
			return nil
		}
		if done, err := a.createKey(t); done || err != nil {
			return err
		}
		// Back from the phrase, to the choice of key. Nothing has been saved,
		// so going back loses nothing but the words, and those are worth less
		// than a question: say so instead. Going on makes a fresh key.
		a.ui.Toast("Account not created. The new key was thrown away, so those words will never control an account: destroy any copy of them you made.", nil)
	}
}

// createKey makes a key of type t and saves it once its phrase has been
// written down and checked. done is false if the user went back from the
// phrase.
func (a *app) createKey(t keys.Type) (done bool, err error) {
	ui := a.ui
	ui.Busy("Generating", "Generating your key...")
	seed, err := entropy.NewSeed(a.timings, nil)
	if err != nil {
		return false, err
	}
	defer wipe(seed)
	mn, err := keys.SeedToMnemonic(t, seed)
	if err != nil {
		return false, err
	}
	addr, _, err := keys.PublicInfo(t, seed, keys.Path{})
	if err != nil {
		return false, err
	}
	words := strings.Fields(mn)
	if prev := ui.Idle; prev > 0 && prev < phraseIdleLock {
		ui.Idle = phraseIdleLock
		defer func() { ui.Idle = prev }()
	}
	for {
		if !a.showPhrase(words, t) {
			return false, nil
		}
		if a.quizPhrase(words) {
			break
		}
	}
	name, ok := a.askName(a.defaultName(), "")
	if !ok || name == "" {
		name = a.defaultName()
	}
	ui.Busy("Saving", "Encrypting and saving the key...")
	meta, err := a.ks.Add(t, seed, keys.Path{}, name)
	if err != nil {
		return false, err
	}
	if meta.Addr != addr {
		return false, errors.New("Key derivation was not repeatable")
	}
	a.created(meta)
	return true, nil
}

func (a *app) restoreFlow() error {
	ui := a.ui
	var t keys.Type
	var seed []byte
	for seed == nil {
		// Esc on the words goes back to the choice of kind.
		if t == "" {
			var ok bool
			if t, ok = a.askType("Restore an account", true); !ok {
				return nil
			}
		}
		words := ui.Words("Recovery phrase", t.Words(), wordlist.English,
			ui.Para(fmt.Sprintf("Type the %d words in order. A few letters are usually enough for each.", t.Words()), nil))
		if words == nil {
			t = ""
			continue
		}
		var err error
		if seed, err = keys.MnemonicToSeed(t, strings.Join(words, " ")); err != nil {
			ui.Error("Recovery phrase", err)
			seed = nil
		}
	}
	defer wipe(seed)
	p := keys.Path{}
	if t == keys.XHD {
		// No yes-or-no question here: someone after another account of the
		// phrase would answer no and lose the words they just typed. The
		// picker starts at the first account and steps to any other.
		var ok bool
		var err error
		for {
			p, ok, err = a.pickAccount("Restore an account", join(
				ui.Para("Choose the account of this phrase to save. Account 0 is its first. Once one is saved, add the others from it without typing the words again.", nil),
			), 0, seed)
			if err != nil {
				return err
			}
			if ok || ui.Confirm("Leave without saving?", ui.Para("The words you typed will have to be typed again.", nil), "Leave", "Stay") {
				break
			}
		}
		if !ok {
			return nil
		}
	} else {
		ui.Busy("Restoring", "Deriving the account from the phrase...")
		addr, _, err := keys.PublicInfo(t, seed, p)
		if err != nil {
			return err
		}
		if k, exists := a.ks.Get(addr); exists {
			ui.Toast(fmt.Sprintf("That account is already on this device, named %q. Nothing was changed.", review.Printable(k.Name, 40)), nil)
			return nil
		}
		// Saving is first: the words were just typed, so Enter carries on.
		if !ui.Offer("Save this account?", join(
			[]string{"Type   " + t.Label(), ""},
			a.addressBlock(addr),
			blank,
			ui.Para("If this is not the address you expected, the phrase belongs to the other kind of account. Cancel and restore it as that kind.", nil),
		), "Save it", "") {
			return nil
		}
	}
	// The words could have been typed by a device posing as a keyboard,
	// from a phrase the attacker knows: an account it could then sign for,
	// labeled as this device's own in every review. Only the owner knows
	// the passphrase.
	if !a.reauthRetry("Restore an account") {
		return nil
	}
	return a.saveAccount(t, seed, p)
}

// reauthRetry is reauth, offering another try after a wrong passphrase. It
// is false when the user gives up.
func (a *app) reauthRetry(title string) bool {
	for !a.reauth(title) {
		if !a.ui.Confirm(title, a.ui.Para("Try the passphrase again? Nothing is saved without it.", nil), "Try again", "Cancel") {
			return false
		}
	}
	return true
}

// saveAccount names the account at p of seed and saves it.
func (a *app) saveAccount(t keys.Type, seed []byte, p keys.Path) error {
	name, ok := a.askName(a.defaultName(), "")
	if !ok || name == "" {
		name = a.defaultName()
	}
	a.ui.Busy("Saving", "Encrypting and saving the key...")
	meta, err := a.ks.Add(t, seed, p, name)
	if err != nil {
		return err
	}
	a.created(meta)
	return nil
}

// deriveFlow adds another account of an HD account's phrase. It starts at
// the next account number not on this device and reaches any other.
func (a *app) deriveFlow(k keystore.Meta) error {
	ui := a.ui
	next, err := a.ks.NextAccount(k.Addr)
	if err != nil {
		return err
	}
	seed, err := a.ks.Seed(k.Addr)
	if err != nil {
		return err
	}
	defer wipe(seed)
	p, ok, err := a.pickAccount("Add an account", join(
		ui.Para("Another account of the phrase of "+review.Printable(k.Name, 40)+". It needs no new words: that phrase restores it too.", nil),
		blank,
		ui.Para(fmt.Sprintf("Account %d is the next one not on this device.", next), tui.Dim),
	), next, seed)
	if err != nil || !ok {
		return err
	}
	return a.saveAccount(keys.XHD, seed, p)
}

// accountStep is one button of pickAccount.
type accountStep int

const (
	accountUp accountStep = iota
	accountDown
	accountDone
)

// pickAccount chooses an account of the HD phrase whose seed is seed, and
// returns its path. It starts at account start and shows the account's
// number, path and address while buttons move the number one at a time,
// so nothing is typed. An account already on this device cannot be
// chosen. ok is false on Esc.
//
// The path's last level, the address index, is always 0: accounts are
// told apart by their number alone, as an index needs explaining and
// Lute Airgap makes every account it holds.
func (a *app) pickAccount(title string, intro []string, start uint32, seed []byte) (keys.Path, bool, error) {
	ui := a.ui
	p := keys.Path{Account: start}
	sel := accountDone
	for {
		addr, _, err := keys.PublicInfo(keys.XHD, seed, p)
		if err != nil {
			return keys.Path{}, false, err
		}
		var held []string
		have, exists := a.ks.Get(addr)
		if exists {
			held = ui.Para(fmt.Sprintf("Already on this device, named %q.", review.Printable(have.Name, 40)), tui.Yellow)
		}
		var items []tui.MenuItem[accountStep]
		add := func(label string, v accountStep, show bool) {
			if show {
				items = append(items, tui.MenuItem[accountStep]{Label: label, Value: v})
			}
		}
		// The number stops below 2^31, as Path.Valid says.
		add("Next account", accountUp, (keys.Path{Account: p.Account + 1}).Valid())
		add("Previous account", accountDown, p.Account > 0)
		add("Use this account", accountDone, !exists)
		// The highlight stays on the button just pressed, so Enter presses
		// it again; at 0, where "Previous account" is gone, it moves to
		// "Next account", and so it does on an account already here, where
		// "Use this account" is gone.
		want := sel
		if (want == accountDown && p.Account == 0) || (want == accountDone && exists) {
			want = accountUp
		}
		initial := 0
		for i, it := range items {
			if it.Value == want {
				initial = i
			}
		}
		lines := join(
			intro,
			blank,
			[]string{"Account   " + tui.Cyan(fmt.Sprint(p.Account)), "Path      " + p.String(), ""},
			a.addressBlock(addr),
			held,
		)
		v, ok := tui.Menu(ui, title, items, tui.MenuOpts{Intro: lines, Initial: initial, Esc: "Cancel", EnterOnly: true})
		if !ok {
			return keys.Path{}, false, nil
		}
		sel = v
		switch v {
		case accountUp:
			p.Account++
		case accountDown:
			p.Account--
		case accountDone:
			return p, true, nil
		}
	}
}

func (a *app) exportFlow() error {
	ui := a.ui
	accounts := core.Accounts(a.ks)
	done, err := a.withTransfer("to receive your account list", func(volume platform.Volume) (bool, error) {
		path := filepath.Join(volume.Path, format.TransferDir, format.AccountsFile)
		return true, writeDurable(path, format.BuildAccounts(accounts))
	})
	if err != nil || !done {
		return err
	}
	n := len(accounts)
	ui.Step("Accounts written", join(
		ui.Para(fmt.Sprintf("%d %s written to %s/%s on the stick. The file holds public addresses only: nothing in it can spend your funds.", n, plural(n, "account", "accounts"), format.TransferDir, format.AccountsFile), nil),
		blank,
		ui.Para("In Lute, choose Add account, then \"Airgap account\", and pick that file.", nil),
		blank,
		a.removeNote(),
	), "")
	return nil
}

func (a *app) changePassphrase() error {
	ui := a.ui
	if !a.reauth("Change passphrase") {
		return nil
	}
	pass, ok := a.newPassphrase("New passphrase")
	if !ok {
		return nil
	}
	ui.Busy("Change passphrase", "Re-encrypting the key storage...")
	if err := a.ks.ChangePassphrase(pass, a.kdf); err != nil {
		return err
	}
	ui.Toast("The passphrase has been changed. Type the new one from now on, every time you start this stick.", tui.Green)
	return nil
}
