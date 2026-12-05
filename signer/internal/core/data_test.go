package core

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/algorand/falcon"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/GalaxyPay/lute-airgap/signer/internal/arc60"
	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
	"github.com/GalaxyPay/lute-airgap/signer/internal/testutil"
)

// signIn is a sign-in request for signer, of scheme, through the file
// format as a wallet would send it.
func signIn(t *testing.T, signer, account, scheme string) *format.DataRequest {
	t.Helper()
	s := arc60.SIWA{}
	str := func(v string) *string { return &v }
	s.Domain, s.AccountAddress, s.URI = str("example.com"), str(account), str("https://example.com/login")
	s.Version, s.ChainID, s.Type = str("1"), str("algorand:SGO1GKSzyE7IEPItTxCByw9x8FmnrCDe"), str(scheme)
	s.Statement = str("Sign in to Example")
	auth := sha256.Sum256([]byte("example.com"))
	req := &format.DataRequest{
		ID: "sign-in", Signer: signer, Data: arc60.Canonical(&s), Domain: "example.com",
		AuthenticatorData: auth[:], Scope: arc60.ScopeAuth, Encoding: "base64",
	}
	if scheme != arc60.Ed25519 {
		req.Scheme = scheme
	}
	parsed, err := format.ParseData(format.BuildData(req))
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func testKeystore(t *testing.T) *keystore.Keystore {
	t.Helper()
	ks, err := keystore.Create(t.TempDir(), "correct horse", keystore.KDF{Name: "argon2id", M: 1024, T: 1, P: 1})
	if err != nil {
		t.Fatal(err)
	}
	return ks
}

func TestSignDataEachKeyType(t *testing.T) {
	ks := testKeystore(t)
	classic, _ := ks.Add(keys.Algo25, bytes.Repeat([]byte{1}, 32), keys.Path{}, "Classic")
	hd, _ := ks.Add(keys.XHD, bytes.Repeat([]byte{2}, 32), keys.Path{Account: 1, Index: 2}, "HD")
	pq, _ := ks.Add(keys.Falcon25, bytes.Repeat([]byte{3}, 32), keys.Path{}, "Falcon")

	for _, c := range []struct {
		meta   keystore.Meta
		scheme string
	}{{classic, arc60.Ed25519}, {hd, arc60.Ed25519}, {pq, arc60.Falcon}} {
		t.Run(string(c.meta.Type), func(t *testing.T) {
			// A Falcon account signs in under its ed25519 address's name
			// here, as any account the key may sign for.
			req := signIn(t, c.meta.Addr, classic.Addr, c.scheme)
			m, rv, err := ReviewData(ks, req)
			if err != nil {
				t.Fatal(err)
			}
			if rv.Status != review.Sign {
				t.Fatalf("status %v", rv.Status)
			}
			sig, err := SignData(ks, m, rv)
			if err != nil {
				t.Fatal(err)
			}
			msg := m.ToSign()
			if c.meta.Type == keys.Falcon25 {
				var pk falcon.PublicKey
				k, _ := keys.Derive(keys.Falcon25, bytes.Repeat([]byte{3}, 32), keys.Path{})
				copy(pk[:], k.FalconPK)
				k.Dispose()
				if pk.Verify(falcon.CompressedSignature(sig), msg[:]) != nil {
					t.Fatal("Falcon signature does not verify")
				}
			} else {
				pk, _ := types.DecodeAddress(c.meta.Addr)
				if !ed25519.Verify(pk[:], msg[:], sig) {
					t.Fatal("signature does not verify")
				}
			}
			// The signed file reads back with the signature in it.
			back, err := format.ParseData(format.BuildSignedData(req, sig))
			if err != nil || !bytes.Equal(back.Signature, sig) || !bytes.Equal(back.Data, req.Data) {
				t.Fatalf("signed file: %v", err)
			}
		})
	}
}

func TestDataRefusals(t *testing.T) {
	ks := testKeystore(t)
	classic, _ := ks.Add(keys.Algo25, bytes.Repeat([]byte{1}, 32), keys.Path{}, "Classic")
	hd, _ := ks.Add(keys.XHD, bytes.Repeat([]byte{2}, 32), keys.Path{Account: 1}, "HD")

	t.Run("scheme does not suit the key", func(t *testing.T) {
		if _, _, err := ReviewData(ks, signIn(t, classic.Addr, classic.Addr, arc60.Falcon)); err == nil {
			t.Fatal("an ed25519 key was asked for a Falcon signature")
		}
	})
	t.Run("path of another account", func(t *testing.T) {
		req := signIn(t, hd.Addr, hd.Addr, arc60.Ed25519)
		req.HDPath = "m/44'/283'/0'/0/0"
		if _, _, err := ReviewData(ks, req); err == nil || !strings.Contains(err.Error(), "path") {
			t.Fatalf("got %v", err)
		}
		req.HDPath = "m/44'/283'/1'/0/0"
		if _, _, err := ReviewData(ks, req); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no key here", func(t *testing.T) {
		other := testutil.RandomAddress()
		m, rv, err := ReviewData(ks, signIn(t, other, other, arc60.Ed25519))
		if err != nil {
			t.Fatal(err)
		}
		if rv.Status != review.NoKey {
			t.Fatalf("status %v", rv.Status)
		}
		if _, err := SignData(ks, m, rv); err == nil {
			t.Fatal("signed without a key")
		}
	})
	t.Run("changed after review", func(t *testing.T) {
		m, rv, err := ReviewData(ks, signIn(t, classic.Addr, classic.Addr, arc60.Ed25519))
		if err != nil {
			t.Fatal(err)
		}
		m.Request.Domain = "evil.example"
		if _, err := SignData(ks, m, rv); err == nil {
			t.Fatal("signed a request changed after its review")
		}
	})
}
