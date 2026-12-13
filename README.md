# Lute Airgap

A USB stick that turns any PC into an offline signing device for
[Lute](https://lute.app), the Algorand wallet. Keys, including post-quantum
Falcon-1024 keys that hardware wallets do not yet support, are created and
kept on a computer with no way to reach a network; only signatures leave it.

The same signer also ships as an Android app for a phone kept offline,
which trades the stick's kernel-level airgap for convenience: requests and
signatures cross as animated QR codes. The
[security model](technical/security-model.md#the-phone) compares the two.

This README is for developers. **If you want to use Lute Airgap, read the
[user documentation](https://airgap.lute.app)** (source in
[docs/](docs/)).

## How it fits together

```text
  Online computer                               Offline computer
  running Lute                                  booted from the Lute Airgap stick

  build transaction  ── request file ──▶  review on screen, sign
                        (transfer stick)
  send to network    ◀── signed file ───  keys never leave
```

- **The image** is a Linux kernel with its root filesystem linked in, placed
  on a FAT32 EFI partition as `EFI/BOOT/BOOTX64.EFI`, plus a small ext4
  partition (`LUTEKEYS`) for the encrypted keystore. It boots on 64-bit
  UEFI PCs with Secure Boot off.
- **The kernel** is built with `CONFIG_NET` off, so it has no networking
  code and cannot create a socket of any kind. It has no network, radio,
  SATA, NVMe or SD drivers, no loadable modules, no swap and no core dumps.
  The build refuses to produce an image if the resolved configuration says
  otherwise ([post-build.sh](os/external/board/lute-airgap/post-build.sh)).
- **Userspace** is BusyBox for start-up and one statically linked program,
  the signer. There is no interpreter, package manager or shell prompt.
- **The signer** is a full-screen terminal program in Go. It checks the
  airgap at every start, keeps keys under Argon2id and AES-256-GCM, decodes
  and explains every transaction before signing, and mounts the transfer
  stick itself through system calls.
- **Lute** adds an "Airgap" account type that holds only an address,
  saves a request file to the transfer stick and reads it back once the
  device has signed it.
- **The npm package** [`@galaxypay/lute-airgap`](js/) is the wallet side of
  that exchange, for Lute and any other wallet: the file format, the
  animated QR transfer, a signing session, browser transports, and an
  adapter that lets the Algorand Foundation keystore sign with an airgapped
  key through `key.store.sign`.

The threat model, each defense with the file that implements it, and the
known limits are in the [security model](technical/security-model.md). The
files exchanged with a wallet are specified in
[file-format.md](technical/file-format.md).

## Repository layout

| Path                     | What                                                            |
| ------------------------ | --------------------------------------------------------------- |
| [signer/](signer/)       | The signer (Go).                                                |
| [os/](os/)               | The bootable image: a Buildroot external tree, built in Docker. |
| [android/](android/)     | The Android app (Kotlin, Compose), built in Docker.             |
| [js/](js/)               | The npm package for wallets (TypeScript), tested in Docker.     |
| [technical/](technical/) | Security model and file format.                                 |
| [docs/](docs/)           | User documentation, published with GitHub Pages.                |

Inside `signer/internal/`:

| Package    | What                                                                   |
| ---------- | ---------------------------------------------------------------------- |
| `app`      | The screens and their order. Driven end to end by a scripted terminal. |
| `tui`      | Full-screen widgets, key parsing, console font switching.              |
| `platform` | Appliance or development machine: airgap check, mounting, keyboards.   |
| `keys`     | Mnemonics, derivation and signing: Falcon-1024, Ed25519 and xHD.       |
| `keystore` | The encrypted key file.                                                |
| `entropy`  | Seed generation: kernel generator plus key-press timings.              |
| `review`   | Turns a request into what the user reads, with warnings.               |
| `format`   | The request, signed and accounts files.                                |
| `release`  | Release signatures (minisign format) and update checks.                |
| `interop`  | Golden files shared with the npm package's tests.                      |

## Supported keys

| Type                        | In Lute  | Mnemonic        |
| --------------------------- | -------- | --------------- |
| Falcon-1024 (deterministic) | Falcon25 | 25 words        |
| Ed25519                     | Algo25   | 25 words        |
| Ed25519, HD (xHD, ARC-52)   | HD       | 24 words, BIP39 |

The stick and the phone name each type as Lute does.

For Falcon-1024 and Ed25519 keys, the signer uses the official
[Algorand Go SDK](https://github.com/algorand/go-algorand-sdk), which links
the reference Falcon implementation,
[algorand/falcon](https://github.com/algorand/falcon). Lute and the npm
package use the JavaScript SDK and a WebAssembly build of the same Falcon
code. xHD keys, derived along m/44'/283'/account'/0/index from a 24-word
phrase, go through [xhd.go](signer/internal/keys/xhd.go), a port to Go of
the parts of
[@algorandfoundation/xhd-wallet-api](https://github.com/algorandfoundation/xHD-Wallet-API-ts)
that make keys and sign, so the signer needs no JavaScript runtime. Tests
hold the sides together:

- fixed vectors: one seed must give the same recovery phrase, Falcon address
  and Ed25519 address on both sides
  ([keys_test.go](signer/internal/keys/keys_test.go));
- the xHD port must match, byte for byte, keys and signatures made by two
  versions of the library (1.0.3 on libsodium, and 2.0.0-canary.3, which
  Lute uses), which agreed with each other on every value, as well as the
  library's published vectors
  ([xhd_test.go](signer/internal/keys/xhd_test.go)).
  [testdata/gen](signer/internal/keys/testdata/gen/) remakes those vectors;
- a round trip: a request written by the npm package is signed by the
  signer, and the package's tests verify the signatures it wrote
  ([interop_test.go](signer/internal/interop/interop_test.go)). Its header
  says how to regenerate the fixtures when the format changes.

## Building

Requires only Docker. On Windows, run the scripts from Git Bash or WSL.

```sh
# Test and build the signer (Go runs inside a container):
signer/go.sh vet ./...
signer/go.sh test ./...
signer/build.sh             # -> signer/dist/lute-airgap-signer (static, ~7 MB)

# Type-check, test and build the npm package (Node runs inside a container):
js/test.sh                  # -> js/dist

# The bootable image:
os/build.sh                 # -> os/output/lute-airgap.img
os/build.sh test            # test image, booted and driven in QEMU
os/build.sh shell           # a shell in the build container

# Everything release.yml checks before a release, cheapest first:
./check.sh                  # ends with os/build.sh test (slow)
./check.sh --quick          # all but the image boot test
```

The first image build downloads and compiles a kernel and takes 15 to 30
minutes; later builds take a minute or two. Build state is kept in the
`lute-airgap-build` Docker volume.

`os/build.sh test` builds a variant that also shows the signer on the
serial port and also trusts a test release key
([os/test/release-test.pub](os/test/release-test.pub), whose secret half is
committed on purpose). It boots the image five times in QEMU with a network
card attached and drives it through first run, account creation, export,
unlock, signing, installing an update signed with the test key, and starting
the updated stick ([boot_test.py](os/test/boot_test.py)). Release images
have no serial console, and the image build refuses to make one whose signer
trusts the test key.

### Running the signer without the stick

`signer/dist/lute-airgap-signer` runs in any Linux terminal. Without
`LUTE_AIRGAP_APPLIANCE=1` it starts in development mode, says so on every
screen, and keeps its keys and a stand-in transfer stick under `.dev/` (or
`$LUTE_AIRGAP_DEV_DIR`). Text size (F2) can only be changed on a Linux virtual
console.

### Writing the image

Write `os/output/lute-airgap.img` to a USB stick with
[balenaEtcher](https://etcher.balena.io/) or `dd`.

## Releasing

Work happens on `dev`. CI does not run on pushes to `dev`, so run
`./check.sh` locally before merging: it runs what release.yml checks before
a release, the signer and docs site builds that CI runs on a pull request,
and fails if `signer/VERSION` is already released. It warns when the npm
package changed but its version is already out, which npm.yml would
otherwise skip without failing. A pull request
that touches only the npm package (`js/`) or documentation (`docs/`, any
Markdown file) needs no new version and releases no image or app
([version-exempt.sh](.github/version-exempt.sh)). To release,
bump `signer/VERSION` and merge a pull request from `dev` into `main`; CI on
that pull request runs the quick checks (the version, the signer, the npm
package and the app tests), but not the image boot test. The
full suite ([ci.yml](.github/workflows/ci.yml)) can also be run by hand from
the Actions tab. On the merge, [release.yml](.github/workflows/release.yml)
runs the signer tests, the app tests and the boot test, builds the release
image and the app, and only if all of it passes signs them, tags the
commit `v<version>`, and attaches everything to a draft release for a
maintainer to publish.

The work is split so that code from outside this repository stays away
from the keys and, where it can, from what gets signed:

- `test` runs every check (Go, the npm package, the app's tests) in a
  workspace that is thrown away. Test-only downloads, such as npm packages
  and the Android files Robolectric fetches for itself, never touch the
  tree a release is built from.
- `image` and `android` build from fresh checkouts with no secrets, and
  upload what they built, unsigned.
- `sign` is the only job that is given the keys, and runs only if the
  other three passed. It takes the two builds' files by name into separate
  directories, so one build cannot replace the other's output. It builds
  two toolchain images (Go, pinned by digest; the Android image, whose JDK
  and build-tools are pinned by version only) and this repository's Go
  signing tool, all before any key is in reach. A key is then given only
  to a container with no network: `apksigner` sees just the APK and an
  empty output directory, and the signing tool sees the repository
  read-only.
- `publish` checks nothing out, and tags through GitHub's API.

What this does not cover: a Gradle plugin or a Buildroot download that
went bad can still shape the file a build job hands over, and that file
is then signed. Before publishing the draft, check its APK against a
build of your own with `android/build.sh verify-apk`. The stick image
cannot be checked that way yet, because its build is not reproducible.

Restrict the `release` environment to the `main` branch and add required
reviewers, so a key is only used for a merge a maintainer let through.

The files:

| File                                  | What                                                             |
| ------------------------------------- | ---------------------------------------------------------------- |
| `lute-airgap-android-<v>.apk`         | The Android app, to sideload. Never published in a store.        |
| `lute-airgap-android-<v>.apk.minisig` | Its signature.                                                   |
| `lute-airgap-android-update-<v>.tar`  | The app's update: the APK and its signature, in a tar.           |
| `lute-airgap-stick-<v>.img`           | The stick image, for a new stick.                                |
| `lute-airgap-stick-<v>.img.minisig`   | Its signature.                                                   |
| `lute-airgap-stick-update-<v>.tar`    | The stick's update: the system file and its signature, in a tar. |
| `lute-airgap-stick-sources-<v>.tar`   | Licenses and source of the open-source parts in the stick image. |

Each name says which device the file is for, and the update files say
`update`, so the assets sort into the phone's and the stick's. The draft's
notes carry the same table for users.

The update tars are made by [os/pack-update.sh](os/pack-update.sh) and hold
exactly the payload and its `.minisig`. The device reads them without
unpacking them on the stick.

### The npm package

`@galaxypay/lute-airgap` is versioned apart from the signer, in
[js/package.json](js/package.json). On a merge into `main` whose package
version has not been released yet, [npm.yml](.github/workflows/npm.yml)
type-checks, tests and builds it, stages it on npm with provenance, and tags
the commit `js-v<version>`. A staged version is not installable until a
maintainer approves it with 2FA, in the package's stage queue on npmjs.com or
with `npm stage approve <stage-id>` (`npm stage list` gives the id). To
release:

1. Bump the version in `js/package.json` and merge into `main`.
2. When `npm.yml` has passed, approve the staged version.

The tag marks a version as staged, so a later merge does not stage it again.
If you reject a staged version, delete its tag or bump the version to stage
another.

It uses npm trusted publishing, so no npm token is stored. Setting it up,
once:

1. Publish the first version by hand (`cd js && npm publish --access public`)
   and tag it `js-v<version>`: a trusted publisher can only be added to a
   package that exists.
2. On npmjs.com, in the package's settings, add a trusted publisher:
   GitHub Actions, repository `GalaxyPay/lute-airgap`, workflow `npm.yml`,
   environment `release`. Leave `npm publish` and `npm dist-tag` unchecked,
   so it can only stage.
3. Set the package to require two-factor authentication and disallow tokens.

`npm.yml` builds, tests and packs the package in a job with no publishing
identity; only the `stage` job gets one, and it runs npm on the packed file
with scripts off, never `pnpm install`.

### Gradle dependencies

Gradle checks every plugin and library that it downloads against the SHA-256
in [verification-metadata.xml](android/app/gradle/verification-metadata.xml)
and fails on any it does not list. After changing a dependency in
`android/app/build.gradle.kts`, run `android/build.sh gradle-verify` and
review the diff before committing it: a new version should add entries, and
a hash that changed for a version that did not is an artifact that was
swapped. Robolectric, the test library, fetches Android's own jars by
itself when the tests run, outside this check; that is why the release
workflow runs the tests in a job apart from the one that builds the APK.

### Release signatures

Signatures are [minisign](https://jedisct1.github.io/minisign/)'s (Ed25519
over BLAKE2b-512), so users can check a download with the standard tool:

```sh
minisign -Vm lute-airgap-stick-0.4.0.img -p release/lute-airgap.pub
```

The trusted comment, which the signature covers, names the file's kind and
version (`lute-airgap-stick 0.4.0`, `lute-airgap-stick-update 0.4.0`), so an
image signature cannot pass as an update or another version.

The public keys in `release/*.pub` are built into the signer
([signer/build.sh](signer/build.sh)). The device installs an update only if
it is signed by one of them and is newer than the running version, and
writes the bytes it checked, unpacked from the tar in memory, not a second
read of the file
([update.go](signer/internal/app/update.go)). The new system file is
written beside the old one, read back, and renamed over it, so a failure
before the rename leaves the old system in place; the
[security model](technical/security-model.md) says what a power cut at the
rename itself can do. The keys partition is never touched,
so a new version must keep reading the keystore format of every earlier
one.

Setting up the key, once:

```sh
signer/release-tool.sh keygen -public release/lute-airgap.pub -secret ../lute-airgap-release.key
```

Commit `release/lute-airgap.pub`. Put the whole secret key file in the
secret `LUTE_AIRGAP_SIGNING_KEY` of the `release` environment (an
environment secret, not a repository secret, which every job of every
workflow could read; add required reviewers to the environment), keep an offline backup, and
delete other copies. The secret is not password protected, because the
workflow must use it unattended.

To replace the key, add the new public key beside the old one in
`release/`, and publish a release signed with the old key. Every stick that
installs it then trusts both, and later releases can be signed with the new
key alone. If the old key leaks, sticks still on older versions trust it,
so tell users to make new sticks from the new image.

### Android app signing

Android installs an update over the app only if the new APK is signed with
the same key as the installed one, so this key signs every release for
good: if it is lost, no update can ever install, and uninstalling deletes
the keys on the phone. It is separate from the release key above, which
the app checks before it installs an update at all.

The APK is built unsigned and reproducibly (`android/build.sh release`):
the same commit gives the same bytes. It is then signed with APK Signature
Scheme v2 and v3 only, which leave the zip entries as built, so anyone can
check that a published APK is this source, signed with the release key:

```sh
android/build.sh verify-apk lute-airgap-android-0.11.0.apk
```

That rebuilds the APK from the checked-out source (check out the release's
tag first), and compares every entry, in order, after checking the
signing certificate against `release/lute-airgap-apk.sha256`.

Setting up the key, once:

```sh
android/build.sh apk-keygen ../lute-airgap-apk.p12
```

It asks for a password, and writes the certificate's SHA-256 to
`release/lute-airgap-apk.sha256`; commit that. Put the base64 of the key
file (`base64 -w0 ../lute-airgap-apk.p12`) in the secret
`LUTE_AIRGAP_APK_KEY` and its password in `LUTE_AIRGAP_APK_KEY_PASSWORD`,
both in the `release` environment, keep an offline backup of the file and
its password, and delete other copies. The phone's Device status screen
shows the certificate's SHA-256, for users to compare with the published
one.

## Documentation site

`docs/` is a [VitePress](https://vitepress.dev) site. `.github/workflows/docs.yml`
builds it on every change and publishes it to GitHub Pages from `main`
(Settings > Pages > Source: GitHub Actions). To preview it locally, run
`pnpm install` and `pnpm dev` in `docs/`. The two devices' unlock
screens, the triskelion icons and the link-preview image in `docs/public/`
are drawn from the signer's own unlock screen and `banner.go`, and from the
app's layout and logo drawables: after changing any of them, or the
version, run `docs/graphics/build.sh` and commit what it redraws. It is
written for people who will use the
stick or the phone, not build them: keep source links and jargon out of it and put
technical material in `technical/`.

## Status

Tested, not audited. The signer and the Lute integration are covered by
automated tests, the Android app by UI tests, and the image by a QEMU boot
test that sets up a stick, signs a request and installs an update. Nothing
here has had an independent security review, and the image has been tried
on few real computers. Known gaps are listed in the
[security model](technical/security-model.md#limits). To report a security
problem, see [SECURITY.md](SECURITY.md).

## License

Copyright © 2026 Galaxy Pay, LLC.

[AGPL-3.0](LICENSE.md), the same as Lute, except the npm package in
[js/](js/), which is [MIT](js/LICENSE) so that any wallet can use it. The
stick image and the app also contain open-source software under other
licenses: see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
