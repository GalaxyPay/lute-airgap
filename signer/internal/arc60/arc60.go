// Package arc60 decides whether a data request may be signed, and builds the
// bytes that are signed. ARC-60 (still a draft) lets a site ask a wallet to
// sign data; the only scope wallets accept today is AUTH, "Sign in with
// Algorand" (SIWA), and that is all this package accepts.
//
// It follows what Lute and Pera sign, which is the draft's formula, not its
// prose: the signature is over sha256(data) || sha256(authenticatorData),
// 64 bytes, with no prefix. Since nothing separates those bytes from what
// Algorand verifies elsewhere, 64 bytes that start like a logic signature's
// are refused (keys.CheckData). The checks are Lute's (src/classes/LuteData.ts),
// in its order, apart from the one that compares the domain with the site
// that asked: the device cannot see the site, so it shows the domain
// instead. A few are stricter: the account address must be an address, and
// every field has a size cap.
//
// The device never signs bytes the wallet supplies: it parses the message,
// checks it, and hashes it itself. A 64-byte message cannot be taken for a
// transaction, whose bytes to sign are "TX" and a msgpack transaction of
// well over 64 bytes (a sender and a genesis hash alone are 64).
package arc60

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

// ScopeAuth is ARC-60's AUTH scope: a SIWA message.
const ScopeAuth = 1

// The signature schemes a SIWA message can name.
const (
	Ed25519 = "ed25519"
	Falcon  = "falcon-1024-det"
)

// SIWA is a "Sign in with Algorand" message. Optional fields are nil when
// absent.
type SIWA struct {
	Domain         *string   `json:"domain"`
	AccountAddress *string   `json:"account_address"`
	URI            *string   `json:"uri"`
	Version        *string   `json:"version"`
	ChainID        *string   `json:"chain_id"`
	Type           *string   `json:"type"`
	Statement      *string   `json:"statement"`
	Nonce          *string   `json:"nonce"`
	IssuedAt       *string   `json:"issued-at"`
	ExpirationTime *string   `json:"expiration-time"`
	NotBefore      *string   `json:"not-before"`
	RequestID      *string   `json:"request-id"`
	Resources      *[]string `json:"resources"`
}

// Message is a data request that passed every check that does not depend
// on the key: what review shows and what core signs.
type Message struct {
	Request *format.DataRequest
	SIWA    SIWA
	// Scheme is the signature scheme the request asks for: Ed25519 or
	// Falcon.
	Scheme string
}

// Error is a reason a request cannot be signed, worded for the user.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func errf(format string, a ...any) error { return &Error{fmt.Sprintf(format, a...)} }

// checkData is keys.CheckData; a test replaces it, since no honest
// message's hash can be ground to a refused prefix in a test's time.
var checkData = keys.CheckData

// Caps on each field of the message, in bytes. The whole message is
// already capped at format.MaxDataBytes.
const (
	maxField     = 1024
	maxURI       = 2048
	maxResources = 32
)

// Check runs every check that does not depend on the key, in Lute's order.
// The key's checks are CheckKey's.
func Check(req *format.DataRequest) (*Message, error) {
	// 1. What Lute's validate() switches on.
	if req.Encoding != "base64" {
		return nil, errf("The data is in an encoding this device cannot read (%q)", printable(req.Encoding))
	}
	if req.Scope != ScopeAuth {
		return nil, errf("This device signs only sign-in requests (scope %d), not scope %d", ScopeAuth, req.Scope)
	}
	// 2. The authenticator data starts with the hash of the domain, which
	// binds the signature to it.
	domainHash := sha256.Sum256([]byte(req.Domain))
	if len(req.AuthenticatorData) < 32 || !bytes.Equal(req.AuthenticatorData[:32], domainHash[:]) {
		return nil, errf("The authenticator data does not match the domain %q", printable(req.Domain))
	}
	// 3. A SIWA object and nothing else.
	siwa, err := parseSIWA(req.Data)
	if err != nil {
		return nil, err
	}
	// 4. Exactly its canonical form, so that what is shown is all that is
	// signed: no duplicate keys, no spacing, no alternative escapes.
	if !bytes.Equal(Canonical(siwa), req.Data) {
		return nil, errf("The sign-in message is not in canonical JSON form (RFC 8785)")
	}
	// 5. The domains and schemes agree.
	if *siwa.Domain != req.Domain {
		return nil, errf("The message is for %q, but the request names %q", printable(*siwa.Domain), printable(req.Domain))
	}
	scheme := req.Scheme
	if scheme == "" {
		scheme = Ed25519
	}
	if *siwa.Type != scheme {
		return nil, errf("The message names the %q scheme, but the request asks for %q", printable(*siwa.Type), printable(scheme))
	}
	m := &Message{Request: req, SIWA: *siwa, Scheme: scheme}
	// Not one of Lute's checks: the bytes signed must not be valid as a
	// logic signature (keys.CheckData). Keys.SignData checks again.
	if err := checkData(m.ToSign()); err != nil {
		return nil, &Error{err.Error()}
	}
	return m, nil
}

