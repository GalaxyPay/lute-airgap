// Package mobile is the signer's core as the Android app sees it, built
// into an Android library with gomobile bind.
//
// The rule it enforces is that Go decides and Kotlin lays out. Seeds and the
// master key never leave this package. A request is signed only as it was
// reviewed, by an id this package hands out. Auto-lock is checked here on
// every call that touches keys. The airgap policy is checked, on facts the
// app gathers fresh, by the calls that open the keys, sign, show or take
// recovery words (Setup, Unlock, Sign, RecoveryPhrase, NewKey, Restore), and
// by CheckAirgap, which the app calls on a timer and whenever the phone's
// state changes; the other calls rely on those. So a mistake in the UI
// cannot keep keys open, or sign or show a phrase on a phone that is online.
// The facts themselves are the app's word: Go cannot see the phone, only
// refuse facts that are missing.
//
// gomobile can only pass strings, byte slices, numbers, booleans, errors and
// pointers to exported structs, so structured results cross as JSON. The
// JSON shapes are the exported *JSON types in this package.
package mobile

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/GalaxyPay/lute-airgap/signer/internal/arc60"
	"github.com/GalaxyPay/lute-airgap/signer/internal/core"
	"github.com/GalaxyPay/lute-airgap/signer/internal/entropy"
	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
)

// version is set at build time, with -X …/mobile.version. It is not
// exported: gomobile would give the app a setter for it, and the update
// check compares against it.
var version = "dev"

// Version is the version of this build.
func Version() string { return version }

// The error values are not exported, so gomobile gives the app no setter
// for them; IsLocked and IsNoReview tell them apart.
var (
	// errLocked is returned by every call that needs keys once the session
	// has locked, whether by Lock, by the auto-lock, or by the policy.
	errLocked = errors.New("locked")
	// errNoReview is returned by Sign for an id that is unknown, already
	// used, or from before the last lock.
	errNoReview = errors.New("that request is no longer open; scan it again")
)

// IsLocked is true for an error saying the keys have locked.
func IsLocked(err error) bool { return errors.Is(err, errLocked) }

// IsNoReview is true for an error from Sign about a review no longer open.
func IsNoReview(err error) bool { return errors.Is(err, errNoReview) }

// phraseIdle is the least auto-lock while a new recovery phrase is being
// written down: 25 words by hand can take longer than the auto-lock, and
// locking would throw the unsaved key away.
const phraseIdle = 15 * time.Minute

// maxKDFKiB is the most Argon2id memory the app may ask for, 2 GiB: more
// would not run on the phones the app is for.
const maxKDFKiB = 2 * 1024 * 1024

// Signer is one device's keys. Its methods are safe to call from any
// thread.
type Signer struct {
	mu      sync.Mutex
	dir     string
	kdf     keystore.KDF
	keys    []release.PublicKey
	now     func() time.Time
	timings *entropy.KeyTimings
	// stretch runs Argon2id; hw then binds its output to this phone (see
	// hardware.go). deriver puts the two together.
	stretch keystore.Derive
	hw      HardwareKey
	// setup is held through Setup, so two calls cannot both find no
	// keystore and each replace the hardware key under the other's.
	setup sync.Mutex

	ks *keystore.Keystore
	// locks counts calls to lock. Unlock and Setup derive the key without
	// mu, which takes seconds; a lock in that time must win, so they open
	// the keys only if the count has not moved.
	locks    uint64
	idle     time.Duration
	deadline time.Time
	reviews  map[string]*pendingReview
	draft    *draft
}

// pendingReview is a request reviewed and not yet signed: transactions
// (req and rv) or a sign-in (msg and data).
type pendingReview struct {
	req  *format.Request
	rv   review.File
	msg  *arc60.Message
	data review.Data
	// dangers is how many danger warnings the review raised: Sign needs
	// the app to say that many were acknowledged.
	dangers int
}

// NewSigner opens the signer whose keystore lives in dataDir, the app's
// private storage. kdfMiB sets the Argon2id memory for a keystore created or
// re-encrypted here, in MiB: more than the stick's default if the app asks,
// never less, and 0 keeps the default. Give it a HardwareKey
// (SetHardwareKey) before Setup or Unlock.
func NewSigner(dataDir string, kdfMiB int) *Signer {
	kdf := keystore.DefaultKDF
	kdf.HW = keystore.HWAndroid
	if m := uint64(kdfMiB) * 1024; kdfMiB > 0 && m > uint64(kdf.M) && m <= maxKDFKiB {
		kdf.M = uint32(m)
	}
	return &Signer{
		dir: dataDir, kdf: kdf, keys: release.Keys(), now: time.Now,
		timings: entropy.NewKeyTimings(), idle: 5 * time.Minute,
		stretch: keystore.Stretch,
	}
}

