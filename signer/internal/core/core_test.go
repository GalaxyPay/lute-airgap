package core

import (
	"archive/tar"
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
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
