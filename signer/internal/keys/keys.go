// Package keys derives accounts from 25-word seeds and signs with them.
//
// Everything here goes through the official Algorand Go SDK, which links the
// reference Falcon implementation (github.com/algorand/falcon). The results
// match Lute, which uses the JavaScript SDK: see the vectors in keys_test.go.
package keys

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha512"
	"errors"
	"fmt"
	"strings"

	"github.com/algorand/falcon"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Type names a kind of key. The values are the ones used in the file formats
// shared with Lute.
type Type string

const (
	Falcon25 Type = "falcon25"
	Algo25   Type = "algo25"
)

const (
	SeedBytes     = 32
	MnemonicWords = 25
)

// Label is how a key type is shown to the user.
func (t Type) Label() string {
	switch t {
	case Falcon25:
		return "Falcon-1024 (post-quantum)"
	case Algo25:
		return "Ed25519 (classic)"
	}
	return string(t)
}

// Valid reports whether t is a key type this signer knows.
func (t Type) Valid() bool { return t == Falcon25 || t == Algo25 }

// NormalizeMnemonic lowercases and collapses whitespace, as typed input needs.
func NormalizeMnemonic(mn string) string {
	return strings.Join(strings.Fields(strings.ToLower(mn)), " ")
}

// MnemonicToSeed returns the 32-byte seed of a recovery phrase, or an error
// worded for the user when a word or the checksum is wrong.
func MnemonicToSeed(mn string) ([]byte, error) {
	words := NormalizeMnemonic(mn)
	if len(strings.Fields(words)) != MnemonicWords {
		return nil, fmt.Errorf("A recovery phrase has %d words", MnemonicWords)
	}
	seed, err := mnemonic.ToKey(words)
	if err != nil || len(seed) != SeedBytes {
		return nil, errors.New("That is not a valid recovery phrase: a word is wrong or out of order")
	}
	return seed, nil
}

// SeedToMnemonic returns the 25 words for a seed.
func SeedToMnemonic(seed []byte) (string, error) {
	if len(seed) != SeedBytes {
		return "", errors.New("bad seed length")
	}
	return mnemonic.FromKey(seed)
}

// Key is a derived signing key. Dispose it when the signing session ends.
type Key struct {
	Type Type
	Addr string
	// FalconPK is the Falcon-1024 public key; nil for ed25519, whose public
	// key is the address itself.
	FalconPK []byte

	address types.Address
	ed      ed25519.PrivateKey
	falcon  *crypto.Falcon1024Account
}

// Derive builds the key for a seed. Falcon key generation takes a noticeable
// moment, so a key is derived once per signing session and reused.
func Derive(t Type, seed []byte) (*Key, error) {
	if len(seed) != SeedBytes {
		return nil, errors.New("bad seed length")
	}
	switch t {
	case Algo25:
		sk := ed25519.NewKeyFromSeed(seed)
		var addr types.Address
		copy(addr[:], sk.Public().(ed25519.PublicKey))
		return &Key{Type: t, Addr: addr.String(), address: addr, ed: sk}, nil
	case Falcon25:
		pqSeed := falconSeed(seed)
		acct, err := crypto.Falcon1024AccountFromPQSeed(pqSeed[:])
		zero(pqSeed[:])
		if err != nil {
			return nil, err
		}
		addr, err := acct.Address()
		if err != nil {
			zero(acct.PrivateKey[:])
			return nil, err
		}
		return &Key{
			Type:     t,
			Addr:     addr.String(),
			FalconPK: append([]byte(nil), acct.PublicKey[:]...),
			address:  addr,
			falcon:   &acct,
		}, nil
	}
	return nil, fmt.Errorf("unknown key type %q", t)
}

// falconSeed is the SDK's mnemonic.ToPQSeed for Falcon-1024,
// SHA-512/256("PQK" || scheme || seed), taken from the seed itself. The SDK
// takes the 25 words, and making them would leave the recovery phrase in
// strings that cannot be wiped.
func falconSeed(seed []byte) [32]byte {
	in := make([]byte, 0, 3+len(types.PQSchemeFalcon1024)+len(seed))
	in = append(in, "PQK"...)
	in = append(in, types.PQSchemeFalcon1024[:]...)
	in = append(in, seed...)
	out := sha512.Sum512_256(in)
	zero(in)
	return out
}

// falconSigner signs with the private key where it lies. The SDK's AsSigner
// copies the whole account into a new signer on every call, and its PQSign
// copies the private key again: copies Dispose could never reach.
type falconSigner struct{ acct *crypto.Falcon1024Account }

func (s falconSigner) PQSign(msg []byte) ([]byte, error) {
	return (*falcon.PrivateKey)(&s.acct.PrivateKey).SignCompressed(msg)
}

func (s falconSigner) PQPublicKey() []byte { return s.acct.PublicKey[:] }

func (s falconSigner) PQScheme() types.PQScheme { return types.PQSchemeFalcon1024 }

// Sign returns the msgpack SignedTxn for tx. When the key is not the
// sender's own (a rekeyed account), the signer address is recorded in sgnr.
// The signature is verified before it is returned.
func (k *Key) Sign(tx types.Transaction) ([]byte, error) {
	toSign := crypto.TransactionBytesToSign(tx)
	switch k.Type {
	case Algo25:
		if k.ed == nil {
			return nil, errors.New("key has been disposed")
		}
		sig := ed25519.Sign(k.ed, toSign)
		if !ed25519.Verify(k.ed.Public().(ed25519.PublicKey), toSign, sig) {
			return nil, errors.New("Signature failed its self-check")
		}
		stx := types.SignedTxn{Txn: tx}
		copy(stx.Sig[:], sig)
		if tx.Sender != k.address {
			stx.AuthAddr = k.address
		}
		return msgpack.Encode(stx), nil
	case Falcon25:
		if k.falcon == nil {
			return nil, errors.New("key has been disposed")
		}
		signer := transaction.PQAccountTransactionSigner{Signer: falconSigner{k.falcon}}
		blobs, err := signer.SignTransactions([]types.Transaction{tx}, []int{0})
		if err != nil {
			return nil, err
		}
		if len(blobs) != 1 {
			return nil, errors.New("Falcon signer returned nothing")
		}
		var stx types.SignedTxn
		if err := msgpack.Decode(blobs[0], &stx); err != nil {
			return nil, err
		}
		if !bytes.Equal(stx.PQsig.PublicKey, k.FalconPK) ||
			crypto.PQAddressFromSig(stx.PQsig) != k.address ||
			!crypto.VerifyPQSig(toSign, stx.PQsig) {
			return nil, errors.New("Signature failed its self-check")
		}
		return blobs[0], nil
	}
	return nil, fmt.Errorf("unknown key type %q", k.Type)
}

// Dispose zeroes the private key. The key cannot sign afterwards.
func (k *Key) Dispose() {
	if k.ed != nil {
		zero(k.ed)
		k.ed = nil
	}
	if k.falcon != nil {
		zero(k.falcon.PrivateKey[:])
		k.falcon = nil
	}
}

// PublicInfo returns the address (and Falcon public key) for a seed without
// keeping the private key.
func PublicInfo(t Type, seed []byte) (addr string, falconPK []byte, err error) {
	k, err := Derive(t, seed)
	if err != nil {
		return "", nil, err
	}
	defer k.Dispose()
	return k.Addr, k.FalconPK, nil
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
