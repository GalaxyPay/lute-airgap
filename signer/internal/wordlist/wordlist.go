// Package wordlist holds the 2048 English words recovery phrases are made of
// (BIP-39), for completing words as they are typed. The Algorand SDK checks
// the phrase itself; a test confirms this list is the one it uses.
package wordlist

import (
	_ "embed"
	"strings"
)

//go:embed english.txt
var raw string

// English is the word list, in order.
var English = strings.Fields(raw)
