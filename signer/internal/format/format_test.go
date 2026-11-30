package format_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/testutil"
)

var (
	a = testutil.RandomAddress()
	b = testutil.RandomAddress()
)

func TestRequestRoundTrip(t *testing.T) {
	g := testutil.Group(testutil.Pay(a, b, 1), testutil.Pay(b, a, 2))
	req, err := format.ParseRequest(testutil.Unsigned("req12345",
		[]testutil.Item{{Txn: g[0], Signer: a}, {Txn: g[1]}},
		map[string]any{"origin": "Lute test"}))
	if err != nil {
		t.Fatal(err)
	}
	if req.ID != "req12345" || req.Origin != "Lute test" || len(req.Items) != 2 {
		t.Fatalf("unexpected request: %+v", req)
	}
	if req.Items[0].Signer != a || req.Items[1].Signer != "" {
		t.Fatalf("signers: %q %q", req.Items[0].Signer, req.Items[1].Signer)
	}
	for i := range g {
		if crypto.GetTxID(req.Items[i].Txn) != crypto.GetTxID(g[i]) {
			t.Fatalf("transaction %d changed in transit", i)
		}
	}
}

func TestMalformedRequestsAreRefused(t *testing.T) {
	item := []testutil.Item{{Txn: testutil.Pay(a, b, 1), Signer: a}}
	good := testutil.Unsigned("req12345", item, nil)
	var parsed map[string]any
	json.Unmarshal(good, &parsed)
	txn := parsed["txns"].([]any)[0].(map[string]any)["txn"].(string)

	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"not json", []byte("nope"), "not valid JSON"},
		{"wrong format", []byte("{}"), "Not a Lute Airgap transaction file"},
		{"newer version", testutil.Unsigned("req12345", item, map[string]any{"v": 2}), "version"},
		{"bad id", testutil.Unsigned("x", item, nil), "request id"},
		{"no txns", testutil.Unsigned("req12345", nil, nil), "no transactions"},
		{"garbage txn", testutil.Unsigned("req12345", item, map[string]any{"txns": []any{map[string]any{"txn": "AAAA", "signer": a}}}), "cannot be decoded"},
		{"bad signer", testutil.Unsigned("req12345", item, map[string]any{"txns": []any{map[string]any{"txn": txn, "signer": "x"}}}), "invalid signer"},
		{"bad decimals", testutil.Unsigned("req12345", item, map[string]any{"assets": map[string]any{"5": map[string]any{"decimals": 99}}}), "decimals"},
		{"no decimals", testutil.Unsigned("req12345", item, map[string]any{"assets": map[string]any{"5": map[string]any{"name": "x"}}}), "decimals"},
	}
	for _, c := range cases {
		_, err := format.ParseRequest(c.data)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error containing %q", c.name, err, c.want)
		}
	}
	if _, err := format.ParseRequest(good); err != nil {
		t.Fatalf("good request refused: %v", err)
	}
}

func TestNonCanonicalEncodingIsRefused(t *testing.T) {
	// A zero amount written out explicitly: decodes, but is not canonical.
	item := []testutil.Item{{Txn: testutil.Pay(a, b, 0), Signer: a}}
	good := testutil.Unsigned("req12345", item, nil)
	var parsed map[string]any
	json.Unmarshal(good, &parsed)
	_ = parsed
	req, err := format.ParseRequest(good)
	if err != nil {
		t.Fatal(err)
	}
	raw := req.Items[0].Bytes
	// Map header 0x88 (8 fields) becomes 0x89, with "amt": 0 prepended.
	if raw[0] != 0x88 {
		t.Skipf("unexpected encoding header %#x", raw[0])
	}
	bad := append([]byte{0x89, 0xa3, 'a', 'm', 't', 0x00}, raw[1:]...)
	file := map[string]any{"format": "lute-airgap/txns", "v": 1, "id": "req12345",
		"txns": []any{map[string]any{"txn": bad, "signer": a}}}
	data, _ := json.Marshal(file) // []byte marshals as base64
	if _, err := format.ParseRequest(data); err == nil || !strings.Contains(err.Error(), "canonically") {
		t.Fatalf("non-canonical transaction accepted: %v", err)
	}
}

func TestSignedAndAccountsFiles(t *testing.T) {
	g := testutil.Group(testutil.Pay(a, b, 1), testutil.Pay(b, a, 2))
	extra := map[string]any{"origin": "Lute test", "created": "2026-11-28T10:00:00.000Z",
		"assets": map[string]any{"5": map[string]any{"name": "X", "decimals": 2}}}
	req, err := format.ParseRequest(testutil.Unsigned("req12345",
		[]testutil.Item{{Txn: g[0], Signer: a}, {Txn: g[1]}}, extra))
	if err != nil {
		t.Fatal(err)
	}
	out := format.BuildSigned(req, [][]byte{{1, 2, 3}, nil})
	var signed struct {
		Format, ID, Created, Origin string
		V                           int
		Txns                        []struct {
			Txn    string
			Signer *string
			Stxn   *string
		}
		Assets map[string]format.AssetHint
	}
	json.Unmarshal(out, &signed)
	if signed.Format != "lute-airgap/txns" || signed.V != 1 || signed.ID != "req12345" ||
		signed.Origin != "Lute test" || signed.Created != "2026-11-28T10:00:00.000Z" ||
		signed.Assets["5"].Decimals != 2 || len(signed.Txns) != 2 ||
		*signed.Txns[0].Stxn != "AQID" || *signed.Txns[0].Signer != a ||
		signed.Txns[1].Stxn != nil || signed.Txns[1].Signer != nil {
		t.Fatalf("unexpected signed file:\n%s", out)
	}
	// The signed file is still a request, and reads back as the same one.
	again, err := format.ParseRequest(out)
	if err != nil {
		t.Fatalf("signed file refused: %v", err)
	}
	for i := range req.Items {
		if !bytes.Equal(again.Items[i].Bytes, req.Items[i].Bytes) || again.Items[i].Signer != req.Items[i].Signer {
			t.Fatalf("transaction %d changed when signed", i+1)
		}
	}
	if _, err := format.ParseRequest(bytes.Replace(out, []byte(`"AQID"`), []byte(`"!!"`), 1)); err == nil {
		t.Fatal("a malformed stxn was accepted")
	}

	accounts := string(format.BuildAccounts([]format.Account{{Addr: a, Type: "algo25", Name: "A&B"}}))
	if !strings.Contains(accounts, `"lute-airgap/accounts"`) || !strings.Contains(accounts, `"A&B"`) || strings.Contains(accounts, "falconPk") {
		t.Fatalf("unexpected accounts file:\n%s", accounts)
	}
}