// KeyDeriver runs Argon2id for a Signer, somewhere else. The app runs it in
// a short-lived process: the memory Argon2id takes is not returned to
// Android until the process that used it ends, and 512 MiB held for good is
// too much for a small phone. kdf is the keystore's KDF as JSON; pass both
// to DeriveKey in the other process. The error's message is shown to the
// user.
type KeyDeriver interface {
	DeriveKey(passphrase, kdf string) ([]byte, error)
}

// DeriveKey runs Argon2id in this process: what a KeyDeriver's other
// process calls. kdf is the JSON it was given. The hardware step comes
// after, in the app's own process.
func DeriveKey(passphrase, kdf string) ([]byte, error) {
	var k keystore.KDF
	if err := json.Unmarshal([]byte(kdf), &k); err != nil {
		return nil, errors.New("keystore file is damaged")
	}
	return keystore.Stretch(passphrase, k)
}

// SetKeyDeriver makes every passphrase check, from Setup to Delete, derive
// through d. Call it once, before any of them. nil derives in this process.
func (s *Signer) SetKeyDeriver(d KeyDeriver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d == nil {
		s.stretch = keystore.Stretch
		return
	}
	s.stretch = func(passphrase string, kdf keystore.KDF) ([]byte, error) {
		j, err := json.Marshal(kdf)
		if err != nil {
			return nil, err
		}
		return d.DeriveKey(passphrase, string(j))
	}
}

// deriver is the current Derive, Argon2id and then the hardware key, for
// calls made without holding mu.
func (s *Signer) deriver() keystore.Derive {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bind(s.stretch, s.hw)
}

// HasKeystore is true once Setup has run on this device.
func (s *Signer) HasKeystore() bool { return keystore.Exists(s.dir) }

// PassphraseProblem says what is wrong with a new passphrase, or "".
func PassphraseProblem(passphrase string) string {
	if dev && passphrase != "" {
		return ""
	}
	return keystore.PassphraseProblem(passphrase)
}

// DevBuild is true for the dev build, which accepts any passphrase: the app
// says so on every screen.
func DevBuild() bool { return dev }

// AddTiming feeds the time of a touch, in nanoseconds from any monotonic
// clock, into the entropy mixed into new keys.
func (s *Signer) AddTiming(nanos int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timings.Add(nanos)
}

// SetAutoLock sets how long the keys stay open without Touch: one to ten
// minutes. It cannot be turned off.
func (s *Signer) SetAutoLock(seconds int64) error {
	if seconds < 60 || seconds > 600 {
		return errors.New("auto-lock must be between one and ten minutes")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idle = time.Duration(seconds) * time.Second
	if s.ks != nil {
		s.touch()
	}
	return nil
}

// Setup creates the keystore and opens it. facts are the current airgap
// facts; keys are not opened on a device that fails the policy.
func (s *Signer) Setup(passphrase, facts string) error {
	if err := requireAirgap(facts); err != nil {
		return err
	}
	if p := PassphraseProblem(passphrase); p != "" {
		return errors.New(p)
	}
	s.setup.Lock()
	defer s.setup.Unlock()
	if s.HasKeystore() {
		// Checked before the hardware key is replaced, which would leave
		// the keystore there unopenable.
		return errors.New("A keystore already exists")
	}
	s.mu.Lock()
	h := s.hw
	s.mu.Unlock()
	if h == nil {
		return errNoHardware
	}
	if err := h.Create(); err != nil {
		return errors.New("This phone's secure hardware could not make a key: " + err.Error())
	}
	locks := s.lockCount()
	ks, err := keystore.CreateWith(s.dir, passphrase, s.kdf, s.deriver())
	if err != nil {
		return err
	}
	// The keystore exists now even if a lock came meanwhile: it opens with
	// the passphrase just chosen.
	return s.open(ks, locks)
}

// Unlock opens the keystore. A wrong passphrase gives keystore's "Wrong
// passphrase" error. If the keys are locked while the passphrase is being
// checked (the screen went off, say), they stay locked, and the error is
// one IsLocked recognizes.
func (s *Signer) Unlock(passphrase, facts string) error {
	if err := requireAirgap(facts); err != nil {
		return err
	}
	locks := s.lockCount()
	ks, err := keystore.OpenWith(s.dir, passphrase, s.deriver())
	if err != nil {
		return err
	}
	return s.open(ks, locks)
}

func (s *Signer) lockCount() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.locks
}

