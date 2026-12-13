package mobile

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/GalaxyPay/lute-airgap/signer/internal/arc60"
	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/testutil"
)

const pass = "correct horse battery"

var fastKDF = keystore.KDF{Name: "argon2id", M: 1024, T: 1, P: 1, HW: keystore.HWAndroid}

// fakeHW stands in for the app's Android Keystore key.
type fakeHW struct {
	key   []byte
	level string
	macs  int
	err   error
}

func newFakeHW() *fakeHW { return &fakeHW{level: "tee"} }

func (h *fakeHW) Create() error {
	h.key = make([]byte, 32)
	_, err := rand.Read(h.key)
	return err
}

func (h *fakeHW) Mac(data []byte) ([]byte, error) {
	h.macs++
	if h.err != nil {
		return nil, h.err
	}
	m := hmac.New(sha256.New, h.key)
	m.Write(data)
	return m.Sum(nil), nil
}

func (h *fakeHW) Level() string {
	if h.key == nil {
		return ""
	}
	return h.level
}

// newSigner is NewSigner with a fast KDF and a fake hardware key.
func newSigner(dir string, hw *fakeHW) *Signer {
	s := NewSigner(dir, 0)
	s.kdf = fastKDF
	s.SetHardwareKey(hw)
	return s
}

func facts(f FactsJSON) string {
	// As the app sends them: lists are never null.
	if f.AccessibilityServices == nil {
		f.AccessibilityServices = []ServiceJSON{}
	}
	if f.Restrictions == nil {
		f.Restrictions = []string{}
	}
	b, _ := json.Marshal(f)
	return string(b)
}

var offline = facts(FactsJSON{AirplaneMode: true})

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestSigner(t *testing.T) (*Signer, *clock) {
	t.Helper()
	c := &clock{time.Unix(1_700_000_000, 0)}
	s := newSigner(t.TempDir(), newFakeHW())
	s.now = c.now
	if err := s.Setup(pass, offline); err != nil {
		t.Fatal(err)
	}
	return s, c
}

