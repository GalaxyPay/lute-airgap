// Package testutil builds transactions and request files, of transactions
// and of sign-ins, for tests.
package testutil

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// MainNet is the Algorand MainNet genesis hash.
const MainNet = "wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkkit8="

// RandomAddress returns an address nobody holds the key for.
func RandomAddress() string {
	var a types.Address
	if _, err := rand.Read(a[:]); err != nil {
		panic(err)
	}
	return a.String()
}

func mustAddr(s string) types.Address {
	a, err := types.DecodeAddress(s)
	if err != nil {
		panic(err)
	}
	return a
}

// Pay builds a MainNet payment. Adjust the result before grouping.
func Pay(from, to string, amount uint64) types.Transaction {
	tx := types.Transaction{Type: types.PaymentTx}
	tx.Sender = mustAddr(from)
	tx.Fee = 1000
	tx.FirstValid = 100
	tx.LastValid = 1100
	tx.GenesisID = "mainnet-v1.0"
	gh, _ := base64.StdEncoding.DecodeString(MainNet)
	copy(tx.GenesisHash[:], gh)
	tx.Receiver = mustAddr(to)
	tx.Amount = types.MicroAlgos(amount)
	return tx
}

// Addr decodes an address or panics.
func Addr(s string) types.Address { return mustAddr(s) }

// Group assigns one group id to the transactions.
func Group(txns ...types.Transaction) []types.Transaction {
	gid, err := crypto.ComputeGroupID(txns)
	if err != nil {
		panic(err)
	}
	for i := range txns {
		txns[i].Group = gid
	}
	return txns
}

// Item is one transaction of a request under construction. An empty Signer
// marks it as context only.
type Item struct {
	Txn    types.Transaction
	Signer string
}

// Unsigned serializes a request file the way a wallet does
// (js/src/format.ts). extra is merged into the top-level object, and can
// override any field.
func Unsigned(id string, items []Item, extra map[string]any) []byte {
	txns := make([]map[string]any, len(items))
	for i, it := range items {
		var signer any
		if it.Signer != "" {
			signer = it.Signer
		}
		txns[i] = map[string]any{
			"txn":    base64.StdEncoding.EncodeToString(msgpack.Encode(it.Txn)),
			"signer": signer,
		}
	}
	file := map[string]any{"format": "lute-airgap/txns", "v": 1, "id": id, "txns": txns}
	for k, v := range extra {
		file[k] = v
	}
	out, err := json.Marshal(file)
	if err != nil {
		panic(err)
	}
	return out
}

// SignIn serializes a data request, a "Sign in with Algorand" message for
// domain, the way a wallet does: signer is the address of the key asked to
// sign, account the account signing in, scheme "ed25519" or
// "falcon-1024-det". The message is canonical JSON (RFC 8785), and the
// authenticator data is the domain's hash.
func SignIn(id, signer, account, domain, scheme string) []byte {
	// Keys in sorted order and plain ASCII values: this is canonical.
	msg := `{"account_address":"` + account + `","chain_id":"algorand:wGHE2Pwdvd7S12BL5FaOP20EGYesN73k",` +
		`"domain":"` + domain + `","issued-at":"2026-01-01T00:00:00Z","nonce":"n0nce",` +
		`"statement":"Sign in to the example site","type":"` + scheme + `",` +
		`"uri":"https://` + domain + `/login","version":"1"}`
	auth := sha256.Sum256([]byte(domain))
	file := map[string]any{
		"format": "lute-airgap/data", "v": 1, "id": id, "signer": signer,
		"data": base64.StdEncoding.EncodeToString([]byte(msg)), "domain": domain,
		"authenticatorData": base64.StdEncoding.EncodeToString(auth[:]),
		"scope":             1, "encoding": "base64",
	}
	if scheme != "ed25519" {
		file["scheme"] = scheme
	}
	out, err := json.Marshal(file)
	if err != nil {
		panic(err)
	}
	return out
}

// ConsoleCells is how many columns text takes on the Linux console of the
// kernel the image ships (6.12: vc_con_write_normal and is_double_width in
// drivers/tty/vt/vt.c, conv_uni_to_pc in consolemap.c), written out here
// from the kernel's rule and independent of the signer's own measure, so
// that tests check that measure against the console and not against
// itself. The console has no combining: every character it is sent takes a
// cell, or two in the ranges below, a combining mark included; only U+FEFF
// and U+200B to U+200F draw nothing.
func ConsoleCells(text string) int {
	n := 0
	for _, r := range text {
		switch {
		case r == 0xFEFF || (r >= 0x200B && r <= 0x200F):
		case r >= 0x1100 && r <= 0x115F, r >= 0x2329 && r <= 0x232A,
			r >= 0x2E80 && r <= 0x303E, r >= 0x3040 && r <= 0xA4CF,
			r >= 0xAC00 && r <= 0xD7A3, r >= 0xF900 && r <= 0xFAFF,
			r >= 0xFE10 && r <= 0xFE19, r >= 0xFE30 && r <= 0xFE6F,
			r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6,
			r >= 0x20000 && r <= 0x2FFFD, r >= 0x30000 && r <= 0x3FFFD:
			n += 2
		default:
			n++
		}
	}
	return n
}