// open makes ks the open keystore, unless the keys were locked since
// lockCount returned locks.
func (s *Signer) open(ks *keystore.Keystore, locks uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks != locks {
		ks.Lock()
		return errLocked
	}
	s.lock()
	s.ks = ks
	s.reviews = map[string]*pendingReview{}
	s.touch()
	return nil
}

// Lock wipes the keys, open reviews and any unsaved new key from memory.
func (s *Signer) Lock() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lock()
}

func (s *Signer) lock() {
	s.locks++
	if s.ks != nil {
		s.ks.Lock()
	}
	s.ks = nil
	s.reviews = nil
	if s.draft != nil {
		s.draft.wipe()
		s.draft = nil
	}
}

func (s *Signer) touch() {
	idle := s.idle
	if s.draft != nil && idle < phraseIdle {
		idle = phraseIdle
	}
	s.deadline = s.now().Add(idle)
}

// expired is true once the deadline has passed by either clock. Go
// compares times by the monotonic clock, which on Android stops while the
// phone sleeps, so keys left open across a night would not expire by it
// alone; the wall clock, which keeps running, catches that. Setting the wall
// clock back cannot extend the deadline either, since the monotonic one
// still holds.
func (s *Signer) expired() bool {
	now := s.now()
	return now.After(s.deadline) || now.Round(0).After(s.deadline.Round(0))
}

// live checks the session is open and in time, and counts the call as
// activity. Callers hold mu.
func (s *Signer) live() error {
	if s.ks == nil {
		return errLocked
	}
	if s.expired() {
		s.lock()
		return errLocked
	}
	s.touch()
	return nil
}

// Touch records activity, keeping the keys open. It returns an error IsLocked recognizes when
// they have locked already, so the UI can go to the unlock screen.
func (s *Signer) Touch() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.live()
}

// Unlocked is true while the keys are open and in time. Unlike Touch it
// does not count as activity, so the UI can poll it without keeping the
// keys open; when the time is up it locks them.
func (s *Signer) Unlocked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ks == nil {
		return false
	}
	if s.expired() {
		s.lock()
		return false
	}
	return true
}

// CheckAirgap is called whenever the airgap facts change. It locks the keys
// at once if the device no longer passes the policy.
func (s *Signer) CheckAirgap(facts string) error {
	if err := requireAirgap(facts); err != nil {
		s.Lock()
		return err
	}
	return nil
}

// ----- accounts ----------------------------------------------------------

// AccountJSON is one account, as Accounts lists it.
type AccountJSON struct {
	Addr      string `json:"addr"`
	Type      string `json:"type"`
	TypeLabel string `json:"typeLabel"`
	Name      string `json:"name"`
	// Path is where an "xhd" account lies under its phrase, such as
	// m/44'/283'/0'/0/0; absent for other types.
	Path string `json:"path,omitempty"`
}

func accountJSON(m keystore.Meta) AccountJSON {
	a := AccountJSON{m.Addr, string(m.Type), m.Type.Label(), review.Printable(m.Name, 64), ""}
	if m.Path != nil {
		a.Path = m.Path.String()
	}
	return a
}

// Accounts lists the accounts on this device as a JSON array of
// AccountJSON, in the keystore's order.
func (s *Signer) Accounts() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	out := []AccountJSON{}
	for _, m := range s.ks.List() {
		out = append(out, accountJSON(m))
	}
	return marshal(out)
}

