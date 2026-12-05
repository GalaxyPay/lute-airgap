package arc60

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/keys"
)

// testdata/arc60_vectors.json holds sign-ins signed by the libraries Lute
// uses, for each kind of key (keys/testdata/gen/arc60.mjs makes it). The
// device must accept each message as canonical, build the same 64 bytes and,
// Ed25519 and this Falcon both being deterministic, make the same signature.
func TestLuteVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/arc60_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []struct {
			Type              keys.Type
			Seed              string
			Account, Index    uint32
			Domain            string
			Data              string
			AuthenticatorData string
			ToSign            string
			PublicKey         string
			Signature         string
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Vectors) < 30 {
		t.Fatalf("only %d vectors", len(file.Vectors))
	}
	seen := map[keys.Type]int{}
	for i, v := range file.Vectors {
		seen[v.Type]++
		p := keys.Path{Account: v.Account, Index: v.Index}
		k, err := keys.Derive(v.Type, unhex(v.Seed), p)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := base64.StdEncoding.DecodeString(v.Data)
		auth, _ := base64.StdEncoding.DecodeString(v.AuthenticatorData)
		req := &format.DataRequest{
			ID: "vector", Signer: k.Addr, Data: data, Domain: v.Domain,
			AuthenticatorData: auth, Scope: ScopeAuth, Encoding: "base64",
		}
		if v.Type == keys.Falcon25 {
			req.Scheme = Falcon
			if !bytes.Equal(k.FalconPK, unhex(v.PublicKey)) {
				t.Fatalf("vector %d: Falcon public key differs", i)
			}
		} else if pk, _ := types.DecodeAddress(k.Addr); hex.EncodeToString(pk[:]) != v.PublicKey {
			t.Fatalf("vector %d: public key differs", i)
		}
		m, err := Check(req)
		if err != nil {
			t.Fatalf("vector %d refused: %v\n%s", i, err, data)
		}
		if err := m.CheckKey(v.Type, p); err != nil {
			t.Fatalf("vector %d: %v", i, err)
		}
		msg := m.ToSign()
		if hex.EncodeToString(msg[:]) != v.ToSign {
			t.Fatalf("vector %d: bytes to sign differ", i)
		}
		sig, err := k.SignData(msg)
		k.Dispose()
		if err != nil {
			t.Fatalf("vector %d: %v", i, err)
		}
		if hex.EncodeToString(sig) != v.Signature {
			t.Fatalf("vector %d (%s): signature differs", i, v.Type)
		}
	}
	for _, kt := range []keys.Type{keys.Algo25, keys.XHD, keys.Falcon25} {
		if seen[kt] == 0 {
			t.Fatalf("no %s vectors", kt)
		}
	}
}
