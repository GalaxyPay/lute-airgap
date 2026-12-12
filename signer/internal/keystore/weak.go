package keystore

import (
	"strings"
	"unicode"
)

// A passphrase of 16 characters can still be one a guesser tries early:
// "passwordpassword", "1234567890123456", "qwertyuiopasdfgh",
// "Password12345678!". Published password lists are almost all shorter than
// 16 characters, so rather than carry one, weakPassphrase refuses the shapes
// the long entries on those lists take: a short unit repeated, few distinct
// characters, and what is left once keyboard and alphabet runs and the most
// common words are taken out.

// sequences are runs a guesser walks along: the alphabet, digits and the
// rows of a QWERTY keyboard, in either direction.
var sequences = []string{
	"abcdefghijklmnopqrstuvwxyz",
	"01234567890",
	"qwertyuiop",
	"asdfghjkl",
	"zxcvbnm",
	"1qaz2wsx3edc4rfv5tgb6yhn7ujm8ik9ol0p",
	"!@#$%^&*()",
}

// commonWords open or fill most long entries on published password lists.
// They are matched case-insensitively, anywhere.
var commonWords = []string{
	"password", "passw0rd", "p@ssword", "p@ssw0rd", "qwerty", "letmein",
	"iloveyou", "welcome", "admin", "monkey", "dragon", "master", "sunshine",
	"princess", "football", "baseball", "shadow", "superman", "batman",
	"trustno1", "secret", "changeme", "default", "login", "hello", "freedom",
	"whatever", "starwars", "pokemon", "lute", "airgap", "algorand", "crypto",
	"bitcoin", "wallet", "passphrase",
}

// famous are passphrases long enough to pass every other rule that are
// known to every guesser, spaces and case ignored.
var famous = []string{
	"correcthorsebatterystaple",
	"thequickbrownfoxjumpsoverthelazydog",
	"tobeornottobethatisthequestion",
	"maytheforcebewithyou",
	"allyourbasearebelongtous",
	"loremipsumdolorsitamet",
	"iamthewalrusgoogoogjoob",
}

// minLeft is how many characters must remain once sequences and common
// words are taken out.
const minLeft = 8

// weakPassphrase says why a passphrase of acceptable length is still
// guessable, or returns "".
func weakPassphrase(passphrase string) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, passphrase)
	runes := []rune(s)
	for _, f := range famous {
		if s == f {
			return "That passphrase is well known"
		}
	}
	for unit := 1; unit <= len(runes)/2; unit++ {
		if len(runes)%unit == 0 && strings.Repeat(string(runes[:unit]), len(runes)/unit) == s {
			return "That is a short pattern repeated"
		}
	}
	distinct := map[rune]bool{}
	for _, r := range runes {
		distinct[r] = true
	}
	if len(distinct) < 6 {
		return "That uses too few different characters"
	}
	if left := len([]rune(stripPatterns(s))); left < minLeft {
		return "That is mostly keyboard runs, counting or common words"
	}
	return ""
}

// stripPatterns removes the common words, then every run of three or more
// characters that follows a sequence, forward or backward.
func stripPatterns(s string) string {
	for _, w := range commonWords {
		s = strings.ReplaceAll(s, w, "")
	}
	runes := []rune(s)
	drop := make([]bool, len(runes))
	for _, seq := range sequences {
		for _, q := range []string{seq, reverse(seq)} {
			for i := range runes {
				n := 0
				for i+n < len(runes) && strings.Contains(q, string(runes[i:i+n+1])) {
					n++
				}
				if n >= 3 {
					for k := i; k < i+n; k++ {
						drop[k] = true
					}
				}
			}
		}
	}
	var b strings.Builder
	for i, r := range runes {
		if !drop[i] {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func reverse(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}
