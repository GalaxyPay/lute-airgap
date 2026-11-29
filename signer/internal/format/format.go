// Package format reads and writes the files that cross the airgap.
// See technical/file-format.md. Lute carries the wallet side of the same format in
// src/utils/airgapFormat.ts; the two change together.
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
	UnsignedFormat = "lute-airgap/unsigned"
	SignedFormat   = "lute-airgap/signed"
	AccountsFormat = "lute-airgap/accounts"
	Version        = 1

	// TransferDir is the folder on the transfer stick both sides use.
	TransferDir    = "lute-airgap"
	UnsignedSuffix = ".unsigned.json"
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

// Request is a parsed and fully validated unsigned file.
type Request struct {
	ID     string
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

type unsignedFile struct {
	ID     string `json:"id"`
	Origin string `json:"origin"`
	Txns   []struct {
		Txn    string  `json:"txn"`
		Signer *string `json:"signer"`
	} `json:"txns"`
	Assets map[string]struct {
		Name     string `json:"name"`
		Unit     string `json:"unit"`
		Decimals *int   `json:"decimals"`
	} `json:"assets"`
}

// ParseUnsigned validates everything, so callers never see a half-formed
// request.
func ParseUnsigned(data []byte) (*Request, error) {
	if err := checkHeader(data, UnsignedFormat, "an unsigned transaction file"); err != nil {
		return nil, err
	}
	var f unsignedFile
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
	req := &Request{ID: f.ID, Origin: f.Origin}
	for i, raw := range f.Txns {
		n := i + 1
		b, err := base64.StdEncoding.DecodeString(raw.Txn)
		if err != nil || len(b) == 0 {
			return nil, errf("Transaction %d is not base64", n)
		}
		var tx types.Transaction
		if err := msgpack.Decode(b, &tx); err != nil {
			return nil, errf("Transaction %d cannot be decoded: %v", n, err)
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

type signedFile struct {
	Format string    `json:"format"`
	V      int       `json:"v"`
	ID     string    `json:"id"`
	Stxns  []*string `json:"stxns"`
}

// BuildSigned serializes the answer to a request. A nil entry marks a
// transaction that was not signed.
func BuildSigned(id string, stxns [][]byte) []byte {
	f := signedFile{Format: SignedFormat, V: Version, ID: id, Stxns: make([]*string, len(stxns))}
	for i, s := range stxns {
		if s != nil {
			e := base64.StdEncoding.EncodeToString(s)
			f.Stxns[i] = &e
		}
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
