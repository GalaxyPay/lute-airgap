// Package format reads and writes the files that cross the airgap.
// See technical/file-format.md. The npm package in js/ carries the wallet side
// of the same format (js/src/format.ts); the two change together.
package format

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

const (
	TxnsFormat     = "lute-airgap/txns"
	DataFormat     = "lute-airgap/data"
	AccountsFormat = "lute-airgap/accounts"
	Version        = 1

	// TransferDir is the folder on the transfer stick both sides use.
	TransferDir = "lute-airgap"
	// A request file, lute-<id>.json, is renamed lute-<id>.signed.json when
	// it is signed. Both kinds of request, transactions and data, are named
	// alike: readers go by the contents, not the name.
	RequestPrefix  = "lute-"
	UnsignedSuffix = ".json"
	SignedSuffix   = ".signed.json"
	AccountsFile   = "accounts.json"

	MaxFileBytes = 4 * 1024 * 1024
	MaxTxns      = 256
)

// AssetHint is what the online wallet says about an asset. The signer cannot
// check any of it, so it is only ever shown next to the raw on-chain values.
type AssetHint struct {
	Name     string `json:"name,omitempty"`
	Unit     string `json:"unit,omitempty"`
	Decimals int    `json:"decimals"`
}

// Item is one transaction of a request, decoded.
type Item struct {
	Txn types.Transaction
	// Bytes are the exact bytes from the file.
	Bytes []byte
	// Signer is the address whose key must sign, or "" for a transaction
	// included only so its group can be reviewed in full.
	Signer string
}

// Request is a parsed and fully validated transaction file. Signatures
// already in it are ignored: signing always starts from the transactions.
type Request struct {
	ID      string
	Created string
	// Origin is kept for troubleshooting, and written back when signed. It
	// is not shown: nothing vouches for it.
	Origin string
	Items  []Item
	Assets map[string]AssetHint
}

// Error is a problem with a file, worded for the user.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func errf(format string, a ...any) error { return &Error{fmt.Sprintf(format, a...)} }

var (
	idRE    = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	assetRE = regexp.MustCompile(`^[0-9]{1,20}$`)
)

type header struct {
	Format string `json:"format"`
	V      int    `json:"v"`
}

// Kind returns the format string a file declares, such as TxnsFormat or
// DataFormat, so a reader can pick the parser; "" when it is not a JSON
// object with one. Nothing else in the file is checked.
func Kind(data []byte) string {
	if len(data) > MaxFileBytes {
		return ""
	}
	var h header
	if json.Unmarshal(data, &h) != nil {
		return ""
	}
	return h.Format
}

func checkHeader(data []byte, format, what string) error {
	if len(data) > MaxFileBytes {
		return errf("%s is too big", what)
	}
	var h header
	if err := json.Unmarshal(data, &h); err != nil {
		return errf("%s is not valid JSON", what)
	}
	if h.Format != format {
		return errf("Not %s (format is %q)", what, h.Format)
	}
	if h.V != Version {
		return errf("Unsupported version %d of %s; this software reads version %d", h.V, what, Version)
	}
	return nil
}

type parsedFile struct {
	ID      string `json:"id"`
	Created string `json:"created"`
	Origin  string `json:"origin"`
	Txns    []struct {
		Txn    string  `json:"txn"`
		Signer *string `json:"signer"`
		Stxn   *string `json:"stxn"`
	} `json:"txns"`
	Assets map[string]struct {
		Name     string `json:"name"`
		Unit     string `json:"unit"`
		Decimals *int   `json:"decimals"`
	} `json:"assets"`
}

