package keys

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/sha512"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"

	"github.com/GalaxyPay/lute-airgap/signer/internal/wordlist"
)

// BIP-39 recovery phrases, as Lute and Pera make them for xHD accounts. The
// words carry entropy plus a SHA-256 checksum; PBKDF2 stretches the words
// into the 64-byte seed the xHD root key comes from.

var wordIndex = sync.OnceValue(func() map[string]int {
	m := make(map[string]int, len(wordlist.English))
	for i, w := range wordlist.English {
		m[w] = i
	}
	return m
})

// bip39Words turns 16 to 32 bytes of entropy, in steps of 4, into 12 to 24
// words.
func bip39Words(entropy []byte) ([]string, error) {
	n := len(entropy)
	if n < 16 || n > 32 || n%4 != 0 {
		return nil, fmt.Errorf("BIP-39 entropy must be 16 to 32 bytes in steps of 4, not %d", n)
	}
	sum := sha256.Sum256(entropy)
	bit := func(i int) int {
		if i < n*8 {
			return int(entropy[i/8]>>(7-i%8)) & 1
		}
		i -= n * 8 // checksum bits: n/4 of them, all in the first byte
		return int(sum[0]>>(7-i)) & 1
	}
	count := (n*8 + n/4) / 11
	words := make([]string, count)
	for w := range count {
		idx := 0
		for b := range 11 {
			idx = idx<<1 | bit(w*11+b)
		}
		words[w] = wordlist.English[idx]
	}
	return words, nil
}

// errChecksum means every word is in the list but the phrase as a whole is
// not one: usually a word typed wrong or two words swapped.
var errChecksum = errors.New("not a valid recovery phrase (checksum)")

// bip39Entropy turns 12, 15, 18, 21 or 24 words back into their entropy,
// checking the checksum. Words must be lowercase.
func bip39Entropy(words []string) ([]byte, error) {
	count := len(words)
	if count < 12 || count > 24 || count%3 != 0 {
		return nil, fmt.Errorf("a BIP-39 phrase has 12 to 24 words in steps of 3, not %d", count)
	}
	packed := make([]byte, (count*11+7)/8)
	defer clear(packed)
	index := wordIndex()
	for w, word := range words {
		idx, ok := index[word]
		if !ok {
			return nil, fmt.Errorf("word %d is not in the word list", w+1)
		}
		for b := range 11 {
			if idx>>(10-b)&1 == 1 {
				i := w*11 + b
				packed[i/8] |= 0x80 >> (i % 8)
			}
		}
	}
	n := count * 4 / 3 // entropy bytes; the remaining count/3 bits are checksum
	entropy := make([]byte, n)
	copy(entropy, packed[:n])
	csBits := count / 3
	mask := byte(0xff << (8 - csBits))
	sum := sha256.Sum256(entropy)
	if packed[n]&mask != sum[0]&mask {
		clear(entropy)
		return nil, errChecksum
	}
	return entropy, nil
}

// bip39Seed is the 64-byte seed for a phrase. Lute and Pera use no
// passphrase; the parameter exists for the published test vectors.
func bip39Seed(words []string, passphrase string) []byte {
	salt := []byte("mnemonic" + norm.NFKD.String(passphrase))
	seed, err := pbkdf2.Key(sha512.New, norm.NFKD.String(strings.Join(words, " ")), salt, 2048, 64)
	if err != nil {
		// Only FIPS-only mode refuses these parameters; the signer never runs in it.
		panic(err)
	}
	return seed
}
