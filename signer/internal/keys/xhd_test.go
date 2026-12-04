package keys

import (
	"bytes"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"filippo.io/edwards25519"
)

// The phrase of the library's published vectors (README and tests of
// @algorandfoundation/xhd-wallet-api 2.0.0-canary.3, and its Kotlin twin).
const salonPhrase = "salon zoo engage submit smile frost later decide wing sight chaos renew lizard rely canal coral scene hobby scare step bus leaf tobacco slice"

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("bad hex %q: %v", s, err)
	}
	return b
}

func rootOf(t *testing.T, s string) *xkey {
	t.Helper()
	var k xkey
	if n := copy(k[:], unhex(t, s)); n != len(k) {
		t.Fatalf("root is %d bytes", n)
	}
	return &k
}

// xhdPublicChild is deriveChildNodePublic (src/bip32-ed25519.ts:190): a
// child public key from an extended public key, with no private key. The
// signer has no use for it; the tests use it as a second route to every
// public key, by point addition where the private path adds scalars.
func xhdPublicChild(xpub []byte, index uint32, g int) ([]byte, error) {
	if index >= hardened {
		return nil, errors.New("can not derive public key with harden")
	}
	data := make([]byte, 1+32+4)
	copy(data[1:], xpub[:32])
	binary.LittleEndian.PutUint32(data[33:], index)
	data[0] = 0x02
	z := hmacSHA512(xpub[32:], data)
	zl := trunc(z[:32], g)
	var left [32]byte // 8*zL
	var shifted byte
	for i := range 32 {
		left[i] = zl[i]<<3 | shifted
		shifted = zl[i] >> 5
	}
	p, err := baseNoclamp(left[:])
	if err != nil {
		return nil, err
	}
	P, err := new(edwards25519.Point).SetBytes(p[:])
	if err != nil {
		return nil, err
	}
	A, err := new(edwards25519.Point).SetBytes(xpub[:32])
	if err != nil {
		return nil, err
	}
	data[0] = 0x03
	c := hmacSHA512(xpub[32:], data)
	return append(new(edwards25519.Point).Add(P, A).Bytes(), c[32:]...), nil
}

// xpubAt is the extended public key at path: public key and chain code.
func xpubAt(t *testing.T, root *xkey, path []uint32, g int) []byte {
	t.Helper()
	k, err := xhdDerive(root, path, g)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := baseNoclamp(k[:32])
	if err != nil {
		t.Fatal(err)
	}
	return append(pub[:], k[64:]...)
}