// RecoveryPhrase returns an account's recovery words, as a JSON array,
// once the passphrase has been typed again: as the stick's "Show recovery
// phrase", for writing down a phrase that was lost. facts are the airgap
// facts now: no phrase is shown on a phone that fails the policy, and the
// keys lock.
func (s *Signer) RecoveryPhrase(addr, passphrase, facts string) (string, error) {
	if err := s.CheckAirgap(facts); err != nil {
		return "", err
	}
	ks, err := s.checkPassphrase(passphrase)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.stillOpen(ks); err != nil {
		return "", err
	}
	meta, ok := ks.Get(addr)
	if !ok {
		return "", errors.New("no such account")
	}
	seed, err := ks.Seed(addr)
	if err != nil {
		return "", err
	}
	defer wipe(seed)
	mn, err := keys.SeedToMnemonic(meta.Type, seed)
	if err != nil {
		return "", err
	}
	return marshal(strings.Fields(mn))
}

// Rename names an account.
func (s *Signer) Rename(addr, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return err
	}
	return s.ks.Rename(addr, strings.TrimSpace(name))
}

// RemoveNote is what the remove screen of account addr adds to its warning,
// or "": for an HD account, that its recovery phrase stays on the phone in
// the other accounts made from it.
func (s *Signer) RemoveNote(addr string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	others, err := s.ks.SamePhrase(addr)
	if err != nil {
		return "", err
	}
	return core.SamePhraseNote(others, "phone"), nil
}

// Delete removes an account's key from this device. The passphrase must be
// typed again: without the recovery phrase, this cannot be undone.
func (s *Signer) Delete(addr, passphrase string) error {
	ks, err := s.checkPassphrase(passphrase)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.stillOpen(ks); err != nil {
		return err
	}
	return ks.Remove(addr)
}

// CheckPassphrase returns nil if passphrase is the current one, before an
// action that needs it typed again: releasing a locked-down phone. It works
// with the keys locked and ignores the airgap policy, since a phone whose
// lockdown went wrong must still be releasable; the keys are opened only to
// check, and closed again at once.
func (s *Signer) CheckPassphrase(passphrase string) error {
	ks, err := keystore.OpenWith(s.dir, passphrase, s.deriver())
	if err != nil {
		return err
	}
	ks.Lock()
	return nil
}

// checkPassphrase checks the current passphrase without holding mu through
// the derivation: it can take seconds, and the app's KeyDeriver needs the
// main thread, which may be waiting on mu (to lock, say). It returns the
// keystore it checked against; pass that to stillOpen before using it.
func (s *Signer) checkPassphrase(passphrase string) (*keystore.Keystore, error) {
	s.mu.Lock()
	if err := s.live(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	ks, check := s.ks, s.ks.Checker()
	s.mu.Unlock()
	if err := check.Check(passphrase); err != nil {
		return nil, err
	}
	return ks, nil
}

// stillOpen, with mu held, fails if the keys locked, or were locked and
// opened again, since checkPassphrase.
func (s *Signer) stillOpen(ks *keystore.Keystore) error {
	if err := s.live(); err != nil {
		return err
	}
	if s.ks != ks {
		return errLocked
	}
	return nil
}

// ChangePassphrase re-encrypts the keystore under a new passphrase, once the
// current one has been typed.
func (s *Signer) ChangePassphrase(current, next string) error {
	ks, err := s.checkPassphrase(current)
	if err != nil {
		return err
	}
	if p := PassphraseProblem(next); p != "" {
		return errors.New(p)
	}
	// Derived without mu held, as in checkPassphrase.
	w, err := keystore.DeriveNew(next, s.kdf, s.deriver())
	if err != nil {
		return err
	}
	defer w.Wipe()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.stillOpen(ks); err != nil {
		return err
	}
	return ks.Rewrap(w)
}

// ExportAccounts returns the accounts file for Lute: public keys only.
func (s *Signer) ExportAccounts() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return nil, err
	}
	return format.BuildAccounts(core.Accounts(s.ks)), nil
}

// ----- new and restored accounts -------------------------------------------

// draft is a new key shown to the user but not yet saved: it is saved only
// once three of its words have been typed back.
type draft struct {
	t     keys.Type
	seed  []byte
	addr  string
	words []string
	quiz  []int
}

func (d *draft) wipe() {
	for i := range d.seed {
		d.seed[i] = 0
	}
	d.words = nil
}

// NewKeyJSON is a new key to write down, as NewKey returns it.
type NewKeyJSON struct {
	Words     []string `json:"words"`
	Addr      string   `json:"addr"`
	TypeLabel string   `json:"typeLabel"`
	// Quiz holds three word numbers, counting from 1, to ask back.
	Quiz []int `json:"quiz"`
}

