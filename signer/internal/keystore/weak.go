package keystore

import (
	"sort"
	"strings"
)

// A passphrase of 16 characters can still be one a guesser tries early:
// "passwordpassword", "1234567890123456", "qwertyuiopasdfgh",
// "Password12345678!", "1q2w3e4r5t6y7u8i", "jennifer12345678". Published
// password lists are almost all shorter than 16 characters, so rather than
// carry one, weakPassphrase refuses the shapes the long entries on those
// lists take: a short unit repeated, few distinct characters, and what is
// left once keyboard, keypad and alphabet runs and the most common words
// and names are taken out, with the usual digit-for-letter swaps undone and
// doubled characters counted once.
//
// It is a floor, not a measure of strength: two uncommon words run together
// pass it. The advice shown with every refusal, several random words, is
// what makes a passphrase strong.

// sequences are runs a guesser walks along: the alphabet, digits, the rows,
// columns and diagonals of a QWERTY keyboard, and the columns and rows of
// a number pad, in either direction.
var sequences = []string{
	"abcdefghijklmnopqrstuvwxyz",
	"01234567890",
	"qwertyuiop",
	"asdfghjkl",
	"zxcvbnm",
	"1qaz2wsx3edc4rfv5tgb6yhn7ujm8ik9ol0p",
	"qazwsxedcrfvtgbyhnujmikolp",
	"1q2w3e4r5t6y7u8i9o0p",
	"q1w2e3r4t5y6u7i8o9p0",
	"a1s2d3f4g5h6j7k8l9",
	"1a2s3d4f5g6h7j8k9l",
	"qawsedrftgyhujikolp",
	"azsxdcfvgbhnjmk",
	"!@#$%^&*()",
	"147258369",
	"741852963",
	"789456123",
	"963852741",
	"369258147",
	"159357",
	"13579",
	"24680",
}

// commonWords open or fill most long entries on published password lists:
// the words themselves, names, teams, seasons, months and days. They are
// matched case-insensitively, anywhere, longest first.
var commonWords = strings.Fields(`
	password passw0rd p@ssword p@ssw0rd passphrase passcode qwerty azerty
	letmein iloveyou welcome administrator admin root user guest monkey
	dragon master sunshine princess football baseball basketball soccer
	hockey shadow superman batman spiderman trustno1 secret changeme default
	login hello freedom whatever starwars pokemon minecraft lute airgap
	algorand algo crypto bitcoin ethereum wallet computer internet samsung
	google apple android iphone michael jennifer jessica jordan thomas
	charlie daniel andrew joshua matthew robert william ashley nicole
	michelle anthony hannah george harley ranger hunter killer soldier
	buster tigger pepper ginger cookie flower angel lovely mustang ferrari
	mercedes porsche yankees cowboys steelers lakers arsenal chelsea
	liverpool manchester united barcelona madrid juventus summer winter
	spring autumn january february march april june july august september
	october november december monday tuesday wednesday thursday friday
	saturday sunday test temp pass love fuck shit asdf zxcv abc123 qwe123
	access system server office money happy lucky magic purple orange
	yellow silver golden diamond forever family friend number phone school
	london paris newyork america england`)

func init() {
	sort.SliceStable(commonWords, func(i, j int) bool { return len(commonWords[i]) > len(commonWords[j]) })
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
// words are taken out: more than one more name or word of the usual length.
const minLeft = 10

// weakPassphrase says why a passphrase of acceptable length is still
// guessable, or returns "". It is given the passphrase as it is counted:
// in NFKC form (so fullwidth letters are plain ones) and without spaces.
func weakPassphrase(passphrase string) string {
	s := strings.ToLower(passphrase)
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
	// Doubled characters ("1122334455667788", "ppaasswwoorrdd") are judged
	// once as typed and once with each run counted as one character.
	if left(runes) < minLeft || left(undouble(runes)) < minLeft {
		return "That is mostly keyboard runs, counting or common words"
	}
	return ""
}

// unleet undoes the swaps of digits and signs for the letters they look
// like, one rune for one.
var unleet = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "8", "b", "@", "a", "$", "s", "!", "i")

// undouble counts each run of one character once.
func undouble(runes []rune) []rune {
	var out []rune
	for i, r := range runes {
		if i == 0 || r != runes[i-1] {
			out = append(out, r)
		}
	}
	return out
}

// left is how many characters remain once the common words, as typed or
// with letters swapped for digits and signs, and every run of three or
// more characters that follows a sequence, forward or backward, are taken
// out.
func left(runes []rune) int {
	drop := make([]bool, len(runes))
	mark := func(text []rune, word []rune) {
		for i := 0; i+len(word) <= len(text); i++ {
			if string(text[i:i+len(word)]) == string(word) {
				for k := i; k < i+len(word); k++ {
					drop[k] = true
				}
			}
		}
	}
	plain := []rune(unleet.Replace(string(runes)))
	for _, w := range commonWords {
		word := []rune(w)
		mark(runes, word)
		// The replacer maps one rune to one, so positions line up.
		if len(plain) == len(runes) {
			mark(plain, word)
		}
	}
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
	n := 0
	for _, d := range drop {
		if !d {
			n++
		}
	}
	return n
}

func reverse(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}
