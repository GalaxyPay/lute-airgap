// Package keystore is the encrypted key file on the boot stick's data
// partition.
//
// A random master key encrypts each account's 32-byte seed with AES-256-GCM.
// Each xHD account is a record of its own holding the phrase's entropy and
// its path; the address, which the entropy and path determine, names it.
// The master key is itself wrapped under a key derived from the passphrase
// with Argon2id. Changing the passphrase also replaces the master key and
// re-encrypts the records under it, so the old passphrase opens no later
// copy of the file. No previous generation is kept beside it.
//
// On the phone the key that wraps the master key also passes through a key
// held in the phone's secure hardware (KDF.HW), so the file opens only on
// that phone. The stick's keystore has no such step.
//
// Only the KDF parameters and the wrapped master key are readable without
// the passphrase. Everything else (the accounts' names, addresses, types,
// paths and Falcon public keys, with each seed sealed again inside) is one
// "vault" sealed under the master key, so a thief learns nothing about what
// the file holds, and no part of it can be changed, removed or added to
// without the passphrase. The KDF parameters are bound to the wrapped
// master key as associated data.
package keystore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

const (
	Format        = "lute-airgap/keystore"
	File          = "keystore.json"
	MinPassphrase = 16
	// Version is the file's format version. Version 1 (before signer 0.19)
	// kept the accounts in the clear and is not read: no release used it.
	Version = 2
)

// KDF holds Argon2id parameters. M is memory in KiB.
type KDF struct {
	Name string `json:"name"`
	M    uint32 `json:"m"`
	T    uint32 `json:"t"`
	P    uint8  `json:"p"`
	Salt string `json:"salt,omitempty"`
	// HW names a second step after Argon2id, in hardware that the key never
	// leaves: "" for none (the stick), HWAndroid for the phone. The Derive
	// in use must perform it; Argon2id refuses a keystore that names one.
	HW string `json:"hw,omitempty"`
}

// HWAndroid binds the keystore to the phone it was made on: the key from
// Argon2id is passed through HMAC-SHA256 under a key that Android Keystore
// holds in StrongBox or the TEE, and the result wraps the master key.
const HWAndroid = "android-keystore"

// ErrBoundElsewhere is returned by Argon2id for a keystore bound to a
// phone's secure hardware.
var ErrBoundElsewhere = errors.New("This keystore is bound to a phone's secure hardware and opens only on that phone")

// DefaultKDF costs 512 MiB per guess, which keeps an offline attack on a
// stolen stick expensive and still fits a 2 GB machine.
var DefaultKDF = KDF{Name: "argon2id", M: 512 * 1024, T: 3, P: 4}

type sealed struct {
	IV string `json:"iv"`
	CT string `json:"ct"`
}

// Meta is the public part of a stored key.
type Meta struct {
	Addr string    `json:"addr"`
	Type keys.Type `json:"type"`
	Name string    `json:"name"`
	// FalconPK is base64, kept so exports need no key generation.
	FalconPK string `json:"falconPk,omitempty"`
	// Path is where an xHD account lies under its phrase; nil for other
	// types. Signing derives the address from the seed and this path and
	// refuses a record whose address differs, so a changed path cannot
	// make a record sign for another account.
	Path *keys.Path `json:"path,omitempty"`
}

// KeyPath is the path to derive the account with: the zero Path for keys
// other than xHD.
func (m Meta) KeyPath() keys.Path {
	if m.Path == nil {
		return keys.Path{}
	}
	return *m.Path
}

type record struct {
	Meta
	Seed sealed `json:"seed"`
}

// file is the keystore as written.
type file struct {
	Format string `json:"format"`
	V      int    `json:"v"`
	KDF    KDF    `json:"kdf"`
	MK     sealed `json:"mk"`
	Vault  sealed `json:"vault"`
}

// vault is what the file's vault holds, sealed under the master key.
type vault struct {
	Keys []record `json:"keys"`
}

// data is the keystore in memory.
type data struct {
	KDF  KDF
	MK   sealed
	Keys []record
}

// ErrWrongPassphrase is returned by Open for a passphrase that does not
// unwrap the master key.
var ErrWrongPassphrase = errors.New("Wrong passphrase")

