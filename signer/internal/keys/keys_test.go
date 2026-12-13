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
	mn, err := SeedToMnemonic(Algo25, vectorSeed())
	if err != nil || mn != vectorMnemonic {
		t.Fatalf("mnemonic\n got %q (%v)\nwant %q", mn, err, vectorMnemonic)
	}
	addr, pk, err := PublicInfo(Falcon25, vectorSeed(), Path{})
	if err != nil || addr != vectorFalcon {
		t.Fatalf("falcon address: got %s (%v), want %s", addr, err, vectorFalcon)
	}
	if len(pk) != 1793 {
		t.Fatalf("falcon public key is %d bytes", len(pk))
	}
	addr, pk, err = PublicInfo(Algo25, vectorSeed(), Path{})
	if err != nil || addr != vectorEd25519 || pk != nil {
		t.Fatalf("ed25519 address: got %s (%v), want %s", addr, err, vectorEd25519)
	}
}

func TestMnemonicRoundTrip(t *testing.T) {
	seed, err := MnemonicToSeed(Algo25, "  "+strings.ToUpper(vectorMnemonic)+" ")
	if err != nil || !bytes.Equal(seed, vectorSeed()) {
		t.Fatalf("round trip failed: %v", err)
	}
	words := strings.Fields(vectorMnemonic)
	words[0], words[1] = words[1], words[0]
	if _, err := MnemonicToSeed(Algo25, strings.Join(words, " ")); err == nil || !strings.Contains(err.Error(), "not a valid recovery phrase") {
		t.Fatalf("swapped words accepted: %v", err)
	}
	if _, err := MnemonicToSeed(Algo25, "abandon ability"); err == nil || !strings.Contains(err.Error(), "25 words") {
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
		mn, err := SeedToMnemonic(Falcon25, seed)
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
	for _, kt := range []Type{Falcon25, Algo25, XHD} {
		key, err := Derive(kt, vectorSeed(), Path{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := key.Sign(payment(t, key.Addr)); err != nil {
			t.Fatal(err)
		}
		var private []byte
		switch kt {
		case Falcon25:
			private = key.falcon.PrivateKey[:]
		case Algo25:
			private = key.ed
		case XHD:
			private = key.xhd[:]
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
	key, err := Derive(Falcon25, vectorSeed(), Path{})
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
	key, err := Derive(Algo25, vectorSeed(), Path{})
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

// The library's published phrase, restored as Lute restores it: the first
// account is the published public key (xhd_test.go), as an address.
func TestXHDParityWithLute(t *testing.T) {
	seed, err := MnemonicToSeed(XHD, "  "+strings.ToUpper(salonPhrase)+" ")
	if err != nil {
		t.Fatal(err)
	}
	mn, err := SeedToMnemonic(XHD, seed)
	if err != nil || mn != salonPhrase {
		t.Fatalf("round trip: %q (%v)", mn, err)
	}
	for _, c := range []struct {
		p   Path
		pub string
	}{
		{Path{0, 0}, "7bda7ac12627b2c259f1df6875d30c10b35f55b33ad2cc8ea2736eaa3ebcfab9"},
		{Path{0, 1}, "5bae8828f111064637ac5061bd63bc4fcfe4a833252305f25eeab9c64ecdf519"},
		{Path{2, 1}, "1f0f75fbbca12b22523973191061b2f96522740e139a3420c730717ac5b0dfc0"},
	} {
		var want types.Address
		copy(want[:], unhex(t, c.pub))
		addr, pk, err := PublicInfo(XHD, seed, c.p)
		if err != nil || addr != want.String() || pk != nil {
			t.Fatalf("%s: got %s (%v), want %s", c.p, addr, err, want)
		}
	}
	if (Path{2, 1}).String() != "m/44'/283'/2'/0/1" {
		t.Fatal(Path{2, 1}.String())
	}
}

func TestXHDMnemonicChecks(t *testing.T) {
	words := strings.Fields(salonPhrase)
	words[0], words[1] = words[1], words[0]
	if _, err := MnemonicToSeed(XHD, strings.Join(words, " ")); err == nil || !strings.Contains(err.Error(), "not a valid recovery phrase") {
		t.Fatalf("swapped words accepted: %v", err)
	}
	if _, err := MnemonicToSeed(XHD, vectorMnemonic); err == nil || !strings.Contains(err.Error(), "24 words") {
		t.Fatalf("25 words accepted as xHD: %v", err)
	}
	if _, err := MnemonicToSeed(Algo25, salonPhrase); err == nil || !strings.Contains(err.Error(), "25 words") {
		t.Fatalf("24 words accepted as algo25: %v", err)
	}
	if _, err := MnemonicToSeed("other", salonPhrase); err == nil {
		t.Fatal("unknown type accepted")
	}
	if XHD.Words() != 24 || Algo25.Words() != 25 || Falcon25.Words() != 25 {
		t.Fatal("word counts")
	}
}

func TestPathsAreXHDOnly(t *testing.T) {
	for _, kt := range []Type{Falcon25, Algo25} {
		if _, err := Derive(kt, vectorSeed(), Path{Index: 1}); err == nil {
			t.Fatalf("%s key derived with a path", kt)
		}
	}
	for _, p := range []Path{{Account: hardened}, {Index: hardened}} {
		if _, err := Derive(XHD, vectorSeed(), p); err == nil {
			t.Fatalf("path %v accepted", p)
		}
	}
	a, _, _ := PublicInfo(XHD, vectorSeed(), Path{0, 0})
	b, _, _ := PublicInfo(XHD, vectorSeed(), Path{1, 0})
	c, _, _ := PublicInfo(XHD, vectorSeed(), Path{0, 1})
	if a == b || a == c || b == c {
		t.Fatal("paths give the same address")
	}
}

func TestXHDSigning(t *testing.T) {
	key, err := Derive(XHD, vectorSeed(), Path{3, 7})
	if err != nil {
		t.Fatal(err)
	}
	if key.Path != (Path{3, 7}) {
		t.Fatalf("path %v", key.Path)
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
		if crypto.GetTxID(stx.Txn) != crypto.GetTxID(tx) {
			t.Fatal("signed a different transaction")
		}
		pk, _ := types.DecodeAddress(key.Addr)
		if !ed25519.Verify(pk[:], crypto.TransactionBytesToSign(tx), stx.Sig[:]) {
			t.Fatal("signature does not verify")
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

func TestCheckDataPrefixes(t *testing.T) {
	msg := func(prefix string) [64]byte {
		var m [64]byte
		for i := range m {
			m[i] = byte(0xA0 + i)
		}
		copy(m[:], prefix)
		return m
	}
	for _, p := range []string{"Program", "PQProgram", "MsigProgram", "ProgData", "Program\x0a\x80\x35"} {
		if err := CheckData(msg(p)); err != ErrDataPrefix {
			t.Errorf("%q: got %v, want ErrDataPrefix", p, err)
		}
	}
	// "TX" cannot be a transaction in 64 bytes, and "MX" is not checked on
	// chain: neither is refused. Nor is a near miss.
	for _, p := range []string{"", "TX", "MX", "Progra", "program", "PQProgra"} {
		if err := CheckData(msg(p)); err != nil {
			t.Errorf("%q: refused: %v", p, err)
		}
	}
}

func TestSignDataRefusesLogicSigPrefix(t *testing.T) {
	var m [64]byte
	copy(m[:], "Program")
	for _, kt := range []Type{Algo25, XHD, Falcon25} {
		key, err := Derive(kt, vectorSeed(), Path{})
		if err != nil {
			t.Fatal(err)
		}
		if sig, err := key.SignData(m); err != ErrDataPrefix || sig != nil {
			t.Errorf("%s: got %x, %v; want ErrDataPrefix", kt, sig, err)
		}
		m2 := m
		m2[0] = 'Q'
		if _, err := key.SignData(m2); err != nil {
			t.Errorf("%s: an ordinary message: %v", kt, err)
		}
		key.Dispose()
	}
}
