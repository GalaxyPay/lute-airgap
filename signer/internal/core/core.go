// Package core holds the decisions every signer front end must make the same
// way: which reviews need more than a single action to sign, how a reviewed
// request (transactions, or an ARC-60 sign-in) is checked and signed, and
// when an update may be installed. It knows nothing
// of screens or files, so a front end other than the stick's terminal app
// can call it and cannot drift from it on what is safe.
package core

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/GalaxyPay/lute-airgap/signer/internal/arc60"
	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
)

// Accounts is the accounts file's entries for every key in ks: public data
// only.
func Accounts(ks *keystore.Keystore) []format.Account {
	// Never nil: a device with no accounts writes an empty list, which the
	// wallet's package reads, not null, which it refuses.
	out := []format.Account{}
	for _, k := range ks.List() {
		a := format.Account{Addr: k.Addr, Type: string(k.Type), Name: k.Name, FalconPK: k.FalconPK}
		if k.Path != nil {
			account, index := k.Path.Account, k.Path.Index
			a.Account, a.Index = &account, &index
		}
		out = append(out, a)
	}
	return out
}

// Flagged counts the warnings a review raised, of either severity, for the
// request as a whole and for each transaction.
func Flagged(rv review.File) int {
	n := len(rv.Warnings)
	for _, t := range rv.Txns {
		n += len(t.Warnings)
	}
	return n
}

// Dangers counts the warnings of Danger severity a review raised.
func Dangers(rv review.File) int {
	n := 0
	count := func(ws []review.Warning) {
		for _, w := range ws {
			if w.Severity == review.Danger {
				n++
			}
		}
	}
	count(rv.Warnings)
	for _, t := range rv.Txns {
		count(t.Warnings)
	}
	return n
}

// NeedsCare is true when a request raised a Danger warning, so that
// agreeing to it must take a deliberate act beyond the usual one: the word
// "yes" on the stick, an acknowledgement on the phone. Cautions alone do
// not: they are shown, and signing goes ahead as usual.
func NeedsCare(rv review.File) bool { return Dangers(rv) > 0 }

// Sign signs every transaction the review marked for this device, with keys
// derived from the keystore for this call only and disposed before it
// returns. The result has one entry per transaction, nil where nothing was
// signed, ready for format.BuildSigned.
func Sign(ks *keystore.Keystore, req *format.Request, rv review.File) ([][]byte, error) {
	derived := map[string]*keys.Key{}
	defer func() {
		for _, k := range derived {
			k.Dispose()
		}
	}()
	out := make([][]byte, len(rv.Txns))
	for i, t := range rv.Txns {
		if t.Status != review.Sign {
			continue
		}
		key := derived[t.Signer]
		if key == nil {
			var err error
			if key, err = derive(ks, t.Signer); err != nil {
				return nil, err
			}
			derived[t.Signer] = key
		}
		blob, err := key.Sign(req.Items[i].Txn)
		if err != nil {
			return nil, err
		}
		out[i] = blob
	}
	return out, nil
}

// derive makes the key for addr from the keystore. The caller disposes it.
// A key whose address is not the one it is stored under is refused: the
// record's type or path has been changed.
func derive(ks *keystore.Keystore, addr string) (*keys.Key, error) {
	meta, ok := ks.Get(addr)
	if !ok {
		return nil, errors.New("No key for that address on this device")
	}
	seed, err := ks.Seed(addr)
	if err != nil {
		return nil, err
	}
	key, err := keys.Derive(meta.Type, seed, meta.KeyPath())
	wipe(seed)
	if err != nil {
		return nil, err
	}
	if key.Addr != addr {
		key.Dispose()
		return nil, errors.New("A stored key does not match its address. The key storage is damaged.")
	}
	return key, nil
}

// ReviewData checks a data request and explains it. An error means the
// request can never be signed, by this device or another: it is shown in
// place of a review. When the signer's key is on this device, the request
// must also suit that key (its scheme and derivation path); when it is not,
// the review says so, and there is nothing to sign.
func ReviewData(ks *keystore.Keystore, req *format.DataRequest) (*arc60.Message, review.Data, error) {
	m, err := arc60.Check(req)
	if err != nil {
		return nil, review.Data{}, err
	}
	own := map[string]string{}
	for _, k := range ks.List() {
		own[k.Addr] = k.Name
	}
	if meta, ok := ks.Get(req.Signer); ok {
		if err := m.CheckKey(meta.Type, meta.KeyPath()); err != nil {
			return nil, review.Data{}, err
		}
	}
	return m, review.ReviewData(m, review.Context{Own: own}), nil
}