var b64 = base64.StdEncoding

// mkAAD binds the wrapped master key to the KDF parameters it was wrapped
// under, the hardware binding included.
func mkAAD(kdf KDF) []byte {
	params, err := json.Marshal(kdf)
	if err != nil {
		panic(err) // plain strings and numbers
	}
	return append([]byte("lute-airgap:mk:v2:"), params...)
}

const vaultAAD = "lute-airgap:vault:v2"

func keyAAD(t keys.Type, addr string) []byte {
	return []byte(fmt.Sprintf("lute-airgap:key:v2:%s:%s", t, addr))
}

// ErrNameTaken is returned for an account name another account has.
var ErrNameTaken = errors.New("Another account has that name. Choose a different one.")

// The other things wrong with a name, as CheckName reports them.
var (
	ErrNameEmpty = errors.New("Give the account a name")
	ErrNameLong  = fmt.Errorf("That name is too long. Use at most %d characters.", MaxName)
	ErrNameChars = errors.New("That name has a character that cannot be shown. Use letters, digits and punctuation.")
)

const (
	// MaxName is the longest account name, in characters.
	MaxName = 40
	// MaxNameBytes is the longest account name in UTF-8 bytes, which is the
	// accounts file's limit (technical/file-format.md): a name the device
	// took must be one the wallet reads.
	MaxNameBytes = 64
)

// CheckName says what is wrong with an account name, or returns nil. A name
// is what a review shows for one of the device's own accounts, so it must
// be something a person can see and tell from the others: not empty, short
// enough to be shown whole, and free of characters that draw nothing. Add
// and Rename apply it, after trimming the space around the name, so every
// front end has the same rule. It is also the rule the wallet's package
// applies to the names in an accounts file.
func CheckName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrNameEmpty
	}
	if utf8.RuneCountInString(name) > MaxName || len(name) > MaxNameBytes {
		return ErrNameLong
	}
	seen := false
	for _, r := range name {
		if r == utf8.RuneError || unseen(r) {
			return ErrNameChars
		}
		seen = seen || unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S)
	}
	// Marks alone, with nothing to sit on, show as nothing much.
	if !seen {
		return ErrNameChars
	}
	return nil
}

// unseen is true for characters that draw nothing, or a blank that is not
// the plain space: controls, format characters (zero-width and
// bidirectional ones among them), line and paragraph separators, the other
// spaces (no-break, ideographic and the rest of category Zs), variation
// selectors and the blank fillers. The wallet's package refuses an accounts
// file with any of them in a name (js/src/format.ts), so the two must
// agree.
func unseen(r rune) bool {
	switch {
	case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector):
		return true
	case r != ' ' && unicode.Is(unicode.Zs, r):
		return true
	case r == 0x115f || r == 0x1160 || r == 0x3164 || r == 0xffa0 || r == 0x2800:
		return true
	}
	return false
}

// sameName compares names as a person reading them would: ignoring case,
// the form of each character, characters that draw nothing, and how much
// space is around and between the words.
func sameName(a, b string) bool {
	clean := func(s string) string {
		s = strings.Map(func(r rune) rune {
			if unseen(r) {
				return -1
			}
			return r
		}, norm.NFKC.String(s))
		return strings.Join(strings.Fields(s), " ")
	}
	return strings.EqualFold(clean(a), clean(b))
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func seal(key, plaintext, aad []byte) (sealed, error) {
	aead, err := gcm(key)
	if err != nil {
		return sealed{}, err
	}
	iv := make([]byte, aead.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return sealed{}, err
	}
	ct := aead.Seal(nil, iv, plaintext, aad)
	return sealed{IV: b64.EncodeToString(iv), CT: b64.EncodeToString(ct)}, nil
}

// gcmNonce and gcmTag are AES-GCM's standard nonce and tag sizes.
const gcmNonce, gcmTag = 12, 16

// decodeSealed decodes a sealed value, failing if it is not well formed.
func decodeSealed(s sealed) (iv, ct []byte, err error) {
	iv, err1 := b64.DecodeString(s.IV)
	ct, err2 := b64.DecodeString(s.CT)
	if err1 != nil || err2 != nil || len(iv) != gcmNonce || len(ct) < gcmTag {
		return nil, nil, errors.New("corrupt keystore record")
	}
	return iv, ct, nil
}

// open fails on a wrong key or any change to the ciphertext or its binding.
func open(key []byte, s sealed, aad []byte) ([]byte, error) {
	iv, ct, err := decodeSealed(s)
	if err != nil {
		return nil, err
	}
	aead, err := gcm(key)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, iv, ct, aad)
}

