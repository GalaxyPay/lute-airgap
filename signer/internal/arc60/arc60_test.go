package arc60

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

// The first CAIP-122 vector of ARC-60's reference implementation
// (assets/arc-0060/test-vectors.json in algorandfoundation/ARCs): an
// Ed25519 seed, the message it signed and the signature. Ed25519 is
// deterministic, so the same 64 bytes must give the same signature.
const (
	vectorSeed = "b12e7cb8127d8fd07b03893f1aaa743bb737cff749ebac7f9af62b376f4494cc"
	vectorPK   = "0e2a12dc464ac74ec3ef7141a3704b01a81b469b9b9437b606efc7ce2ade1571"
	vectorAddr = "BYVBFXCGJLDU5Q7POFA2G4CLAGUBWRU3TOKDPNQG57D44KW6CVY3FPIXRM"
	vectorData = "eyJhY2NvdW50X2FkZHJlc3MiOiJCWVZCRlhDR0pMRFU1UTdQT0ZBMkc0Q0xBR1VCV1JVM1RPS0RQTlFHNTdENDRLVzZDVlkzRlBJWFJNIiwiY2hhaW5faWQiOiIyODMiLCJkb21haW4iOiJhcmM2MC5pbyIsImV4cGlyYXRpb24tdGltZSI6IjIwMjItMTItMzFUMjM6NTk6NTlaIiwiaXNzdWVkLWF0IjoiMjAyMS0xMi0zMVQyMzo1OTo1OVoiLCJub25jZSI6IkE0bkVRWVkzU3M5c0NrVE13SUladWk1VmVVUzVZMUhBUURLMitpdk50WDg9Iiwibm90LWJlZm9yZSI6IjIwMjEtMTItMzFUMjM6NTk6NTlaIiwicmVzb3VyY2VzIjpbImF1dGgiLCJzaWduIl0sInN0YXRlbWVudCI6IldlIGFyZSByZXF1ZXN0aW5nIHlvdSB0byBzaWduIHRoaXMgbWVzc2FnZSB0byBhdXRoZW50aWNhdGUgdG8gYXJjNjAuaW8iLCJ0eXBlIjoiZWQyNTUxOSIsInVyaSI6Imh0dHBzOi8vYXJjNjAuaW8iLCJ2ZXJzaW9uIjoiMSJ9"
	vectorAuth = "281187fa8467178cff8d0d00caddc16d54a062eea86e4756b92fe464609aae84"
	vectorSig  = "0d03efc66ee165f1b6271905d59879021697fe1af02350c43172502d8d96b1ee41856afbe1c5d7b9911fcfc736c2800c376471aa025dcbfab421f5a67b83e009"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func vectorRequest() *format.DataRequest {
	data, _ := base64.StdEncoding.DecodeString(vectorData)
	return &format.DataRequest{
		ID: "arc60-vector", Signer: vectorAddr, Data: data, Domain: "arc60.io",
		AuthenticatorData: unhex(vectorAuth), Scope: ScopeAuth, Encoding: "base64",
	}
}

func TestReferenceVector(t *testing.T) {
	auth := sha256.Sum256([]byte("arc60.io"))
	if !bytes.Equal(auth[:], unhex(vectorAuth)) {
		t.Fatal("the vector's authenticator data is not sha256 of its domain")
	}
	m, err := Check(vectorRequest())
	if err != nil {
		t.Fatal(err)
	}
	if *m.SIWA.ChainID != "283" || len(*m.SIWA.Resources) != 2 || m.Scheme != Ed25519 {
		t.Fatalf("parsed %+v", m.SIWA)
	}
	if err := m.CheckKey(keys.Algo25, keys.Path{}); err != nil {
		t.Fatal(err)
	}
	msg := m.ToSign()
	sk := ed25519.NewKeyFromSeed(unhex(vectorSeed))
	if !bytes.Equal(sk.Public().(ed25519.PublicKey), unhex(vectorPK)) {
		t.Fatal("seed does not give the vector's public key")
	}
	if got := ed25519.Sign(sk, msg[:]); !bytes.Equal(got, unhex(vectorSig)) {
		t.Fatalf("signature %x, want %s", got, vectorSig)
	}
	// And through the device's own key.
	k, err := keys.Derive(keys.Algo25, unhex(vectorSeed), keys.Path{})
	if err != nil {
		t.Fatal(err)
	}
	defer k.Dispose()
	if k.Addr != vectorAddr {
		t.Fatalf("address %s", k.Addr)
	}
	sig, err := k.SignData(msg)
	if err != nil || !bytes.Equal(sig, unhex(vectorSig)) {
		t.Fatalf("SignData %x, %v", sig, err)
	}
}

// siwa writes a canonical message with fields over a valid base.
func siwa(fields map[string]string) []byte {
	s := SIWA{}
	base := map[string]string{
		"domain": "example.com", "account_address": vectorAddr, "uri": "https://example.com",
		"version": "1", "chain_id": "algorand:wGHE2Pwdvd7S12BL5FaOP20EGYesN73k", "type": "ed25519",
	}
	for k, v := range fields {
		base[k] = v
	}
	set := func(p **string, k string) {
		if v, ok := base[k]; ok && v != "-" {
			*p = &v
		}
	}
	set(&s.Domain, "domain")
	set(&s.AccountAddress, "account_address")
	set(&s.URI, "uri")
	set(&s.Version, "version")
	set(&s.ChainID, "chain_id")
	set(&s.Type, "type")
	set(&s.Statement, "statement")
	set(&s.Nonce, "nonce")
	return Canonical(&s)
}

func request(data []byte) *format.DataRequest {
	auth := sha256.Sum256([]byte("example.com"))
	return &format.DataRequest{
		ID: "test", Signer: vectorAddr, Data: data, Domain: "example.com",
		AuthenticatorData: auth[:], Scope: ScopeAuth, Encoding: "base64",
	}
}

func TestRefusals(t *testing.T) {
	if _, err := Check(request(siwa(nil))); err != nil {
		t.Fatalf("a good message: %v", err)
	}
	cases := []struct {
		name   string
		change func(r *format.DataRequest)
		want   string
	}{
		{"encoding", func(r *format.DataRequest) { r.Encoding = "msgpack" }, "encoding"},
		{"scope", func(r *format.DataRequest) { r.Scope = 2 }, "scope 2"},
		{"short authenticator data", func(r *format.DataRequest) { r.AuthenticatorData = r.AuthenticatorData[:31] }, "authenticator data"},
		{"authenticator data for another domain", func(r *format.DataRequest) {
			h := sha256.Sum256([]byte("evil.example"))
			r.AuthenticatorData = h[:]
		}, "authenticator data"},
		{"not UTF-8", func(r *format.DataRequest) { r.Data = []byte("{\"domain\":\"\xff\"}") }, "UTF-8"},
		{"not an object", func(r *format.DataRequest) { r.Data = []byte(`["domain"]`) }, "JSON object"},
		{"unknown key", func(r *format.DataRequest) { r.Data = []byte(`{"admin":"yes"}`) }, `"admin"`},
		{"wrong type", func(r *format.DataRequest) { r.Data = []byte(`{"version":1}`) }, `"version" has the wrong type`},
		{"missing field", func(r *format.DataRequest) { r.Data = siwa(map[string]string{"uri": "-"}) }, `"uri" is missing`},
		{"trailing data", func(r *format.DataRequest) { r.Data = append(siwa(nil), " {}"...) }, "more after"},
		{"unknown scheme", func(r *format.DataRequest) { r.Data = siwa(map[string]string{"type": "rsa"}) }, "does not know"},
		{"bad account address", func(r *format.DataRequest) { r.Data = siwa(map[string]string{"account_address": "nope"}) }, "account_address"},
		{"field too long", func(r *format.DataRequest) {
			r.Data = siwa(map[string]string{"statement": strings.Repeat("a", maxField+1)})
		}, "longer than"},
		{"not canonical: spacing", func(r *format.DataRequest) {
			r.Data = bytes.Replace(siwa(nil), []byte(`,"chain_id"`), []byte(`, "chain_id"`), 1)
		}, "canonical"},
		{"not canonical: key order", func(r *format.DataRequest) {
			r.Data = []byte(`{"domain":"example.com","account_address":"` + vectorAddr + `","chain_id":"x","type":"ed25519","uri":"u","version":"1"}`)
		}, "canonical"},
		{"not canonical: escaped letter", func(r *format.DataRequest) {
			r.Data = bytes.Replace(siwa(nil), []byte(`"version":"1"`), []byte(`"version":"`+string(rune(0x5c))+`u0031"`), 1)
		}, "canonical"},
		{"not canonical: key case", func(r *format.DataRequest) {
			r.Data = bytes.Replace(siwa(nil), []byte(`"version"`), []byte(`"Version"`), 1)
		}, "canonical"},
		{"duplicate key", func(r *format.DataRequest) {
			r.Data = bytes.Replace(siwa(nil), []byte(`{`), []byte(`{"account_address":"x",`), 1)
		}, "canonical"},
		{"null", func(r *format.DataRequest) {
			r.Data = bytes.Replace(siwa(nil), []byte(`"type"`), []byte(`"statement":null,"type"`), 1)
		}, "canonical"},
		{"another domain in the message", func(r *format.DataRequest) { r.Data = siwa(map[string]string{"domain": "evil.example"}) }, `"evil.example"`},
		{"scheme differs from type", func(r *format.DataRequest) { r.Scheme = Falcon }, "scheme"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := request(siwa(nil))
			c.change(r)
			_, err := Check(r)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
		})
	}
}

