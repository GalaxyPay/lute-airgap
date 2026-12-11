# CLAUDE.md

Guidance for Claude Code in this repository. It is a map, not a copy of the
README: follow the links for detail.

## Preferences live in three places

1. **This file**: project conventions, for everyone.
2. **`CLAUDE.local.md`** (gitignored, may not exist): the maintainer's
   personal and machine-specific preferences, such as commit attribution and
   Windows shell quirks. Claude Code loads it automatically; when it exists,
   it overrides this file.
3. **Auto-memory**, under `~/.claude/projects/<this path>/memory/`
   (`MEMORY.md` is the index). Claude Code loads it in the main session only,
   not in subagents, worktrees or other checkouts. Once a preference is
   settled, move it into one of the files above.

A subagent sees this file but no memory, so put any preference it needs in
its prompt.

## What this is

Lute Airgap is an offline signer for [Lute](https://lute.app), the Algorand
wallet. It ships as a bootable USB stick (Linux with `CONFIG_NET` off, and
one static Go program) and as an Android app for a phone kept offline. The
wallet sends a request file (over a transfer stick or animated QR codes),
the device shows what the request does, signs it, and sends the signatures
back. Read [README.md](README.md) first: it covers the architecture, the
repository layout, building and releasing.

| Path         | What                                                         | Language           |
| ------------ | ------------------------------------------------------------ | ------------------ |
| `signer/`    | The signer: the stick's terminal app and the phone's core    | Go (cgo for Falcon)|
| `os/`        | The bootable image: Buildroot external tree, QEMU boot test  | shell, Python      |
| `android/`   | The Android app (Compose)                                    | Kotlin             |
| `js/`        | `@galaxypay/lute-airgap`, the wallet side, MIT-licensed      | TypeScript         |
| `technical/` | Security model and file format (the spec)                    | Markdown           |
| `docs/`      | User docs site (VitePress), airgap.lute.app                  | Markdown           |
| `release/`   | Public keys built into the signer; APK certificate hash      |                    |

### How the signer is split

- `signer/internal/core`: the decisions every front end must make the same
  way (which reviews need extra confirmation, signing a reviewed request,
  whether to install an update). Both front ends call it.
- **Stick front end**: `cmd/lute-airgap-signer` → `internal/app` (screens,
  driven end to end by a scripted terminal in tests) → `internal/tui`,
  `internal/platform` (airgap check, mounting; appliance mode versus
  development mode).
- **Phone front end**: `signer/mobile` is built with gomobile into
  `android/app/libs/signer.aar`. Structured results cross as JSON (the
  `*JSON` types). Kotlin reaches it only through `Backend.kt`, which has a
  fake for UI tests.
- Shared packages: `keys` (Falcon-1024, Ed25519, xHD/BIP-39), `keystore`,
  `entropy`, `review` (turns a request into what the user reads, with
  warnings), `format` (the files), `qrstream` (the `LA1` QR fountain code),
  `release` (minisign signatures and update checks), `wordlist`, `testutil`.

## Invariants: don't break these

- **Go decides, Kotlin lays out.** The Android UI makes no security
  decisions: airgap policy, auto-lock, passphrase rules, what is safe to
  show, and what gets signed all live in Go (`signer/mobile`,
  `internal/core`). Seeds and the master key never leave Go. See
  [security-model.md, "Go decides, Kotlin lays out"](technical/security-model.md).
- **Old keystores must stay readable.** Updates never touch the keys
  partition, so each version must read the keystore format of every earlier
  one.
- **Two implementations, one contract.** The file format and the QR scheme
  are implemented in Go and again in `js/`, and shared golden files keep the
  two in step:
  - format or signing changes: `signer/go.sh test ./internal/interop/ -update`,
    then `js/test.sh` (see the header of `interop_test.go`);
  - QR changes: `signer/internal/qrstream/testdata/vectors.json`, read by
    `js/src/qr.ts`'s tests;
  - xHD vectors come from `signer/internal/keys/testdata/gen/`.
  When the format changes, update [technical/file-format.md](technical/file-format.md).
- **The test release key must never reach a release.** The secret half of
  `os/test/release-test.pub` is committed on purpose, and the image build
  refuses a release image whose signer trusts it. Keep that check.
- **Security docs follow the code.** [technical/security-model.md](technical/security-model.md)
  names the file that implements each defense; update it when a defense
  changes or moves.
- **Addresses are shown whole.** Never split an Algorand address into groups
  of four (or any groups) on the stick, the phone or in the docs.

## Commands

Everything runs in Docker; the host needs only Docker and bash. On Windows,
use Git Bash. Each tool mounts `signer/` as its working directory, so Go
package paths are relative to `signer/`.

| Command                                         | Cost         | Notes                                   |
| ----------------------------------------------- | ------------ | --------------------------------------- |
| `signer/go.sh test ./...`                       | fast         | `./internal/keys/ -run TestName` for one |
| `signer/go.sh vet ./...`                        | fast         |                                         |
| `signer/go.sh run cmd/gofmt -l .`               | fast         | CI fails on unformatted Go              |
| `signer/build.sh`                               | fast         | `signer/dist/lute-airgap-signer`        |
| `js/test.sh`                                    | medium       | typecheck, vitest, tsdown               |
| `js/test.sh pnpm <script>`                      | medium       | any command in `js/`                    |
| `android/build.sh app-test`                     | slow         | Robolectric UI tests                    |
| `android/build.sh app-dev`                      | slow         | dev APK (`app.lute.airgap.dev`)         |
| `os/build.sh test`                              | **very slow** | image plus QEMU boot test              |
| `./check.sh --quick` / `./check.sh`             | slow / very slow | what CI and release.yml check      |

**Ask before running `os/build.sh`** (any mode) or the full `./check.sh`:
an image build takes many minutes, longer when the kernel config changes.
Finish and test the signer, js and docs changes first, then ask. Go and js
tests need no permission.

Running the signer outside the stick: `signer/dist/lute-airgap-signer` in any
Linux terminal starts in development mode, with state under `.dev/`.

## Versions and branches

- Work happens on `dev`; a pull request from `dev` into `main` releases.
  CI does not run on pushes to `dev`.
- `signer/VERSION` is the version of the stick and the app together. A
  change outside `js/`, `docs/` and `*.md` needs a new version before it
  merges ([version-exempt.sh](.github/version-exempt.sh)).
- `js/package.json` versions the npm package on its own.
- After changing the signer's unlock screen, `internal/app/banner.go`, the
  app's layout or logo drawables, or the version, run
  `docs/graphics/build.sh` and commit what it redraws.
- After changing the signing screens of the stick or the app, run
  `docs/demo/build.sh` and commit what it redraws in `docs/public/demo/`:
  the docs' animated demo (`<AirgapDemo>`) is made from them. It reads
  Lute's source from `../lute` (or `$LUTE`) for Lute's screens.
  `docs/demo/export.sh` records the demo as MP4s, which are not committed.

## Writing conventions

- **American English** everywhere: code, comments, UI text, docs, commits
  (color, behavior, canceled, recognize).
- **Comments and docs use plain, concrete prose.** Most files open with a
  comment that says what the file is for and why; keep it accurate when
  you change the file.
- **Commit messages**: a short subject, often prefixed by area (`signer:`,
  `android:`, `js:`, `docs:`, `release:`, `keys:`), naming any version bump
  (`...; signer 0.15.0, js 0.2.0`). The body is prose that explains what
  changed and why, wrapped at about 72 columns.
- **`docs/` is for people who use the devices**, not for developers: no
  source links or jargon there. Technical material goes in `technical/`.
- Formatting: gofmt for Go, Prettier (`.prettierrc`) for TS and Markdown,
  LF line endings (`.gitattributes`).