// NewKey makes a key of keyType ("falcon25", "algo25" or "xhd") from the kernel's
// randomness and the touch timings, and returns its words to write down. It
// replaces any earlier unsaved key. Nothing is saved until SaveNewKey. facts
// are the airgap facts now, checked as for RecoveryPhrase.
func (s *Signer) NewKey(keyType, facts string) (string, error) {
	t := keys.Type(keyType)
	if !t.Valid() {
		return "", fmt.Errorf("unknown account type %q", keyType)
	}
	if err := s.CheckAirgap(facts); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	seed, err := entropy.NewSeed(s.timings, nil)
	if err != nil {
		return "", err
	}
	mn, err := keys.SeedToMnemonic(t, seed)
	if err != nil {
		wipe(seed)
		return "", err
	}
	addr, _, err := keys.PublicInfo(t, seed, keys.Path{})
	if err != nil {
		wipe(seed)
		return "", err
	}
	if s.draft != nil {
		s.draft.wipe()
	}
	d := &draft{t: t, seed: seed, addr: addr, words: strings.Fields(mn), quiz: quiz(t.Words())}
	s.draft = d
	s.touch()
	numbers := make([]int, len(d.quiz))
	for i, q := range d.quiz {
		numbers[i] = q + 1
	}
	return marshal(NewKeyJSON{Words: d.words, Addr: addr, TypeLabel: t.Label(), Quiz: numbers})
}

func quiz(n int) []int {
	picked := map[int]bool{}
	for len(picked) < 3 {
		v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
		if err != nil {
			panic(err) // the kernel generator is gone; nothing is safe
		}
		picked[int(v.Int64())] = true
	}
	var out []int
	for i := range picked {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// CheckQuiz checks the answers to the new key's quiz without saving it, so
// the app can ask for a name only once they are right. SaveNewKey checks
// them again.
func (s *Signer) CheckQuiz(answers string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return err
	}
	_, err := s.checkQuiz(answers)
	return err
}

// checkQuiz returns the new key once answers match its quiz. Callers hold
// mu.
func (s *Signer) checkQuiz(answers string) (*draft, error) {
	d := s.draft
	if d == nil {
		return nil, errors.New("there is no new key to save")
	}
	given := strings.Fields(strings.ToLower(answers))
	if len(given) != len(d.quiz) {
		return nil, errors.New("answer every word asked for")
	}
	for i, q := range d.quiz {
		if given[i] != d.words[q] {
			return nil, fmt.Errorf("that is not word %d; check your paper against the screen", q+1)
		}
	}
	return d, nil
}

// SaveNewKey saves the key from NewKey under name, once answers (the words
// asked for by its quiz, in order, separated by spaces) are right. It
// returns the saved account as AccountJSON. A wrong answer keeps the key
// unsaved, so the user can check their copy and try again.
func (s *Signer) SaveNewKey(answers, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	d, err := s.checkQuiz(answers)
	if err != nil {
		return "", err
	}
	meta, err := s.ks.Add(d.t, d.seed, keys.Path{}, s.name(name))
	if err != nil {
		return "", err
	}
	if meta.Addr != d.addr {
		return "", errors.New("key derivation was not repeatable")
	}
	d.wipe()
	s.draft = nil
	s.touch()
	return marshal(accountJSON(meta))
}

// DiscardNewKey throws away the unsaved key from NewKey.
func (s *Signer) DiscardNewKey() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.draft != nil {
		s.draft.wipe()
		s.draft = nil
		s.touch()
	}
}

// name is the name to save an account under: the one given, or the first
// "Account N" no other account has. A name already in use is refused when
// the account is saved (keystore.ErrNameTaken).
func (s *Signer) name(name string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	for n := len(s.ks.List()) + 1; ; n++ {
		if name := fmt.Sprintf("Account %d", n); !s.ks.NameInUse(name, "") {
			return name
		}
	}
}

// RestorePreview returns the address the words give for keyType, so the
// user can check it before saving, as AccountJSON with no name. It fails
// with a message for the user when the words are not a valid phrase, and
// with ErrExists when the account is already on this device. The accounts
// of an "xhd" phrase are shown with RestoreAddress instead, at any path.
func (s *Signer) RestorePreview(keyType, words string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	t, seed, err := parsePhrase(keyType, words)
	if err != nil {
		return "", err
	}
	defer wipe(seed)
	a, held, err := s.at(t, seed, keys.Path{})
	if err != nil {
		return "", err
	}
	if held {
		return "", &ExistsError{Name: a.Name}
	}
	return marshal(a)
}

