package format

import (
	"encoding/base64"
	"encoding/json"

	"github.com/algorand/go-algorand-sdk/v2/types"
)

// A data request asks for one ARC-60 signature, such as a "Sign in with
// Algorand" message. It has a format of its own, not a place in a
// transaction file: a device that predates it would ignore the unknown
// field and sign the transactions, where an unknown format is refused.
// What the fields mean, and what makes a request acceptable, is in package
// arc60; here they are only read and written.
const (
	MaxDataBytes          = 16 * 1024
	MaxAuthenticatorBytes = 1024
	// MaxSignatureBytes leaves room for a compressed Falcon-1024 signature.
	MaxSignatureBytes = 2048
)

// DataRequest is a parsed data request file. Every field is the wallet's
// claim, carried here as it arrived so it can be checked and echoed back.
type DataRequest struct {
	ID      string
	Created string
	Origin  string
	// Signer is the address of the key asked to sign.
	Signer string
	// Data and AuthenticatorData are decoded from base64.
	Data              []byte
	Domain            string
	AuthenticatorData []byte
	// RequestID, HDPath and Scheme are ARC-60's optional fields, "" when
	// absent.
	RequestID string
	HDPath    string
	Scheme    string
	// Scope and Encoding are ARC-60's metadata.
	Scope    int
	Encoding string
	// Signature is what the device added; nil in a request not yet signed.
	Signature []byte
}

type dataFile struct {
	Format            string  `json:"format"`
	V                 int     `json:"v"`
	ID                string  `json:"id"`
	Created           string  `json:"created,omitempty"`
	Origin            string  `json:"origin,omitempty"`
	Signer            string  `json:"signer"`
	Data              string  `json:"data"`
	Domain            string  `json:"domain"`
	AuthenticatorData string  `json:"authenticatorData"`
	RequestID         *string `json:"requestId,omitempty"`
	HDPath            *string `json:"hdPath,omitempty"`
	Scheme            *string `json:"scheme,omitempty"`
	Scope             *int    `json:"scope"`
	Encoding          string  `json:"encoding"`
	Signature         *string `json:"signature,omitempty"`
}

// ParseData reads a data request file, signed or not. It checks the shape of
// every field; whether the request may be signed is arc60's to decide.
func ParseData(data []byte) (*DataRequest, error) {
	if err := checkHeader(data, DataFormat, "a Lute Airgap data request"); err != nil {
		return nil, err
	}
	var f dataFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, errf("Request file is malformed")
	}
	if !idRE.MatchString(f.ID) {
		return nil, errf("Missing or malformed request id")
	}
	if len(f.Origin) > 128 {
		return nil, errf("Malformed origin")
	}
	if len(f.Created) > 64 {
		return nil, errf("Malformed creation time")
	}
	addr, err := types.DecodeAddress(f.Signer)
	if err != nil || addr.String() != f.Signer {
		return nil, errf("The request has an invalid signer")
	}
	req := &DataRequest{ID: f.ID, Created: f.Created, Origin: f.Origin, Signer: f.Signer}
	if req.Data, err = base64.StdEncoding.DecodeString(f.Data); err != nil || len(req.Data) == 0 {
		return nil, errf("The data to sign is missing or not base64")
	}
	if len(req.Data) > MaxDataBytes {
		return nil, errf("The data to sign is more than %d bytes", MaxDataBytes)
	}
	if f.Domain == "" || len(f.Domain) > 255 {
		return nil, errf("Missing or malformed domain")
	}
	req.Domain = f.Domain
	if req.AuthenticatorData, err = base64.StdEncoding.DecodeString(f.AuthenticatorData); err != nil {
		return nil, errf("The authenticator data is not base64")
	}
	if len(req.AuthenticatorData) > MaxAuthenticatorBytes {
		return nil, errf("The authenticator data is more than %d bytes", MaxAuthenticatorBytes)
	}
	for _, o := range []struct {
		v    *string
		to   *string
		max  int
		name string
	}{
		{f.RequestID, &req.RequestID, 128, "request id"},
		{f.HDPath, &req.HDPath, 64, "derivation path"},
		{f.Scheme, &req.Scheme, 32, "signature scheme"},
	} {
		if o.v == nil {
			continue
		}
		if *o.v == "" || len(*o.v) > o.max {
			return nil, errf("Malformed %s", o.name)
		}
		*o.to = *o.v
	}
	if f.Scope == nil {
		return nil, errf("The request has no scope")
	}
	req.Scope = *f.Scope
	if f.Encoding == "" || len(f.Encoding) > 32 {
		return nil, errf("Missing or malformed encoding")
	}
	req.Encoding = f.Encoding
	if f.Signature != nil {
		sig, err := base64.StdEncoding.DecodeString(*f.Signature)
		if err != nil || len(sig) == 0 || len(sig) > MaxSignatureBytes {
			return nil, errf("The signature is malformed")
		}
		req.Signature = sig
	}
	return req, nil
}

// BuildSignedData writes the request back out with the signature added.
// Everything the request said is kept, so it can be reviewed and signed
// again, and so the wallet can check that the answer is for its question.
func BuildSignedData(req *DataRequest, sig []byte) []byte {
	return marshal(dataFileOf(req, sig))
}

// BuildData writes a data request, unsigned. The wallet writes these; the
// device needs it only in tests and tools.
func BuildData(req *DataRequest) []byte {
	return marshal(dataFileOf(req, req.Signature))
}

func dataFileOf(req *DataRequest, sig []byte) dataFile {
	opt := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	scope := req.Scope
	f := dataFile{
		Format: DataFormat, V: Version, ID: req.ID, Created: req.Created, Origin: req.Origin,
		Signer:            req.Signer,
		Data:              base64.StdEncoding.EncodeToString(req.Data),
		Domain:            req.Domain,
		AuthenticatorData: base64.StdEncoding.EncodeToString(req.AuthenticatorData),
		RequestID:         opt(req.RequestID),
		HDPath:            opt(req.HDPath),
		Scheme:            opt(req.Scheme),
		Scope:             &scope,
		Encoding:          req.Encoding,
	}
	if sig != nil {
		f.Signature = opt(base64.StdEncoding.EncodeToString(sig))
	}
	return f
}
