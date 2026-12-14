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

// A seed sealed under one account's address does not open under another's,
// even for someone holding the master key who rewrites the vault.
func TestRecordMovedUnderAnotherAddressIsRejected(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "a passphrase", fastKDF)
	a, _ := ks.Add(keys.Algo25, seed(1), keys.Path{}, "A")
	b, _ := ks.Add(keys.Algo25, seed(9), keys.Path{}, "B")
	ks.data.Keys[0].Seed, ks.data.Keys[1].Seed = ks.data.Keys[1].Seed, ks.data.Keys[0].Seed
	if err := ks.save(); err != nil {
		t.Fatal(err)
	}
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

// Without the passphrase, the file shows nothing of the accounts, and no
// change to any part of it opens: the vault, the wrapped key, the cost, the
// hardware binding.
func TestFileHidesAndBindsEverything(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "a passphrase", fastKDF)
	m, _ := ks.Add(keys.Falcon25, seed(3), keys.Path{}, "Savings")
	x, _ := ks.Add(keys.XHD, seed(4), keys.Path{Account: 2}, "Spending")
	ks.Lock()
	path := filepath.Join(dir, File)
	raw, _ := os.ReadFile(path)
	// Search the file with its base64 taken out: random ciphertext holds
	// a short name like "xhd" by chance in about one run in fifty. Each
	// piece taken out must be base64, so nothing readable hides there.
	var parsed file
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	plain := raw
	for _, s := range []string{parsed.MK.IV, parsed.MK.CT, parsed.Vault.IV, parsed.Vault.CT} {
		if _, err := base64.StdEncoding.DecodeString(s); err != nil || s == "" {
			t.Fatalf("sealed field %q is not base64", s)
		}
		plain = bytes.ReplaceAll(plain, []byte(`"`+s+`"`), []byte(`""`))
	}
	for _, secret := range []string{m.Addr, x.Addr, "Savings", "Spending", m.FalconPK[:40], "falcon25", "xhd"} {
		if bytes.Contains(plain, []byte(secret)) {
			t.Errorf("the file shows %q", secret)
		}
	}
	tamper := func(name string, change func(f *file), wrongPass bool) {
		t.Helper()
		var f file
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		change(&f)
		out, _ := json.Marshal(f)
		os.WriteFile(path, out, 0o600)
		_, err := Open(dir, "a passphrase")
		switch {
		case err == nil:
			t.Errorf("%s: opened", name)
		case wrongPass != errors.Is(err, ErrWrongPassphrase):
			t.Errorf("%s: %v", name, err)
		}
	}
	flip := func(s *sealed) {
		ct, _ := base64.StdEncoding.DecodeString(s.CT)
		ct[0] ^= 1
		s.CT = base64.StdEncoding.EncodeToString(ct)
	}
	// The vault opens only after the passphrase proved right: damage.
	tamper("vault", func(f *file) { flip(&f.Vault) }, false)
	tamper("vault swapped for the key's", func(f *file) { f.Vault = f.MK }, false)
	// Anything that changes the key derived, or the wrapped key itself,
	// cannot be told from a wrong passphrase.
	tamper("wrapped key", func(f *file) { flip(&f.MK) }, true)
	tamper("memory cost", func(f *file) { f.KDF.M *= 2 }, true)
	tamper("passes", func(f *file) { f.KDF.T++ }, true)
	tamper("lanes", func(f *file) { f.KDF.P++ }, true)
	tamper("salt", func(f *file) {
		salt, _ := base64.StdEncoding.DecodeString(f.KDF.Salt)
		salt[0] ^= 1
		f.KDF.Salt = base64.StdEncoding.EncodeToString(salt)
	}, true)
	// A cost no build writes is damage, refused before any memory is asked
	// for.
	tamper("memory beyond any build's", func(f *file) { f.KDF.M = maxKDFMemory + 1 }, false)
	tamper("passes beyond any build's", func(f *file) { f.KDF.T = maxKDFPasses + 1 }, false)
	tamper("format version", func(f *file) { f.V = 1 }, false)
	os.WriteFile(path, raw, 0o600)
	if _, err := Open(dir, "a passphrase"); err != nil {
		t.Fatalf("the original no longer opens: %v", err)
	}
}

