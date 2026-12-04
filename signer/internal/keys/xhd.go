package keys

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"

	"filippo.io/edwards25519"
)

// xHD: Algorand's hierarchical deterministic Ed25519 keys (ARC-52,
// BIP32-Ed25519 with Peikert's amendment), as Lute and Pera derive them.
//
// Ported from @algorandfoundation/xhd-wallet-api 2.0.0-canary.3, commit
// 5560df8cb638692ffc43ac247640c9826bac0b4a (the version Lute pins). Line
// references below are to that commit. Only what the signer needs is ported:
// the root key, private child derivation, the public key and signing; not
// ECDH, the Identity context or public derivation (a test-only copy of the
// last checks the private path).
//
// testdata/xhd_vectors.json holds the output of that version and of 1.0.3,
// the last one built on libsodium, for the same inputs; testdata/gen makes it.
// The tests require every byte here to match.

const (
	hardened = 1 << 31

	// g is how many top bits of each zL are cleared (BIP32DerivationType).
	// Lute and Pera use Peikert's 9; Khovratovich's 32 is the original
	// scheme, kept for the tests, which check both against the vectors.
	gPeikert      = 9
	gKhovratovich = 32
)

// xkey is an extended private key: kL, the scalar (little-endian, not
// reduced mod L); kR, the key for signature nonces; and the chain code.
type xkey [96]byte

func (k *xkey) wipe() { clear(k[:]) }

// xhdRoot is fromSeed (src/bip32-ed25519.ts:45). seed is the 64-byte BIP-39
// seed.
func xhdRoot(seed []byte) *xkey {
	k := sha512.Sum512(seed)
	defer clear(k[:])
	// While the third highest bit of kL is set, rehash: k = HMAC(kL, kR).
	// The paper discards such a seed; the library, and so every wallet, retries.
	for k[31]&0x20 != 0 {
		next := hmacSHA512(k[:32], k[32:])
		copy(k[:], next)
		clear(next)
	}
	k[0] &= 0b1111_1000
	k[31] &= 0b0111_1111
	k[31] |= 0b0100_0000

	var root xkey
	copy(root[:64], k[:])
	// The chain code comes from the seed, not from k: SHA-256(0x01 || seed).
	h := sha256.New()
	h.Write([]byte{0x01})
	h.Write(seed)
	copy(root[64:], h.Sum(nil))
	return &root
}

func hmacSHA512(key []byte, parts ...[]byte) []byte {
	m := hmac.New(sha512.New, key)
	for _, p := range parts {
		m.Write(p)
	}
	return m.Sum(nil)
}

// trunc clears the top g bits of a 32-byte little-endian number
// (trunc_256_minus_g_bits, src/bip32-ed25519.ts:78).
func trunc(z []byte, g int) [32]byte {
	var t [32]byte
	copy(t[:], z)
	for i := 31; i >= 0 && g > 0; i-- {
		if g >= 8 {
			t[i] = 0
			g -= 8
		} else {
			t[i] &= 0xff >> g
			break
		}
	}
	return t
}

// errTooDeep is the library's refusal when kL + 8*zL reaches 2^255. It takes
// about twenty levels below an account to happen; BIP-44 paths have five.
var errTooDeep = errors.New("xHD: derived key reached 2^255 (zL * 8 is larger than 2^255, which is not safe)")

// xhdChild is deriveChildNodePrivate (src/bip32-ed25519.ts:118). Indexes of
// 2^31 and above are hardened.
func xhdChild(k *xkey, index uint32, g int) (*xkey, error) {
	var data []byte
	var zTag, cTag byte
	if index < hardened {
		// deriveNonHardened (:239): 0x02/0x03 || public key || index.
		pub, err := baseNoclamp(k[:32])
		if err != nil {
			return nil, err
		}
		data = make([]byte, 1+32+4)
		copy(data[1:], pub[:])
		binary.LittleEndian.PutUint32(data[33:], index)
		zTag, cTag = 0x02, 0x03
	} else {
		// deriveHardened (:270): 0x00/0x01 || kL || kR || index.
		data = make([]byte, 1+64+4)
		copy(data[1:], k[:64])
		binary.LittleEndian.PutUint32(data[65:], index)
		zTag, cTag = 0x00, 0x01
	}
	defer clear(data)
	cc := k[64:]
	data[0] = zTag
	z := hmacSHA512(cc, data)
	defer clear(z)
	data[0] = cTag
	c := hmacSHA512(cc, data)
	defer clear(c)

	zl := trunc(z[:32], g)
	defer clear(zl[:])

	var child xkey
	// kL' = kL + 8*zL as 256-bit integers (:162), not reduced mod L, and
	// refused at 2^255 or more (:165).
	if zl[31]>>5 != 0 { // 8*zL itself would need more than 256 bits
		return nil, errTooDeep
	}
	var carry uint16
	var shifted byte // bits of zL moved into the next byte by the multiply
	for i := range 32 {
		m := zl[i]<<3 | shifted
		shifted = zl[i] >> 5
		s := uint16(k[i]) + uint16(m) + carry
		child[i] = byte(s)
		carry = s >> 8
	}
	if carry != 0 || child[31]&0x80 != 0 {
		child.wipe()
		return nil, errTooDeep
	}
	// kR' = (kR + zR) mod 2^256 (:172).
	carry = 0
	for i := range 32 {
		s := uint16(k[32+i]) + uint16(z[32+i]) + carry
		child[32+i] = byte(s)
		carry = s >> 8
	}
	copy(child[64:], c[32:])
	return &child, nil
}