// Derive turns a passphrase into the 32-byte key that wraps the master key.
// Argon2id is the one to use; a Derive may run it somewhere else, such as
// another process (the Android app does, so the memory is returned after
// every use).
type Derive func(passphrase string, kdf KDF) ([]byte, error)

// Check reports whether kdf's parameters can be used.
func (kdf KDF) Check() error {
	if kdf.Name != "argon2id" {
		return fmt.Errorf("unsupported KDF %q", kdf.Name)
	}
	if kdf.HW != "" && kdf.HW != HWAndroid {
		return fmt.Errorf("unsupported hardware binding %q", kdf.HW)
	}
	// Upper bounds too: a damaged digit, or someone who wrote the file,
	// could otherwise ask for more memory than the machine has, which ends
	// the process rather than returning an error, or for a run of hours.
	// They are the most this software ever writes, with a little room.
	salt, err := b64.DecodeString(kdf.Salt)
	if err != nil || len(salt) < 8 || len(salt) > 64 ||
		kdf.M < 8 || kdf.M > maxKDFMemory || kdf.T < 1 || kdf.T > maxKDFPasses || kdf.P < 1 || kdf.P > maxKDFLanes {
		return errors.New("keystore file is damaged")
	}
	return nil
}

const (
	// maxKDFMemory is 2 GiB, in KiB: the most the phone may be set to use.
	// The stick writes DefaultKDF.
	maxKDFMemory = 2 * 1024 * 1024
	// maxKDFPasses and maxKDFLanes are above DefaultKDF's 3 and 4, which
	// both devices write.
	maxKDFPasses = 8
	maxKDFLanes  = 8
)

// Argon2id derives the key in this process, for a keystore with no
// hardware step.
func Argon2id(passphrase string, kdf KDF) ([]byte, error) {
	if kdf.HW != "" {
		return nil, ErrBoundElsewhere
	}
	return Stretch(passphrase, kdf)
}

// Stretch runs Argon2id alone, whatever hardware step kdf names: the first
// half of a Derive for a bound keystore.
func Stretch(passphrase string, kdf KDF) ([]byte, error) {
	if err := kdf.Check(); err != nil {
		return nil, err
	}
	salt, _ := b64.DecodeString(kdf.Salt)
	// NFKC, so the same passphrase typed on another keyboard still matches.
	pass := []byte(norm.NFKC.String(passphrase))
	defer zero(pass)
	return argon2.IDKey(pass, salt, kdf.T, kdf.M, kdf.P, 32), nil
}

// checkedKEK derives with derive and checks what comes back.
func checkedKEK(derive Derive, passphrase string, kdf KDF) ([]byte, error) {
	kek, err := derive(passphrase, kdf)
	if err != nil {
		return nil, err
	}
	if len(kek) != 32 {
		zero(kek)
		return nil, errors.New("the key derivation gave a key of the wrong length")
	}
	return kek, nil
}

// PassphraseProblem returns what is wrong with a new passphrase, or "".
// A stolen stick can be guessed at offline without limit, so the rule
// refuses what a guesser tries first: anything short, a pattern, and the
// shapes of the long passphrases on published password lists (weak.go).
//
// The passphrase is judged as Stretch will hash it, after NFKC, and its
// length is counted without spaces and without characters that draw
// nothing: eight characters padded with spaces, or with marks that
// normalization folds away, are still eight characters to a guesser.
func PassphraseProblem(passphrase string) string {
	counted := countedRunes(passphrase)
	if len(counted) < MinPassphrase {
		return fmt.Sprintf("Use at least %d characters, not counting spaces: several random words are best", MinPassphrase)
	}
	if strings.Trim(string(counted), string(counted[0])) == "" {
		return "That is one character repeated. Use several random words"
	}
	if why := weakPassphrase(string(counted)); why != "" {
		return why + ". Use several random words"
	}
	return ""
}

