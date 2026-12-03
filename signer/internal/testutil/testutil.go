// Package testutil builds transactions and request files for tests.
package testutil

import (
	"crypto/rand"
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
