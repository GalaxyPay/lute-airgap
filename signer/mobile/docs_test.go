package mobile

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

// The documentation site's animated demo shows the phone app reviewing
// and signing the interop request, the one Lute's tests make, in the real
// app's screens. Those are drawn by the app's Robolectric tests with a
// fake backend, which cannot run Go, so this test writes what the backend
// would have answered. docs/demo/build.sh runs it with -docs-demo set;
// otherwise it is skipped.
var docsDemo = flag.String("docs-demo", "", "write the phone demo's review, accounts and signed file to this folder")

// TestDocsDemo restores the interop test keys, as "Savings" (Falcon) and
// "Spending" (algo25), reviews the interop request and signs it, and
// writes:
//
//	accounts.json        the AccountJSON list
//	review.json          the ReviewJSON
//	request.json         the request, as Lute sends it
//	signed.json          the signed file the phone sends back
func TestDocsDemo(t *testing.T) {
	if *docsDemo == "" {
		t.Skip("only for docs/demo/build.sh")
	}
	s, _ := newTestSigner(t)
	// The interop keys: seed bytes 1 to 32 (see internal/interop).
	seed := make([]byte, keys.SeedBytes)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	for _, a := range []struct {
		kt   keys.Type
		name string
	}{{keys.Falcon25, "Savings"}, {keys.Algo25, "Spending"}} {
		mn, err := keys.SeedToMnemonic(a.kt, seed)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Restore(string(a.kt), mn, 0, a.name, offline); err != nil {
			t.Fatal(err)
		}
	}
	accounts, err := s.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	req, err := os.ReadFile("../internal/interop/testdata/request.unsigned.json")
	if err != nil {
		t.Fatal(err)
	}
	rv, err := s.Review(req)
	if err != nil {
		t.Fatal(err)
	}
	r := decode[ReviewJSON](t)(rv, nil)
	signed, err := s.Sign(r.ID, r.Dangers, offline)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"accounts.json": []byte(accounts),
		"review.json":   []byte(rv),
		"request.json":  req,
		"signed.json":   signed,
	} {
		if err := os.WriteFile(filepath.Join(*docsDemo, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
