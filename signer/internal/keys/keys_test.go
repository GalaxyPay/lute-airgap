package keys

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Parity vectors. These values were produced by the libraries Lute uses
// (algosdk 3.9.0 and falcon-1024 0.2.0, JavaScript) for the seed 01 02 .. 20.
// If either side ever derived something else, an account made on the device
// could not be restored in Lute, or the reverse.
const (
	vectorMnemonic = "dizzy army link gate asthma dragon expect arch pave deal always baby category age post bid actual good minimum script demand shy abstract ability move"
	vectorFalcon   = "ZEJ4BLG3XWAUUZQGCEDJLYIC6D2NCWHRSX5DJMDPE54PXXR7G3PCQTARXU"
	vectorEd25519  = "PG2VMLUP4ZKPSQDYWEJORKMLU6IB7BJ242K35V7A4OIQXLIESZSCUKNU44"
)

func vectorSeed() []byte {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	return seed
}

func TestParityWithLute(t *testing.T) {
	mn, err := SeedToMnemonic(vectorSeed())
	if err != nil || mn != vectorMnemonic {
		t.Fatalf("mnemonic\n got %q (%v)\nwant %q", mn, err, vectorMnemonic)
	}
	addr, pk, err := PublicInfo(Falcon25, vectorSeed())
	if err != nil || addr != vectorFalcon {
		t.Fatalf("falcon address: got %s (%v), want %s", addr, err, vectorFalcon)
	}
	if len(pk) != 1793 {
		t.Fatalf("falcon public key is %d bytes", len(pk))
	}
	addr, pk, err = PublicInfo(Algo25, vectorSeed())
	if err != nil || addr != vectorEd25519 || pk != nil {
		t.Fatalf("ed25519 address: got %s (%v), want %s", addr, err, vectorEd25519)
	}
}

func TestMnemonicRoundTrip(t *testing.T) {
	seed, err := MnemonicToSeed("  " + strings.ToUpper(vectorMnemonic) + " ")
	if err != nil || !bytes.Equal(seed, vectorSeed()) {
		t.Fatalf("round trip failed: %v", err)
	}
	words := strings.Fields(vectorMnemonic)
	words[0], words[1] = words[1], words[0]
	if _, err := MnemonicToSeed(strings.Join(words, " ")); err == nil || !strings.Contains(err.Error(), "not a valid recovery phrase") {
		t.Fatalf("swapped words accepted: %v", err)
	}
	if _, err := MnemonicToSeed("abandon ability"); err == nil || !strings.Contains(err.Error(), "25 words") {
		t.Fatalf("short phrase accepted: %v", err)
	}
}

// falconSeed must stay what the SDK derives through the words.
func TestFalconSeedMatchesSDK(t *testing.T) {
	for i := 0; i < 32; i++ {
		seed := make([]byte, SeedBytes)
		if _, err := rand.Read(seed); err != nil {
			t.Fatal(err)
		}
		mn, err := SeedToMnemonic(seed)
		if err != nil {
			t.Fatal(err)
		}
		want, err := mnemonic.ToPQSeed(mn, types.PQSchemeFalcon1024)
		if err != nil {
			t.Fatal(err)
		}
		if got := falconSeed(seed); !bytes.Equal(got[:], want) {
			t.Fatalf("seed %x: falconSeed %x, SDK %x", seed, got, want)
		}
	}
}

// Dispose zeroes the private key a signature was made with, not a copy.
func TestDisposeZeroes(t *testing.T) {
	for _, kt := range []Type{Falcon25, Algo25} {
		key, err := Derive(kt, vectorSeed())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := key.Sign(payment(t, key.Addr)); err != nil {
			t.Fatal(err)
		}
		var private []byte
		if kt == Falcon25 {
			private = key.falcon.PrivateKey[:]
		} else {
			private = key.ed
		}
		if bytes.Count(private, []byte{0}) == len(private) {
			t.Fatalf("%s: private key is zero before Dispose", kt)
		}
		key.Dispose()
		if bytes.Count(private, []byte{0}) != len(private) {
			t.Fatalf("%s: private key not zeroed by Dispose", kt)
		}
	}
}

func payment(t *testing.T, sender string) types.Transaction {
	t.Helper()
	snd, err := types.DecodeAddress(sender)
	if err != nil {
		t.Fatal(err)
	}
	rcv, _ := types.DecodeAddress(vectorEd25519)
	tx := types.Transaction{Type: types.PaymentTx}
	tx.Sender = snd
	tx.Fee = 1000
	tx.FirstValid = 100
	tx.LastValid = 1100
	tx.GenesisID = "testnet-v1.0"
	tx.GenesisHash[0] = 1
	tx.Receiver = rcv
	tx.Amount = 5
	return tx
}

func TestFalconSigning(t *testing.T) {
	key, err := Derive(Falcon25, vectorSeed())
	if err != nil {
		t.Fatal(err)
	}
	// Its own account, then an account rekeyed to it.
	for _, sender := range []string{key.Addr, vectorEd25519} {
		tx := payment(t, sender)
		blob, err := key.Sign(tx)
		if err != nil {
			t.Fatal(err)
		}
		var stx types.SignedTxn
		if err := msgpack.Decode(blob, &stx); err != nil {
			t.Fatal(err)
		}
		if crypto.GetTxID(stx.Txn) != crypto.GetTxID(tx) {
			t.Fatal("signed a different transaction")
		}
		if !crypto.VerifyPQSig(crypto.TransactionBytesToSign(tx), stx.PQsig) {
			t.Fatal("signature does not verify")
		}
		if crypto.PQAddressFromSig(stx.PQsig).String() != key.Addr {
			t.Fatal("signature is not from this key")
		}
		wantAuth := sender != key.Addr
		if (stx.AuthAddr.String() == key.Addr) != wantAuth || (!wantAuth && !stx.AuthAddr.IsZero()) {
			t.Fatalf("sgnr wrong for sender %s: %s", sender, stx.AuthAddr)
		}
	}
	key.Dispose()
	if _, err := key.Sign(payment(t, key.Addr)); err == nil {
		t.Fatal("disposed key still signs")
	}
}

func TestEd25519Signing(t *testing.T) {
	key, err := Derive(Algo25, vectorSeed())
	if err != nil {
		t.Fatal(err)
	}
	for _, sender := range []string{key.Addr, vectorFalcon} {
		tx := payment(t, sender)
		blob, err := key.Sign(tx)
		if err != nil {
			t.Fatal(err)
		}
		var stx types.SignedTxn
		if err := msgpack.Decode(blob, &stx); err != nil {
			t.Fatal(err)
		}
		pk, _ := types.DecodeAddress(key.Addr)
		if !ed25519.Verify(pk[:], crypto.TransactionBytesToSign(tx), stx.Sig[:]) {
			t.Fatal("signature does not verify")
		}
		if (sender != key.Addr) != (stx.AuthAddr.String() == key.Addr) {
			t.Fatalf("sgnr wrong for sender %s", sender)
		}
	}
}