// The cost and binding are bound to the wrapped key: a key wrapped under one
// set of parameters does not open when the file names another, even with a
// Derive that ignores them.
func TestKDFBoundToWrappedKey(t *testing.T) {
	dir := t.TempDir()
	fixed := func(string, KDF) ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil }
	ks, err := CreateWith(dir, "a passphrase", fastKDF, fixed)
	if err != nil {
		t.Fatal(err)
	}
	ks.Lock()
	path := filepath.Join(dir, File)
	raw, _ := os.ReadFile(path)
	var f file
	json.Unmarshal(raw, &f)
	f.KDF.HW = HWAndroid
	out, _ := json.Marshal(f)
	os.WriteFile(path, out, 0o600)
	if _, err := OpenWith(dir, "a passphrase", fixed); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("a changed binding opened: %v", err)
	}
}

// Two accounts cannot share a name, as a person would read it.
func TestNamesAreUnique(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "a passphrase", fastKDF)
	a, _ := ks.Add(keys.Algo25, seed(1), keys.Path{}, "Savings")
	for _, name := range []string{"Savings", "savings", " SAVINGS ", "Ｓａｖｉｎｇｓ"} {
		if _, err := ks.Add(keys.Algo25, seed(2), keys.Path{}, name); !errors.Is(err, ErrNameTaken) {
			t.Errorf("%q: %v", name, err)
		}
	}
	b, err := ks.Add(keys.Algo25, seed(2), keys.Path{}, "Spending")
	if err != nil {
		t.Fatal(err)
	}
	if err := ks.Rename(b.Addr, "savings"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("rename onto another's name: %v", err)
	}
	if err := ks.Rename(a.Addr, "SAVINGS"); err != nil {
		t.Fatalf("renaming an account to its own name: %v", err)
	}
	if !ks.NameInUse("spending", a.Addr) || ks.NameInUse("spending", b.Addr) {
		t.Fatal("NameInUse")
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
	mk := ks.mk
	ks.Lock()
	if !bytes.Equal(mk, make([]byte, 32)) || ks.mk != nil {
		t.Fatal("master key not zeroed and dropped")
	}
	// A locked keystore writes nothing: a save under the zeroed key would
	// leave a file no passphrase opens.
	before, _ := os.ReadFile(filepath.Join(dir, File))
	if _, err := ks.Add(keys.Algo25, seed(1), keys.Path{}, "Late"); err == nil {
		t.Fatal("a locked keystore took an account")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, File)); !bytes.Equal(before, after) {
		t.Fatal("a locked keystore wrote the file")
	}
	if _, err := Open(dir, "a passphrase"); err != nil {
		t.Fatalf("after a write refused while locked: %v", err)
	}
}

