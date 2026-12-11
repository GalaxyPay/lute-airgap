// The phone's secure hardware, as a second step after Argon2id.
//
// On the phone the key that wraps the master key is not Argon2id's output
// but an HMAC of it under a key that Android Keystore holds in StrongBox or
// the TEE and never releases. A copy of keystore.json taken off the phone
// therefore cannot be attacked with a passphrase guess anywhere else: each
// guess needs this phone's hardware, one at a time. The app only hosts the
// key (HardwareKey); this file decides when it is made, what it is given,
// and which hardware is good enough.
package mobile

import (
	"errors"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keystore"
)

// HardwareKey is an HMAC-SHA256 key in Android Keystore, implemented by the
// app. Its methods may be called from any thread.
type HardwareKey interface {
	// Create makes a new key, replacing any there is.
	Create() error
	// Mac returns HMAC-SHA256 of data under the key.
	Mac(data []byte) ([]byte, error)
	// Level says where the key is held: "strongbox", "tee" or "software",
	// or "" when there is no key.
	Level() string
}

// macDomain is put before the Argon2id output, so the hardware key's MACs
// for this purpose can be told from any other.
const macDomain = "lute-airgap/keystore-hw/v1\x00"

var (
	errNoHardware    = errors.New("This phone's secure hardware cannot be reached, so the keys cannot be opened")
	errNoHardwareKey = errors.New("The key in this phone's secure hardware is missing. The keystore cannot be opened; restore your accounts from their recovery phrases")
	errSoftwareKey   = errors.New("This phone keeps keys in software only, not in secure hardware, so Lute Airgap cannot protect them here")
	errNotBound      = errors.New("This keystore is not bound to this phone's secure hardware")
)

// SetHardwareKey gives the Signer its hardware key. Call it once, before
// Setup or Unlock: without one neither works.
func (s *Signer) SetHardwareKey(h HardwareKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hw = h
}

// hardwareOK checks the key exists in hardware this package accepts.
// Software keys are accepted only by the dev build, for emulators.
func hardwareOK(h HardwareKey) error {
	if h == nil {
		return errNoHardware
	}
	switch h.Level() {
	case "strongbox", "tee":
		return nil
	case "software":
		if dev {
			return nil
		}
		return errSoftwareKey
	case "":
		return errNoHardwareKey
	}
	return errNoHardware
}

// bind is the Derive the keystore uses: stretch (Argon2id, wherever it
// runs), then the hardware MAC.
func bind(stretch keystore.Derive, h HardwareKey) keystore.Derive {
	return func(passphrase string, kdf keystore.KDF) ([]byte, error) {
		if kdf.HW != keystore.HWAndroid {
			return nil, errNotBound
		}
		if err := hardwareOK(h); err != nil {
			return nil, err
		}
		k, err := stretch(passphrase, kdf)
		if err != nil {
			return nil, err
		}
		defer wipe(k)
		if len(k) != 32 {
			return nil, errors.New("the key derivation gave a key of the wrong length")
		}
		in := append([]byte(macDomain), k...)
		defer wipe(in)
		out, err := h.Mac(in)
		if err != nil {
			return nil, errors.New("This phone's secure hardware refused to open the keys: " + err.Error())
		}
		if len(out) != 32 {
			wipe(out)
			return nil, errors.New("This phone's secure hardware gave a key of the wrong length")
		}
		return out, nil
	}
}

// KeyProtection says, for the Device page, where the key that binds the
// keystore to this phone is held.
func (s *Signer) KeyProtection() string {
	s.mu.Lock()
	h := s.hw
	s.mu.Unlock()
	if h == nil {
		return "Secure hardware: not available"
	}
	switch h.Level() {
	case "strongbox":
		return "Keys bound to this phone's secure chip (StrongBox)"
	case "tee":
		return "Keys bound to this phone's secure hardware (TEE)"
	case "software":
		return "Keys NOT bound to secure hardware: this phone keeps keys in software"
	}
	if s.HasKeystore() {
		return "Secure hardware key missing: the keystore cannot be opened"
	}
	return "Keys will be bound to this phone's secure hardware when you set it up"
}
