// Package keys derives accounts from recovery phrases and signs with them.
//
// Falcon-1024 and classic Ed25519 keys go through the official Algorand Go
// SDK, which links the reference Falcon implementation
// (github.com/algorand/falcon). xHD keys, from 24-word BIP-39 phrases, go
// through xhd.go, a port of the library Lute uses. The results match Lute:
// see the vectors in keys_test.go and xhd_test.go.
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
	// XHD is an Ed25519 key derived along m/44'/283'/account'/0/index from a
	// 24-word BIP-39 phrase, as Lute's and Pera's HD accounts are (ARC-52).
	XHD Type = "xhd"
)

// SeedBytes is the size of every stored seed: the Algorand SDK's seed for
// 25-word keys, the BIP-39 entropy for xHD keys.
const SeedBytes = 32

// Words is how many words a phrase of type t has.
func (t Type) Words() int {
	if t == XHD {
		return 24
	}
	return 25
}

// Path picks one xHD account from a phrase: m/44'/283'/Account'/0/Index.
// Both numbers are below 2^31. Other key types have the zero Path.
type Path struct {
	Account uint32 `json:"account"`
	Index   uint32 `json:"index"`
}

func (p Path) String() string {
	return fmt.Sprintf("m/44'/283'/%d'/0/%d", p.Account, p.Index)
}

// Valid reports whether p can be derived.
func (p Path) Valid() bool { return p.Account < hardened && p.Index < hardened }

// Label is how a key type is shown to the user: the name Lute gives it.
func (t Type) Label() string {
	switch t {
	case Falcon25:
		return "Falcon25"
	case Algo25:
		return "Algo25"
	case XHD:
		return "HD"
	}
	return string(t)
}

// Valid reports whether t is a key type this signer knows.
func (t Type) Valid() bool { return t == Falcon25 || t == Algo25 || t == XHD }

// NormalizeMnemonic lowercases and collapses whitespace, as typed input needs.
func NormalizeMnemonic(mn string) string {
	return strings.Join(strings.Fields(strings.ToLower(mn)), " ")
}

var errBadPhrase = errors.New("That is not a valid recovery phrase: a word is wrong or out of order")

// MnemonicToSeed returns the 32-byte seed of a recovery phrase of type t, or
// an error worded for the user when a word or the checksum is wrong.
func MnemonicToSeed(t Type, mn string) ([]byte, error) {
	if !t.Valid() {
		return nil, fmt.Errorf("unknown key type %q", t)
	}
	words := strings.Fields(NormalizeMnemonic(mn))
	if len(words) != t.Words() {
		return nil, fmt.Errorf("A recovery phrase of this kind has %d words", t.Words())
	}
	if t == XHD {
		seed, err := bip39Entropy(words)
		if err != nil || len(seed) != SeedBytes {
			return nil, errBadPhrase
		}
		return seed, nil
	}
	seed, err := mnemonic.ToKey(strings.Join(words, " "))
	if err != nil || len(seed) != SeedBytes {
		return nil, errBadPhrase
	}
	return seed, nil
}

// SeedToMnemonic returns the words for a seed of type t: 25 Algorand words,
// or 24 BIP-39 words for xHD.
func SeedToMnemonic(t Type, seed []byte) (string, error) {
	if len(seed) != SeedBytes {
		return "", errors.New("bad seed length")
	}
	switch t {
	case XHD:
		words, err := bip39Words(seed)
		if err != nil {
			return "", err
		}
		return strings.Join(words, " "), nil
	case Falcon25, Algo25:
		return mnemonic.FromKey(seed)
	}
	return "", fmt.Errorf("unknown key type %q", t)
}

// Key is a derived signing key. Dispose it when the signing session ends.
type Key struct {
	Type Type
	Addr string
	// Path is the account's place under an xHD phrase; zero for other types.
	Path Path
	// FalconPK is the Falcon-1024 public key; nil for ed25519, whose public
	// key is the address itself.
	FalconPK []byte

	address types.Address
	ed      ed25519.PrivateKey
	falcon  *crypto.Falcon1024Account
	xhd     *xkey // the derived extended key, not the root
}

