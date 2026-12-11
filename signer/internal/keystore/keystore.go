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
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

const (
	Format        = "lute-airgap/keystore"
	File          = "keystore.json"
	MinPassphrase = 10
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

type data struct {
	Format string   `json:"format"`
	V      int      `json:"v"`
	KDF    KDF      `json:"kdf"`
	MK     sealed   `json:"mk"`
	Keys   []record `json:"keys"`
}

// ErrWrongPassphrase is returned by Open for a passphrase that does not
// unwrap the master key.
var ErrWrongPassphrase = errors.New("Wrong passphrase")

var b64 = base64.StdEncoding

const mkAAD = "lute-airgap:mk:v1"

func keyAAD(t keys.Type, addr string) []byte {
	return []byte(fmt.Sprintf("lute-airgap:key:v1:%s:%s", t, addr))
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
	// Upper bounds too: a damaged digit could otherwise ask for terabytes,
	// which ends the process rather than returning an error, or run for
	// days. They are far above any cost this software chooses.
	salt, err := b64.DecodeString(kdf.Salt)
	if err != nil || len(salt) < 8 || len(salt) > 64 ||
		kdf.M < 8 || kdf.M > maxKDFMemory || kdf.T < 1 || kdf.T > 64 || kdf.P < 1 || kdf.P > 64 {
		return errors.New("keystore file is damaged")
	}
	return nil
}

// maxKDFMemory is 4 GiB, in KiB.
const maxKDFMemory = 4 * 1024 * 1024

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
func PassphraseProblem(passphrase string) string {
	runes := []rune(passphrase)
	if len(runes) < MinPassphrase {
		return fmt.Sprintf("Use at least %d characters", MinPassphrase)
	}
	if strings.Trim(passphrase, string(runes[0])) == "" {
		return "That is one character repeated"
	}
	return ""
}

// writeAtomic writes a temp file, flushes it, and renames it into place, so
// a power cut leaves either the old file or the new one.
func writeAtomic(dir, name string, content []byte) error {
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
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
}

// Exists reports whether dir holds a keystore.
func Exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, File))
	return err == nil
}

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
	ks.data = data{Format: Format, V: 1, Keys: []record{}}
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
	mk, err := seal(w.kek, ks.mk, []byte(mkAAD))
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
	raw, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return nil, fmt.Errorf("Cannot read the keystore: %v", err)
	}
	var d data
	if err := json.Unmarshal(raw, &d); err != nil || d.Format != Format || d.V != 1 {
		return nil, errors.New("Cannot read the keystore: it is damaged, or from a newer version")
	}
	if err := d.KDF.Check(); err != nil {
		return nil, fmt.Errorf("Cannot read the keystore: %v", err)
	}
	// A wrapped key that is not even well formed is damage, not a wrong
	// passphrase: saying "wrong passphrase" forever would mislead.
	if _, _, err := decodeSealed(d.MK); err != nil {
		return nil, errors.New("Cannot read the keystore: it is damaged")
	}
	ks := &Keystore{dir: dir, data: d, derive: derive}
	kek, err := checkedKEK(derive, passphrase, d.KDF)
	if err != nil {
		return nil, err
	}
	defer zero(kek)
	ks.mk, err = open(kek, d.MK, []byte(mkAAD))
	if err != nil {
		return nil, ErrWrongPassphrase
	}
	// The passphrase was right, so this is the owner: delete a backup an
	// older version left.
	removeOldBackup(dir)
	return ks, nil
}

func (ks *Keystore) save() error {
	out, err := json.MarshalIndent(ks.data, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(ks.dir, File, append(out, '\n'))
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
	addr, pk, err := keys.PublicInfo(t, seed, p)
	if err != nil {
		return Meta{}, err
	}
	if _, ok := ks.Get(addr); ok {
		return Meta{}, errors.New("That account is already on this device")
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
	mine, err := ks.Seed(addr)
	if err != nil {
		return 0, err
	}
	defer zero(mine)
	var next uint32
	for _, k := range ks.data.Keys {
		if k.Type != keys.XHD {
			continue
		}
		seed, err := ks.Seed(k.Addr)
		if err != nil {
			return 0, err
		}
		same := subtle.ConstantTimeCompare(seed, mine) == 1
		zero(seed)
		if same && k.Path != nil && k.Path.Account >= next {
			next = k.Path.Account + 1
		}
	}
	if !(keys.Path{Account: next}).Valid() {
		return 0, errors.New("No account numbers are left under this phrase")
	}
	return next, nil
}

// Rename changes an account's display name.
func (ks *Keystore) Rename(addr, name string) error {
	for i := range ks.data.Keys {
		if ks.data.Keys[i].Addr == addr {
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
	mk, err := open(kek, c.mk, []byte(mkAAD))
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
	wrapped, err := seal(w.kek, mk, []byte(mkAAD))
	if err != nil {
		zero(mk)
		return err
	}
	next.KDF, next.MK = w.kdf, wrapped
	old := ks.data
	ks.data = next
	if err := ks.save(); err != nil {
		ks.data = old
		zero(mk)
		return err
	}
	zero(ks.mk)
	ks.mk = mk
	return nil
}

// Lock zeroes the master key. The keystore is unusable afterwards.
func (ks *Keystore) Lock() { zero(ks.mk) }

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
