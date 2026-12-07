package release

import (
	"errors"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/blake2b"
)

func TestSignAndCheck(t *testing.T) {
	sk, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	other, _ := GenerateKey()
	keys := []PublicKey{other.Public(), sk.Public()}
	msg := []byte("the system file")
	sig, err := sk.Sign(msg, KindUpdate+" 0.4.0")
	if err != nil {
		t.Fatal(err)
	}

	v, key, err := Check(keys, KindUpdate, msg, sig)
	if err != nil || v != "0.4.0" || key.ID != sk.ID {
		t.Fatalf("Check = %q, %v, %v", v, key.IDString(), err)
	}
	if _, _, err := Check(keys, KindImage, msg, sig); err == nil {
		t.Fatal("an update signature passed as an image signature")
	}
	if _, _, err := Check(keys, KindUpdate, []byte("the system filE"), sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("changed file: %v", err)
	}
	if _, _, err := Check([]PublicKey{other.Public()}, KindUpdate, msg, sig); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown key: %v", err)
	}
	// The version is in the trusted comment, which the global signature
	// covers: it cannot be edited.
	forged := strings.Replace(string(sig), "0.4.0", "9.9.9", 1)
	if _, _, err := Check(keys, KindUpdate, msg, []byte(forged)); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("edited version: %v", err)
	}
	// The algorithm bytes are not signed. Relabeled "Ed" (legacy: the file
	// itself is signed), the signature would vouch for the file's hash as
	// if it were the file.
	lines := strings.Split(string(sig), "\n")
	raw, _ := b64.DecodeString(lines[1])
	raw[1] = 'd'
	lines[1] = b64.EncodeToString(raw)
	hash := blake2b.Sum512(msg)
	if _, _, err := Check(keys, KindUpdate, hash[:], []byte(strings.Join(lines, "\n"))); err == nil {
		t.Fatal("a relabeled signature passed for the file's hash")
	}
}

func TestKeyFilesRoundTrip(t *testing.T) {
	sk, _ := GenerateKey()
	back, err := ParseSecretKey(sk.File())
	if err != nil || back.ID != sk.ID || !back.Key.Equal(sk.Key) {
		t.Fatalf("secret key: %v", err)
	}
	for _, text := range []string{sk.Public().File(), sk.Public().String()} {
		pk, err := ParsePublicKey(text)
		if err != nil || pk.ID != sk.ID || !pk.Key.Equal(sk.Public().Key) {
			t.Fatalf("public key from %q: %v", text, err)
		}
	}
	if _, err := ParsePublicKey(sk.File()); err == nil {
		t.Fatal("a secret key was taken as a public key")
	}
}

// testdata/hello.txt.minisig was made by the minisign tool itself, with the
// key in testdata/minisign.pub, so this checks real interoperability.
func TestVerifiesMinisignOutput(t *testing.T) {
	pub, _ := os.ReadFile("testdata/minisign.pub")
	msg, _ := os.ReadFile("testdata/hello.txt")
	sig, _ := os.ReadFile("testdata/hello.txt.minisig")
	key, err := ParsePublicKey(string(pub))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := Check([]PublicKey{key}, KindUpdate, msg, sig)
	if err != nil || v != "1.2.3" {
		t.Fatalf("Check = %q, %v", v, err)
	}
	if !strings.Contains(string(pub), key.IDString()) {
		t.Fatalf("key id %s is not the one minisign printed", key.IDString())
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.4.0", "0.3.0", true}, {"0.3.0", "0.4.0", false}, {"0.3.0", "0.3.0", false},
		{"0.10.0", "0.9.9", true}, {"1.0.0", "0.99.99", true},
		{"0.1.0", "dev", true}, {"dev", "0.1.0", false}, {"0.4", "0.3.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}