// CheckKey checks the message against the key asked to sign it: of type t,
// and for an xHD key at path p. The key's address is the request's signer;
// core checks that the derived key has it, which for Falcon also checks the
// public key.
func (m *Message) CheckKey(t keys.Type, p keys.Path) error {
	want := Ed25519
	if t == keys.Falcon25 {
		want = Falcon
	}
	if m.Scheme != want {
		return errf("The request asks for the %q signature scheme, but the key of this %s account uses %q", printable(m.Scheme), t.Label(), want)
	}
	// 6. A derivation path names one account under an HD phrase.
	if hd := m.Request.HDPath; hd != "" {
		if t != keys.XHD {
			return errf("The request names a derivation path, but the account is not an HD account")
		}
		if hd != p.String() {
			return errf("The request names the path %s, but the account is at %s", printable(hd), p)
		}
	}
	return nil
}

// ToSign is the 64 bytes that are signed: sha256(data) || sha256(authenticatorData).
func (m *Message) ToSign() [64]byte {
	var out [64]byte
	d := sha256.Sum256(m.Request.Data)
	a := sha256.Sum256(m.Request.AuthenticatorData)
	copy(out[:32], d[:])
	copy(out[32:], a[:])
	return out
}

func parseSIWA(data []byte) (*SIWA, error) {
	bad := func(why string) error {
		return errf("The data is not a sign-in message this device can read: %s", why)
	}
	if !utf8.Valid(data) {
		return nil, bad("it is not UTF-8 text")
	}
	var s SIWA
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.As(err, &typeErr) && typeErr.Field != "":
			return nil, bad(fmt.Sprintf("%q has the wrong type", typeErr.Field))
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			return nil, bad("it has a field " + printable(strings.TrimPrefix(err.Error(), "json: unknown field ")) + " that a sign-in message does not")
		}
		return nil, bad("it is not a JSON object of text fields")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, bad("there is more after the JSON object")
	}
	for _, r := range []struct {
		name string
		v    *string
	}{
		{"domain", s.Domain}, {"account_address", s.AccountAddress}, {"uri", s.URI},
		{"version", s.Version}, {"chain_id", s.ChainID}, {"type", s.Type},
	} {
		if r.v == nil {
			return nil, bad(fmt.Sprintf("%q is missing", r.name))
		}
	}
	if *s.Type != Ed25519 && *s.Type != Falcon {
		return nil, errf("The message names a signature scheme this device does not know (%q)", printable(*s.Type))
	}
	if addr, err := types.DecodeAddress(*s.AccountAddress); err != nil || addr.String() != *s.AccountAddress {
		return nil, bad("its account_address is not an Algorand address")
	}
	for _, f := range s.fields() {
		max := maxField
		if f.name == "uri" {
			max = maxURI
		}
		if f.v != nil && len(*f.v) > max {
			return nil, bad(fmt.Sprintf("%q is longer than %d bytes", f.name, max))
		}
	}
	if s.Resources != nil {
		if len(*s.Resources) > maxResources {
			return nil, bad(fmt.Sprintf("it lists more than %d resources", maxResources))
		}
		for _, r := range *s.Resources {
			if len(r) > maxURI {
				return nil, bad(fmt.Sprintf("a resource is longer than %d bytes", maxURI))
			}
		}
	}
	return &s, nil
}

type namedField struct {
	name string
	v    *string
}

// fields are the message's text fields by JSON name.
func (s *SIWA) fields() []namedField {
	return []namedField{
		{"domain", s.Domain}, {"account_address", s.AccountAddress}, {"uri", s.URI},
		{"version", s.Version}, {"chain_id", s.ChainID}, {"type", s.Type},
		{"statement", s.Statement}, {"nonce", s.Nonce}, {"issued-at", s.IssuedAt},
		{"expiration-time", s.ExpirationTime}, {"not-before", s.NotBefore},
		{"request-id", s.RequestID},
	}
}

// Canonical writes s as RFC 8785 (JCS) does: keys sorted by UTF-16 code
// unit, which for these ASCII keys is byte order; no whitespace; strings
// escaped as ECMAScript's JSON.stringify escapes them. SIWA has no numbers,
// so JCS's number formatting is not needed.
func Canonical(s *SIWA) []byte {
	type member struct {
		key   string
		value []byte
	}
	var members []member
	for _, f := range s.fields() {
		if f.v != nil {
			members = append(members, member{f.name, jcsString(*f.v)})
		}
	}
	if s.Resources != nil {
		var b bytes.Buffer
		b.WriteByte('[')
		for i, r := range *s.Resources {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(jcsString(r))
		}
		b.WriteByte(']')
		members = append(members, member{"resources", b.Bytes()})
	}
	sort.Slice(members, func(i, j int) bool { return members[i].key < members[j].key })
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(jcsString(m.key))
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// jcsString is JSON.stringify of a string: quote, backslash and control
// characters escaped, the short forms where JSON has them, and everything
// else as it is. s is valid UTF-8, so there are no lone surrogates.
func jcsString(s string) []byte {
	var b bytes.Buffer
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if c < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
	return b.Bytes()
}

// printable keeps wallet-supplied text in an error message from driving the
// terminal, and short.
func printable(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == 80 {
			b.WriteString("...")
			break
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == utf8.RuneError {
			r = '?'
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
