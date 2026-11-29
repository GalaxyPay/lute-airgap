package tui

import (
	"crypto/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/mnemonic"

	"github.com/GalaxyPay/lute-airgap/signer/internal/wordlist"
)

func TestParseKeys(t *testing.T) {
	var names []KeyName
	for _, k := range ParseKeys([]byte("a\x1b[A\x1b[5~\r\x7f\x1b"), 0) {
		names = append(names, k.Name)
	}
	want := []KeyName{KeyChar, KeyUp, KeyPageUp, KeyEnter, KeyBackspace, KeyEscape}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("got %v, want %v", names, want)
	}
	if k := ParseKeys([]byte("é"), 0); len(k) != 1 || k[0].Ch != 'é' {
		t.Fatalf("multi-byte character: %+v", k)
	}
	// An escape sequence cut off mid-way must not read past the input.
	if k := ParseKeys([]byte("\x1b[1"), 0); len(k) != 1 || k[0].Name != KeyUnknown {
		t.Fatalf("truncated sequence: %+v", k)
	}
}

func TestWrapAndAddressLines(t *testing.T) {
	for _, line := range Wrap(strings.Repeat("word ", 40)+strings.Repeat("x", 130), 30, "  ") {
		if len(line) > 30 {
			t.Fatalf("line of %d characters: %q", len(line), line)
		}
	}
	addr := strings.Repeat("ABCD", 14) + "EF"
	one := AddressLines(addr, 80)
	two := AddressLines(addr, 40)
	if len(one) != 1 || len(two) != 2 {
		t.Fatalf("lines: %d and %d", len(one), len(two))
	}
	if one[0] != addr {
		t.Fatalf("address not shown as one 58-character string: %q", one[0])
	}
	if strings.Join(two, "") != addr {
		t.Fatal("address changed when split")
	}
}

func TestWordlistIsTheOneTheSDKUses(t *testing.T) {
	if len(wordlist.English) != 2048 {
		t.Fatalf("%d words", len(wordlist.English))
	}
	known := map[string]bool{}
	for _, w := range wordlist.English {
		known[w] = true
	}
	for i := 0; i < 200; i++ {
		seed := make([]byte, 32)
		rand.Read(seed)
		mn, err := mnemonic.FromKey(seed)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range strings.Fields(mn) {
			if !known[w] {
				t.Fatalf("the SDK produced %q, which is not in the list", w)
			}
		}
	}
}
