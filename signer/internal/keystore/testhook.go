package keystore

import (
	"errors"

	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

// MovePathForTest changes the path stored for addr and saves the file, as
// someone holding the master key could. It exists so that core's tests can
// check that signing re-derives the address and refuses a record that does
// not match it; nothing else calls it.
func MovePathForTest(ks *Keystore, addr string, p keys.Path) error {
	for i := range ks.data.Keys {
		if ks.data.Keys[i].Addr == addr {
			ks.data.Keys[i].Path = &p
			return ks.save()
		}
	}
	return errors.New("No such account")
}
