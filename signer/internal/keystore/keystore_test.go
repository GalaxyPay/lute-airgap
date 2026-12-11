package keystore

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

var fastKDF = KDF{Name: "argon2id", M: 1024, T: 1, P: 1}

func seed(fill byte) []byte { return bytes.Repeat([]byte{fill}, 32) }

// dirNames lists a folder's files, sorted, space-separated.
func dirNames(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

// A backup left by an older version is deleted once the owner unlocks.
func TestOldBackupIsDeleted(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "a passphrase", fastKDF)
	ks.Lock()
	raw, _ := os.ReadFile(filepath.Join(dir, File))
	os.WriteFile(filepath.Join(dir, File+".bak"), raw, 0o600)
	if _, err := Open(dir, "not the passphrase"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatal(err)
	}
	if names := dirNames(t, dir); names != File+" "+File+".bak" {
		t.Fatalf("deleted on a wrong passphrase: %s", names)
	}
	if _, err := Open(dir, "a passphrase"); err != nil {
		t.Fatal(err)
	}
	if names := dirNames(t, dir); names != File {
		t.Fatalf("left in the folder: %s", names)
	}
}

// A damaged file says so: a wrapped key that is not well formed is not a
// wrong passphrase, and a cost no version chooses is refused before it is
// tried.
func TestDamagedKeystore(t *testing.T) {
	for _, c := range []struct {
		name   string
		damage func(d *data)
	}{
		{"wrapped key not base64", func(d *data) { d.MK.CT = "not base64!" }},
		{"wrapped key nonce cut", func(d *data) { d.MK.IV = d.MK.IV[:8] }},
		{"terabytes of memory", func(d *data) { d.KDF.M = 1 << 31 }},
		{"days of passes", func(d *data) { d.KDF.T = 1 << 20 }},
	} {
		dir := t.TempDir()
		ks, _ := Create(dir, "a passphrase", fastKDF)
		c.damage(&ks.data)
		ks.save()
		_, err := Open(dir, "a passphrase")
		if err == nil || errors.Is(err, ErrWrongPassphrase) || !strings.Contains(err.Error(), "damaged") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestStoreReopenAndWrongPassphrase(t *testing.T) {
	dir := t.TempDir()
	ks, err := Create(dir, "correct horse", fastKDF)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := ks.Add(keys.Algo25, seed(1), keys.Path{}, "Savings")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ks.Add(keys.Algo25, seed(1), keys.Path{}, "Again"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("duplicate accepted: %v", err)
	}
	if _, err := Open(dir, "wrong horse!"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	again, err := Open(dir, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if list := again.List(); len(list) != 1 || list[0] != meta {
		t.Fatalf("list: %+v", list)
	}
	got, err := again.Seed(meta.Addr)
	if err != nil || !bytes.Equal(got, seed(1)) {
		t.Fatalf("seed did not survive: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, File))
	if bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(seed(1)))) {
		t.Fatal("seed is in the file in clear")
	}
}

// A Derive elsewhere (the Android app's KDF process) is used for every
// derivation, its errors come back unchanged, and a key of the wrong length
// is refused.
func TestDeriveElsewhere(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	counting := func(p string, kdf KDF) ([]byte, error) {
		calls++
		return Argon2id(p, kdf)
	}
	ks, err := CreateWith(dir, "correct horse", fastKDF, counting)
	if err != nil {
		t.Fatal(err)
	}
	if !ks.Verify("correct horse") {
		t.Fatal("Verify failed")
	}
	if err := ks.ChangePassphrase("battery staple", fastKDF); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("derive called %d times, want 3", calls)
	}
	// Made elsewhere, opened here: the same keys either way.
	if _, err := Open(dir, "battery staple"); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWith(dir, "battery staple", counting); err != nil || calls != 4 {
		t.Fatalf("OpenWith: %v, %d calls", err, calls)
	}

	failed := errors.New("the phone ran low on memory")
	failing := func(string, KDF) ([]byte, error) { return nil, failed }
	if _, err := OpenWith(dir, "battery staple", failing); err != failed {
		t.Fatalf("derive error changed: %v", err)
	}
	short := func(string, KDF) ([]byte, error) { return make([]byte, 16), nil }
	if _, err := OpenWith(dir, "battery staple", short); err == nil || errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("short key: %v", err)
	}
}

func TestChangePassphrase(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "first passphrase", fastKDF)
	meta, err := ks.Add(keys.Falcon25, seed(2), keys.Path{}, "PQ")
	if err != nil {
		t.Fatal(err)
	}
	// A copy taken before the change, by someone who will later learn the
	// old passphrase.
	copied, _ := Open(dir, "first passphrase")
	oldMK := append([]byte{}, copied.mk...)
	if err := ks.ChangePassphrase("second passphrase", fastKDF); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, "first passphrase"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("old passphrase still opens: %v", err)
	}
	// Nothing in the folder opens with the old passphrase...
	if names := dirNames(t, dir); names != File {
		t.Fatalf("left in the folder: %s", names)
	}
	// ...and the master key it gave opens no record now: it was replaced.
	if bytes.Equal(oldMK, ks.mk) {
		t.Fatal("the master key was not replaced")
	}
	for _, r := range ks.data.Keys {
		if _, err := open(oldMK, r.Seed, keyAAD(r.Type, r.Addr)); err == nil {
			t.Fatal("a record still opens with the old master key")
		}
	}
	if got, _ := ks.Seed(meta.Addr); !bytes.Equal(got, seed(2)) {
		t.Fatal("the open keystore lost its seed")
	}
	again, err := Open(dir, "second passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if !again.Verify("second passphrase") || again.Verify("first passphrase") {
		t.Fatal("Verify disagrees with Open")
	}
	m, _ := again.Get(meta.Addr)
	if m.FalconPK == "" {
		t.Fatal("Falcon public key not kept")
	}
	if got, _ := again.Seed(meta.Addr); !bytes.Equal(got, seed(2)) {
		t.Fatal("seed changed")
	}
}

