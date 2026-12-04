package keys

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// testdata/bip39_vectors.json is the English part of the BIP-39 reference
// vectors (github.com/trezor/python-mnemonic, vectors.json, MIT licence),
// whose seeds use the passphrase "TREZOR".
func TestBIP39ReferenceVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/bip39_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct{ Entropy, Mnemonic, Seed string }
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 24 {
		t.Fatalf("%d vectors", len(vectors))
	}
	for _, v := range vectors {
		entropy, _ := hex.DecodeString(v.Entropy)
		words, err := bip39Words(entropy)
		if err != nil || strings.Join(words, " ") != v.Mnemonic {
			t.Fatalf("words for %s\n got %q (%v)\nwant %q", v.Entropy, words, err, v.Mnemonic)
		}
		back, err := bip39Entropy(strings.Fields(v.Mnemonic))
		if err != nil || !bytes.Equal(back, entropy) {
			t.Fatalf("entropy for %q: got %x (%v)", v.Mnemonic, back, err)
		}
		if seed := hex.EncodeToString(bip39Seed(words, "TREZOR")); seed != v.Seed {
			t.Fatalf("seed for %q\n got %s\nwant %s", v.Mnemonic, seed, v.Seed)
		}
	}
}

func TestBIP39Refusals(t *testing.T) {
	good := strings.Fields(salonPhrase)
	if _, err := bip39Entropy(good); err != nil {
		t.Fatal(err)
	}
	swapped := append([]string(nil), good...)
	swapped[0], swapped[1] = swapped[1], swapped[0]
	if _, err := bip39Entropy(swapped); err != errChecksum {
		t.Fatalf("swapped words: %v", err)
	}
	unknown := append([]string(nil), good...)
	unknown[5] = "lute"
	if _, err := bip39Entropy(unknown); err == nil || !strings.Contains(err.Error(), "word 6") {
		t.Fatalf("unknown word: %v", err)
	}
	upper := append([]string(nil), good...)
	upper[0] = "SALON"
	if _, err := bip39Entropy(upper); err == nil {
		t.Fatal("uppercase word accepted")
	}
	for _, n := range []int{0, 11, 13, 23, 25, 27} {
		words := make([]string, n)
		for i := range words {
			words[i] = "abandon"
		}
		if _, err := bip39Entropy(words); err == nil {
			t.Fatalf("%d words accepted", n)
		}
	}
	for _, n := range []int{0, 12, 15, 33, 64} {
		if _, err := bip39Words(make([]byte, n)); err == nil {
			t.Fatalf("%d bytes of entropy accepted", n)
		}
	}
}