// decode unmarshals a JSON result: decode[T](t)(s.Call(...)).
func decode[T any](t *testing.T) func(string, error) T {
	return func(s string, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var v T
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func restore(t *testing.T, s *Signer, kt keys.Type) AccountJSON {
	t.Helper()
	seed := make([]byte, keys.SeedBytes)
	rand.Read(seed)
	mn, _ := keys.SeedToMnemonic(kt, seed)
	return decode[AccountJSON](t)(s.Restore(string(kt), mn, 0, "", offline))
}

func TestPolicy(t *testing.T) {
	cases := []struct {
		name   string
		facts  string
		ok     bool
		locked bool
	}{
		{"offline", offline, true, false},
		{"airplane off", facts(FactsJSON{}), false, false},
		{"socket", facts(FactsJSON{AirplaneMode: true, SocketOpened: true}), false, false},
		{"connected to Wi-Fi in airplane mode", facts(FactsJSON{AirplaneMode: true, WifiOn: true, NetworkConnected: true}), false, false},
		{"accessibility", facts(FactsJSON{AirplaneMode: true, AccessibilityServices: []ServiceJSON{{Name: "com.evil/.Tapper"}}}), false, false},
		{"accessibility, part of the phone", facts(FactsJSON{AirplaneMode: true, AccessibilityServices: []ServiceJSON{{Name: "com.google.android.marvin.talkback/.TalkBackService", System: true}}}), true, false},
		{"accessibility, old shape", `{"socketOpened":false,"networkConnected":false,"airplaneMode":true,"debuggingEnabled":false,"accessibilityServices":["com.evil/.Tapper"]}`, false, false},
		{"radios only warn", facts(FactsJSON{AirplaneMode: true, WifiOn: true, BluetoothOn: true, NFCOn: true}), true, false},
		{"debugging", facts(FactsJSON{AirplaneMode: true, DebuggingEnabled: true}), dev, false},
		{"locked down", facts(FactsJSON{AirplaneMode: true, DeviceOwner: true, LockTask: true, Restrictions: requiredRestrictions()}), true, true},
		{"owner, restriction missing", facts(FactsJSON{AirplaneMode: true, DeviceOwner: true, LockTask: true, Restrictions: requiredRestrictions()[1:]}), true, false},
		{"bluetooth setting on, radio held off", facts(FactsJSON{AirplaneMode: true, BluetoothOn: true, DeviceOwner: true, LockTask: true, Restrictions: requiredRestrictions()}), true, true},
		{"owner, not pinned", facts(FactsJSON{AirplaneMode: true, DeviceOwner: true, Restrictions: requiredRestrictions()}), true, false},
		{"unreadable", "{", false, false},
		{"empty", "", false, false},
	}
	for _, c := range cases {
		p := decode[PolicyJSON](t)(Policy(c.facts), nil)
		if p.OK != c.ok || p.LockedDown != c.locked {
			t.Errorf("%s: ok %v locked %v, findings %+v", c.name, p.OK, p.LockedDown, p.Findings)
		}
		if err := requireAirgap(c.facts); (err == nil) != c.ok {
			t.Errorf("%s: requireAirgap = %v", c.name, err)
		}
	}
}

func TestUnlock(t *testing.T) {
	s, _ := newTestSigner(t)
	s.Lock()
	if s.Unlocked() {
		t.Fatal("unlocked after Lock")
	}
	if err := s.Unlock("wrong passphrase!", offline); !errors.Is(err, keystore.ErrWrongPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	var ae *AirgapError
	if err := s.Unlock(pass, facts(FactsJSON{})); !errors.As(err, &ae) {
		t.Fatalf("airplane mode off: %v", err)
	}
	if err := s.Unlock(pass, offline); err != nil || !s.Unlocked() {
		t.Fatalf("unlock: %v", err)
	}
}

func TestAutoLock(t *testing.T) {
	s, c := newTestSigner(t)
	c.t = c.t.Add(4 * time.Minute)
	if err := s.Touch(); err != nil {
		t.Fatal("locked before the auto-lock time")
	}
	// Touch moved the deadline on.
	c.t = c.t.Add(4 * time.Minute)
	if _, err := s.Accounts(); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(5*time.Minute + time.Second)
	if _, err := s.Accounts(); !IsLocked(err) {
		t.Fatalf("after the auto-lock time: %v", err)
	}
	if s.ks != nil {
		t.Fatal("the keystore is still open")
	}

	// Asking whether keys are open is not activity: polling must not keep
	// them open.
	s.Unlock(pass, offline)
	for range 6 {
		c.t = c.t.Add(time.Minute)
		s.Unlocked()
	}
	if s.Unlocked() || s.ks != nil {
		t.Fatal("polling Unlocked kept the keys open")
	}

	// Auto-lock cannot be turned off, nor set past ten minutes.
	for _, seconds := range []int64{0, 30, 601, 86400} {
		if err := s.SetAutoLock(seconds); err == nil {
			t.Fatalf("accepted an auto-lock of %d seconds", seconds)
		}
	}
}

func TestNewKey(t *testing.T) {
	s, c := newTestSigner(t)
	for i := range 40 {
		s.AddTiming(int64(i) * 1e6)
	}
	k := decode[NewKeyJSON](t)(s.NewKey("algo25", offline))
	if len(k.Words) != PhraseWords("algo25") || len(k.Quiz) != 3 {
		t.Fatalf("%d words, quiz %v", len(k.Words), k.Quiz)
	}
	// Writing the words down may take longer than the auto-lock.
	c.t = c.t.Add(10 * time.Minute)
	answer := func(wrong int) string {
		var a []string
		for i, q := range k.Quiz {
			w := k.Words[q-1]
			if i == wrong {
				w = "abandon"
				if k.Words[q-1] == w {
					w = "ability"
				}
			}
			a = append(a, strings.ToUpper(w))
		}
		return strings.Join(a, " ")
	}
	if err := s.CheckQuiz(answer(1)); err == nil {
		t.Fatal("the quiz passed with a wrong word")
	}
	if err := s.CheckQuiz(answer(-1)); err != nil {
		t.Fatalf("the quiz failed with the right words: %v", err)
	}
	if _, err := s.SaveNewKey(answer(1), "Savings"); err == nil {
		t.Fatal("saved with a wrong word")
	}
	acc := decode[AccountJSON](t)(s.SaveNewKey(answer(-1), "Savings"))
	if acc.Addr != k.Addr || acc.Name != "Savings" || acc.Type != "algo25" {
		t.Fatalf("saved %+v", acc)
	}
	if _, err := s.SaveNewKey(answer(-1), "again"); err == nil {
		t.Fatal("saved the same key twice")
	}
	if _, err := s.NewKey("rsa", offline); err == nil {
		t.Fatal("made a key of an unknown type")
	}

	// Locking throws an unsaved key away.
	s.NewKey("algo25", offline)
	s.Lock()
	s.Unlock(pass, offline)
	if _, err := s.SaveNewKey("a b c", ""); err == nil {
		t.Fatal("an unsaved key survived a lock")
	}
}

func TestRestore(t *testing.T) {
	s, _ := newTestSigner(t)
	seed := make([]byte, keys.SeedBytes)
	rand.Read(seed)
	mn, _ := keys.SeedToMnemonic(keys.Algo25, seed)
	preview := decode[AccountJSON](t)(s.RestorePreview("algo25", "  "+strings.ToUpper(mn)+" "))
	got := decode[AccountJSON](t)(s.Restore("algo25", mn, 0, "", offline))
	if got.Addr != preview.Addr || got.Name != "Account 1" {
		t.Fatalf("restored %+v, previewed %+v", got, preview)
	}
	var exists *ExistsError
	if _, err := s.Restore("algo25", mn, 0, "", offline); !errors.As(err, &exists) {
		t.Fatalf("restoring twice: %v", err)
	}
	words := strings.Fields(mn)
	words[3], words[4] = words[4], words[3]
	if _, err := s.RestorePreview("algo25", strings.Join(words, " ")); err == nil && words[3] != words[4] {
		t.Fatal("accepted words out of order")
	}
	if err := s.Delete(got.Addr, "wrong passphrase!"); err == nil {
		t.Fatal("deleted without the passphrase")
	}
	if err := s.Delete(got.Addr, pass); err != nil {
		t.Fatal(err)
	}
	if list := decode[[]AccountJSON](t)(s.Accounts()); len(list) != 0 {
		t.Fatalf("%d accounts left", len(list))
	}
}

func TestReviewAndSign(t *testing.T) {
	s, _ := newTestSigner(t)
	ed := restore(t, s, keys.Algo25)
	fa := restore(t, s, keys.Falcon25)
	other := testutil.RandomAddress()
	txns := testutil.Group(
		testutil.Pay(ed.Addr, other, 1_000_000),
		testutil.Pay(fa.Addr, other, 2_000_000),
		testutil.Pay(other, ed.Addr, 5),
	)
	req := testutil.Unsigned("k3m9x2pq7h", []testutil.Item{
		{Txn: txns[0], Signer: ed.Addr}, {Txn: txns[1], Signer: fa.Addr}, {Txn: txns[2]},
	}, nil)

	rv := decode[ReviewJSON](t)(s.Review(req))
	if rv.ToSign != 2 || rv.Total != 3 || !rv.CanSign || rv.Request != "k3m9x2pq7h" {
		t.Fatalf("review %+v", rv)
	}
	if rv.Txns[0].Status != "sign" || rv.Txns[2].Status != "context" || rv.Txns[0].Group == nil {
		t.Fatalf("transactions %+v", rv.Txns)
	}

	// Signing re-checks the airgap, and failing it locks.
	var ae *AirgapError
	if _, err := s.Sign(rv.ID, rv.Dangers, facts(FactsJSON{})); !errors.As(err, &ae) {
		t.Fatalf("signed with airplane mode off: %v", err)
	}
	if s.Unlocked() {
		t.Fatal("still unlocked after the airgap failed")
	}
	s.Unlock(pass, offline)
	if _, err := s.Sign(rv.ID, rv.Dangers, offline); !IsNoReview(err) {
		t.Fatalf("a review survived a lock: %v", err)
	}

	rv = decode[ReviewJSON](t)(s.Review(req))
	signed, err := s.Sign(rv.ID, rv.Dangers, offline)
	if err != nil {
		t.Fatal(err)
	}
	got, err := format.ParseRequest(signed)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "k3m9x2pq7h" || len(got.Items) != 3 {
		t.Fatalf("signed file %+v", got)
	}
	var file struct {
		Txns []struct {
			Stxn string `json:"stxn"`
		} `json:"txns"`
	}
	json.Unmarshal(signed, &file)
	if file.Txns[0].Stxn == "" || file.Txns[1].Stxn == "" || file.Txns[2].Stxn != "" {
		t.Fatal("signatures are not where they belong")
	}
	if _, err := s.Sign(rv.ID, rv.Dangers, offline); !IsNoReview(err) {
		t.Fatalf("signed the same review twice: %v", err)
	}
	if _, err := s.Sign("made-up", 0, offline); !IsNoReview(err) {
		t.Fatalf("signed an unknown review: %v", err)
	}
}

func TestReviewAndSignSignIn(t *testing.T) {
	s, _ := newTestSigner(t)
	ed := restore(t, s, keys.Algo25)
	req := testutil.SignIn("signin0001", ed.Addr, ed.Addr, "example.com", "ed25519")

	rv := decode[ReviewJSON](t)(s.Review(req))
	if rv.Kind != "data" || rv.Data == nil || !rv.CanSign || rv.ToSign != 1 || rv.NeedsCare || len(rv.Txns) != 0 {
		t.Fatalf("review %+v", rv)
	}
	if rv.Data.Headline != "Sign in to example.com" || rv.Data.Status != "sign" || len(rv.Warnings) != 2 ||
		!strings.Contains(rv.Data.Raw, `"domain": "example.com"`) {
		t.Fatalf("data %+v, warnings %+v", rv.Data, rv.Warnings)
	}
	signed, err := s.Sign(rv.ID, rv.Dangers, offline)
	if err != nil {
		t.Fatal(err)
	}
	got, err := format.ParseData(signed)
	if err != nil {
		t.Fatal(err)
	}
	m, err := arc60.Check(got)
	if err != nil {
		t.Fatal(err)
	}
	msg := m.ToSign()
	pk, _ := types.DecodeAddress(ed.Addr)
	if !ed25519.Verify(pk[:], msg[:], got.Signature) {
		t.Fatal("the signature does not verify")
	}
	if _, err := s.Sign(rv.ID, rv.Dangers, offline); !IsNoReview(err) {
		t.Fatalf("signed the same review twice: %v", err)
	}

	// Transactions keep their kind; a sign-in for a key not here signs nothing.
	other := testutil.RandomAddress()
	rv = decode[ReviewJSON](t)(s.Review(testutil.SignIn("signin0002", other, other, "example.com", "ed25519")))
	if rv.CanSign || rv.Data.Status != "noKey" {
		t.Fatalf("review %+v", rv)
	}
	if _, err := s.Sign(rv.ID, rv.Dangers, offline); err == nil {
		t.Fatal("signed without the key")
	}
	// One that does not suit the key is refused before review.
	if _, err := s.Review(testutil.SignIn("signin0003", ed.Addr, ed.Addr, "example.com", "falcon-1024-det")); err == nil {
		t.Fatal("reviewed a Falcon sign-in for an ed25519 key")
	}
}

func TestWarningsNeedCare(t *testing.T) {
	s, _ := newTestSigner(t)
	ed := restore(t, s, keys.Algo25)
	tx := testutil.Pay(ed.Addr, testutil.RandomAddress(), 1)
	tx.RekeyTo = testutil.Addr(testutil.RandomAddress())
	rv := decode[ReviewJSON](t)(s.Review(testutil.Unsigned("rekey1", []testutil.Item{{Txn: tx, Signer: ed.Addr}}, nil)))
	if !rv.NeedsCare || rv.Flagged == 0 || rv.Dangers == 0 || len(rv.Txns[0].Warnings) == 0 || !rv.Txns[0].Warnings[0].Danger {
		t.Fatalf("a rekey raised no danger warning: %+v", rv)
	}
	if !strings.Contains(rv.Txns[0].Raw, `"rekey": "`) {
		t.Fatalf("no raw transaction: %q", rv.Txns[0].Raw)
	}

	// A smart contract call is a caution: shown, but signing needs no
	// acknowledgement.
	call := testutil.Pay(ed.Addr, ed.Addr, 0)
	call.Type = types.ApplicationCallTx
	call.PaymentTxnFields = types.PaymentTxnFields{}
	call.ApplicationID = 7
	rv = decode[ReviewJSON](t)(s.Review(testutil.Unsigned("call1", []testutil.Item{{Txn: call, Signer: ed.Addr}}, nil)))
	if rv.NeedsCare || rv.Dangers != 0 || rv.Flagged != 1 || rv.Txns[0].Warnings[0].Danger {
		t.Fatalf("an app call needs care: %+v", rv)
	}
}

func TestNothingToSign(t *testing.T) {
	s, _ := newTestSigner(t)
	restore(t, s, keys.Algo25)
	someone := testutil.RandomAddress()
	rv := decode[ReviewJSON](t)(s.Review(testutil.Unsigned("nokey1", []testutil.Item{
		{Txn: testutil.Pay(someone, someone, 1), Signer: someone},
	}, nil)))
	if rv.CanSign || rv.Txns[0].Status != "noKey" {
		t.Fatalf("review %+v", rv)
	}
	if _, err := s.Sign(rv.ID, rv.Dangers, offline); err == nil {
		t.Fatal("signed a request with nothing to sign")
	}
}

func TestExportByQR(t *testing.T) {
	s, _ := newTestSigner(t)
	restore(t, s, keys.Falcon25)
	restore(t, s, keys.Algo25)
	accounts, err := s.ExportAccounts()
	if err != nil {
		t.Fatal(err)
	}
	enc, err := NewQREncoder(accounts, 0)
	if err != nil {
		t.Fatal(err)
	}
	dec := NewQRDecoder()
	if err := dec.Add("not ours"); !IsNotOurs(err) {
		t.Fatalf("foreign code: %v", err)
	}
	for i := 0; !dec.Done(); i++ {
		if i > 10*enc.Blocks() {
			t.Fatal("never finished")
		}
		dec.Add(enc.Next())
	}
	if !bytes.Equal(dec.Payload(), accounts) || dec.Known() != dec.Blocks() {
		t.Fatal("payload differs")
	}
}

func TestWords(t *testing.T) {
	var got []string
	json.Unmarshal([]byte(Suggest("ab", 3)), &got)
	if len(got) != 3 || got[0] != "abandon" {
		t.Fatalf("suggest: %v", got)
	}
	if Suggest("", 5) != "[]" || Suggest("zzz", 5) != "[]" {
		t.Fatal("suggested for nothing")
	}
	for in, want := range map[string]string{"aband": "abandon", "Zoo ": "zoo", "ab": "", "qqq": "", "": ""} {
		if got := Complete(in); got != want {
			t.Errorf("Complete(%q) = %q, want %q", in, got, want)
		}
	}
}

func updateTar(t *testing.T, sk release.SecretKey, kind, version, name string, apk []byte) []byte {
	t.Helper()
	sig, err := sk.Sign(apk, kind+" "+version)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{{name, apk}, {name + ".minisig", sig}} {
		w.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.data)), Typeflag: tar.TypeReg})
		w.Write(f.data)
	}
	w.Close()
	return buf.Bytes()
}