// xhdDerive follows path from root (XHDWalletAPI.deriveKey,
// src/x.hd.wallet.api.crypto.ts:129).
func xhdDerive(root *xkey, path []uint32, g int) (*xkey, error) {
	k := new(xkey)
	*k = *root
	for _, index := range path {
		next, err := xhdChild(k, index, g)
		k.wipe()
		if err != nil {
			return nil, err
		}
		k = next
	}
	return k, nil
}

// xhdAddressPath is m/44'/283'/account'/0/index, the path of the Address
// context (GetBIP44PathFromContext, src/x.hd.wallet.api.crypto.ts:88).
func xhdAddressPath(account, index uint32) ([]uint32, error) {
	if account >= hardened || index >= hardened {
		return nil, fmt.Errorf("xHD account and index must be below 2^31, not %d and %d", account, index)
	}
	return []uint32{hardened + 44, hardened + 283, hardened + account, 0, index}, nil
}

// scalar reduces a little-endian number of up to 64 bytes mod L, as
// libsodium's crypto_core_ed25519_scalar_reduce does. The scalars here are
// not reduced (a derived kL is near 2^254, beyond L), which
// edwards25519.Scalar.SetCanonicalBytes would refuse.
func scalar(b []byte) *edwards25519.Scalar {
	var wide [64]byte
	copy(wide[:], b)
	s, err := edwards25519.NewScalar().SetUniformBytes(wide[:])
	clear(wide[:])
	if err != nil {
		panic(err) // always 64 bytes
	}
	return s
}

// baseNoclamp is crypto_scalarmult_ed25519_base_noclamp
// (src/sumo.facade.ts:44): clear bit 255, reduce mod L, refuse zero, and
// multiply the base point. Unlike Ed25519 key expansion it does not clamp.
func baseNoclamp(n []byte) ([32]byte, error) {
	var b [32]byte
	copy(b[:], n)
	b[31] &= 0x7f
	s := scalar(b[:])
	clear(b[:])
	defer s.Set(edwards25519.NewScalar())
	if s.Equal(edwards25519.NewScalar()) == 1 {
		return b, errors.New("xHD: scalar is 0")
	}
	copy(b[:], new(edwards25519.Point).ScalarBaseMult(s).Bytes())
	return b, nil
}

// xhdRawSign is rawSign (src/x.hd.wallet.api.crypto.ts:176): Ed25519 with
// the extended key in place of an RFC 8032 seed. The signature verifies as an
// ordinary Ed25519 signature by the key's public key.
func xhdRawSign(k *xkey, msg []byte) ([]byte, error) {
	pub, err := baseNoclamp(k[:32])
	if err != nil {
		return nil, err
	}
	a := scalar(k[:32])
	defer a.Set(edwards25519.NewScalar())

	// r = SHA-512(kR || msg) mod L
	h := sha512.New()
	h.Write(k[32:64])
	h.Write(msg)
	rh := h.Sum(nil)
	r := scalar(rh)
	clear(rh)
	defer r.Set(edwards25519.NewScalar())
	R, err := baseNoclamp(r.Bytes())
	if err != nil {
		return nil, err
	}

	// S = (r + SHA-512(R || A || msg) * kL) mod L
	h.Reset()
	h.Write(R[:])
	h.Write(pub[:])
	h.Write(msg)
	c := scalar(h.Sum(nil))
	S := edwards25519.NewScalar().MultiplyAdd(c, a, r)
	return append(R[:], S.Bytes()...), nil
}

// xhdPublicKey is the public key of account and index under root
// (XHDWalletAPI.keyGen, src/x.hd.wallet.api.crypto.ts:154).
func xhdPublicKey(root *xkey, account, index uint32) ([32]byte, error) {
	k, err := xhdAddressKey(root, account, index)
	if err != nil {
		return [32]byte{}, err
	}
	defer k.wipe()
	return baseNoclamp(k[:32])
}

func xhdAddressKey(root *xkey, account, index uint32) (*xkey, error) {
	path, err := xhdAddressPath(account, index)
	if err != nil {
		return nil, err
	}
	return xhdDerive(root, path, gPeikert)
}

// xhdSignData signs data exactly as given (XHDWalletAPI.signData,
// src/x.hd.wallet.api.crypto.ts:217). Callers must have made data
// themselves, in a form that cannot be taken for a transaction or another
// protocol message, as ARC-60's hashes are.
func xhdSignData(root *xkey, account, index uint32, data []byte) ([]byte, error) {
	k, err := xhdAddressKey(root, account, index)
	if err != nil {
		return nil, err
	}
	defer k.wipe()
	return xhdRawSign(k, data)
}

// xhdSignTransaction signs a transaction's bytes to sign, "TX" and the
// encoded transaction (XHDWalletAPI.signAlgoTransaction,
// src/x.hd.wallet.api.crypto.ts:239).
func xhdSignTransaction(root *xkey, account, index uint32, bytesToSign []byte) ([]byte, error) {
	if !bytes.HasPrefix(bytesToSign, []byte("TX")) {
		return nil, errors.New(`xHD: transaction is not prefixed with the "TX" tag`)
	}
	return xhdSignData(root, account, index, bytesToSign)
}
