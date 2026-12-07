// Package release signs and checks Lute Airgap releases.
//
// Signatures use the minisign format (Ed25519 over a BLAKE2b-512 hash of the
// file), so anyone can check a download with the standard minisign tool and
// the published public key. The signer on the stick uses the same code to
// check an update before installing it.
//
// The trusted comment of every release signature names what was signed:
// "lute-airgap-stick 0.4.0" for the stick image, "lute-airgap-stick-update 0.4.0"
// for the system file an update installs, and "lute-airgap-android 0.4.0"
// for the Android app. It is covered by the signature, so none can be
// passed off as another, or as another version.
package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/blake2b"
)

const (
	// KindImage is the stick image, written to a new stick.
	KindImage = "lute-airgap-stick"
	// KindUpdate is the system file that an update installs on a stick.
	KindUpdate = "lute-airgap-stick-update"
	// KindAndroid is the Android app, as its self-update installs it.
	KindAndroid = "lute-airgap-android"
)

var b64 = base64.StdEncoding

// PublicKey is a release signing key's public half.
type PublicKey struct {
	ID  [8]byte
	Key ed25519.PublicKey
}

// IDString is the key id as minisign prints it.
func (k PublicKey) IDString() string {
	var rev [8]byte
	for i := range rev {
		rev[i] = k.ID[7-i]
	}
	return strings.ToUpper(hex.EncodeToString(rev[:]))
}

// String is the key's one-line form, as given to minisign -P.
func (k PublicKey) String() string {
	raw := append([]byte("Ed"), k.ID[:]...)
	return b64.EncodeToString(append(raw, k.Key...))
}

// File is the key in minisign's public key file format.
func (k PublicKey) File() string {
	return "untrusted comment: minisign public key " + k.IDString() + "\n" + k.String() + "\n"
}

// lastLine is the key or signature data in a minisign file: the last line
// that is not a comment. A bare one-line key is its own last line.
func lastLine(text string) string {
	line := ""
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "untrusted comment:") {
			line = l
		}
	}
	return line
}

// ParsePublicKey reads a minisign public key, as a file or a bare line.
func ParsePublicKey(text string) (PublicKey, error) {
	raw, err := b64.DecodeString(lastLine(text))
	if err != nil || len(raw) != 2+8+ed25519.PublicKeySize || string(raw[:2]) != "Ed" {
		return PublicKey{}, errors.New("not a minisign public key")
	}
	var k PublicKey
	copy(k.ID[:], raw[2:10])
	k.Key = ed25519.PublicKey(append([]byte{}, raw[10:]...))
	return k, nil
}

// SecretKey is a release signing key. It lives only with the maintainers
// and in the release workflow's secrets, never in this repository.
type SecretKey struct {
	ID  [8]byte
	Key ed25519.PrivateKey
}

const secretComment = "untrusted comment: lute-airgap release secret key - keep private"

// Public is the matching public key.
func (s SecretKey) Public() PublicKey {
	return PublicKey{ID: s.ID, Key: s.Key.Public().(ed25519.PublicKey)}
}

// File is the secret key in this project's own format: the key id and the
// Ed25519 seed. minisign's own secret key format is not used, because it
// needs a password, which an unattended release workflow cannot type.
func (s SecretKey) File() string {
	return secretComment + "\n" + b64.EncodeToString(append(append([]byte{}, s.ID[:]...), s.Key.Seed()...)) + "\n"
}

// ParseSecretKey reads a key written by SecretKey.File, or its last line.
func ParseSecretKey(text string) (SecretKey, error) {
	raw, err := b64.DecodeString(lastLine(text))
	if err != nil || len(raw) != 8+ed25519.SeedSize {
		return SecretKey{}, errors.New("not a Lute Airgap release secret key")
	}
	var s SecretKey
	copy(s.ID[:], raw[:8])
	s.Key = ed25519.NewKeyFromSeed(raw[8:])
	return s, nil
}

