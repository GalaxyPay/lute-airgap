// Package keystore is the encrypted key file on the boot stick's data
// partition.
//
// A random master key encrypts each account's 32-byte seed with AES-256-GCM.
// The master key is itself wrapped under a key derived from the passphrase
// with Argon2id, so changing the passphrase rewrites one small blob and never
// touches the records.
package keystore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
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
}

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

// open fails on a wrong key or any change to the ciphertext or its binding.
func open(key []byte, s sealed, aad []byte) ([]byte, error) {
	aead, err := gcm(key)
	if err != nil {
		return nil, err
	}
	iv, err1 := b64.DecodeString(s.IV)
	ct, err2 := b64.DecodeString(s.CT)
	if err1 != nil || err2 != nil || len(iv) != aead.NonceSize() {
		return nil, errors.New("corrupt keystore record")
	}
	return aead.Open(nil, iv, ct, aad)
}

func deriveKEK(passphrase string, kdf KDF) ([]byte, error) {
	if kdf.Name != "argon2id" {
		return nil, fmt.Errorf("unsupported KDF %q", kdf.Name)
	}
	salt, err := b64.DecodeString(kdf.Salt)
	if err != nil || len(salt) < 8 || kdf.M < 8 || kdf.T < 1 || kdf.P < 1 {
		return nil, errors.New("keystore file is damaged")
	}
	// NFKC, so the same passphrase typed on another keyboard still matches.
	pass := []byte(norm.NFKC.String(passphrase))
	defer zero(pass)
	return argon2.IDKey(pass, salt, kdf.T, kdf.M, kdf.P, 32), nil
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
	// Keeps one previous generation in case the new file is ever unreadable.
	if old, err := os.ReadFile(path); err == nil {
		_ = os.WriteFile(path+".bak", old, 0o600)
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// Keystore is an unlocked key file.
type Keystore struct {
	dir  string
	data data
	mk   []byte
}

// Exists reports whether dir holds a keystore.
func Exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, File))
	return err == nil
}

// Create makes an empty keystore protected by passphrase.
func Create(dir, passphrase string, kdf KDF) (*Keystore, error) {
	if Exists(dir) {
		return nil, errors.New("A keystore already exists")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ks := &Keystore{dir: dir, mk: make([]byte, 32)}
	if _, err := rand.Read(ks.mk); err != nil {
		return nil, err
	}
	ks.data = data{Format: Format, V: 1, Keys: []record{}}
	if err := ks.wrap(passphrase, kdf); err != nil {
		return nil, err
	}
	return ks, ks.save()
}

func (ks *Keystore) wrap(passphrase string, kdf KDF) error {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	kdf.Salt = b64.EncodeToString(salt)
	kek, err := deriveKEK(passphrase, kdf)
	if err != nil {
		return err
	}
	defer zero(kek)
	mk, err := seal(kek, ks.mk, []byte(mkAAD))
	if err != nil {
		return err
	}
	ks.data.KDF = kdf
	ks.data.MK = mk
	return nil
}

// Open unlocks the keystore in dir. It returns ErrWrongPassphrase, or
// another error for a damaged file.
func Open(dir, passphrase string) (*Keystore, error) {
	raw, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return nil, fmt.Errorf("Cannot read the keystore: %v", err)
	}
	var d data
	if err := json.Unmarshal(raw, &d); err != nil || d.Format != Format || d.V != 1 {
		return nil, errors.New("Cannot read the keystore: it is damaged, or from a newer version")
	}
	kek, err := deriveKEK(passphrase, d.KDF)
	if err != nil {
		return nil, fmt.Errorf("Cannot read the keystore: %v", err)
	}
	defer zero(kek)
	mk, err := open(kek, d.MK, []byte(mkAAD))
	if err != nil {
		return nil, ErrWrongPassphrase
	}
	return &Keystore{dir: dir, data: d, mk: mk}, nil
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

// Add stores a seed. The address is derived here, so a record can never be
// mislabeled.
func (ks *Keystore) Add(t keys.Type, seed []byte, name string) (Meta, error) {
	addr, pk, err := keys.PublicInfo(t, seed)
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

// Rename changes an account's display name.
func (ks *Keystore) Rename(addr, name string) error {
	for i := range ks.data.Keys {
		if ks.data.Keys[i].Addr == addr {
			ks.data.Keys[i].Name = name
			return ks.save()
		}
	}
	return errors.New("No such account")
}

// Remove erases an account's key from the stick.
func (ks *Keystore) Remove(addr string) error {
	for i := range ks.data.Keys {
		if ks.data.Keys[i].Addr == addr {
			ks.data.Keys = append(ks.data.Keys[:i], ks.data.Keys[i+1:]...)
			return ks.save()
		}
	}
	return errors.New("No such account")
}

// Verify reports whether passphrase is the current one. It costs a full KDF
// run.
func (ks *Keystore) Verify(passphrase string) bool {
	kek, err := deriveKEK(passphrase, ks.data.KDF)
	if err != nil {
		return false
	}
	defer zero(kek)
	mk, err := open(kek, ks.data.MK, []byte(mkAAD))
	zero(mk)
	return err == nil
}

// ChangePassphrase re-wraps the master key. The records are untouched.
func (ks *Keystore) ChangePassphrase(passphrase string, kdf KDF) error {
	old := ks.data
	if err := ks.wrap(passphrase, kdf); err != nil {
		return err
	}
	if err := ks.save(); err != nil {
		ks.data = old
		return err
	}
	return nil
}

// Lock zeroes the master key. The keystore is unusable afterwards.
func (ks *Keystore) Lock() { zero(ks.mk) }

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
