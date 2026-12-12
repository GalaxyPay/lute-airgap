package mobile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
)

// The phone's keystore opens only with its own hardware key: not on the
// stick, not with another phone's key, and not with the key gone.
func TestKeystoreIsBoundToTheHardwareKey(t *testing.T) {
	dir := t.TempDir()
	hw := newFakeHW()
	s := newSigner(dir, hw)
	if err := s.Setup(pass, offline); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, keystore.File))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"hw": "android-keystore"`)) {
		t.Fatalf("the file does not record the binding:\n%s", raw)
	}

	if _, err := keystore.Open(dir, pass); !errors.Is(err, keystore.ErrBoundElsewhere) {
		t.Fatalf("opened with Argon2id alone: %v", err)
	}
	if _, err := keystore.OpenWith(dir, pass, keystore.Stretch); !errors.Is(err, keystore.ErrWrongPassphrase) {
		t.Fatalf("opened without the hardware step: %v", err)
	}

	other := newFakeHW()
	other.Create()
	if err := newSigner(dir, other).Unlock(pass, offline); !errors.Is(err, keystore.ErrWrongPassphrase) {
		t.Fatalf("another phone's key: %v", err)
	}

	if err := newSigner(dir, &fakeHW{level: "tee"}).Unlock(pass, offline); err != errNoHardwareKey {
		t.Fatalf("no key: %v", err)
	}
	if err := NewSigner(dir, 0).Unlock(pass, offline); err != errNoHardware {
		t.Fatalf("no hardware: %v", err)
	}

	before := hw.macs
	if err := newSigner(dir, hw).Unlock(pass, offline); err != nil {
		t.Fatal(err)
	}
	if hw.macs != before+1 {
		t.Fatalf("%d MACs for one unlock", hw.macs-before)
	}
}

// Setup on a phone that has a keystore must not replace the hardware key,
// which would make that keystore unopenable.
func TestSetupKeepsTheKeyOfAnExistingKeystore(t *testing.T) {
	dir := t.TempDir()
	hw := newFakeHW()
	if err := newSigner(dir, hw).Setup(pass, offline); err != nil {
		t.Fatal(err)
	}
	key := bytes.Clone(hw.key)
	if err := newSigner(dir, hw).Setup(pass, offline); err == nil {
		t.Fatal("Setup ran twice")
	}
	if !bytes.Equal(key, hw.key) {
		t.Fatal("the hardware key was replaced")
	}
}

func TestSetupNeedsHardware(t *testing.T) {
	s := NewSigner(t.TempDir(), 0)
	s.kdf = fastKDF
	if err := s.Setup(pass, offline); err != errNoHardware {
		t.Fatalf("Setup: %v", err)
	}
	if s.HasKeystore() {
		t.Fatal("a keystore was made without hardware")
	}
	failing := newFakeHW()
	failing.err = errors.New("keystore busy")
	s = newSigner(t.TempDir(), failing)
	if err := s.Setup(pass, offline); err == nil || !strings.Contains(err.Error(), "keystore busy") {
		t.Fatalf("Setup with a failing MAC: %v", err)
	}
}

// A keystore made without the hardware step, as on the stick, is refused.
func TestUnboundKeystoreIsRefused(t *testing.T) {
	dir := t.TempDir()
	kdf := fastKDF
	kdf.HW = ""
	ks, err := keystore.Create(dir, pass, kdf)
	if err != nil {
		t.Fatal(err)
	}
	ks.Lock()
	hw := newFakeHW()
	hw.Create()
	if err := newSigner(dir, hw).Unlock(pass, offline); err != errNotBound {
		t.Fatalf("Unlock: %v", err)
	}
}

func TestBindingSurvivesPassphraseChange(t *testing.T) {
	dir := t.TempDir()
	hw := newFakeHW()
	s := newSigner(dir, hw)
	if err := s.Setup(pass, offline); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassphrase(pass, "another walnut harbor"); err != nil {
		t.Fatal(err)
	}
	if _, err := keystore.Open(dir, "another walnut harbor"); !errors.Is(err, keystore.ErrBoundElsewhere) {
		t.Fatalf("after a change, opened with Argon2id alone: %v", err)
	}
	if err := newSigner(dir, hw).Unlock("another walnut harbor", offline); err != nil {
		t.Fatal(err)
	}
}

func TestKeyProtection(t *testing.T) {
	hw := newFakeHW()
	s := newSigner(t.TempDir(), hw)
	if p := s.KeyProtection(); !strings.Contains(p, "when you set it up") {
		t.Fatalf("before setup: %q", p)
	}
	if err := s.Setup(pass, offline); err != nil {
		t.Fatal(err)
	}
	if p := s.KeyProtection(); !strings.Contains(p, "TEE") {
		t.Fatalf("tee: %q", p)
	}
	hw.level = "strongbox"
	if p := s.KeyProtection(); !strings.Contains(p, "StrongBox") {
		t.Fatalf("strongbox: %q", p)
	}
}
