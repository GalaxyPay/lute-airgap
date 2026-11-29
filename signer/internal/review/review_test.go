package review_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
	"github.com/GalaxyPay/lute-airgap/signer/internal/testutil"
)

var (
	me   = testutil.RandomAddress()
	them = testutil.RandomAddress()
	ctx  = review.Context{Own: map[string]string{me: "Savings"}}
)

func reviewOf(t *testing.T, extra map[string]any, items ...testutil.Item) review.File {
	t.Helper()
	req, err := format.ParseUnsigned(testutil.Unsigned("req12345", items, extra))
	if err != nil {
		t.Fatal(err)
	}
	return review.Review(req, ctx)
}

func TestPaymentIsDescribedPlainly(t *testing.T) {
	r := reviewOf(t, nil, testutil.Item{Txn: testutil.Pay(me, them, 5_250_000), Signer: me})
	if r.Network.Name != "Algorand MainNet" || r.SignCount != 1 || r.FeeToSign != 1000 {
		t.Fatalf("unexpected summary: %+v", r)
	}
	if !strings.Contains(r.Txns[0].Headline, "Send 5.25 ALGO") {
		t.Fatalf("headline: %s", r.Txns[0].Headline)
	}
	if len(r.Txns[0].Warnings) != 0 || len(r.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v %v", r.Txns[0].Warnings, r.Warnings)
	}
}

func TestDangerousFieldsWarn(t *testing.T) {
	tx := testutil.Pay(me, them, 1)
	tx.RekeyTo = testutil.Addr(them)
	tx.CloseRemainderTo = testutil.Addr(them)
	tx.Fee = 2_000_000
	w := strings.Join(reviewOf(t, nil, testutil.Item{Txn: tx, Signer: me}).Txns[0].Warnings, "\n")
	for _, want := range []string{"REKEY", "CLOSES THE ACCOUNT", "HIGH FEE"} {
		if !strings.Contains(w, want) {
			t.Errorf("no %q warning in:\n%s", want, w)
		}
	}
}

func TestIncompleteGroupIsFlagged(t *testing.T) {
	g := testutil.Group(testutil.Pay(me, them, 1), testutil.Pay(them, me, 2))
	whole := reviewOf(t, nil, testutil.Item{Txn: g[0], Signer: me}, testutil.Item{Txn: g[1]})
	if len(whole.Warnings) != 0 {
		t.Fatalf("whole group warned: %v", whole.Warnings)
	}
	if whole.Txns[1].Status != review.ContextOnly || whole.Txns[0].Group.Size != 2 {
		t.Fatalf("group not recognized: %+v", whole.Txns)
	}
	partial := reviewOf(t, nil, testutil.Item{Txn: g[0], Signer: me})
	if !strings.Contains(strings.Join(partial.Warnings, " "), "INCOMPLETE GROUP") {
		t.Fatalf("partial group not flagged: %v", partial.Warnings)
	}
	reordered := reviewOf(t, nil, testutil.Item{Txn: g[1]}, testutil.Item{Txn: g[0], Signer: me})
	if !strings.Contains(strings.Join(reordered.Warnings, " "), "INCOMPLETE GROUP") {
		t.Fatalf("reordered group not flagged: %v", reordered.Warnings)
	}
}

func TestUnknownNetworkAndMissingKey(t *testing.T) {
	tx := testutil.Pay(me, them, 1)
	tx.GenesisHash[0] ^= 0xff
	r := reviewOf(t, nil, testutil.Item{Txn: tx, Signer: them})
	if r.Network.Known || r.SignCount != 0 {
		t.Fatalf("unexpected: %+v", r.Network)
	}
	if !strings.Contains(strings.Join(r.Warnings, " "), "No key on this device") {
		t.Fatalf("missing key not reported: %v", r.Warnings)
	}
}

func TestLocalNetIsKnownByItsID(t *testing.T) {
	for _, id := range []string{"dockernet-v1", "sandnet-v1"} {
		tx := testutil.Pay(me, them, 1)
		tx.GenesisHash[0] ^= 0xff // every LocalNet has its own hash
		tx.GenesisID = id
		r := reviewOf(t, nil, testutil.Item{Txn: tx, Signer: me})
		if !r.Network.Known || r.Network.Unit != "ALGO" || len(r.Warnings) != 0 {
			t.Fatalf("%s: %+v, warnings %v", id, r.Network, r.Warnings)
		}
	}
	// A public network's hash with a LocalNet id is not a LocalNet.
	tx := testutil.Pay(me, them, 1)
	tx.GenesisID = "dockernet-v1"
	if r := reviewOf(t, nil, testutil.Item{Txn: tx, Signer: me}); r.Network.Known {
		t.Fatalf("MainNet hash passed as LocalNet: %+v", r.Network)
	}
}

func TestAssetHintIsShownAsAClaim(t *testing.T) {
	tx := testutil.Pay(me, them, 0)
	tx.Type = "axfer"
	tx.Receiver, tx.Amount = [32]byte{}, 0
	tx.XferAsset = 31566704
	tx.AssetAmount = 12_500_000
	tx.AssetReceiver = testutil.Addr(them)
	var assets map[string]any
	json.Unmarshal([]byte(`{"31566704":{"name":"USDC","unit":"USDC","decimals":6}}`), &assets)
	r := reviewOf(t, map[string]any{"assets": assets}, testutil.Item{Txn: tx, Signer: me})
	if !strings.Contains(r.Txns[0].Headline, "12,500,000 base units of asset 31566704") {
		t.Fatalf("headline must give raw values: %s", r.Txns[0].Headline)
	}
	found := false
	for _, f := range r.Txns[0].Fields {
		if f.Label == "Wallet says" && strings.Contains(f.Value, "12.5 USDC") && strings.Contains(f.Value, "Unverified") {
			found = true
		}
	}
	if !found {
		t.Fatalf("hint not shown as a claim: %+v", r.Txns[0].Fields)
	}
}

func TestFormatAmount(t *testing.T) {
	for _, c := range []struct {
		amount   uint64
		decimals int
		want     string
	}{
		{0, 6, "0"}, {1, 6, "0.000001"}, {1_234_567_890_000, 6, "1,234,567.89"},
		{18446744073709551615, 0, "18,446,744,073,709,551,615"},
	} {
		if got := review.FormatAmount(c.amount, c.decimals); got != c.want {
			t.Errorf("FormatAmount(%d, %d) = %s, want %s", c.amount, c.decimals, got, c.want)
		}
	}
}

func TestPrintableStripsControlCharacters(t *testing.T) {
	if got := review.Printable("a\x1b[2Jb\x07", 50); got != "a?[2Jb?" {
		t.Fatalf("got %q", got)
	}
}
