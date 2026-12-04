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
	if err := ks.ChangePassphrase("second passphrase", fastKDF); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, "first passphrase"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("old passphrase still opens: %v", err)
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
	if _, err := os.Stat(filepath.Join(dir, File+".bak")); err != nil {
		t.Fatal("no previous generation kept")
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