// GenerateKey makes a new release signing key.
func GenerateKey() (SecretKey, error) {
	var s SecretKey
	if _, err := rand.Read(s.ID[:]); err != nil {
		return s, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Key = priv
	return s, err
}

// Sign returns a minisign signature file for msg. trusted is covered by the
// signature; it must be one line.
func (s SecretKey) Sign(msg []byte, trusted string) ([]byte, error) {
	if strings.ContainsAny(trusted, "\r\n") {
		return nil, errors.New("the trusted comment must be one line")
	}
	hash := blake2b.Sum512(msg)
	sig := ed25519.Sign(s.Key, hash[:])
	global := ed25519.Sign(s.Key, append(append([]byte{}, sig...), trusted...))
	line := append(append([]byte("ED"), s.ID[:]...), sig...)
	return []byte("untrusted comment: signature from lute-airgap release key " + s.Public().IDString() + "\n" +
		b64.EncodeToString(line) + "\n" +
		"trusted comment: " + trusted + "\n" +
		b64.EncodeToString(global) + "\n"), nil
}

// ErrUnknownKey means the signature was made with a key not in the list.
var ErrUnknownKey = errors.New("it was not signed with a Lute Airgap release key")

// ErrBadSignature means the file or its trusted comment was altered.
var ErrBadSignature = errors.New("its signature does not match: the file has been changed or damaged")

// Verify checks a minisign signature file over msg against keys, and
// returns the trusted comment and the key that signed.
func Verify(keys []PublicKey, msg, sigFile []byte) (trusted string, key PublicKey, err error) {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(string(sigFile), "\r", ""), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "untrusted comment:") ||
		!strings.HasPrefix(lines[2], "trusted comment: ") {
		return "", key, errors.New("not a minisign signature file")
	}
	line, err := b64.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil || len(line) != 2+8+ed25519.SignatureSize {
		return "", key, errors.New("not a minisign signature file")
	}
	global, err := b64.DecodeString(strings.TrimSpace(lines[3]))
	if err != nil || len(global) != ed25519.SignatureSize {
		return "", key, errors.New("not a minisign signature file")
	}
	found := false
	for _, k := range keys {
		if string(k.ID[:]) == string(line[2:10]) {
			key, found = k, true
			break
		}
	}
	if !found {
		return "", key, ErrUnknownKey
	}
	// Only the prehashed form, which Sign makes and minisign makes by
	// default. The legacy form ("Ed") signs the file itself, and the two
	// bytes that say which form it is are not signed: a genuine signature
	// relabeled "Ed" would otherwise vouch for a 64-byte file holding the
	// real file's hash.
	if string(line[:2]) != "ED" {
		return "", key, errors.New("not a minisign signature file of the prehashed kind")
	}
	hash := blake2b.Sum512(msg)
	signed := hash[:]
	sig := line[10:]
	trusted = strings.TrimPrefix(lines[2], "trusted comment: ")
	if !ed25519.Verify(key.Key, signed, sig) ||
		!ed25519.Verify(key.Key, append(append([]byte{}, sig...), trusted...), global) {
		return "", key, ErrBadSignature
	}
	return trusted, key, nil
}

// Check verifies a release file of the given kind and returns its version.
func Check(keys []PublicKey, kind string, msg, sigFile []byte) (version string, key PublicKey, err error) {
	trusted, key, err := Verify(keys, msg, sigFile)
	if err != nil {
		return "", key, err
	}
	fields := strings.Fields(trusted)
	if len(fields) != 2 || fields[0] != kind {
		return "", key, fmt.Errorf("it is signed, but as %q, not as a %s", trusted, kind)
	}
	if _, ok := parseVersion(fields[1]); !ok {
		return "", key, fmt.Errorf("its signed version %q is not a version number", fields[1])
	}
	return fields[1], key, nil
}

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Newer reports whether version a is later than b. A version that is not
// a number, such as "dev", is older than every release.
func Newer(a, b string) bool {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	switch {
	case !okA:
		return false
	case !okB:
		return true
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

// embedded holds the public keys built into this signer, one-line form,
// separated by commas. signer/build.sh sets it from release/*.pub.
var embedded string

// Keys are the release keys built into this signer. An update must be
// signed by one of them. More than one allows a key to be replaced: a
// release that trusts both old and new comes before any signed by the new.
func Keys() []PublicKey {
	var keys []PublicKey
	for _, line := range strings.Split(embedded, ",") {
		if k, err := ParsePublicKey(line); err == nil {
			keys = append(keys, k)
		}
	}
	return keys
}
