package tui

import (
	"crypto/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/mnemonic"

	"github.com/GalaxyPay/lute-airgap/signer/internal/testutil"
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

func TestCellsAndWideWrap(t *testing.T) {
	for s, want := range map[string]int{
		"abc": 3, "署名": 4, "ＡＢ": 4, "a\u200bb": 2, "\ufeff": 0, "한국": 4, "": 0,
		// The stick's console has no combining: a mark takes a cell, and
		// two inside the ranges the console draws wide.
		"e\u0301": 2, "か\u3099": 4, "\u3099\u309a\u302a": 6, "a\u2060b": 3, "a\u00adb": 3,
		// Wide for Unicode but not for the console: two, the larger.
		"\U0001f600": 2,
	} {
		if got := Cells(s); got != want {
			t.Errorf("Cells(%q) = %d, want %d", s, got, want)
		}
	}
	// Never fewer cells than the console draws, for any character.
	for r := rune(0x20); r <= 0x3ffff; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		if s := string(r); Cells(s) < testutil.ConsoleCells(s) {
			t.Fatalf("U+%04X counted as %d cells; the console draws %d", r, Cells(s), testutil.ConsoleCells(s))
		}
	}
	text := "Ｓｉｇｎ ｉｎ " + strings.Repeat("署名", 50) + " ok " + strings.Repeat("x", 45) + " " + strings.Repeat("\u3099", 40) + strings.Repeat("e\u0301", 40)
	for _, cols := range []int{10, 30, 31, 76} {
		lines := Wrap(text, cols, "  ")
		for _, line := range lines {
			if testutil.ConsoleCells(line) > cols {
				t.Fatalf("cols %d: line of %d cells: %q", cols, Cells(line), line)
			}
		}
		joined := strings.ReplaceAll(strings.Join(lines, ""), " ", "")
		if joined != strings.ReplaceAll(text, " ", "") {
			t.Fatalf("cols %d: text changed by wrapping", cols)
		}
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