func TestCheckKey(t *testing.T) {
	m, err := Check(request(siwa(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.CheckKey(keys.XHD, keys.Path{Account: 1}); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckKey(keys.Falcon25, keys.Path{}); err == nil {
		t.Fatal("a Falcon key accepted an ed25519 request")
	}
	m.Request.HDPath = "m/44'/283'/1'/0/0"
	if err := m.CheckKey(keys.XHD, keys.Path{Account: 1}); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckKey(keys.XHD, keys.Path{Account: 2}); err == nil {
		t.Fatal("accepted another account's path")
	}
	if err := m.CheckKey(keys.Algo25, keys.Path{}); err == nil {
		t.Fatal("accepted a path for a classic key")
	}

	r := request(siwa(map[string]string{"type": Falcon}))
	r.Scheme = Falcon
	fm, err := Check(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := fm.CheckKey(keys.Falcon25, keys.Path{}); err != nil {
		t.Fatal(err)
	}
	if err := fm.CheckKey(keys.Algo25, keys.Path{}); err == nil {
		t.Fatal("an ed25519 key accepted a Falcon request")
	}
}

// Canonical escapes strings as JSON.stringify does, the canonicalize
// package's (and RFC 8785's) rule.
func TestCanonicalStrings(t *testing.T) {
	for in, want := range map[string]string{
		"plain":          `"plain"`,
		`q"b\`:           `"q\"b\\"`,
		"\b\f\n\r\t":     `"\b\f\n\r\t"`,
		"\x00\x1f":       `"\u0000\u001f"`,
		"\x7f":           "\"\x7f\"",
		"/":              `"/"`,
		"é   \U0001F600": "\"é   \U0001F600\"",
		"<&>":            `"<&>"`,
	} {
		if got := string(jcsString(in)); got != want {
			t.Errorf("%q: got %s, want %s", in, got, want)
		}
	}
}

// The bytes to sign go through keys.CheckData before a message is
// accepted, so the review shows the refusal rather than signing failing.
func TestCheckRefusesLogicSigPrefix(t *testing.T) {
	saved := checkData
	defer func() { checkData = saved }()
	var seen [64]byte
	checkData = func(msg [64]byte) error {
		seen = msg
		return keys.ErrDataPrefix
	}
	req := request(siwa(nil))
	_, err := Check(req)
	if err == nil || err.Error() != keys.ErrDataPrefix.Error() {
		t.Fatalf("got %v, want the prefix refusal", err)
	}
	d := sha256.Sum256(req.Data)
	a := sha256.Sum256(req.AuthenticatorData)
	if !bytes.Equal(seen[:32], d[:]) || !bytes.Equal(seen[32:], a[:]) {
		t.Fatal("CheckData was not given the bytes to sign")
	}
}
