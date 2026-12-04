// lute-airgap-release makes and checks release signatures. Run it through
// signer/release-tool.sh, from the repository root:
//
//	keygen -public release/lute-airgap.pub -secret <path outside the repo>
//	sign   -key-env NAME | -key-file PATH  -kind KIND  -version V  FILE...
//	verify -public PATH  -kind KIND  [-version V]  FILE...
//
// sign writes FILE.minisig next to each file. KIND is lute-airgap-stick or
// lute-airgap-stick-update. The signatures are minisign's, so users can also check
// a download with: minisign -Vm FILE -P <public key>
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen(os.Args[2:])
	case "sign":
		err = sign(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "lute-airgap-release:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: lute-airgap-release keygen|sign|verify [flags] (see the source for details)")
	os.Exit(2)
}

func keygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	public := fs.String("public", "", "where to write the public key")
	secret := fs.String("secret", "", "where to write the secret key (keep it out of the repository)")
	fs.Parse(args)
	if *public == "" || *secret == "" {
		return errors.New("keygen needs -public and -secret")
	}
	for _, path := range []string{*secret, *public} {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s exists; refusing to overwrite a key", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	}
	sk, err := release.GenerateKey()
	if err != nil {
		return err
	}
	if err := os.WriteFile(*secret, []byte(sk.File()), 0o600); err != nil {
		return err
	}
	// Both halves or neither: a secret key without its public half is of
	// no use, and would block the next attempt.
	if err := os.WriteFile(*public, []byte(sk.Public().File()), 0o644); err != nil {
		os.Remove(*secret)
		return err
	}
	fmt.Printf("Key %s\n  public: %s\n  secret: %s\n", sk.Public().IDString(), *public, *secret)
	return nil
}

func checkKind(kind string) error {
	if kind != release.KindImage && kind != release.KindUpdate && kind != release.KindAndroid {
		return fmt.Errorf("-kind must be %s, %s or %s", release.KindImage, release.KindUpdate, release.KindAndroid)
	}
	return nil
}

func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	keyEnv := fs.String("key-env", "", "environment variable holding the secret key")
	keyFile := fs.String("key-file", "", "file holding the secret key")
	kind := fs.String("kind", "", "what is being signed")
	version := fs.String("version", "", "the release version")
	fs.Parse(args)
	if err := checkKind(*kind); err != nil {
		return err
	}
	if *version == "" || strings.ContainsAny(*version, " \r\n") {
		return errors.New("sign needs -version")
	}
	var text string
	switch {
	case *keyEnv != "":
		text = os.Getenv(*keyEnv)
		if text == "" {
			return fmt.Errorf("$%s is empty", *keyEnv)
		}
	case *keyFile != "":
		raw, err := os.ReadFile(*keyFile)
		if err != nil {
			return err
		}
		text = string(raw)
	default:
		return errors.New("sign needs -key-env or -key-file")
	}
	sk, err := release.ParseSecretKey(text)
	if err != nil {
		return err
	}
	for _, path := range fs.Args() {
		msg, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sig, err := sk.Sign(msg, *kind+" "+*version)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path+".minisig", sig, 0o644); err != nil {
			return err
		}
		fmt.Printf("signed %s with key %s\n", filepath.Base(path), sk.Public().IDString())
	}
	return nil
}

func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	public := fs.String("public", "", "the public key file")
	kind := fs.String("kind", "", "what was signed")
	version := fs.String("version", "", "the version it must claim")
	fs.Parse(args)
	if err := checkKind(*kind); err != nil {
		return err
	}
	raw, err := os.ReadFile(*public)
	if err != nil {
		return err
	}
	pk, err := release.ParsePublicKey(string(raw))
	if err != nil {
		return err
	}
	for _, path := range fs.Args() {
		msg, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sig, err := os.ReadFile(path + ".minisig")
		if err != nil {
			return err
		}
		v, _, err := release.Check([]release.PublicKey{pk}, *kind, msg, sig)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if *version != "" && v != *version {
			return fmt.Errorf("%s: signed as version %s, not %s", path, v, *version)
		}
		fmt.Printf("%s: good signature, %s %s, key %s\n", filepath.Base(path), *kind, v, pk.IDString())
	}
	return nil
}