// ParseRequest validates everything, so callers never see a half-formed
// request. It reads a file whether or not it has been signed.
func ParseRequest(data []byte) (*Request, error) {
	if err := checkHeader(data, TxnsFormat, "a Lute Airgap transaction file"); err != nil {
		return nil, err
	}
	var f parsedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, errf("Request file is malformed")
	}
	if !idRE.MatchString(f.ID) {
		return nil, errf("Missing or malformed request id")
	}
	if len(f.Txns) == 0 {
		return nil, errf("Request has no transactions")
	}
	if len(f.Txns) > MaxTxns {
		return nil, errf("Request has more than %d transactions", MaxTxns)
	}
	if len(f.Origin) > 128 {
		return nil, errf("Malformed origin")
	}
	if len(f.Created) > 64 {
		return nil, errf("Malformed creation time")
	}
	req := &Request{ID: f.ID, Created: f.Created, Origin: f.Origin}
	for i, raw := range f.Txns {
		n := i + 1
		b, err := base64.StdEncoding.DecodeString(raw.Txn)
		if err != nil || len(b) == 0 {
			return nil, errf("Transaction %d is not base64", n)
		}
		var tx types.Transaction
		if err := msgpack.Decode(b, &tx); err != nil {
			// %q: the decoder's message can quote the file's own bytes.
			return nil, errf("Transaction %d cannot be decoded: %q", n, err.Error())
		}
		// A non-canonical encoding, or one with fields this software does
		// not know, would be signed as something other than what was sent.
		if !bytes.Equal(msgpack.Encode(tx), b) {
			return nil, errf("Transaction %d is not canonically encoded", n)
		}
		signer := ""
		if raw.Signer != nil {
			addr, err := types.DecodeAddress(*raw.Signer)
			if err != nil || addr.String() != *raw.Signer {
				return nil, errf("Transaction %d has an invalid signer", n)
			}
			signer = *raw.Signer
		}
		if raw.Stxn != nil {
			if _, err := base64.StdEncoding.DecodeString(*raw.Stxn); err != nil {
				return nil, errf("Signed transaction %d is not base64", n)
			}
		}
		req.Items = append(req.Items, Item{Txn: tx, Bytes: b, Signer: signer})
	}
	if f.Assets != nil {
		req.Assets = map[string]AssetHint{}
		for id, a := range f.Assets {
			if !assetRE.MatchString(id) || len(a.Name) > 64 || len(a.Unit) > 16 {
				return nil, errf("Malformed asset hints")
			}
			if a.Decimals == nil || *a.Decimals < 0 || *a.Decimals > 19 {
				return nil, errf("Asset %s has invalid decimals", id)
			}
			req.Assets[id] = AssetHint{Name: a.Name, Unit: a.Unit, Decimals: *a.Decimals}
		}
	}
	return req, nil
}

type txnEntry struct {
	Txn    string  `json:"txn"`
	Signer *string `json:"signer"`
	Stxn   string  `json:"stxn,omitempty"`
}

type txnsFile struct {
	Format  string               `json:"format"`
	V       int                  `json:"v"`
	ID      string               `json:"id"`
	Created string               `json:"created,omitempty"`
	Origin  string               `json:"origin,omitempty"`
	Txns    []txnEntry           `json:"txns"`
	Assets  map[string]AssetHint `json:"assets,omitempty"`
}

// BuildSigned writes the request back out with signatures added. stxns has
// one entry per transaction, nil where nothing was signed. All the request
// said is kept, so the file can be reviewed and signed again from scratch.
func BuildSigned(req *Request, stxns [][]byte) []byte {
	f := txnsFile{Format: TxnsFormat, V: Version, ID: req.ID, Created: req.Created,
		Origin: req.Origin, Txns: make([]txnEntry, len(req.Items)), Assets: req.Assets}
	for i, item := range req.Items {
		e := txnEntry{Txn: base64.StdEncoding.EncodeToString(item.Bytes)}
		if item.Signer != "" {
			e.Signer = &item.Signer
		}
		if i < len(stxns) && stxns[i] != nil {
			e.Stxn = base64.StdEncoding.EncodeToString(stxns[i])
		}
		f.Txns[i] = e
	}
	return marshal(f)
}

// Account is one entry of the accounts file.
type Account struct {
	Addr string `json:"addr"`
	Type string `json:"type"`
	Name string `json:"name,omitempty"`
	// FalconPK is the base64 Falcon-1024 public key; present for falcon25.
	FalconPK string `json:"falconPk,omitempty"`
	// Account and Index place an xhd account under its phrase, as
	// m/44'/283'/account'/0/index; present for xhd only.
	Account *uint32 `json:"account,omitempty"`
	Index   *uint32 `json:"index,omitempty"`
}

type accountsFile struct {
	Format   string    `json:"format"`
	V        int       `json:"v"`
	Accounts []Account `json:"accounts"`
}

// BuildAccounts serializes the public account list for Lute.
func BuildAccounts(accounts []Account) []byte {
	return marshal(accountsFile{Format: AccountsFormat, V: Version, Accounts: accounts})
}

func marshal(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		panic(err) // only plain strings and numbers are ever encoded
	}
	return buf.Bytes()
}