func TestCheckUpdate(t *testing.T) {
	old := version
	version = "1.0.0"
	t.Cleanup(func() { version = old })
	sk, _ := release.GenerateKey()
	keys := []release.PublicKey{sk.Public()}
	apk := []byte("PK an apk")

	u, err := checkUpdate(keys, updateTar(t, sk, release.KindAndroid, "1.1.0", "lute-airgap-android-1.1.0.apk", apk))
	if err != nil || u.Version != "1.1.0" || !bytes.Equal(u.Apk, apk) || u.KeyID != sk.Public().IDString() {
		t.Fatalf("good update: %+v, %v", u, err)
	}
	if _, err := checkUpdate(keys, updateTar(t, sk, release.KindAndroid, "1.0.0", "a.apk", apk)); err == nil {
		t.Fatal("accepted the version already running")
	}
	if _, err := checkUpdate(keys, updateTar(t, sk, release.KindUpdate, "1.1.0", "a.apk", apk)); err == nil {
		t.Fatal("accepted a stick update as an app update")
	}
	other, _ := release.GenerateKey()
	if _, err := checkUpdate(keys, updateTar(t, other, release.KindAndroid, "1.1.0", "a.apk", apk)); !IsTampered(err) {
		t.Fatalf("unknown key: %v", err)
	}
	if _, err := checkUpdate(nil, updateTar(t, sk, release.KindAndroid, "1.1.0", "a.apk", apk)); err == nil {
		t.Fatal("accepted an update with no release keys built in")
	}
	if _, err := checkUpdate(keys, make([]byte, MaxUpdateBytes+1)); err == nil {
		t.Fatal("accepted an oversized file")
	}
}

