//go:build !dev

package mobile

import "testing"

func TestRealBuildRefusesShortPassphrases(t *testing.T) {
	if DevBuild() || PassphraseProblem("a") == "" {
		t.Fatal("a real build must refuse short passphrases")
	}
	s := NewSigner(t.TempDir(), 0)
	if err := s.Setup("short", offline); err == nil {
		t.Fatal("Setup took a short passphrase")
	}
}

func TestRealBuildRequiresNoDebugging(t *testing.T) {
	r := requiredRestrictions()
	if r[len(r)-1] != "no_debugging_features" {
		t.Fatal("a locked-down phone must refuse adb")
	}
}

func TestRealBuildRefusesSoftwareKeys(t *testing.T) {
	hw := newFakeHW()
	hw.level = "software"
	s := newSigner(t.TempDir(), hw)
	if err := s.Setup(pass, offline); err != errSoftwareKey {
		t.Fatalf("Setup with a software key: %v", err)
	}
}