// RestoreAddress is account number account of the "xhd" phrase words, as
// AccountJSON. The account picker that follows typing an HD phrase calls
// it each time the number changes, so the address shows beside it. When the account is on this device already, Name is its name here.
func (s *Signer) RestoreAddress(words string, account int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	p, err := pathOf(account)
	if err != nil {
		return "", err
	}
	t, seed, err := parsePhrase(string(keys.XHD), words)
	if err != nil {
		return "", err
	}
	defer wipe(seed)
	a, _, err := s.at(t, seed, p)
	if err != nil {
		return "", err
	}
	return marshal(a)
}

// Restore saves account number account of the phrase words of keyType,
// under name, and returns it as AccountJSON. Only an "xhd" phrase has an
// account other than 0. It fails with ErrExists when the
// account is already on this device. facts are the airgap facts now,
// checked as for RecoveryPhrase.
func (s *Signer) Restore(keyType, words string, account int, name, facts string) (string, error) {
	if err := s.CheckAirgap(facts); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	p, err := pathOf(account)
	if err != nil {
		return "", err
	}
	t, seed, err := parsePhrase(keyType, words)
	if err != nil {
		return "", err
	}
	defer wipe(seed)
	if t != keys.XHD && p != (keys.Path{}) {
		return "", errors.New("only an HD phrase has more than one account")
	}
	return s.save(t, seed, p, name)
}

// preview is an account not yet saved, as AccountJSON with no name.
func preview(addr string, t keys.Type, p keys.Path) AccountJSON {
	a := AccountJSON{Addr: addr, Type: string(t), TypeLabel: t.Label()}
	if t == keys.XHD {
		a.Path = p.String()
	}
	return a
}

// NextAccount is the account number to offer for another account of the
// phrase of the "xhd" account addr: one past the highest on this device, as
// Lute counts them.
func (s *Signer) NextAccount(addr string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return 0, err
	}
	n, err := s.ks.NextAccount(addr)
	return int(n), err
}

// DeriveAddress is account number account of the phrase of the "xhd"
// account addr, as AccountJSON. The account picker of "Add an account from
// this phrase" calls it each time the number changes, so the address shows
// beside it. When the account is on this device already, Name
// is its name here.
func (s *Signer) DeriveAddress(addr string, account int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	p, seed, err := s.sibling(addr, account)
	if err != nil {
		return "", err
	}
	defer wipe(seed)
	a, _, err := s.at(keys.XHD, seed, p)
	if err != nil {
		return "", err
	}
	return marshal(a)
}

// AddDerived saves the account DeriveAddress showed, under name, and
// returns it as AccountJSON. It fails with ErrExists when the account is
// already on this device.
func (s *Signer) AddDerived(addr string, account int, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	p, seed, err := s.sibling(addr, account)
	if err != nil {
		return "", err
	}
	defer wipe(seed)
	return s.save(keys.XHD, seed, p, name)
}

// at is the account at p of seed, as AccountJSON, and whether it is on
// this device; when it is, Name is its name here. Callers hold mu.
func (s *Signer) at(t keys.Type, seed []byte, p keys.Path) (AccountJSON, bool, error) {
	addr, _, err := keys.PublicInfo(t, seed, p)
	if err != nil {
		return AccountJSON{}, false, err
	}
	a := preview(addr, t, p)
	m, held := s.ks.Get(addr)
	if held {
		a.Name = review.Printable(m.Name, 40)
	}
	return a, held, nil
}

// save adds the account at p of seed under name, unless it is on this
// device already, and returns it as AccountJSON. Callers hold mu.
func (s *Signer) save(t keys.Type, seed []byte, p keys.Path, name string) (string, error) {
	a, held, err := s.at(t, seed, p)
	if err != nil {
		return "", err
	}
	if held {
		return "", &ExistsError{Name: a.Name}
	}
	meta, err := s.ks.Add(t, seed, p, s.name(name))
	if err != nil {
		return "", err
	}
	return marshal(accountJSON(meta))
}