func addressPath(t *testing.T, account, index uint32) []uint32 {
	t.Helper()
	path, err := xhdAddressPath(account, index)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

type xhdVectors struct {
	Phrases []struct {
		Entropy, Mnemonic, Seed, Root string
		Retries                       int
		Keys                          []struct {
			Account, Index          uint32
			Xprv, Pub, Khovratovich string
		}
		Signatures []struct {
			Account, Index uint32
			G              int
			Msg, Sig       string
		}
		PublicChildren []struct {
			Account uint32
			G       int
			Xpub    string
			Index   uint32
			Child   string
		}
	}
	Seeds []struct {
		Seed, Root string
		Retries    int
	}
	Depths []struct {
		Root  string
		Extra int
	}
}

// TestXHDMatchesTheLibraries checks the port against testdata/xhd_vectors.json:
// the output of xhd-wallet-api 1.0.3 (libsodium) and 2.0.0-canary.3 (noble),
// which agreed on every value. See testdata/gen.
func TestXHDMatchesTheLibraries(t *testing.T) {
	raw, err := os.ReadFile("testdata/xhd_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v xhdVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Phrases) != 64 || len(v.Seeds) != 258 || len(v.Depths) != 4 {
		t.Fatalf("vectors: %d phrases, %d seeds, %d depths", len(v.Phrases), len(v.Seeds), len(v.Depths))
	}

	retried := map[int]bool{}
	for _, s := range v.Seeds {
		root := xhdRoot(unhex(t, s.Seed))
		if got := hex.EncodeToString(root[:]); got != s.Root {
			t.Fatalf("root of seed %s\n got %s\nwant %s", s.Seed, got, s.Root)
		}
		retried[s.Retries] = true
	}

	for _, p := range v.Phrases {
		retried[p.Retries] = true
		entropy := unhex(t, p.Entropy)
		words, err := bip39Words(entropy)
		if err != nil || strings.Join(words, " ") != p.Mnemonic {
			t.Fatalf("words for %s: got %q (%v)", p.Entropy, words, err)
		}
		if back, err := bip39Entropy(words); err != nil || !bytes.Equal(back, entropy) {
			t.Fatalf("entropy of %q: got %x (%v)", p.Mnemonic, back, err)
		}
		seed := bip39Seed(words, "")
		if hex.EncodeToString(seed) != p.Seed {
			t.Fatalf("seed of %q", p.Mnemonic)
		}
		root := xhdRoot(seed)
		if got := hex.EncodeToString(root[:]); got != p.Root {
			t.Fatalf("root of %q\n got %s\nwant %s", p.Mnemonic, got, p.Root)
		}
		before := *root

		pubs := map[[3]uint32][]byte{}
		for _, k := range p.Keys {
			path := addressPath(t, k.Account, k.Index)
			xprv, err := xhdDerive(root, path, gPeikert)
			if err != nil || hex.EncodeToString(xprv[:]) != k.Xprv {
				t.Fatalf("key %d/%d of %q: %v", k.Account, k.Index, p.Mnemonic, err)
			}
			pub, err := xhdPublicKey(root, k.Account, k.Index)
			if err != nil || hex.EncodeToString(pub[:]) != k.Pub {
				t.Fatalf("public key %d/%d of %q: got %x (%v)", k.Account, k.Index, p.Mnemonic, pub, err)
			}
			kh, err := xhdDerive(root, path, gKhovratovich)
			if err != nil {
				t.Fatal(err)
			}
			khPub, err := baseNoclamp(kh[:32])
			if err != nil || hex.EncodeToString(khPub[:]) != k.Khovratovich {
				t.Fatalf("Khovratovich key %d/%d of %q: %v", k.Account, k.Index, p.Mnemonic, err)
			}
			// Second route: from the account's extended public key.
			xpub := xpubAt(t, root, path[:4], gPeikert)
			child, err := xhdPublicChild(xpub, k.Index, gPeikert)
			if err != nil || !bytes.Equal(child[:32], pub[:]) {
				t.Fatalf("public derivation of %d/%d disagrees with private: %v", k.Account, k.Index, err)
			}
			pubs[[3]uint32{k.Account, k.Index, gPeikert}] = pub[:]
			pubs[[3]uint32{k.Account, k.Index, gKhovratovich}] = khPub[:]
		}

		for _, s := range p.Signatures {
			msg := unhex(t, s.Msg)
			k, err := xhdDerive(root, addressPath(t, s.Account, s.Index), s.G)
			if err != nil {
				t.Fatal(err)
			}
			sig, err := xhdRawSign(k, msg)
			if err != nil || hex.EncodeToString(sig) != s.Sig {
				t.Fatalf("signature by %d/%d (g=%d) over %s\n got %x (%v)\nwant %s", s.Account, s.Index, s.G, s.Msg, sig, err, s.Sig)
			}
			if !ed25519.Verify(pubs[[3]uint32{s.Account, s.Index, uint32(s.G)}], msg, sig) {
				t.Fatalf("signature by %d/%d does not verify as Ed25519", s.Account, s.Index)
			}
			if s.G != gPeikert {
				continue
			}
			if data, err := xhdSignData(root, s.Account, s.Index, msg); err != nil || !bytes.Equal(data, sig) {
				t.Fatalf("signData differs from rawSign: %v", err)
			}
			txn, err := xhdSignTransaction(root, s.Account, s.Index, msg)
			if bytes.HasPrefix(msg, []byte("TX")) {
				if err != nil || !bytes.Equal(txn, sig) {
					t.Fatalf("signAlgoTransaction differs from rawSign: %v", err)
				}
			} else if err == nil {
				t.Fatalf("signAlgoTransaction signed bytes without the TX tag: %x", msg)
			}
		}

		for _, c := range p.PublicChildren {
			xpub := xpubAt(t, root, []uint32{hardened + 44, hardened + 283, hardened + c.Account, 0}, c.G)
			if hex.EncodeToString(xpub) != c.Xpub {
				t.Fatalf("extended public key of account %d (g=%d)", c.Account, c.G)
			}
			child, err := xhdPublicChild(xpub, c.Index, c.G)
			if err != nil || hex.EncodeToString(child) != c.Child {
				t.Fatalf("public child %d of account %d (g=%d): %v", c.Index, c.Account, c.G, err)
			}
		}

		if *root != before {
			t.Fatal("deriving changed the root key")
		}
	}
	for _, n := range []int{0, 1, 2, 3} {
		if !retried[n] {
			t.Fatalf("no vector rehashes the root %d times", n)
		}
	}

	for _, d := range v.Depths {
		root := rootOf(t, d.Root)
		path := addressPath(t, 0, 0)
		for range d.Extra {
			path = append(path, 0)
		}
		if _, err := xhdDerive(root, path, gPeikert); err != nil {
			t.Fatalf("%d levels below 0/0 refused: %v", d.Extra, err)
		}
		if _, err := xhdDerive(root, append(path, 0), gPeikert); err != errTooDeep {
			t.Fatalf("%d levels below 0/0 accepted (%v)", d.Extra+1, err)
		}
	}
}

// TestXHDPublishedVectors checks the vectors the library publishes in its
// README (2.0.0-canary.3), its tests and its Kotlin twin's tests.
func TestXHDPublishedVectors(t *testing.T) {
	words := strings.Fields(salonPhrase)
	if _, err := bip39Entropy(words); err != nil {
		t.Fatal(err)
	}
	seed := bip39Seed(words, "")
	if got := hex.EncodeToString(seed); got != "3aff2db416b895ec3cf9a4f8d1e970bc9819920e7bf44a5e350477af0ef557b1511b0986debf78dd38c7c520cd44ff7c7231618f958e21ef0250733a8c1915ea" {
		t.Fatalf("seed %s", got)
	}
	root := xhdRoot(seed)
	if got := hex.EncodeToString(root[:]); got != "a8ba80028922d9fcfa055c78aede55b5c575bcd8d5a53168edf45f36d9ec8f4694592b4bc892907583e22669ecdf1b0409a9f3bd5549f2dd751b51360909cd05796b9206ec30e142e94b790a98805bf999042b55046963174ee6cee2d0375946" {
		t.Fatalf("root %s", got)
	}

	const h = hardened
	type vec struct {
		path      []uint32
		xprv, pub string
	}
	peikert := []vec{
		{[]uint32{h + 44, h + 283, h + 0, 0, 0}, "00cc7480c8edf9f64a680957e05cd0908f3b682a9ffdbafa2a61c43b6df6705095a7d0d2f9afd1f472e855a0f6fe967ccb12f497cf3c8d3213c156e72c0de37a27f9b4be231765ad6fb4a7d93bdf16e8d9ae87bf20662c8c21fb6acf1ce65325", "7bda7ac12627b2c259f1df6875d30c10b35f55b33ad2cc8ea2736eaa3ebcfab9"},
		{[]uint32{h + 44, h + 283, h + 0, 0, 1}, "b0cb47103426b932d562ff6f14e99ecc26b26aec080259e1190c869d6ac9c84fecff83895eb2f9ea75cad60044090cd8f386cff87715059a28a86765db2e3b134e90b59e711981eb6d9c0809c35da23726b997d5731c706309d9c8b3daa5f12c", "5bae8828f111064637ac5061bd63bc4fcfe4a833252305f25eeab9c64ecdf519"},
		{[]uint32{h + 44, h + 283, h + 0, 0, 2}, "a07edb23e4faf30f59cbb26f4213d8dd11220534f027a1075311c96a89d1284ff0d90e3916fb278d86bf043118b681c2e557c9935205f466bcf8cb9420aa5104a12b973d2ff014081d65307a373c2538554106ce0fb53101f879bd1dde98b29b", "00a72635e97cba966529e9bfb4baf4a32d7b8cd2fcd8e2476ce5be1177848cb3"},
		{[]uint32{h + 44, h + 283, h + 1, 0, 0}, "e0aa644b2c36661db958c909ab8b93d0d6a0b6eb9d0bbe485941760e7462464cd5e022ec5ea44b1a7d1a27d609b487acf42b44a363692a5326866ea0648855b4c4e6d8adaf35b81cdbc462be16c6fd75da3119d98e81e04337799eabb880408b", "358d8c4382992849a764438e02b1c45c2ca4e86bbcfe10fd5b963f3610012bc9"},
		{[]uint32{h + 44, h + 283, h + 2, 0, 1}, "00e8a72836b4a1f729a2f7e85f375d1584e39ea8ab8cfb72f6b7a23ef09a934da9a7d81def1cb7a06b81b31b4ab8726c1af90fb3be287f500f6147b41132ac38a0456285f909ef4ed79edadd1c8eec884d418bef891c83670287cb555040d7d9", "1f0f75fbbca12b22523973191061b2f96522740e139a3420c730717ac5b0dfc0"},
		{[]uint32{h + 44, h + 283, h + 3, 0, 0}, "d09fce5c98494bb76ddde59c64b10cb9180334e6022d5446ab87bb13ba30fa4fab2365a9eefc187fc2bdca40f46dd0b6556342f41ce8d1781336d9d135874c514b07ff453850dcc8df10345d1e17460216005532351a36616e84ecf845f03d34", "f035316f915b342ea5fe78dccb59d907b93805732219d436a1bd8488ff4e5b1b"},
		{[]uint32{h + 44, h + 0, h + 0, 0, 0}, "70b91d1dbcf9cbb4486fddbececa0dcd2b898cfb0ce676fc1e18ce6fba169d4f040706f4c965b6f0a72683332c64f4420c422c760fd8bc574a8886fd79edd8b98c3d61188964a420564560ef79219fc69df4279ecc71031df2fe53092feb9563", "ff8b1863ef5e40d0a48c245f26a6dbdf5da94dc75a1851f51d8a04e547bd5f5a"},
		{[]uint32{h + 44, h + 0, h + 0, 0, 1}, "1004d0dbfcc3ba84a005226629f542dde8f9c7679798b888fa661cdfa048834e9bd15949b14e12668114e91851b7ce629c354bb4228b31496b0e65f4b9c20e62fcfd18dcc56550b7798bb5faf1054f1fcda60451cf3a03fd95f1379eeb0297b8", "2b46c2af0890493e486049d456509a0199e565b41a5fb622f0ea4b9337bd2b97"},
		{[]uint32{h + 44, h + 0, h + 0, 0, 2}, "384db2b6e652e7d7022fd1388ec16a3765bd5d6b5e88be10df092eeafa05cd4e60e018b9409664bbdf645ed32642d506ef1f83c5bde2b963d4c1f8cc475b71ee1cab705ce60267c12d9ddf08aee97129e5d8e3c3ff7f3207267b779c355b4de0", "2713f135f19ef3dcfca73cb536b1e077b1165cd0b7bedbef709447319ff0016d"},
	}
	khovratovich := []vec{
		{[]uint32{h + 44, h + 283, h + 0, 0, 0}, "80102bb98faac3fd1789c2c6c559d3715cd9cac228d6d4b0f76a2346eaec8f4601ae14284089243e936be91b2823cc142f753135eaff1bae20d3eec77870c5449f92c790d7abaee0e00a4ec1fb78a1d438e8ccf7c2bad9a018a5bf9a5d510075", "62fe832b7ad10544be8337a670435e5064ae4a66e77bd78909765b46b576a6f3"},
		{[]uint32{h + 44, h + 283, h + 0, 0, 1}, "e85753ef080f08c803cc262f55608087d1a7bb7441ed9fb49c0db527e7ec8f460f12a9fe7388ee2b208984d0ef5a0f305650833e8317a3caa3ced7a9665737ce665fa7ba3dddf6bd6c092b0ea091b6062d085ceea30e521d422fd04e5a2f4551", "530461002eaccec0c7b5795925aa104a7fb45f85ef0aa95bbb5be93b6f8537ad"},
		{[]uint32{h + 44, h + 283, h + 0, 0, 2}, "10c5c957f286e57057159a0192a371ea9a2b2a13dc329b96315c937febec8f46637904af2f161b8762d5ac265e53e87d9ffdd05bac2b74d95c74ae6947cb9b2a9002f399f1d754523898643cbe32b05bbb7e6fca6b46ffa6935fa3026b20a493", "2281c81bee04ee039fa482c283541c6ab06c8324db6f1cc59c68252e1d58bcb3"},
		{[]uint32{h + 44, h + 283, h + 1, 0, 0}, "78ac4eed7f4240a917024c81efb7943d97b568451bab7411bb41c0b1e6ec8f46be0fb00d32d534aa12d88892e2235b32915db07fd4f6885a114f945ee323cb80242d3aea41d4b42e7fc6ac4c18ef928555130d260a7868eb1dcea76baeb3c1e4", "9e12643f6c0068dcf53b04daced6f8c1a90ad21c954a66df4140d79303166a67"},
		{[]uint32{h + 44, h + 283, h + 2, 0, 1}, "c018d31c0e50d114050e43eb1fd992b5785c9ed8bc8d002eb50141e7efec8f46ab9f28e754f0f69236085aab08e129f767ba3ec1552bd4ee5d0e39bcf3a17e9515cd142cf6b0ee617749968470be5e370ad8d302f7764bbb53dadd3a303c11ed", "8a5ddf62d51a2c50e51dbad4634356cc72314a81edd917ac91da96477a9fb5b0"},
		{[]uint32{h + 44, h + 283, h + 3, 0, 0}, "003d917ace754d61099c5d2ba1c6cdef3a2c683bf253dba1b79503c7ebec8f46f0ffc0f4ca053a1edd33eb6dbdb53cade78cfc4f762d9b751bdbb0958b2d5e47dc95c15c22bf9bcab4fcf884d5489e4b8e2f3d5dc79a895ee41cede75428c5a2", "2358e0f2b465ab3e8f55139d8316654d4be39ebb22367d36409fd02a20b0e017"},
		{[]uint32{h + 44, h + 0, h + 0, 0, 0}, "b8e1f7364bb0c7e04259ba54b3b4205e655da6260d0945955c655ca1e3ec8f46566c25ae584a598f5538bc1125db0374a46e73cf2c0b9a7e01c27c88fa3686bcbc6ba8649a131a8d730dfc3c77ebd7d5214f18d80ab16a3362e4f3c1293857cb", "b6d7eea5af0ad83edf4340659e72f0ea2b4566de1fc3b63a40a425aabebe5e49"},
		{[]uint32{h + 44, h + 0, h + 0, 0, 1}, "e89fcb676280e1d81e17a506ab7f5acd31f8fa65d5d417a036eb07cee4ec8f466a471d5f3886f98460869ce28cedef7154dc639a669218ebbf9bb0088ca0f8e803df34c23ab4f0a2fdbb86235f1cb4c540f5c7674e5d45d4661e7e159816fd9b", "b5cec676c5a2129ed1be4223a2702439bbb2462fd77b43f27e2f79fd194a30a2"},
		{[]uint32{h + 44, h + 0, h + 0, 0, 2}, "30edb5d785bdf343523f5ec498c867d6b79c53be5ac566e36e3cccd3e8ec8f46a64042c2a0dd05ecb41ef93eb5790c6ec38fa9186c668433cc509f6f87d32b0c47d06b42463fb520045da406fff183814c22c021659e1af176ebe3f6eca59aa2", "435e5e3446431d462572abee1b8badb88608906a6af27b8497bccfd503edb6fe"},
	}
	for _, set := range []struct {
		g    int
		vecs []vec
	}{{gPeikert, peikert}, {gKhovratovich, khovratovich}} {
		for _, v := range set.vecs {
			k, err := xhdDerive(root, v.path, set.g)
			if err != nil || hex.EncodeToString(k[:]) != v.xprv {
				t.Fatalf("g=%d %v: private key differs (%v)", set.g, v.path, err)
			}
			pub, err := baseNoclamp(k[:32])
			if err != nil || hex.EncodeToString(pub[:]) != v.pub {
				t.Fatalf("g=%d %v: public key %x (%v)", set.g, v.path, pub, err)
			}
		}
	}

	// The Address context through the signer's own entry point.
	if pub, err := xhdPublicKey(root, 2, 1); err != nil || hex.EncodeToString(pub[:]) != "1f0f75fbbca12b22523973191061b2f96522740e139a3420c730717ac5b0dfc0" {
		t.Fatalf("xhdPublicKey(2, 1) = %x (%v)", pub, err)
	}

	// Kotlin's fixed signature (XHDWalletAPITest.kt, simpleSignDataTest):
	// Khovratovich, m/44'/283'/0'/0/0.
	k, err := xhdDerive(root, []uint32{h + 44, h + 283, h + 0, 0, 0}, gKhovratovich)
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte(`{"text":"Hello, World!"}`)
	sig, err := xhdRawSign(k, msg)
	if err != nil || hex.EncodeToString(sig) != "890df7a27330e9bcbc5107a79efafc428a1e034158d15cfa2b0d3cc12caf575d3c49f391aa26d6981d363d6df118eeba9f2d950f8d4576a21f94a2dd1d9ce201" {
		t.Fatalf("signature %x (%v)", sig, err)
	}

	// The library's overflow test: 19 more /0 levels below m/44'/283'/0'/0/0
	// are fine, the 20th reaches 2^255.
	path := []uint32{h + 44, h + 283, h + 0, 0, 0}
	for range 19 {
		path = append(path, 0)
	}
	if _, err := xhdDerive(root, path, gPeikert); err != nil {
		t.Fatal(err)
	}
	if _, err := xhdDerive(root, append(path, 0), gPeikert); err != errTooDeep {
		t.Fatalf("20th level: %v", err)
	}
}

func TestXHDEdges(t *testing.T) {
	if _, err := xhdAddressPath(hardened, 0); err == nil {
		t.Fatal("hardened account accepted")
	}
	if _, err := xhdAddressPath(0, hardened); err == nil {
		t.Fatal("hardened index accepted")
	}
	root := xhdRoot(bip39Seed(strings.Fields(salonPhrase), ""))
	if _, err := xhdSignData(root, hardened, 0, nil); err == nil {
		t.Fatal("signed with a hardened account number")
	}
	if _, err := xhdSignTransaction(root, 0, 0, []byte("MX")); err == nil {
		t.Fatal("signed a transaction without the TX tag")
	}
	if _, err := baseNoclamp(make([]byte, 32)); err == nil {
		t.Fatal("zero scalar accepted")
	}
	// The order of the group, and 2^255 + 0 (bit 255 is cleared), are zero too.
	L := unhex(t, "edd3f55c1a631258d69cf7a2def9de1400000000000000000000000000000010")
	if _, err := baseNoclamp(L); err == nil {
		t.Fatal("L accepted")
	}
	top := make([]byte, 32)
	top[31] = 0x80
	if _, err := baseNoclamp(top); err == nil {
		t.Fatal("2^255 accepted")
	}
	if _, err := xhdPublicChild(make([]byte, 64), hardened, gPeikert); err == nil {
		t.Fatal("public derivation of a hardened index accepted")
	}
	// The same signature twice: signing is deterministic.
	a, _ := xhdSignData(root, 0, 0, []byte("x"))
	b, _ := xhdSignData(root, 0, 0, []byte("x"))
	if !bytes.Equal(a, b) {
		t.Fatal("signatures differ")
	}
}