func TestRecordMovedUnderAnotherAddressIsRejected(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "a passphrase", fastKDF)
	a, _ := ks.Add(keys.Algo25, seed(1), keys.Path{}, "A")
	b, _ := ks.Add(keys.Algo25, seed(9), keys.Path{}, "B")
	path := filepath.Join(dir, File)
	var d data
	raw, _ := os.ReadFile(path)
	json.Unmarshal(raw, &d)
	d.Keys[0].Seed, d.Keys[1].Seed = d.Keys[1].Seed, d.Keys[0].Seed
	out, _ := json.Marshal(d)
	os.WriteFile(path, out, 0o600)
	again, err := Open(dir, "a passphrase")
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{a.Addr, b.Addr} {
		if _, err := again.Seed(addr); err == nil {
			t.Fatalf("swapped record for %s decrypted", addr)
		}
	}
}

func TestRenameRemoveAndLock(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "a passphrase", fastKDF)
	m, _ := ks.Add(keys.Algo25, seed(1), keys.Path{}, "A")
	if err := ks.Rename(m.Addr, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if got, _ := ks.Get(m.Addr); got.Name != "Renamed" {
		t.Fatalf("name: %s", got.Name)
	}
	if err := ks.Remove(m.Addr); err != nil || len(ks.List()) != 0 {
		t.Fatalf("remove: %v", err)
	}
	// The removed key is nowhere on disk: no previous generation is kept.
	if names := dirNames(t, dir); names != File {
		t.Fatalf("left in the folder: %s", names)
	}
	ks.Lock()
	if !bytes.Equal(ks.mk, make([]byte, 32)) {
		t.Fatal("master key not zeroed")
	}
}

func TestPassphraseProblem(t *testing.T) {
	if PassphraseProblem("short") == "" || PassphraseProblem("aaaaaaaaaaaa") == "" {
		t.Fatal("weak passphrase accepted")
	}
	if p := PassphraseProblem("correct horse battery"); p != "" {
		t.Fatalf("good passphrase refused: %s", p)
	}
}

