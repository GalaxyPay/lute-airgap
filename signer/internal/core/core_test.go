package core

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"slices"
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

	file := filepath.Join(dir, keystore.File)
	b, _ := os.ReadFile(file)
	moved := bytes.Replace(b, []byte(`"account": 2`), []byte(`"account": 4`), 1)
	if bytes.Equal(moved, b) {
		t.Fatal("no path in the keystore file")
	}
	os.WriteFile(file, moved, 0o600)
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