// countedRunes are the characters of a passphrase that count toward its
// length: what is left of its NFKC form without spaces, controls, format
// characters and combining marks.
func countedRunes(passphrase string) []rune {
	var out []rune
	for _, r := range norm.NFKC.String(passphrase) {
		if unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Mn, unicode.Me, unicode.Zs, unicode.Zl, unicode.Zp) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// writeAtomic writes a temp file, flushes it, and renames it into place, so
// a power cut leaves either the old file or the new one.
//
// The temp file is made new each time and never opened through a link.
// Someone who had the stick could leave a symbolic link under its name,
// pointing off the key partition; opening that would write the keystore
// wherever it led. The rename replaces whatever has the keystore's name
// without following it.
func writeAtomic(dir, name string, content []byte) error {
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(content); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	removeOldBackup(dir)
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// oldBackup is a copy of the previous generation that versions before 0.17
// kept beside the keystore. It is deleted, never written: it stayed under
// the old passphrase after a change, and held a removed account's key, and
// nothing ever read it back.
const oldBackup = File + ".bak"

func removeOldBackup(dir string) { _ = os.Remove(filepath.Join(dir, oldBackup)) }

// Keystore is an unlocked key file.
type Keystore struct {
	dir    string
	data   data
	mk     []byte
	derive Derive
	// guard, when set, runs before every write and stops it with an error.
	guard func() error
}

// SetWriteGuard sets a check to run before every write of the file. The
// stick uses it to confirm, each time, that the folder is still on its own
// key partition and not on another stick that appeared since.
func (ks *Keystore) SetWriteGuard(guard func() error) { ks.guard = guard }

// Exists reports whether dir holds a keystore: anything with its name, an
// ordinary file or not, so that something planted there is reported when
// it is opened, not taken for an empty device and set up afresh.
func Exists(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, File))
	return err == nil
}

// readFile reads the keystore file, which must be an ordinary file: a link
// in its place would have the signer read, and later replace, a file
// somewhere else.
func readFile(dir string) ([]byte, error) {
	f, err := os.OpenFile(filepath.Join(dir, File), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, errors.New("it is not an ordinary file")
		}
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("it is not an ordinary file")
	}
	// A keystore is a few kilobytes for each account.
	raw, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(raw) > maxFile {
		err = errors.New("it is too big")
	}
	return raw, err
}

// maxFile bounds what Open reads.
const maxFile = 16 << 20

// Create makes an empty keystore protected by passphrase.
func Create(dir, passphrase string, kdf KDF) (*Keystore, error) {
	return CreateWith(dir, passphrase, kdf, Argon2id)
}