// A name must be something a person can see and tell apart: Add and Rename
// both refuse the rest, whichever front end asks.
func TestNamesAreChecked(t *testing.T) {
	ks, _ := Create(t.TempDir(), "a passphrase", fastKDF)
	a, err := ks.Add(keys.Algo25, seed(1), keys.Path{}, "  Savings  ")
	if err != nil || a.Name != "Savings" {
		t.Fatalf("a name is trimmed: %q %v", a.Name, err)
	}
	long := strings.Repeat("S", MaxName)
	for name, want := range map[string]error{
		"":                      ErrNameEmpty,
		"   ":                   ErrNameEmpty,
		"\u3000":                ErrNameEmpty,
		long + "1":              ErrNameLong,
		strings.Repeat("語", 22): ErrNameLong, // 66 bytes
		"Sav\x00ings":           ErrNameChars,
		"Sav\u200bings":         ErrNameChars,
		"Sav\u00adings":         ErrNameChars,
		"Sav\u202eings":         ErrNameChars,
		"Sav\u2028ings":         ErrNameChars,
		"Sav\ufe0fings":         ErrNameChars,
		"Sav\u3164ings":         ErrNameChars,
		"Sav\xffings":           ErrNameChars,
		"My\u00a0Savings":       ErrNameChars,
		"My\u3000Savings":       ErrNameChars,
		"\u0301\u0302":          ErrNameChars,
	} {
		if _, err := ks.Add(keys.Algo25, seed(2), keys.Path{}, name); !errors.Is(err, want) {
			t.Errorf("Add %q: %v, want %v", name, err, want)
		}
		if err := ks.Rename(a.Addr, name); !errors.Is(err, want) {
			t.Errorf("Rename %q: %v, want %v", name, err, want)
		}
	}
	// Space between the words does not make a new name.
	if _, err := ks.Add(keys.Algo25, seed(2), keys.Path{}, "My  Savings"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"my savings", "MY   SAVINGS", "Ｍｙ Ｓａｖｉｎｇｓ"} {
		if _, err := ks.Add(keys.Algo25, seed(3), keys.Path{}, name); !errors.Is(err, ErrNameTaken) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if err := ks.Rename(a.Addr, long); err != nil {
		t.Fatalf("a name of the longest length: %v", err)
	}
}

// The keystore is never written or read through a link someone left on the
// key partition.
func TestLinksAreNotFollowed(t *testing.T) {
	dir := t.TempDir()
	ks, _ := Create(dir, "a passphrase", fastKDF)
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("untouched"), 0o600)
	if err := os.Symlink(victim, filepath.Join(dir, File+".tmp")); err != nil {
		t.Fatal(err)
	}
	if _, err := ks.Add(keys.Algo25, seed(1), keys.Path{}, "A"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "untouched" {
		t.Fatal("the save went through the planted link")
	}
	if st, err := os.Lstat(filepath.Join(dir, File)); err != nil || !st.Mode().IsRegular() {
		t.Fatalf("the keystore is not an ordinary file: %v", err)
	}
	ks.Lock()
	// A link in the keystore's own place is reported, not followed and not
	// taken for an empty device.
	real := filepath.Join(dir, "elsewhere.json")
	os.Rename(filepath.Join(dir, File), real)
	os.Symlink(real, filepath.Join(dir, File))
	if !Exists(dir) {
		t.Fatal("a link in the keystore's place reads as no keystore")
	}
	if _, err := Open(dir, "a passphrase"); err == nil || !strings.Contains(err.Error(), "not an ordinary file") {
		t.Fatalf("opened through a link: %v", err)
	}
	if _, err := Create(dir, "a passphrase", fastKDF); err == nil {
		t.Fatal("created over a link")
	}
}

func TestPassphraseProblem(t *testing.T) {
	for _, weak := range []string{
		"short", "password12", "aaaaaaaaaaaaaaaaaaaa", "passwordpassword",
		"1234567890123456", "qwertyuiopasdfgh", "Password12345678!",
		"abcabcabcabcabcabc", "Correct Horse Battery Staple", "aabbccddeeaabbccdd",
		"iloveyou iloveyou", "zxcvbnm1234567890", "P@ssw0rd2024abcdef",
		// Eight characters, padded with what does not count.
		"Zq7#mV2p        ", "x q z j k w v p ", "abcdefgh\u200b\u200b\u200b\u200b\u200b\u200b\u200b\u200bzzq",
		"z\u0301q\u0301x\u0301j\u0301k\u0301w\u0301v\u0301p\u0301",
		// Keyboard and keypad walks, doubled digits, swapped letters.
		"1q2w3e4r5t6y7u8i", "1122334455667788", "1472583691472583",
		"ppaasswwoorrdd1122", "Adm1n1strat0r2024",
		// Common words and names with a little added.
		"administrator123", "passwordsummer26", "jennifer12345678",
		"manchesterunited", "ｐａｓｓｗｏｒｄｐａｓｓｗｏｒｄ1",
	} {
		if PassphraseProblem(weak) == "" {
			t.Errorf("%q accepted", weak)
		}
	}
	for _, good := range []string{
		"correct horse battery", "violin tundra pebble mosaic",
		"gravel orbit lantern", "my cat ate 3 green figs",
		"Zq7#mV2pL9xR4tKw",
	} {
		if p := PassphraseProblem(good); p != "" {
			t.Errorf("%q refused: %s", good, p)
		}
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

	// Removing one account of a phrase leaves the phrase in the others.
	same := func(addr string, want ...string) {
		t.Helper()
		others, err := ks.SamePhrase(addr)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, o := range others {
			got = append(got, o.Name)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("same phrase as %s: %v, want %v", addr, got, want)
		}
	}
	same(first.Addr, "Index 5", "Seventh")
	same(seventh.Addr, "First", "Index 5")
	same(other.Addr)
	same(classic.Addr)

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