// SignData signs a message ReviewData passed, with a key derived for this
// call only. Every check runs again on the key that signs. The device
// builds the 64 bytes itself (arc60.Message.ToSign): no byte the wallet
// supplied is signed as it came.
func SignData(ks *keystore.Keystore, m *arc60.Message, rv review.Data) ([]byte, error) {
	if rv.Status != review.Sign || rv.Signer != m.Request.Signer {
		return nil, errors.New("Nothing in this request can be signed by this device")
	}
	again, err := arc60.Check(m.Request)
	if err != nil {
		return nil, err
	}
	meta, ok := ks.Get(again.Request.Signer)
	if !ok {
		return nil, errors.New("No key for that address on this device")
	}
	if err := again.CheckKey(meta.Type, meta.KeyPath()); err != nil {
		return nil, err
	}
	key, err := derive(ks, again.Request.Signer)
	if err != nil {
		return nil, err
	}
	defer key.Dispose()
	return key.SignData(again.ToSign())
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// ErrNotUpdate is returned for a file that is not an update package.
var ErrNotUpdate = errors.New("it is not a Lute Airgap update file; download it again")

// NotNewerError is returned for a correctly signed update that is not newer
// than the version running.
type NotNewerError struct {
	Version, Running string
}

func (e *NotNewerError) Error() string {
	return fmt.Sprintf("it is version %s, and version %s is already running", e.Version, e.Running)
}

// Update is an update package whose signature has been checked.
type Update struct {
	Version string
	Key     release.PublicKey
	// Payload is the file to install: the system file on the stick, the
	// APK on a phone. It is the very bytes the signature was checked over.
	Payload []byte
}

// UnpackUpdate returns the payload and its signature from an update tar held
// in memory. The tar must hold exactly two files: the payload, whose name
// ends in ext, and the same name plus ".minisig".
func UnpackUpdate(data []byte, ext string) (payload, sig []byte, err error) {
	files := map[string][]byte{}
	r := tar.NewReader(bytes.NewReader(data))
	// What the files hold cannot be more than the tar itself, except in a
	// sparse file, whose holes the reader fills with zeros: a few bytes
	// that would become gigabytes in memory.
	left := int64(len(data))
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, ErrNotUpdate
		}
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return nil, nil, ErrNotUpdate
		}
		for k := range h.PAXRecords {
			if strings.HasPrefix(k, "GNU.sparse.") {
				return nil, nil, ErrNotUpdate
			}
		}
		if h.Size > left {
			return nil, nil, ErrNotUpdate
		}
		name := path.Base(h.Name)
		if _, dup := files[name]; dup {
			return nil, nil, ErrNotUpdate
		}
		content, err := io.ReadAll(io.LimitReader(r, left+1))
		if err != nil || int64(len(content)) > left {
			return nil, nil, ErrNotUpdate
		}
		files[name] = content
		left -= int64(len(content))
	}
	if len(files) != 2 {
		return nil, nil, ErrNotUpdate
	}
	for name, content := range files {
		if strings.HasSuffix(name, ext) {
			if sig, ok := files[name+".minisig"]; ok && len(sig) <= 4096 {
				return content, sig, nil
			}
		}
	}
	return nil, nil, ErrNotUpdate
}

// CheckUpdate unpacks an update package and checks that its payload is
// signed as kind by one of keys, and is newer than running. Errors that may
// mean tampering, rather than a mistake, satisfy errors.Is with
// release.ErrBadSignature or release.ErrUnknownKey.
func CheckUpdate(keys []release.PublicKey, kind, ext, running string, data []byte) (*Update, error) {
	payload, sig, err := UnpackUpdate(data, ext)
	if err != nil {
		return nil, err
	}
	version, key, err := release.Check(keys, kind, payload, sig)
	if err != nil {
		return nil, err
	}
	if !release.Newer(version, running) {
		return nil, &NotNewerError{Version: version, Running: running}
	}
	return &Update{Version: version, Key: key, Payload: payload}, nil
}

// SamePhraseNote says, for the remove screen of an HD account, that its
// recovery phrase stays on the device ("stick" or "phone") while the other
// accounts made from it remain. others is what keystore.SamePhrase lists.
func SamePhraseNote(others []keystore.Meta, device string) string {
	if len(others) == 0 {
		return ""
	}
	names := make([]string, len(others))
	for i, o := range others {
		names[i] = fmt.Sprintf("%q", review.Printable(o.Name, 40))
	}
	which, them := "another account", "it"
	if len(others) > 1 {
		which, them = fmt.Sprintf("%d other accounts", len(others)), "them"
	}
	return fmt.Sprintf("Its recovery phrase stays on this %s, in %s made from the same phrase: %s. Remove %s too to erase the phrase from this %s.",
		device, which, strings.Join(names, ", "), them, device)
}
