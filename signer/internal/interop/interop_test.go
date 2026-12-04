// Package interop pins the contract with wallets, which use the npm package
// in js/.
//
// testdata/request.unsigned.json is written by the package's own code
// (js/scripts/make-request.ts, run with js/test.sh pnpm make-request). This
// test signs it and compares the result with golden files, which the
// package's tests in turn read and check against the request. Both
// signature schemes are deterministic, so the output is byte-for-byte
// stable.
//
// To regenerate the golden files after an intended change:
//
//	./go.sh test ./internal/interop/ -update
//
// then run js/test.sh, which reads them from here.
package interop

import (
	"bytes"
	"encoding/base64"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the golden file; if intended, run with -update and then js/test.sh", name)
	}
}

func TestSignsARequestWrittenByLute(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "request.unsigned.json"))
	if err != nil {
		t.Fatal(err)
	}
	req, err := format.ParseRequest(raw)
	if err != nil {
		t.Fatalf("Lute's request was refused: %v", err)
	}

	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	byAddr := map[string]*keys.Key{}
	own := map[string]string{}
	var accounts []format.Account
	// The xhd account signs nothing in the request; it is here for the
	// accounts file.
	for _, c := range []struct {
		kt keys.Type
		p  keys.Path
	}{{keys.Falcon25, keys.Path{}}, {keys.Algo25, keys.Path{}}, {keys.XHD, keys.Path{Account: 1, Index: 2}}} {
		k, err := keys.Derive(c.kt, seed, c.p)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Dispose()
		byAddr[k.Addr] = k
		name := "Interop " + string(c.kt)
		own[k.Addr] = name
		acct := format.Account{Addr: k.Addr, Type: string(c.kt), Name: name}
		if k.FalconPK != nil {
			acct.FalconPK = base64.StdEncoding.EncodeToString(k.FalconPK)
		}
		if c.kt == keys.XHD {
			acct.Account, acct.Index = &c.p.Account, &c.p.Index
		}
		accounts = append(accounts, acct)
	}

	rv := review.Review(req, review.Context{Own: own})
	if len(rv.Warnings) != 0 {
		t.Fatalf("a whole group from Lute raised warnings: %v", rv.Warnings)
	}
	if rv.Network.Name != "Algorand TestNet" || rv.SignCount != 3 || rv.FeeToSign != 3000 {
		t.Fatalf("unexpected review: %+v", rv)
	}
	if !strings.Contains(rv.Txns[0].Headline, "Send 2.5 ALGO") || rv.Txns[3].Status != review.ContextOnly {
		t.Fatalf("unexpected transactions: %q, status %v", rv.Txns[0].Headline, rv.Txns[3].Status)
	}

	stxns := make([][]byte, len(req.Items))
	for i, item := range req.Items {
		if rv.Txns[i].Status != review.Sign {
			continue
		}
		if stxns[i], err = byAddr[item.Signer].Sign(item.Txn); err != nil {
			t.Fatal(err)
		}
	}
	golden(t, "request.signed.json", format.BuildSigned(req, stxns))
	golden(t, "accounts.json", format.BuildAccounts(accounts))
}