// CreateWith is Create, deriving keys with derive.
func CreateWith(dir, passphrase string, kdf KDF, derive Derive) (*Keystore, error) {
	if Exists(dir) {
		return nil, errors.New("A keystore already exists")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ks := &Keystore{dir: dir, mk: make([]byte, 32), derive: derive}
	ks.data = data{Keys: []record{}}
	if _, err := rand.Read(ks.mk); err != nil {
		ks.Lock()
		return nil, err
	}
	if err := ks.wrap(passphrase, kdf); err != nil {
		ks.Lock()
		return nil, err
	}
	if err := ks.save(); err != nil {
		ks.Lock()
		return nil, err
	}
	return ks, nil
}

// NewWrap is the slow half of a passphrase change: the key for the new
// passphrase, under a fresh salt. It is made without the keystore, so a
// caller need not hold its own lock while Argon2id runs; Rewrap then uses
// it. Wipe it afterwards.
type NewWrap struct {
	kdf KDF
	kek []byte
}

// DeriveNew derives the key for passphrase under kdf with a fresh salt.
func DeriveNew(passphrase string, kdf KDF, derive Derive) (*NewWrap, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	kdf.Salt = b64.EncodeToString(salt)
	kek, err := checkedKEK(derive, passphrase, kdf)
	if err != nil {
		return nil, err
	}
	return &NewWrap{kdf: kdf, kek: kek}, nil
}

// Wipe zeroes the derived key.
func (w *NewWrap) Wipe() { zero(w.kek) }

func (ks *Keystore) apply(w *NewWrap) error {
	mk, err := seal(w.kek, ks.mk, mkAAD(w.kdf))
	if err != nil {
		return err
	}
	ks.data.KDF = w.kdf
	ks.data.MK = mk
	return nil
}

func (ks *Keystore) wrap(passphrase string, kdf KDF) error {
	w, err := DeriveNew(passphrase, kdf, ks.derive)
	if err != nil {
		return err
	}
	defer w.Wipe()
	return ks.apply(w)
}

// Open unlocks the keystore in dir. It returns ErrWrongPassphrase, or
// another error for a damaged file.
func Open(dir, passphrase string) (*Keystore, error) {
	return OpenWith(dir, passphrase, Argon2id)
}

// OpenWith is Open, deriving keys with derive. An error from derive is
// returned as it is.
func OpenWith(dir, passphrase string, derive Derive) (*Keystore, error) {
	raw, err := readFile(dir)
	if err != nil {
		return nil, fmt.Errorf("Cannot read the keystore: %v", err)
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil || f.Format != Format || f.V != Version {
		return nil, errors.New("Cannot read the keystore: it is damaged, or from another version")
	}
	if err := f.KDF.Check(); err != nil {
		return nil, fmt.Errorf("Cannot read the keystore: %v", err)
	}
	// A sealed value that is not even well formed is damage, not a wrong
	// passphrase: saying "wrong passphrase" forever would mislead.
	if _, _, err := decodeSealed(f.MK); err != nil {
		return nil, errors.New("Cannot read the keystore: it is damaged")
	}
	if _, _, err := decodeSealed(f.Vault); err != nil {
		return nil, errors.New("Cannot read the keystore: it is damaged")
	}
	ks := &Keystore{dir: dir, data: data{KDF: f.KDF, MK: f.MK}, derive: derive}
	kek, err := checkedKEK(derive, passphrase, f.KDF)
	if err != nil {
		return nil, err
	}
	defer zero(kek)
	ks.mk, err = open(kek, f.MK, mkAAD(f.KDF))
	if err != nil {
		return nil, ErrWrongPassphrase
	}
	// The passphrase is right, so a vault that does not open, or does not
	// parse, has been damaged or changed.
	plain, err := open(ks.mk, f.Vault, []byte(vaultAAD))
	if err != nil {
		ks.Lock()
		return nil, errors.New("Cannot read the keystore: it is damaged")
	}
	defer zero(plain)
	var v vault
	if err := json.Unmarshal(plain, &v); err != nil || v.Keys == nil {
		ks.Lock()
		return nil, errors.New("Cannot read the keystore: it is damaged")
	}
	ks.data.Keys = v.Keys
	// The passphrase was right, so this is the owner: delete a backup an
	// older version left.
	removeOldBackup(dir)
	return ks, nil
}

func (ks *Keystore) save() error { return ks.saveAs(ks.mk, ks.data) }

// saveAs writes d, sealing its accounts under mk with a fresh nonce.
func (ks *Keystore) saveAs(mk []byte, d data) error {
	if len(mk) != 32 || d.Keys == nil {
		return errors.New("The keys are locked")
	}
	if ks.guard != nil {
		if err := ks.guard(); err != nil {
			return err
		}
	}
	plain, err := json.Marshal(vault{Keys: d.Keys})
	if err != nil {
		return err
	}
	sealedVault, err := seal(mk, plain, []byte(vaultAAD))
	zero(plain)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(file{Format: Format, V: Version, KDF: d.KDF, MK: d.MK, Vault: sealedVault}, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(ks.dir, File, append(out, '\n'))
}

// NameInUse reports whether an account other than except is named name, as
// a person would read it.
func (ks *Keystore) NameInUse(name, except string) bool {
	for _, k := range ks.data.Keys {
		if k.Addr != except && sameName(k.Name, name) {
			return true
		}
	}
	return false
}

// List returns the stored accounts.
func (ks *Keystore) List() []Meta {
	out := make([]Meta, len(ks.data.Keys))
	for i, k := range ks.data.Keys {
		out[i] = k.Meta
	}
	return out
}

// Get returns one account, or false.
func (ks *Keystore) Get(addr string) (Meta, bool) {
	for _, k := range ks.data.Keys {
		if k.Addr == addr {
			return k.Meta, true
		}
	}
	return Meta{}, false
}

// Add stores a seed; p picks the account of an xHD phrase and is zero for
// other types. The address is derived here, so a record can never be
// mislabeled.
func (ks *Keystore) Add(t keys.Type, seed []byte, p keys.Path, name string) (Meta, error) {
	name = strings.TrimSpace(name)
	if err := CheckName(name); err != nil {
		return Meta{}, err
	}
	addr, pk, err := keys.PublicInfo(t, seed, p)
	if err != nil {
		return Meta{}, err
	}
	if _, ok := ks.Get(addr); ok {
		return Meta{}, errors.New("That account is already on this device")
	}
	if ks.NameInUse(name, "") {
		return Meta{}, ErrNameTaken
	}
	s, err := seal(ks.mk, seed, keyAAD(t, addr))
	if err != nil {
		return Meta{}, err
	}
	m := Meta{Addr: addr, Type: t, Name: name}
	if pk != nil {
		m.FalconPK = b64.EncodeToString(pk)
	}
	if t == keys.XHD {
		m.Path = &p
	}
	ks.data.Keys = append(ks.data.Keys, record{Meta: m, Seed: s})
	if err := ks.save(); err != nil {
		ks.data.Keys = ks.data.Keys[:len(ks.data.Keys)-1]
		return Meta{}, err
	}
	return m, nil
}

// Seed returns a fresh copy of an account's seed. The caller zeroes it.
func (ks *Keystore) Seed(addr string) ([]byte, error) {
	for _, k := range ks.data.Keys {
		if k.Addr == addr {
			seed, err := open(ks.mk, k.Seed, keyAAD(k.Type, k.Addr))
			if err != nil {
				return nil, errors.New("A stored key cannot be decrypted. The key storage is damaged.")
			}
			return seed, nil
		}
	}
	return nil, errors.New("No key for that address on this device")
}

// NextAccount is the account number to offer for a new account from the
// same phrase as the xHD account addr: one past the highest held, as Lute
// counts them. It decrypts the other xHD seeds to tell which share the phrase.
func (ks *Keystore) NextAccount(addr string) (uint32, error) {
	meta, ok := ks.Get(addr)
	if !ok || meta.Type != keys.XHD {
		return 0, errors.New("Not an HD account")
	}
	family, err := ks.samePhrase(addr)
	if err != nil {
		return 0, err
	}
	var next uint32
	for _, k := range family {
		if k.Path != nil && k.Path.Account >= next {
			next = k.Path.Account + 1
		}
	}
	if !(keys.Path{Account: next}).Valid() {
		return 0, errors.New("No account numbers are left under this phrase")
	}
	return next, nil
}

// SamePhrase lists the other accounts made from the same recovery phrase
// as the xHD account addr: while one of them is held, removing addr leaves
// the phrase on the device. It is empty for other key types, whose phrase
// is the account's alone.
func (ks *Keystore) SamePhrase(addr string) ([]Meta, error) {
	meta, ok := ks.Get(addr)
	if !ok || meta.Type != keys.XHD {
		return nil, nil
	}
	family, err := ks.samePhrase(addr)
	if err != nil {
		return nil, err
	}
	var out []Meta
	for _, k := range family {
		if k.Addr != addr {
			out = append(out, k)
		}
	}
	return out, nil
}

// samePhrase returns the xHD accounts, addr's own included, whose seed is
// addr's. It decrypts each xHD seed to compare them.
func (ks *Keystore) samePhrase(addr string) ([]Meta, error) {
	mine, err := ks.Seed(addr)
	if err != nil {
		return nil, err
	}
	defer zero(mine)
	var out []Meta
	for _, k := range ks.data.Keys {
		if k.Type != keys.XHD {
			continue
		}
		seed, err := ks.Seed(k.Addr)
		if err != nil {
			return nil, err
		}
		same := subtle.ConstantTimeCompare(seed, mine) == 1
		zero(seed)
		if same {
			out = append(out, k.Meta)
		}
	}
	return out, nil
}

// Rename changes an account's display name.
func (ks *Keystore) Rename(addr, name string) error {
	name = strings.TrimSpace(name)
	if err := CheckName(name); err != nil {
		return err
	}
	for i := range ks.data.Keys {
		if ks.data.Keys[i].Addr == addr {
			if ks.NameInUse(name, addr) {
				return ErrNameTaken
			}
			old := ks.data.Keys[i].Name
			ks.data.Keys[i].Name = name
			if err := ks.save(); err != nil {
				ks.data.Keys[i].Name = old
				return err
			}
			return nil
		}
	}
	return errors.New("No such account")
}

// Remove erases an account's key from the stick. On an error the account
// stays, in memory as on disk.
func (ks *Keystore) Remove(addr string) error {
	for i := range ks.data.Keys {
		if ks.data.Keys[i].Addr == addr {
			old := ks.data.Keys
			ks.data.Keys = append(append([]record{}, old[:i]...), old[i+1:]...)
			if err := ks.save(); err != nil {
				ks.data.Keys = old
				return err
			}
			return nil
		}
	}
	return errors.New("No such account")
}

// Verify reports whether passphrase is the current one. It costs a full KDF
// run.
func (ks *Keystore) Verify(passphrase string) bool {
	return ks.Checker().Check(passphrase) == nil
}

// Checker checks passphrases against the keystore's wrapping as it is now.
// It holds copies, so it can run while the caller's lock is released.
type Checker struct {
	kdf    KDF
	mk     sealed
	derive Derive
}

// Checker returns a Checker for the current passphrase.
func (ks *Keystore) Checker() Checker {
	return Checker{kdf: ks.data.KDF, mk: ks.data.MK, derive: ks.derive}
}

// Check returns nil for the current passphrase, ErrWrongPassphrase for
// another, or the Derive's own error. It costs a full KDF run.
func (c Checker) Check(passphrase string) error {
	kek, err := checkedKEK(c.derive, passphrase, c.kdf)
	if err != nil {
		return err
	}
	defer zero(kek)
	mk, err := open(kek, c.mk, mkAAD(c.kdf))
	zero(mk)
	if err != nil {
		return ErrWrongPassphrase
	}
	return nil
}

// ChangePassphrase gives the keystore a new master key, wrapped under the
// new passphrase, and re-encrypts every record under it.
func (ks *Keystore) ChangePassphrase(passphrase string, kdf KDF) error {
	w, err := DeriveNew(passphrase, kdf, ks.derive)
	if err != nil {
		return err
	}
	defer w.Wipe()
	return ks.Rewrap(w)
}

// Rewrap is ChangePassphrase with the new key already derived (DeriveNew).
// It is fast.
//
// The master key is replaced, not only re-wrapped: anyone who copied the
// keystore earlier and learns the old passphrase then has the old master
// key, which opens nothing added or changed since.
func (ks *Keystore) Rewrap(w *NewWrap) error {
	mk := make([]byte, 32)
	if _, err := rand.Read(mk); err != nil {
		return err
	}
	next := ks.data
	next.Keys = make([]record, len(ks.data.Keys))
	for i, r := range ks.data.Keys {
		aad := keyAAD(r.Type, r.Addr)
		seed, err := open(ks.mk, r.Seed, aad)
		if err != nil {
			zero(mk)
			return errors.New("A stored key cannot be decrypted. The key storage is damaged.")
		}
		r.Seed, err = seal(mk, seed, aad)
		zero(seed)
		if err != nil {
			zero(mk)
			return err
		}
		next.Keys[i] = r
	}
	wrapped, err := seal(w.kek, mk, mkAAD(w.kdf))
	if err != nil {
		zero(mk)
		return err
	}
	next.KDF, next.MK = w.kdf, wrapped
	if err := ks.saveAs(mk, next); err != nil {
		zero(mk)
		return err
	}
	ks.data = next
	zero(ks.mk)
	ks.mk = mk
	return nil
}

// Lock zeroes the master key and lets go of it and of the accounts. The
// keystore is unusable afterwards: with no key, nothing can be opened and
// nothing written (a zeroed key left in place would still seal, and a save
// would write a vault no passphrase opens).
func (ks *Keystore) Lock() {
	zero(ks.mk)
	ks.mk = nil
	ks.data.Keys = nil
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
