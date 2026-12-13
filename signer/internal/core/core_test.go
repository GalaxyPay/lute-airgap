package core

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
	"github.com/GalaxyPay/lute-airgap/signer/internal/testutil"
)

func tarOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(files[name])), Typeflag: tar.TypeReg})
		w.Write(files[name])
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// rawEntry writes a ustar header and data by hand, for entries the tar
// package will not write.
func rawEntry(buf *bytes.Buffer, name string, flag byte, data []byte) {
	h := make([]byte, 512)
	copy(h, name)
	copy(h[100:], "0000644\x00")
	copy(h[108:], "0000000\x00")
	copy(h[116:], "0000000\x00")
	copy(h[124:], fmt.Sprintf("%011o\x00", len(data)))
	copy(h[136:], "00000000000\x00")
	h[156] = flag
	copy(h[257:], "ustar\x0000")
	copy(h[148:], "        ")
	sum := 0
	for _, b := range h {
		sum += int(b)
	}
	copy(h[148:], fmt.Sprintf("%06o\x00 ", sum))
	buf.Write(h)
	buf.Write(data)
	buf.Write(make([]byte, (512-len(data)%512)%512))
}

func signedPackage(t *testing.T, sk release.SecretKey, kind, version, name string, payload []byte) []byte {
	t.Helper()
	sig, err := sk.Sign(payload, kind+" "+version)
	if err != nil {
		t.Fatal(err)
	}
	return tarOf(t, map[string][]byte{name: payload, name + ".minisig": sig})
}

const kindPhone = "lute-airgap-android"

