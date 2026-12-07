package review_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/types"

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
	req, err := format.ParseRequest(testutil.Unsigned("req12345", items, extra))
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
	w := strings.Join(review.Texts(reviewOf(t, nil, testutil.Item{Txn: tx, Signer: me}).Txns[0].Warnings), "\n")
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
	if !strings.Contains(strings.Join(review.Texts(partial.Warnings), " "), "INCOMPLETE GROUP") {
		t.Fatalf("partial group not flagged: %v", partial.Warnings)
	}
	reordered := reviewOf(t, nil, testutil.Item{Txn: g[1]}, testutil.Item{Txn: g[0], Signer: me})
	if !strings.Contains(strings.Join(review.Texts(reordered.Warnings), " "), "INCOMPLETE GROUP") {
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
	if !strings.Contains(strings.Join(review.Texts(r.Warnings), " "), "No key on this device") {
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
	// A right-to-left override, zero-width space and joiner, byte order
	// mark and line separator; accents and other scripts stay.
	in := "US" + string([]rune{0x202e}) + "DC" + string([]rune{0x200b, 0x200d, 0xfeff, 0x2028}) + " café ドル"
	if got := review.Printable(in, 50); got != "US?DC???? café ドル" {
		t.Fatalf("got %q", got)
	}
}

func appCall(sender string) types.Transaction {
	tx := testutil.Pay(sender, sender, 0)
	tx.Type = types.ApplicationCallTx
	tx.PaymentTxnFields = types.PaymentTxnFields{}
	tx.ApplicationID = 1002541853
	tx.ApplicationArgs = [][]byte{[]byte("swap")}
	tx.Accounts = []types.Address{testutil.Addr(them)}
	return tx
}

// Creating an application shows its state schemas and extra pages, and the
// balance they lock in the creator's account.
func TestAppCreationShowsWhatItLocks(t *testing.T) {
	tx := appCall(me)
	tx.ApplicationID = 0
	tx.ApprovalProgram = []byte{0x0a, 0x81, 0x01}
	tx.ClearStateProgram = []byte{0x0a, 0x81, 0x01}
	tx.GlobalStateSchema = types.StateSchema{NumUint: 2, NumByteSlice: 1}
	tx.LocalStateSchema = types.StateSchema{NumUint: 1}
	tx.ExtraProgramPages = 1
	tx.RejectVersion = 3
	fields := map[string]string{}
	for _, f := range reviewOf(t, nil, testutil.Item{Txn: tx, Signer: me}).Txns[0].Fields {
		fields[f.Label] = f.Value
	}
	// 2 × 100,000 + 2 × 28,500 + 1 × 50,000 microAlgos.
	for label, want := range map[string]string{
		"Global state":        "2 integers, 1 byte slices",
		"Local state":         "1 integers, 0 byte slices for each account that opts in",
		"Extra program pages": "1",
		"Reject if version":   "3 or later",
		"Balance it locks":    "0.307",
	} {
		if !strings.Contains(fields[label], want) {
			t.Errorf("%s = %q, want %q", label, fields[label], want)
		}
	}
}

func TestWarningSeverity(t *testing.T) {
	severities := func(tx types.Transaction) map[string]review.Severity {
		out := map[string]review.Severity{}
		for _, w := range reviewOf(t, nil, testutil.Item{Txn: tx, Signer: me}).Txns[0].Warnings {
			out[strings.SplitN(w.Text, ":", 2)[0]] = w.Severity
		}
		return out
	}
	// An app call is common and usually intended: a caution.
	if got := severities(appCall(me)); len(got) != 1 || got["A smart contract call can move funds in ways this screen cannot show. Sign only if you trust the application."] != review.Caution {
		t.Fatalf("app call: %v", got)
	}
	rekey := testutil.Pay(me, them, 1)
	rekey.RekeyTo = testutil.Addr(them)
	if got := severities(rekey); got["REKEY"] != review.Danger {
		t.Fatalf("rekey to another address: %v", got)
	}
	back := testutil.Pay(me, them, 1)
	back.RekeyTo = testutil.Addr(me)
	if got := severities(back); got["REKEY"] != review.Caution {
		t.Fatalf("rekey back to its own key: %v", got)
	}
	// An account made elsewhere and rekeyed to a key here: the key here
	// signs it back to the account's original key, which this device does
	// not hold. That gives the account away.
	elsewhere := testutil.RandomAddress()
	handBack := testutil.Pay(elsewhere, elsewhere, 0)
	handBack.RekeyTo = testutil.Addr(elsewhere)
	r := reviewOf(t, nil, testutil.Item{Txn: handBack, Signer: me})
	if w := r.Txns[0].Warnings; len(w) != 1 || w[0].Severity != review.Danger || !strings.Contains(w[0].Text, "not on this device") {
		t.Fatalf("rekey back to a key not here: %v", w)
	}
	// The same with the account's own key on this device is only a caution.
	own := review.Context{Own: map[string]string{me: "Savings", elsewhere: "Old"}}
	req, err := format.ParseRequest(testutil.Unsigned("req12346", []testutil.Item{{Txn: handBack, Signer: me}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if w := review.Review(req, own).Txns[0].Warnings; len(w) != 1 || w[0].Severity != review.Caution {
		t.Fatalf("rekey back to a key that is here: %v", w)
	}
	closing := testutil.Pay(me, them, 1)
	closing.CloseRemainderTo = testutil.Addr(them)
	if got := severities(closing); got["CLOSES THE ACCOUNT"] != review.Danger {
		t.Fatalf("close: %v", got)
	}
}

// Fees just under the per-transaction limit, many of them: no transaction
// is flagged on its own, so the request is.
func TestHighTotalFee(t *testing.T) {
	var items []testutil.Item
	for i := range 3 {
		tx := testutil.Pay(me, them, uint64(i))
		tx.Fee = 999_999
		items = append(items, testutil.Item{Txn: tx, Signer: me})
	}
	r := reviewOf(t, nil, items...)
	if len(r.Warnings) != 1 || r.Warnings[0].Severity != review.Danger || !strings.Contains(r.Warnings[0].Text, "2.999997 ALGO") {
		t.Fatalf("warnings: %v", r.Warnings)
	}
	for _, tx := range r.Txns {
		if len(tx.Warnings) != 0 {
			t.Fatalf("a transaction was flagged on its own: %v", tx.Warnings)
		}
	}
	// Two fees that would wrap around to a small total add up to the most.
	a, b := testutil.Pay(me, them, 1), testutil.Pay(me, them, 2)
	a.Fee, b.Fee = 1<<63, 1<<63
	if r := reviewOf(t, nil, testutil.Item{Txn: a, Signer: me}, testutil.Item{Txn: b, Signer: me}); r.FeeToSign != 1<<64-1 {
		t.Fatalf("total %d", r.FeeToSign)
	}
}

func TestRawShowsTheTransaction(t *testing.T) {
	raw := reviewOf(t, nil, testutil.Item{Txn: appCall(me), Signer: me}).Txns[0].Raw
	for _, want := range []string{
		`"snd": "` + me + `"`,
		`"apat": [` + "\n" + `    "` + them + `"`,
		`"apaa": [` + "\n" + `    "c3dhcA=="`,
		`"apid": 1002541853`,
		`"type": "appl"`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %q in:\n%s", want, raw)
		}
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("raw is not JSON: %v\n%s", err, raw)
	}

	// Text from the file is escaped to ASCII, so a direction override or a
	// look-alike letter shows as what it is.
	create := testutil.Pay(me, me, 0)
	create.Type = types.AssetConfigTx
	create.PaymentTxnFields = types.PaymentTxnFields{}
	create.AssetParams = types.AssetParams{Total: 1, AssetName: "Gold\u202eraB", UnitName: "\U0001F600"}
	raw = reviewOf(t, nil, testutil.Item{Txn: create, Signer: me}).Txns[0].Raw
	for _, r := range raw {
		if r != '\n' && (r < 0x20 || r > 0x7e) {
			t.Fatalf("raw has %U:\n%s", r, raw)
		}
	}
	if !strings.Contains(raw, `"an": "Gold\u202eraB"`) || !strings.Contains(raw, `"un": "\ud83d\ude00"`) {
		t.Fatalf("names not escaped:\n%s", raw)
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed["apar"].(map[string]any)["an"] != "Gold\u202eraB" {
		t.Fatalf("escaped raw does not read back: %v %v", err, parsed["apar"])
	}
}

func TestUnknownNetworkSpendsALGO(t *testing.T) {
	tx := testutil.Pay(me, them, 2_000_000)
	tx.GenesisHash[0] ^= 0xff
	tx.GenesisID = "devnet-v1"
	r := reviewOf(t, nil, testutil.Item{Txn: tx, Signer: me})
	if r.Network.Known || r.Network.Unit != "ALGO" || !strings.Contains(r.Txns[0].Headline, "Send 2 ALGO") {
		t.Fatalf("unknown network: %+v, %q", r.Network, r.Txns[0].Headline)
	}
	if len(r.Warnings) != 1 || r.Warnings[0].Severity != review.Caution || !strings.Contains(r.Warnings[0].Text, "Unrecognized network") {
		t.Fatalf("warnings: %+v", r.Warnings)
	}
}

func TestOwnAccountIsNamedOnItsAddress(t *testing.T) {
	r := reviewOf(t, nil, testutil.Item{Txn: testutil.Pay(me, them, 1), Signer: me})
	var from, to *review.Field
	for i, f := range r.Txns[0].Fields {
		if strings.HasSuffix(f.Label, " is") {
			t.Fatalf("a separate name field: %+v", f)
		}
		switch f.Label {
		case "From":
			from = &r.Txns[0].Fields[i]
		case "To":
			to = &r.Txns[0].Fields[i]
		}
	}
	if from == nil || from.Value != me || from.Name != "Savings" || to == nil || to.Name != "" {
		t.Fatalf("from %+v, to %+v", from, to)
	}
}