// Derive builds the key for a seed; p picks the account of an xHD phrase and
// must be zero for the other types. Falcon key generation takes a noticeable
// moment, so a key is derived once per signing session and reused.
func Derive(t Type, seed []byte, p Path) (*Key, error) {
	if len(seed) != SeedBytes {
		return nil, errors.New("bad seed length")
	}
	if t != XHD && p != (Path{}) {
		return nil, fmt.Errorf("a %s key has no derivation path", t)
	}
	switch t {
	case XHD:
		return deriveXHD(seed, p)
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

// deriveXHD keeps only the account's own extended key: the BIP-39 seed and
// the root are wiped before it returns.
func deriveXHD(entropy []byte, p Path) (*Key, error) {
	if !p.Valid() {
		return nil, fmt.Errorf("xHD account and index must be below 2^31, not %d and %d", p.Account, p.Index)
	}
	words, err := bip39Words(entropy)
	if err != nil {
		return nil, err
	}
	seed := bip39Seed(words, "")
	root := xhdRoot(seed)
	clear(seed)
	defer root.wipe()
	k, err := xhdAddressKey(root, p.Account, p.Index)
	if err != nil {
		return nil, err
	}
	pub, err := baseNoclamp(k[:32])
	if err != nil {
		k.wipe()
		return nil, err
	}
	addr := types.Address(pub)
	return &Key{Type: XHD, Addr: addr.String(), Path: p, address: addr, xhd: k}, nil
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
	case XHD:
		if k.xhd == nil {
			return nil, errors.New("key has been disposed")
		}
		sig, err := xhdRawSign(k.xhd, toSign)
		if err != nil {
			return nil, err
		}
		if !ed25519.Verify(k.address[:], toSign, sig) {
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

// refusedDataPrefixes are the domains in which Algorand verifies a
// signature by an account's key, and which 64 bytes of hash output could
// fall into:
//
//   - "Program" || program: a logic signature delegated by an Ed25519
//     account, which carries no address. Grinding the two hashes so the 64
//     bytes read "Program" and a tiny program that always approves (at most
//     about 2^72 SHA-256 with a simple layout, and no less than the 2^56
//     the tag alone costs; done once) would turn one sign-in by any account
//     into permission to spend all of that account's funds.
//   - "PQProgram" || address || program (a logic signature delegated by a
//     Falcon account), "MsigProgram" || address || program (by a multisig
//     account) and "ProgData" || hash || data (data an Ed25519 key signs
//     for a program's ed25519verify): each fixes 40 bytes or more,
//     including an address or hash the site cannot choose, so they are out
//     of reach, but refused all the same: no honest sign-in starts with
//     them.
//
// What no prefix can stop: ed25519verify_bare and falcon_verify check a
// signature over raw bytes, with no domain of their own, so an application
// that verifies signatures that way could be handed a sign-in signature.
//
// Not refused: "TX", since a transaction that the network accepts does not
// fit in the 62 bytes left; and "MX", which signs arbitrary bytes for
// applications and is never checked on chain. Each is two bytes, so
// refusing it would fail about one honest sign-in in 65,000 for no gain.
var refusedDataPrefixes = []string{"Program", "PQProgram", "MsigProgram", "ProgData"}

// ErrDataPrefix is returned for a sign-in whose bytes to sign start with a
// prefix Algorand verifies signatures under.
var ErrDataPrefix = errors.New("This sign-in's bytes happen to read as a smart-contract authorization, so it is refused. Ask the site to try again: a new sign-in will differ.")

// CheckData refuses 64 bytes to sign that start with a prefix in
// refusedDataPrefixes. ARC-60 signs them with no domain of its own, so
// this check is what keeps a sign-in signature from being valid anywhere
// else on Algorand.
func CheckData(msg [64]byte) error {
	for _, p := range refusedDataPrefixes {
		if bytes.HasPrefix(msg[:], []byte(p)) {
			return ErrDataPrefix
		}
	}
	return nil
}

// SignData signs an ARC-60 message: the 64 bytes arc60.Message.ToSign
// makes, sha256(data) || sha256(authenticatorData). It is only ever called
// from core, with bytes the device built itself; the fixed length is what
// keeps it from signing a transaction, whose bytes to sign are longer, and
// CheckData keeps it from signing anything a logic signature or contract
// would accept. It returns the bare signature: Ed25519 for algo25 and xhd
// keys, a compressed Falcon-1024 signature for falcon25, as Lute makes
// them. The signature is verified before it is returned.
func (k *Key) SignData(msg [64]byte) ([]byte, error) {
	if err := CheckData(msg); err != nil {
		return nil, err
	}
	switch k.Type {
	case Algo25:
		if k.ed == nil {
			return nil, errors.New("key has been disposed")
		}
		sig := ed25519.Sign(k.ed, msg[:])
		if !ed25519.Verify(k.address[:], msg[:], sig) {
			return nil, errors.New("Signature failed its self-check")
		}
		return sig, nil
	case XHD:
		if k.xhd == nil {
			return nil, errors.New("key has been disposed")
		}
		// XHDWalletAPI.signData, as Lute calls it: the bytes as given,
		// with the account's own key.
		sig, err := xhdRawSign(k.xhd, msg[:])
		if err != nil {
			return nil, err
		}
		if !ed25519.Verify(k.address[:], msg[:], sig) {
			return nil, errors.New("Signature failed its self-check")
		}
		return sig, nil
	case Falcon25:
		if k.falcon == nil {
			return nil, errors.New("key has been disposed")
		}
		sig, err := falconSigner{k.falcon}.PQSign(msg[:])
		if err != nil {
			return nil, err
		}
		var pk falcon.PublicKey
		copy(pk[:], k.FalconPK)
		if pk.Verify(falcon.CompressedSignature(sig), msg[:]) != nil {
			return nil, errors.New("Signature failed its self-check")
		}
		return sig, nil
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
	if k.xhd != nil {
		k.xhd.wipe()
		k.xhd = nil
	}
}

// PublicInfo returns the address (and Falcon public key) for a seed without
// keeping the private key.
func PublicInfo(t Type, seed []byte, p Path) (addr string, falconPK []byte, err error) {
	k, err := Derive(t, seed, p)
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