func TestCheckUpdate(t *testing.T) {
	sk, err := release.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	keys := []release.PublicKey{sk.Public()}
	apk := []byte("an apk")
	good := signedPackage(t, sk, kindPhone, "1.2.0", "lute-airgap-android-1.2.0.apk", apk)

	u, err := CheckUpdate(keys, kindPhone, ".apk", "1.1.9", good)
	if err != nil {
		t.Fatal(err)
	}
	if u.Version != "1.2.0" || !bytes.Equal(u.Payload, apk) {
		t.Fatalf("got version %q payload %q", u.Version, u.Payload)
	}

	t.Run("not newer", func(t *testing.T) {
		_, err := CheckUpdate(keys, kindPhone, ".apk", "1.2.0", good)
		var old *NotNewerError
		if !errors.As(err, &old) || old.Version != "1.2.0" || old.Running != "1.2.0" {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("stick update offered to a phone", func(t *testing.T) {
		// Signed with a release key, but as the stick's system file: the
		// kind in the signature tells them apart even with the name changed.
		pkg := signedPackage(t, sk, release.KindUpdate, "1.2.0", "lute-airgap-android-1.2.0.apk", apk)
		if _, err := CheckUpdate(keys, kindPhone, ".apk", "1.1.9", pkg); err == nil {
			t.Fatal("accepted an update signed as another kind")
		}
	})
	t.Run("wrong payload type", func(t *testing.T) {
		if _, err := CheckUpdate(keys, release.KindUpdate, ".efi", "1.1.9", good); !errors.Is(err, ErrNotUpdate) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("unknown key", func(t *testing.T) {
		other, _ := release.GenerateKey()
		pkg := signedPackage(t, other, kindPhone, "1.2.0", "a.apk", apk)
		if _, err := CheckUpdate(keys, kindPhone, ".apk", "1.1.9", pkg); !errors.Is(err, release.ErrUnknownKey) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("changed after signing", func(t *testing.T) {
		sig, _ := sk.Sign(apk, kindPhone+" 1.2.0")
		pkg := tarOf(t, map[string][]byte{"a.apk": []byte("another apk"), "a.apk.minisig": sig})
		if _, err := CheckUpdate(keys, kindPhone, ".apk", "1.1.9", pkg); !errors.Is(err, release.ErrBadSignature) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("extra file", func(t *testing.T) {
		sig, _ := sk.Sign(apk, kindPhone+" 1.2.0")
		pkg := tarOf(t, map[string][]byte{"a.apk": apk, "a.apk.minisig": sig, "readme": nil})
		if _, err := CheckUpdate(keys, kindPhone, ".apk", "1.1.9", pkg); !errors.Is(err, ErrNotUpdate) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("sparse file", func(t *testing.T) {
		// A PAX sparse file, all hole, in a few KiB: read whole, its real
		// size (here 64 MiB, but it could be anything) would be in memory.
		var buf bytes.Buffer
		record := func(k, v string) string {
			s := " " + k + "=" + v + "\n"
			n := len(s) + 2
			if len(strconv.Itoa(n)+s) != n {
				n++
			}
			return strconv.Itoa(n) + s
		}
		pax := record("GNU.sparse.major", "1") + record("GNU.sparse.minor", "0") +
			record("GNU.sparse.name", "a.apk") + record("GNU.sparse.realsize", "67108864")
		rawEntry(&buf, "PaxHeaders/a.apk", 'x', []byte(pax))
		// The data is the sparse map, one block: one region, of 0 bytes.
		sparseMap := make([]byte, 512)
		copy(sparseMap, "1\n0\n0\n")
		rawEntry(&buf, "a.apk", '0', sparseMap)
		rawEntry(&buf, "a.apk.minisig", '0', []byte("a signature"))
		buf.Write(make([]byte, 1024))
		if _, _, err := UnpackUpdate(buf.Bytes(), ".apk"); !errors.Is(err, ErrNotUpdate) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("not a tar", func(t *testing.T) {
		if _, err := CheckUpdate(keys, kindPhone, ".apk", "1.1.9", []byte("hello")); !errors.Is(err, ErrNotUpdate) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestNeedsCare(t *testing.T) {
	danger := func(s string) review.Warning { return review.Warning{Text: s, Severity: review.Danger} }
	caution := func(s string) review.Warning { return review.Warning{Text: s, Severity: review.Caution} }
	quiet := review.File{Txns: []review.Txn{{}, {}}}
	if NeedsCare(quiet) || Flagged(quiet) != 0 {
		t.Fatal("a request without warnings needs care")
	}
	perTxn := review.File{Txns: []review.Txn{{}, {Warnings: []review.Warning{danger("a"), danger("b")}}}}
	if !NeedsCare(perTxn) || Flagged(perTxn) != 2 || Dangers(perTxn) != 2 {
		t.Fatalf("per-transaction warnings: flagged %d", Flagged(perTxn))
	}
	whole := review.File{Warnings: []review.Warning{danger("incomplete group")}, Txns: []review.Txn{{Warnings: []review.Warning{danger("rekey")}}}}
	if !NeedsCare(whole) || Flagged(whole) != 2 {
		t.Fatalf("request warnings: flagged %d", Flagged(whole))
	}
	// Cautions are counted, but signing needs nothing more for them.
	mild := review.File{Warnings: []review.Warning{caution("unknown network")}, Txns: []review.Txn{{Warnings: []review.Warning{caution("app call")}}}}
	if NeedsCare(mild) || Flagged(mild) != 2 || Dangers(mild) != 0 {
		t.Fatalf("cautions: needs care %v, flagged %d, dangers %d", NeedsCare(mild), Flagged(mild), Dangers(mild))
	}
}

// An xHD account signs; a record whose path was changed on disk refuses to,
// since the path then names another address.
func TestSignXHDAndRefuseAMovedPath(t *testing.T) {
	dir := t.TempDir()
	ks, err := keystore.Create(dir, "correct horse", keystore.KDF{Name: "argon2id", M: 1024, T: 1, P: 1})
	if err != nil {
		t.Fatal(err)
	}
	seed := bytes.Repeat([]byte{7}, keys.SeedBytes)
	meta, err := ks.Add(keys.XHD, seed, keys.Path{Account: 2, Index: 3}, "HD")
	if err != nil {
		t.Fatal(err)
	}
	raw := testutil.Unsigned("xhd-test", []testutil.Item{{Txn: testutil.Pay(meta.Addr, testutil.RandomAddress(), 1), Signer: meta.Addr}}, nil)
	req, err := format.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx := review.Context{Own: map[string]string{meta.Addr: meta.Name}}
	out, err := Sign(ks, req, review.Review(req, ctx))
	if err != nil {
		t.Fatal(err)
	}
	var stx types.SignedTxn
	if err := msgpack.Decode(out[0], &stx); err != nil {
		t.Fatal(err)
	}
	pk, _ := types.DecodeAddress(meta.Addr)
	if !ed25519.Verify(pk[:], crypto.TransactionBytesToSign(req.Items[0].Txn), stx.Sig[:]) {
		t.Fatal("signature does not verify")
	}

	// The vault cannot be changed without the master key; someone who has
	// it, or a bug, still cannot make a record sign for another account.
	if err := keystore.MovePathForTest(ks, meta.Addr, keys.Path{Account: 4, Index: 3}); err != nil {
		t.Fatal(err)
	}
	again, err := keystore.Open(dir, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Sign(again, req, review.Review(req, ctx)); err == nil || !strings.Contains(err.Error(), "does not match its address") {
		t.Fatalf("signed with a moved path: %v", err)
	}
}

func TestAccountsCarryPaths(t *testing.T) {
	ks, err := keystore.Create(t.TempDir(), "correct horse", keystore.KDF{Name: "argon2id", M: 1024, T: 1, P: 1})
	if err != nil {
		t.Fatal(err)
	}
	ks.Add(keys.Algo25, bytes.Repeat([]byte{1}, 32), keys.Path{}, "Classic")
	ks.Add(keys.XHD, bytes.Repeat([]byte{1}, 32), keys.Path{}, "HD 0")
	ks.Add(keys.XHD, bytes.Repeat([]byte{1}, 32), keys.Path{Account: 1, Index: 4}, "HD 1")
	got := string(format.BuildAccounts(Accounts(ks)))
	for _, want := range []string{`"type": "algo25"`, `"type": "xhd"`, `"account": 0,`, `"index": 0`, `"account": 1,`, `"index": 4`} {
		if !strings.Contains(got, want) {
			t.Fatalf("accounts file lacks %s:\n%s", want, got)
		}
	}
	if strings.Count(got, `"account"`) != 2 {
		t.Fatalf("a classic account has a path:\n%s", got)
	}
}

// A device with no accounts exports an empty list, not null: the wallet's
// package refuses a file whose accounts are not a list.
func TestNoAccountsIsAnEmptyList(t *testing.T) {
	ks, err := keystore.Create(t.TempDir(), "correct horse", keystore.KDF{Name: "argon2id", M: 1024, T: 1, P: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(format.BuildAccounts(Accounts(ks))); !strings.Contains(got, `"accounts": []`) && !strings.Contains(got, `"accounts":[]`) {
		t.Fatalf("accounts file of an empty device:\n%s", got)
	}
}