// xHD accounts: one record per account, the path kept and reopened, and the
// next account number counted per phrase.
func TestXHDAccounts(t *testing.T) {
	dir := t.TempDir()
	ks, err := Create(dir, "correct horse", fastKDF)
	if err != nil {
		t.Fatal(err)
	}
	first, err := ks.Add(keys.XHD, seed(1), keys.Path{}, "First")
	if err != nil {
		t.Fatal(err)
	}
	if first.Path == nil || *first.Path != (keys.Path{}) {
		t.Fatalf("path %v", first.Path)
	}
	other, _ := ks.Add(keys.XHD, seed(2), keys.Path{}, "Other phrase")
	classic, _ := ks.Add(keys.Algo25, seed(1), keys.Path{}, "Classic")
	if classic.Path != nil || classic.KeyPath() != (keys.Path{}) {
		t.Fatal("a classic account has a path")
	}
	if _, err := ks.Add(keys.Algo25, seed(3), keys.Path{Index: 1}, "Bad"); err == nil {
		t.Fatal("a classic account took a path")
	}
	if _, err := ks.Add(keys.XHD, seed(1), keys.Path{}, "Again"); err == nil {
		t.Fatal("the same xHD account twice")
	}

	next := func(addr string, want uint32) {
		t.Helper()
		if n, err := ks.NextAccount(addr); err != nil || n != want {
			t.Fatalf("next account: %d (%v), want %d", n, err, want)
		}
	}
	next(first.Addr, 1)
	if _, err := ks.Add(keys.XHD, seed(1), keys.Path{Account: 0, Index: 5}, "Index 5"); err != nil {
		t.Fatal(err)
	}
	next(first.Addr, 1)
	seventh, err := ks.Add(keys.XHD, seed(1), keys.Path{Account: 6}, "Seventh")
	if err != nil {
		t.Fatal(err)
	}
	next(first.Addr, 7)
	next(seventh.Addr, 7)
	next(other.Addr, 1)
	if _, err := ks.NextAccount(classic.Addr); err == nil {
		t.Fatal("next account of a classic account")
	}

	again, err := Open(dir, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	m, ok := again.Get(seventh.Addr)
	if !ok || m.KeyPath() != (keys.Path{Account: 6}) || m.Type != keys.XHD {
		t.Fatalf("reopened: %+v", m)
	}
	if s, _ := again.Seed(seventh.Addr); !bytes.Equal(s, seed(1)) {
		t.Fatal("seed did not survive")
	}
	if addr, _, _ := keys.PublicInfo(keys.XHD, seed(1), keys.Path{Account: 6}); addr != seventh.Addr {
		t.Fatal("record is not the account its path names")
	}
}

// A keystore bound to a phone's hardware opens only through a Derive that
// performs the hardware step: Argon2id alone refuses it, by name.
func TestHardwareBinding(t *testing.T) {
	dir := t.TempDir()
	kdf := fastKDF
	kdf.HW = HWAndroid
	mac := func(passphrase string, kdf KDF) ([]byte, error) {
		k, err := Stretch(passphrase, kdf)
		if err != nil {
			return nil, err
		}
		k[0] ^= 1 // stands in for the hardware MAC
		return k, nil
	}
	ks, err := CreateWith(dir, "correct horse", kdf, mac)
	if err != nil {
		t.Fatal(err)
	}
	ks.Lock()
	if _, err := Open(dir, "correct horse"); !errors.Is(err, ErrBoundElsewhere) {
		t.Fatalf("Argon2id alone: %v", err)
	}
	if _, err := OpenWith(dir, "correct horse", Stretch); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("without the hardware step: %v", err)
	}
	if _, err := OpenWith(dir, "correct horse", mac); err != nil {
		t.Fatal(err)
	}

	kdf.HW = "tpm"
	if err := kdf.Check(); err == nil {
		t.Fatal("accepted an unknown binding")
	}
}
