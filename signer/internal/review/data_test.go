package review_test

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/arc60"
	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
)

func dataMessage(t *testing.T, signer string, chain string, extraAuth int) *arc60.Message {
	t.Helper()
	str := func(v string) *string { return &v }
	s := arc60.SIWA{
		Domain: str("example.com"), AccountAddress: str(them), URI: str("https://example.com"),
		Version: str("1"), ChainID: str(chain), Type: str("ed25519"),
		IssuedAt: str("2026-01-01T00:00:00Z"), Resources: &[]string{"https://example.com/a"},
	}
	auth := sha256.Sum256([]byte("example.com"))
	m, err := arc60.Check(&format.DataRequest{
		ID: "data1234", Signer: signer, Data: arc60.Canonical(&s), Domain: "example.com",
		AuthenticatorData: append(auth[:], make([]byte, extraAuth)...), Scope: 1, Encoding: "base64",
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSignInReview(t *testing.T) {
	rv := review.ReviewData(dataMessage(t, me, "algorand:wGHE2Pwdvd7S12BL5FaOP20EGYesN73k", 5), ctx)
	if rv.Status != review.Sign || rv.Headline != "Sign in to example.com" {
		t.Fatalf("got %+v", rv)
	}
	byLabel := map[string]review.Field{}
	for _, f := range rv.Fields {
		byLabel[f.Label] = f
	}
	if f := byLabel["Account"]; !f.Address || f.Value != them {
		t.Fatalf("account field %+v", f)
	}
	// Signed by a key of this device for another account: a rekeyed one.
	if f := byLabel["Signing key"]; f.Value != me || f.Name != "Savings" {
		t.Fatalf("signing key field %+v", f)
	}
	if !strings.HasPrefix(byLabel["Network"].Value, "Algorand MainNet") {
		t.Fatalf("network %q", byLabel["Network"].Value)
	}
	if !strings.Contains(byLabel["Authenticator data"].Value, "5 bytes") || byLabel["Resource 1"].Value == "" {
		t.Fatalf("fields %+v", rv.Fields)
	}
	// Two standing cautions, the site and the clock; no danger.
	if len(rv.Warnings) != 2 {
		t.Fatalf("warnings %+v", rv.Warnings)
	}
	for _, w := range rv.Warnings {
		if w.Severity != review.Caution {
			t.Fatalf("warning %+v", w)
		}
	}
	if !strings.Contains(rv.Raw, `"domain": "example.com"`) {
		t.Fatalf("raw %s", rv.Raw)
	}
}

func TestSignInReviewUnknownChainAndKey(t *testing.T) {
	rv := review.ReviewData(dataMessage(t, them, "283", 0), ctx)
	if rv.Status != review.NoKey {
		t.Fatalf("status %v", rv.Status)
	}
	if len(rv.Warnings) != 3 || !strings.Contains(rv.Warnings[0].Text, "Unrecognized chain") {
		t.Fatalf("warnings %+v", rv.Warnings)
	}
	for _, f := range rv.Fields {
		if f.Label == "Signing key" || f.Label == "Authenticator data" {
			t.Fatalf("unexpected field %+v", f)
		}
	}
}

func TestChainOf(t *testing.T) {
	for id, want := range map[string]string{
		"algorand:wGHE2Pwdvd7S12BL5FaOP20EGYesN73k": "Algorand MainNet",
		"algorand:SGO1GKSzyE7IEPItTxCByw9x8FmnrCDe": "Algorand TestNet",
		"algorand:mFgazF-2uRS1tMiL9dsj01hJGySEmPN2": "Algorand BetaNet",
		"algorand:localnet":                         "LocalNet (development)",
	} {
		if got, known := review.ChainOf(id); !known || got != want {
			t.Errorf("%s: %q %v", id, got, known)
		}
	}
	for _, id := range []string{"algorand:wGHE", "eip155:1", "", "algorand:"} {
		if _, known := review.ChainOf(id); known {
			t.Errorf("%q known", id)
		}
	}
}