// pathOf checks an account number and returns its path. The address
// index is always 0: accounts are told apart by their number alone, so
// there is no second number to explain. Accounts an earlier version saved
// at another index still load and sign.
func pathOf(account int) (keys.Path, error) {
	if account < 0 || account > 1<<31-1 {
		return keys.Path{}, errors.New("the account number is a whole number from 0 to 2147483647")
	}
	return keys.Path{Account: uint32(account)}, nil
}

// sibling checks the number and returns the path and the phrase's seed of
// the "xhd" account addr. Callers hold mu and wipe the seed.
func (s *Signer) sibling(addr string, account int) (keys.Path, []byte, error) {
	p, err := pathOf(account)
	if err != nil {
		return keys.Path{}, nil, err
	}
	if m, ok := s.ks.Get(addr); !ok || m.Type != keys.XHD {
		return keys.Path{}, nil, errors.New("not an HD account")
	}
	seed, err := s.ks.Seed(addr)
	if err != nil {
		return keys.Path{}, nil, err
	}
	return p, seed, nil
}

// ExistsError is returned when restoring an account already on the device.
type ExistsError struct{ Name string }

func (e *ExistsError) Error() string {
	return fmt.Sprintf("that account is already on this device, named %q", e.Name)
}

func parsePhrase(keyType, words string) (keys.Type, []byte, error) {
	t := keys.Type(keyType)
	if !t.Valid() {
		return "", nil, fmt.Errorf("unknown account type %q", keyType)
	}
	seed, err := keys.MnemonicToSeed(t, words)
	return t, seed, err
}

// ----- review and sign -------------------------------------------------------

// Review parses and reviews a request, transactions or a sign-in, and
// keeps it open for Sign. It returns a ReviewJSON, whose kind says which.
func (s *Signer) Review(request []byte) (string, error) {
	if format.Kind(request) == format.DataFormat {
		return s.reviewData(request)
	}
	req, err := format.ParseRequest(request)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	own := map[string]string{}
	for _, k := range s.ks.List() {
		own[k.Addr] = k.Name
	}
	rv := review.Review(req, review.Context{Own: own})
	id := s.keep(&pendingReview{req: req, rv: rv, dangers: core.Dangers(rv)})
	return marshal(reviewJSON(id, rv))
}

func (s *Signer) reviewData(request []byte) (string, error) {
	req, err := format.ParseData(request)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return "", err
	}
	m, rv, err := core.ReviewData(s.ks, req)
	if err != nil {
		return "", err
	}
	id := s.keep(&pendingReview{msg: m, data: rv, dangers: dataDangers(rv)})
	return marshal(dataReviewJSON(id, rv))
}

// keep holds a review open for Sign. The app shows one review at a time,
// so a new one closes any other: only what is on screen can be signed.
// s.mu is held.
func (s *Signer) keep(p *pendingReview) string {
	id := newID()
	clear(s.reviews)
	s.reviews[id] = p
	return id
}

// Discard closes a review without signing.
func (s *Signer) Discard(reviewID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.reviews, reviewID)
}

// errUnacknowledged is Sign's error when the app's count of acknowledged
// danger warnings is not the review's.
var errUnacknowledged = errors.New("Every red warning must be acknowledged before signing. Review the request again.")

// Sign signs the request reviewed as reviewID, exactly as it was reviewed,
// and returns the signed file for Lute. acknowledged is the number of
// danger warnings the user acknowledged on screen: it must be the number
// the review raised (ReviewJSON's dangers), or nothing is signed and the
// review is closed. facts are the airgap facts now. Each review can be
// signed once.
func (s *Signer) Sign(reviewID string, acknowledged int, facts string) ([]byte, error) {
	if err := s.CheckAirgap(facts); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.live(); err != nil {
		return nil, err
	}
	p, ok := s.reviews[reviewID]
	if !ok {
		return nil, errNoReview
	}
	delete(s.reviews, reviewID)
	if acknowledged != p.dangers {
		return nil, errUnacknowledged
	}
	if p.msg != nil {
		sig, err := core.SignData(s.ks, p.msg, p.data)
		if err != nil {
			return nil, err
		}
		return format.BuildSignedData(p.msg.Request, sig), nil
	}
	if p.rv.SignCount == 0 {
		return nil, errors.New("nothing in this request can be signed by this device")
	}
	stxns, err := core.Sign(s.ks, p.req, p.rv)
	if err != nil {
		return nil, err
	}
	return format.BuildSigned(p.req, stxns), nil
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func marshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