// elsewhere stands in for the app's KDF process: it gets the passphrase and
// the KDF as JSON, and calls DeriveKey as that process does.
type elsewhere struct {
	calls  int
	err    error
	during func()
}

func (e *elsewhere) DeriveKey(passphrase, kdf string) ([]byte, error) {
	e.calls++
	if e.during != nil {
		e.during()
	}
	if e.err != nil {
		return nil, e.err
	}
	return DeriveKey(passphrase, kdf)
}

func TestKeyDeriverIsUsedForEveryPassphrase(t *testing.T) {
	c := &clock{time.Unix(1_700_000_000, 0)}
	dir := t.TempDir()
	hw := newFakeHW()
	s := newSigner(dir, hw)
	s.now = c.now
	d := &elsewhere{}
	s.SetKeyDeriver(d)
	if err := s.Setup(pass, offline); err != nil {
		t.Fatal(err)
	}
	s.Lock()
	if err := s.Unlock(pass, offline); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassphrase(pass, "another walnut harbor"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("NOSUCHADDRESS", "wrong passphrase"); !errors.Is(err, keystore.ErrWrongPassphrase) {
		t.Fatalf("Delete: %v", err)
	}
	// Setup, Unlock, ChangePassphrase twice (check, then rewrap), Delete.
	if d.calls != 5 {
		t.Fatalf("%d derivations elsewhere, want 5", d.calls)
	}

	// A keystore made elsewhere opens in process, and the reverse.
	in := newSigner(dir, hw)
	if err := in.Unlock("another walnut harbor", offline); err != nil {
		t.Fatal(err)
	}

	// The other process's failure is what the user sees.
	s.Lock()
	d.err = errors.New("Not enough memory to unlock. Close other apps and try again.")
	if err := s.Unlock("another walnut harbor", offline); err != d.err {
		t.Fatalf("Unlock: %v", err)
	}
	if s.Unlocked() {
		t.Fatal("unlocked after a failed derivation")
	}
}

func TestDeriveKeyRefusesBadKDF(t *testing.T) {
	for _, kdf := range []string{"", "{", `{"name":"scrypt","m":1024,"t":1,"p":1,"salt":"AAAAAAAAAAAAAAAAAAAAAA=="}`, `{"name":"argon2id","m":1024,"t":1,"p":1}`} {
		if _, err := DeriveKey(pass, kdf); err == nil {
			t.Errorf("DeriveKey accepted %q", kdf)
		}
	}
}

// The app's KeyDeriver needs the main thread, and the main thread may be
// waiting to lock the Signer (the app was left). So no passphrase check may
// hold the Signer's lock while it derives: here the derivation locks the
// Signer itself, which would deadlock if it did.
func TestNoLockHeldWhileDeriving(t *testing.T) {
	s, _ := newTestSigner(t)
	d := &elsewhere{}
	s.SetKeyDeriver(d)
	d.during = func() { s.Lock() }
	if err := s.ChangePassphrase(pass, "another walnut harbor"); !IsLocked(err) {
		t.Fatalf("ChangePassphrase: %v", err)
	}
	d.during = nil
	if err := s.Unlock(pass, offline); err != nil {
		t.Fatalf("the passphrase changed after all: %v", err)
	}
	d.during = func() { s.Lock() }
	if err := s.Delete("NOSUCHADDRESS", pass); !IsLocked(err) {
		t.Fatalf("Delete: %v", err)
	}
	// Locked and opened again while deriving: still refused, since the
	// check was against the keystore as it was.
	d.during = nil
	if err := s.Unlock(pass, offline); err != nil {
		t.Fatal(err)
	}
	d.during = func() {
		d.during = nil
		s.Lock()
		_ = s.Unlock(pass, offline)
	}
	if err := s.Delete("NOSUCHADDRESS", pass); !IsLocked(err) {
		t.Fatalf("Delete after a relock: %v", err)
	}
}

// The screen goes off, or the app is left, while the passphrase is being
// checked: the lock wins, and the keys do not open behind it.
func TestLockDuringUnlockWins(t *testing.T) {
	s, _ := newTestSigner(t)
	s.Lock()
	d := &elsewhere{}
	s.SetKeyDeriver(d)
	d.during = func() { s.Lock() }
	if err := s.Unlock(pass, offline); !IsLocked(err) {
		t.Fatalf("Unlock: %v", err)
	}
	if s.Unlocked() {
		t.Fatal("the keys opened after a lock")
	}
	// The next try, with no lock in the way, opens them.
	d.during = nil
	if err := s.Unlock(pass, offline); err != nil {
		t.Fatal(err)
	}

	// The same for Setup: the keystore is made, but left locked.
	s = newSigner(t.TempDir(), newFakeHW())
	s.SetKeyDeriver(&elsewhere{during: func() { s.Lock() }})
	if err := s.Setup(pass, offline); !IsLocked(err) {
		t.Fatalf("Setup: %v", err)
	}
	if s.Unlocked() || !s.HasKeystore() {
		t.Fatalf("after Setup: unlocked %v, keystore %v", s.Unlocked(), s.HasKeystore())
	}
}

// Facts with a blocking one left out do not pass: missing is not "no".
func TestMissingFactsBlock(t *testing.T) {
	var all map[string]any
	if err := json.Unmarshal([]byte(offline), &all); err != nil {
		t.Fatal(err)
	}
	if err := requireAirgap(offline); err != nil {
		t.Fatalf("all facts: %v", err)
	}
	for _, k := range blockingFacts {
		some := map[string]any{}
		for kk, v := range all {
			if kk != k {
				some[kk] = v
			}
		}
		raw, _ := json.Marshal(some)
		if requireAirgap(string(raw)) == nil {
			t.Errorf("passed without %s", k)
		}
	}
	// Nor is null "no": it would decode as false, or as no services.
	for k := range all {
		some := map[string]any{}
		for kk, v := range all {
			some[kk] = v
		}
		some[k] = nil
		raw, _ := json.Marshal(some)
		if requireAirgap(string(raw)) == nil {
			t.Errorf("passed with %s null", k)
		}
	}
	if !slices.Contains(blockingFacts, "debuggingEnabled") {
		t.Error("debugging blocks, so its fact must be required")
	}
}

func TestCheckPassphrase(t *testing.T) {
	s, _ := newTestSigner(t)
	if err := s.CheckPassphrase(pass); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckPassphrase("wrong passphrase"); !errors.Is(err, keystore.ErrWrongPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	// Locked, and failing the airgap policy: a locked-down phone must
	// still be releasable.
	s.Lock()
	if err := s.CheckPassphrase(pass); err != nil {
		t.Fatalf("locked: %v", err)
	}
	if s.Unlocked() {
		t.Fatal("CheckPassphrase left the keys open")
	}
}

// With no_bluetooth in force the radio is off even if the setting still
// reads on (seen on a phone), so there is nothing to warn about.
func TestBluetoothHeldOffIsNotWarnedAbout(t *testing.T) {
	warns := func(f FactsJSON) bool {
		p := decode[PolicyJSON](t)(Policy(facts(f)), nil)
		for _, x := range p.Findings {
			if strings.Contains(x.Text, "Bluetooth") {
				return true
			}
		}
		return false
	}
	if !warns(FactsJSON{AirplaneMode: true, BluetoothOn: true}) {
		t.Error("Bluetooth on, not held off: no warning")
	}
	if warns(FactsJSON{AirplaneMode: true, BluetoothOn: true, Restrictions: []string{"no_bluetooth"}}) {
		t.Error("Bluetooth held off: warned anyway")
	}
}

func TestRecoveryPhrase(t *testing.T) {
	s, _ := newTestSigner(t)
	seed := make([]byte, keys.SeedBytes)
	rand.Read(seed)
	mn, _ := keys.SeedToMnemonic(keys.Algo25, seed)
	a := decode[AccountJSON](t)(s.Restore("falcon25", mn, 0, "", offline))
	if _, err := s.RecoveryPhrase(a.Addr, "wrong passphrase", offline); !errors.Is(err, keystore.ErrWrongPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	words := decode[[]string](t)(s.RecoveryPhrase(a.Addr, pass, offline))
	if strings.Join(words, " ") != mn {
		t.Fatalf("got %v, want %s", words, mn)
	}
	if _, err := s.RecoveryPhrase("NOSUCHADDRESS", pass, offline); err == nil {
		t.Fatal("a phrase for an unknown account")
	}
	s.Lock()
	if _, err := s.RecoveryPhrase(a.Addr, pass, offline); !IsLocked(err) {
		t.Fatalf("locked: %v", err)
	}
}

// The calls that show or take recovery words check the airgap themselves,
// and lock the keys when it fails.
func TestWordsNeedTheAirgap(t *testing.T) {
	online := facts(FactsJSON{AirplaneMode: true, NetworkConnected: true})
	var ae *AirgapError
	for name, call := range map[string]func(s *Signer, addr string) error{
		"RecoveryPhrase": func(s *Signer, addr string) error { _, err := s.RecoveryPhrase(addr, pass, online); return err },
		"NewKey":         func(s *Signer, _ string) error { _, err := s.NewKey("algo25", online); return err },
		"Restore": func(s *Signer, _ string) error {
			mn, _ := keys.SeedToMnemonic(keys.Algo25, make([]byte, keys.SeedBytes))
			_, err := s.Restore("algo25", mn, 0, "", online)
			return err
		},
	} {
		s, _ := newTestSigner(t)
		a := restore(t, s, keys.Falcon25)
		if err := call(s, a.Addr); !errors.As(err, &ae) {
			t.Errorf("%s on a connected phone: %v", name, err)
		}
		if s.Unlocked() {
			t.Errorf("%s left the keys open", name)
		}
	}
}

func TestXHDAccounts(t *testing.T) {
	s, _ := newTestSigner(t)
	if PhraseWords("xhd") != 24 || PhraseWords("falcon25") != 25 || PhraseWords("other") != 0 {
		t.Fatal("PhraseWords")
	}
	k := decode[NewKeyJSON](t)(s.NewKey("xhd", offline))
	if len(k.Words) != 24 || len(k.Quiz) != 3 || k.Quiz[2] > 24 {
		t.Fatalf("new xhd key: %d words, quiz %v", len(k.Words), k.Quiz)
	}
	s.DiscardNewKey()

	// The library's published phrase; its account 1 index 0 is published too.
	const phrase = "salon zoo engage submit smile frost later decide wing sight chaos renew lizard rely canal coral scene hobby scare step bus leaf tobacco slice"
	first := decode[AccountJSON](t)(s.Restore("xhd", phrase, 0, "HD", offline))
	if first.Path != "m/44'/283'/0'/0/0" || first.Type != "xhd" {
		t.Fatalf("restored %+v", first)
	}
	if n, err := s.NextAccount(first.Addr); err != nil || n != 1 {
		t.Fatalf("next account %d (%v)", n, err)
	}
	pub, _ := hex.DecodeString("358d8c4382992849a764438e02b1c45c2ca4e86bbcfe10fd5b963f3610012bc9")
	var want types.Address
	copy(want[:], pub)
	p := decode[AccountJSON](t)(s.DeriveAddress(first.Addr, 1))
	if p.Addr != want.String() || p.Path != "m/44'/283'/1'/0/0" || p.Name != "" {
		t.Fatalf("preview %+v, want %s", p, want)
	}
	got := decode[AccountJSON](t)(s.AddDerived(first.Addr, 1, ""))
	if got.Addr != want.String() || got.Name != "Account 2" {
		t.Fatalf("added %+v", got)
	}
	var exists *ExistsError
	if a := decode[AccountJSON](t)(s.DeriveAddress(first.Addr, 1)); a.Addr != want.String() || a.Name != "Account 2" {
		t.Fatalf("address of a held account %+v", a)
	}
	if a := decode[AccountJSON](t)(s.DeriveAddress(first.Addr, 2)); a.Path != "m/44'/283'/2'/0/0" || a.Name != "" {
		t.Fatalf("address of a new account %+v", a)
	}
	if _, err := s.AddDerived(got.Addr, 1, ""); !errors.As(err, &exists) {
		t.Fatalf("adding a held account: %v", err)
	}
	if n, _ := s.NextAccount(got.Addr); n != 2 {
		t.Fatalf("next account after 1: %d", n)
	}
	if note, err := s.RemoveNote(first.Addr); err != nil || !strings.Contains(note, "stays on this phone") || !strings.Contains(note, `"`+got.Name+`"`) {
		t.Fatalf("remove note: %q, %v", note, err)
	}
	for _, bad := range []int{-1, 1 << 31} {
		if _, err := s.DeriveAddress(first.Addr, bad); err == nil {
			t.Fatalf("account %d accepted", bad)
		}
	}
	classic := restore(t, s, keys.Algo25)
	if _, err := s.DeriveAddress(classic.Addr, 1); err == nil {
		t.Fatal("derived from a classic account")
	}
	if _, err := s.NextAccount(classic.Addr); err == nil {
		t.Fatal("next account of a classic account")
	}
	if note, err := s.RemoveNote(classic.Addr); err != nil || note != "" {
		t.Fatalf("remove note of a classic account: %q, %v", note, err)
	}

	words := decode[[]string](t)(s.RecoveryPhrase(got.Addr, pass, offline))
	if strings.Join(words, " ") != phrase {
		t.Fatalf("recovery phrase of the derived account: %v", words)
	}
	list := decode[[]AccountJSON](t)(s.Accounts())
	if len(list) != 3 || list[1].Path != "m/44'/283'/1'/0/0" || list[2].Path != "" {
		t.Fatalf("accounts %+v", list)
	}
	file, err := s.ExportAccounts()
	if err != nil || !strings.Contains(string(file), `"account": 1,`) {
		t.Fatalf("export: %s (%v)", file, err)
	}
	s.Lock()
	if _, err := s.AddDerived(first.Addr, 3, ""); !IsLocked(err) {
		t.Fatalf("locked: %v", err)
	}
}

// An HD phrase can be restored at any path, as typing it leads to the path
// picker: someone after account 1 need not save account 0 first.
func TestRestoreXHDAtAPath(t *testing.T) {
	s, _ := newTestSigner(t)
	const phrase = "salon zoo engage submit smile frost later decide wing sight chaos renew lizard rely canal coral scene hobby scare step bus leaf tobacco slice"
	pub, _ := hex.DecodeString("358d8c4382992849a764438e02b1c45c2ca4e86bbcfe10fd5b963f3610012bc9")
	var want types.Address
	copy(want[:], pub)
	a := decode[AccountJSON](t)(s.RestoreAddress(phrase, 1))
	if a.Addr != want.String() || a.Path != "m/44'/283'/1'/0/0" || a.Name != "" {
		t.Fatalf("address %+v, want %s", a, want)
	}
	got := decode[AccountJSON](t)(s.Restore("xhd", phrase, 1, "One", offline))
	if got.Addr != want.String() || got.Path != "m/44'/283'/1'/0/0" {
		t.Fatalf("restored %+v", got)
	}
	if a := decode[AccountJSON](t)(s.RestoreAddress(phrase, 1)); a.Name != "One" {
		t.Fatalf("held account %+v", a)
	}
	var exists *ExistsError
	if _, err := s.Restore("xhd", phrase, 1, "", offline); !errors.As(err, &exists) {
		t.Fatalf("restoring a held account: %v", err)
	}
	if n, err := s.NextAccount(got.Addr); err != nil || n != 2 {
		t.Fatalf("next account %d (%v)", n, err)
	}
	if _, err := s.RestoreAddress("salon zoo", 0); err == nil {
		t.Fatal("a short phrase accepted")
	}
	if _, err := s.RestoreAddress(phrase, -1); err == nil {
		t.Fatal("a negative account accepted")
	}
	seed := make([]byte, keys.SeedBytes)
	rand.Read(seed)
	mn, _ := keys.SeedToMnemonic(keys.Algo25, seed)
	if _, err := s.Restore("algo25", mn, 1, "", offline); err == nil {
		t.Fatal("a classic phrase restored at account 1")
	}
}

// Two accounts cannot share a name on the phone either, and an unnamed one
// gets the first free "Account N".
func TestNamesAreUniqueOnThePhone(t *testing.T) {
	s, _ := newTestSigner(t)
	words := func(fill byte) string {
		mn, _ := keys.SeedToMnemonic(keys.Algo25, bytes.Repeat([]byte{fill}, keys.SeedBytes))
		return mn
	}
	first := decode[AccountJSON](t)(s.Restore("algo25", words(1), 0, "Account 2", offline))
	if _, err := s.Restore("algo25", words(2), 0, "account 2", offline); !errors.Is(err, keystore.ErrNameTaken) {
		t.Fatalf("a second \"Account 2\": %v", err)
	}
	second := decode[AccountJSON](t)(s.Restore("algo25", words(2), 0, "", offline))
	if second.Name != "Account 3" {
		t.Fatalf("default name %q, want Account 3", second.Name)
	}
	if err := s.Rename(second.Addr, " ACCOUNT 2 "); !errors.Is(err, keystore.ErrNameTaken) {
		t.Fatalf("rename onto another's name: %v", err)
	}
	if err := s.Rename(first.Addr, "account 2"); err != nil {
		t.Fatalf("an account renamed to its own name: %v", err)
	}
}

// The app may ask for more Argon2id memory than the stick's default, never
// less: the cost of a guess is Go's decision.
func TestKDFMemoryFloor(t *testing.T) {
	def := keystore.DefaultKDF.M
	for _, c := range []struct {
		mib  int
		want uint32
	}{{0, def}, {1, def}, {256, def}, {-5, def}, {1024, 1024 * 1024}, {1 << 30, def}} {
		if got := NewSigner(t.TempDir(), c.mib).kdf.M; got != c.want {
			t.Errorf("%d MiB: memory %d KiB, want %d", c.mib, got, c.want)
		}
	}
}

// Go, not the app, decides that every danger warning was acknowledged: a
// count that is not the review's signs nothing and closes the review. Only
// the latest review can be signed.
func TestSignNeedsEveryDangerAcknowledged(t *testing.T) {
	s, _ := newTestSigner(t)
	ed := restore(t, s, keys.Algo25)
	tx := testutil.Pay(ed.Addr, testutil.RandomAddress(), 1)
	tx.RekeyTo = testutil.Addr(testutil.RandomAddress())
	tx.CloseRemainderTo = testutil.Addr(testutil.RandomAddress())
	req := testutil.Unsigned("rekey2", []testutil.Item{{Txn: tx, Signer: ed.Addr}}, nil)

	rv := decode[ReviewJSON](t)(s.Review(req))
	if rv.Dangers != 2 {
		t.Fatalf("dangers %d, want 2", rv.Dangers)
	}
	for _, n := range []int{0, 1, 3, -1} {
		rv = decode[ReviewJSON](t)(s.Review(req))
		if _, err := s.Sign(rv.ID, n, offline); err != errUnacknowledged {
			t.Fatalf("%d acknowledged: %v", n, err)
		}
		if _, err := s.Sign(rv.ID, rv.Dangers, offline); !IsNoReview(err) {
			t.Fatalf("the review survived a wrong count: %v", err)
		}
	}

	older := decode[ReviewJSON](t)(s.Review(req))
	newer := decode[ReviewJSON](t)(s.Review(req))
	if _, err := s.Sign(older.ID, older.Dangers, offline); !IsNoReview(err) {
		t.Fatalf("an older review was signed: %v", err)
	}
	if _, err := s.Sign(newer.ID, newer.Dangers, offline); err != nil {
		t.Fatal(err)
	}
}
