package mobile

import (
	"errors"
	"strings"

	"github.com/GalaxyPay/lute-airgap/signer/internal/core"
	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
	"github.com/GalaxyPay/lute-airgap/signer/internal/qrstream"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/wordlist"
)

// ----- recovery phrase words ---------------------------------------------

// PhraseWords is how many words a recovery phrase of keyType has: 25, or
// 24 for "xhd". It is 0 for a type this signer does not know.
func PhraseWords(keyType string) int {
	t := keys.Type(keyType)
	if !t.Valid() {
		return 0
	}
	return t.Words()
}

// Suggest returns, as a JSON array, the words of the phrase list that start
// with prefix, up to max of them. An empty prefix suggests nothing.
func Suggest(prefix string, max int) string {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	out := []string{}
	if prefix != "" {
		for _, w := range wordlist.English {
			if strings.HasPrefix(w, prefix) {
				out = append(out, w)
				if len(out) == max {
					break
				}
			}
		}
	}
	s, _ := marshal(out)
	return s
}

// Complete returns the word typed text stands for: the word itself, or the
// only word it begins; "" when there is none or more than one.
func Complete(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return ""
	}
	match := ""
	for _, w := range wordlist.English {
		if w == text {
			return w
		}
		if strings.HasPrefix(w, text) {
			if match != "" {
				return ""
			}
			match = w
		}
	}
	return match
}

// ----- QR codes ------------------------------------------------------------

// QREncoder shows a payload as an endless loop of QR codes.
type QREncoder struct{ e *qrstream.Encoder }

// NewQREncoder returns an encoder for payload, in blocks of block bytes once
// compressed; 0 for the default.
func NewQREncoder(payload []byte, block int) (*QREncoder, error) {
	e, err := qrstream.NewEncoder(payload, block)
	if err != nil {
		return nil, err
	}
	return &QREncoder{e}, nil
}

// Next returns the text of the next QR code to show.
func (q *QREncoder) Next() string { return q.e.Next() }

// Blocks is the least number of codes a receiver must read.
func (q *QREncoder) Blocks() int { return q.e.Blocks() }

// QRDecoder rebuilds a request from scanned QR codes.
type QRDecoder struct{ d *qrstream.Decoder }

// NewQRDecoder returns a decoder for requests from Lute.
func NewQRDecoder() *QRDecoder { return &QRDecoder{qrstream.NewDecoder(format.MaxFileBytes)} }

// Add takes the text of one scanned QR code. Codes that are not Lute
// Airgap's, or were misread, are ignored with an error the scanner can
// count but need not show.
//
// The codes come from the online computer. Should one ever make the decoder
// panic, it starts over and the code counts as misread: a panic here would
// otherwise end the app.
func (q *QRDecoder) Add(text string) (err error) {
	defer func() {
		if recover() != nil {
			q.d = qrstream.NewDecoder(format.MaxFileBytes)
			err = qrstream.ErrBadFrame
		}
	}()
	_, err = q.d.Add(text)
	return err
}

// Known and Blocks give the progress, for a progress bar: done when equal.
func (q *QRDecoder) Known() int  { return q.d.Progress().Known }
func (q *QRDecoder) Blocks() int { return q.d.Progress().Blocks }

// Done is true once Payload holds the request.
func (q *QRDecoder) Done() bool { return q.d.Progress().Done }

// Payload is the request, once Done.
func (q *QRDecoder) Payload() []byte { return q.d.Payload() }

// IsNotOurs is true for an error from Add about a QR code that is not Lute
// Airgap's at all, as opposed to one of ours misread.
func IsNotOurs(err error) bool { return errors.Is(err, qrstream.ErrNotFrame) }

// ----- updates -------------------------------------------------------------

// MaxUpdateBytes caps an update package read from a stick.
const MaxUpdateBytes = 96 << 20

// UpdateFile is the name an update package starts with; it ends in .tar.
const UpdateFile = release.KindAndroid

// Update is an update whose signature checks out. Install Apk as it is: it
// is the very bytes that were checked.
type Update struct {
	Version string
	KeyID   string
	Apk     []byte
}

// CheckUpdate checks an update package (lute-airgap-android-update-<version>.tar)
// against the release keys built into this app, and that it is newer than
// this one. IsTampered tells an error that may mean tampering from a
// mistake.
func CheckUpdate(data []byte) (*Update, error) {
	return checkUpdate(release.Keys(), data)
}

func checkUpdate(keys []release.PublicKey, data []byte) (*Update, error) {
	if len(keys) == 0 {
		return nil, errors.New("this build has no release keys, so it cannot check updates")
	}
	if len(data) > MaxUpdateBytes {
		return nil, errors.New("it is too large to be a Lute Airgap update")
	}
	u, err := core.CheckUpdate(keys, release.KindAndroid, ".apk", version, data)
	if err != nil {
		return nil, err
	}
	return &Update{Version: u.Version, KeyID: u.Key.IDString(), Apk: u.Payload}, nil
}

// IsTampered is true for a CheckUpdate error that may mean the file was
// changed after it was signed, rather than a mistake such as an old file.
func IsTampered(err error) bool {
	return errors.Is(err, release.ErrBadSignature) || errors.Is(err, release.ErrUnknownKey)
}

// ReleaseKeys lists the IDs of the release keys built into this app, as
// minisign prints them, separated by spaces, for the status screen.
func ReleaseKeys() string {
	var ids []string
	for _, k := range release.Keys() {
		ids = append(ids, k.IDString())
	}
	return strings.Join(ids, " ")
}
