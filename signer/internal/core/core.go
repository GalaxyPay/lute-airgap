// Package core holds the decisions every signer front end must make the same
// way: which reviews need more than a single action to sign, how a reviewed
// request is signed, and when an update may be installed. It knows nothing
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

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
)

// Accounts is the accounts file's entries for every key in ks: public data
// only.
func Accounts(ks *keystore.Keystore) []format.Account {
	var out []format.Account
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
			meta, ok := ks.Get(t.Signer)
			if !ok {
				return nil, errors.New("No key for that address on this device")
			}
			seed, err := ks.Seed(t.Signer)
			if err != nil {
				return nil, err
			}
			key, err = keys.Derive(meta.Type, seed, meta.KeyPath())
			wipe(seed)
			if err != nil {
				return nil, err
			}
			if key.Addr != t.Signer {
				key.Dispose()
				return nil, errors.New("A stored key does not match its address. The key storage is damaged.")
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
		name := path.Base(h.Name)
		if _, dup := files[name]; dup {
			return nil, nil, ErrNotUpdate
		}
		if files[name], err = io.ReadAll(r); err != nil {
			return nil, nil, ErrNotUpdate
		}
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
