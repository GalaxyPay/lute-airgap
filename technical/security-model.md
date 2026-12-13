# Security model

This page says what Lute Airgap defends against, how, and where it stops.
It is written to be checked: each claim points at the file that makes it
true.

Lute Airgap runs on two kinds of device: a bootable USB stick for a PC
("the stick") and an Android app ("the phone"). They share the code that
parses, reviews and signs, and the keystore format. Most of this page is
about the stick, the stronger of the two. [The phone](#the-phone) says
what is the same there, what is better and what is worse, and
[Stick and phone compared](#stick-and-phone-compared) sums it up.

## What is being protected

The private keys of Algorand accounts, and the owner's intent: a signature
should exist only for a transaction the owner has read and agreed to.

## Assumed attacker

- Controls the **online computer** completely: malware in the browser, a
  malicious Lute build, a hostile dapp, a compromised network.
- May control the contents of the **transfer stick**, since it is written by
  the online computer, and on the phone, the **QR codes** its camera reads.
- May later obtain the **boot stick** or the **phone** (loss or theft),
  while it is locked or powered off.

Not assumed: an attacker who can modify the boot stick, the offline
computer or the phone and then have the owner use it again. See
[Limits](#limits).

## Defenses: the stick

### No path to a network

| Layer   | Mechanism                                                                                                                                                                                                            | Where                                                           |
| ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------- |
| Kernel  | `CONFIG_NET` is off: there is no networking code, and no socket of any kind can be created, not even a local one. No network device, Wi-Fi, Bluetooth, NFC, cellular, USB-network, USB-serial or Thunderbolt driver. | [linux.config](../os/external/board/lute-airgap/linux.config)   |
| Kernel  | `CONFIG_MODULES` is off: no driver can be added after the build.                                                                                                                                                     | same                                                            |
| Build   | The build fails if the resolved configuration enables any forbidden option.                                                                                                                                          | [post-build.sh](../os/external/board/lute-airgap/post-build.sh) |
| Runtime | At every start the signer tries to open IPv4, IPv6, raw-packet and Bluetooth sockets and looks for network interfaces and radio subsystems. If any attempt succeeds or anything is found, it refuses to open keys.   | [platform.go](../signer/internal/platform/platform.go)          |
| Test    | The boot test attaches a working network card to the virtual machine and requires the system to report a verified airgap.                                                                                            | [boot_test.py](../os/test/boot_test.py)                         |

The signer mounts the transfer stick and powers the machine off through
system calls of its own. It never starts another program.

### The host computer's storage is untouched

The kernel has no SATA, NVMe, SD/MMC, RAID or loop drivers, so internal
disks cannot be read or written. The system runs entirely from RAM. There
is no swap, hibernation, suspend or core dump, and freed memory is zeroed
(`INIT_ON_FREE_DEFAULT_ON`).

### The keys partition

[platform.go](../signer/internal/platform/platform.go), `DataDir`. The
keystore is on the boot stick's ext4 partition labeled `LUTEKEYS`, which
must be on the same disk as the FAT32 partition labeled `LUTE-BOOT`: a
partition that has only the label, on some other disk, is never mounted.
The signer finds it itself, reading only the superblock of each block
device, and mounts it `nosuid,nodev,noexec,nosymfollow`; no script or BusyBox tool looks for it
by label (BusyBox's `findfs` and `blkid`, which would match a FAT volume
labeled `LUTEKEYS` too, are not built in).

- Before looking, it waits for the USB devices to settle (no change in the
  list of drives for 2 seconds, at most 20).
- Exactly one such partition must exist. Every stick is written from the
  same image, so nothing tells two apart: a transfer stick carrying one
  could otherwise be taken for the boot stick's own, and a keystore set up
  or restored there would travel to the online computer. With more than
  one, the signer refuses to open or create a keystore. That includes a
  second stick that is a whole copy of the image: it is refused, not told
  apart.
- The count is checked again before the keystore is created or opened, and
  before every write to it, so a stick that appears later is caught before
  anything is written.
- A lock file keeps two sessions from finding and mounting it at once
  (only the test image runs two).
- The keystore is never read or written through a symbolic link: the mount
  does not follow them, the file is opened with `O_NOFOLLOW`, and a link in
  its place is reported, not taken for an empty stick
  ([keystore.go](../signer/internal/keystore/keystore.go)).

The transfer stick, which the online computer writes, is read only as FAT
or exFAT.

### Keys at rest

[keystore.go](../signer/internal/keystore/keystore.go). The keystore is a file on the
boot stick's second partition (format version 2).

- A random 256-bit master key encrypts each account's 32-byte seed with
  AES-256-GCM: for an xHD account, the 32 bytes of BIP39 entropy, stored
  again in a record of its own for each account of the phrase. The account
  type and address are bound in as associated data, so a record moved
  under another address fails to decrypt.
- The list of accounts (names, addresses, key types, xHD paths, Falcon
  public keys, and each sealed seed) is itself sealed under the master key,
  as one AES-256-GCM blob with a fresh nonce at every save. Nothing about
  the accounts can be read from the file, or changed in it, without the
  passphrase: the file shows only that a keystore exists, its Argon2id
  parameters and, from the size of the sealed list, roughly how many
  accounts it holds. Seeds stay sealed inside it, so each is decrypted only when
  it is used.
- The master key is wrapped under a key derived from the passphrase with
  Argon2id: 512 MiB, 3 passes, 4 lanes, random 16-byte salt. The whole KDF
  block (salt, cost, and on the phone the hardware binding) is bound into
  the wrapped key as associated data, so a file whose cost was lowered, or
  whose binding was removed, does not open.
- On use, the address is re-derived from the decrypted seed and compared
  with the record before anything is signed.
- Writes go to a temporary file, are flushed, and renamed into place, so a
  power cut leaves the old file or the new one. No previous generation is
  kept: a copy would stay under the old passphrase after a change, and
  would keep the key of an account that was removed. The
  flash memory may still hold old blocks the file system has let go of.
- Changing the passphrase replaces the master key and re-encrypts every
  record under the new one. Someone who copied the keystore before the
  change and later learns the old passphrase can open only what that copy
  held, not accounts added since.
- A file whose Argon2id cost is out of bounds (over 2 GiB, over 8 passes or
  8 lanes: more than any version writes) or whose wrapped master key is malformed is reported as damaged, never
  as a wrong passphrase. Version 1 files, from before the first public
  release, are not read.
- Account names are unique (compared after Unicode normalization, without
  regard to case, with invisible characters removed and runs of spaces
  collapsed), so an account cannot be added under the name of one the
  owner already knows. A name has 1 to 40 characters, at most 64 bytes, and
  no control, format or invisible character (`CheckName` in
  [keystore.go](../signer/internal/keystore/keystore.go), the same rule on
  both devices and in the wallet package). Look-alike letters from another
  script, such as a Cyrillic "а", are not caught.
- The sealed list carries no counter, so someone who can write the file at
  two different times can put back an older list (a removed account, an
  old name) until the passphrase is changed, which replaces the master
  key. They cannot change or read what is in it.

A stolen stick therefore gives an attacker an offline guessing attack
against the passphrase, at about one guess per second per 512 MiB of memory
they commit. The passphrase rule
([weak.go](../signer/internal/keystore/weak.go), `PassphraseProblem`)
asks for at least 16 characters, counted after Unicode normalization and
without spaces or invisible characters. It refuses a passphrase with fewer
than 6 different characters, and one that is mostly keyboard, keypad or
alphabet runs, a repeated unit, very common words and names (also with
digits swapped for letters), or a famous phrase: once those are taken out,
at least 10 characters must be left. This is a floor, not a strength meter,
and no list of common passwords is consulted: the advice is several random
words.

### Key generation

[entropy.go](../signer/internal/entropy/entropy.go). A new seed is
`SHA-512(domain ‖ kernel ‖ keys)`, truncated to 32 bytes.

- `kernel` is 64 bytes from the kernel generator (`getrandom`), which is fed
  by the CPU's hardware RNG and by interrupt timing, including the keyboard.
  This is the source a key rests on.
- `keys` is a digest of the arrival time, in nanoseconds, of every key
  pressed since the signer started: the passphrase, menu choices, anything.
  It is collected silently. Only times are recorded, never which key, so it
  holds nothing about the passphrase.

The seed is unpredictable if either input is. The key timings overlap with
what the kernel already gathers, so they are a second, independent reading
of the same physical events rather than a new source; they are there so
that a fault in the kernel generator alone does not decide a key.

Hardware identifiers and clocks are deliberately not mixed in: someone who
knows the machine can guess them, so they would add the look of entropy
without the substance.

### Reviewing before signing

[review.go](../signer/internal/review/review.go). The signer trusts only the
transaction bytes in the request.

- Every transaction is decoded on the offline machine and shown in full:
  addresses are never abbreviated where they must be compared.
- Names and decimals supplied by the wallet are labeled as the wallet's
  claim, next to the raw amount and asset id.
- Rekeys to another address, close-outs, clawbacks, asset destruction and
  reconfiguration, application updates and deletions, high fees, incomplete
  groups, mixed networks and transaction types the signer cannot explain
  each raise a red warning, which signing must acknowledge ("yes" on the
  stick). Smart contract calls, rekeys back to the account's own key,
  unknown networks and transactions with no key here raise a yellow one,
  which is shown and needs nothing more. A rekey back to the account's own
  key is yellow only when it is signed with that key or the device holds
  it. Signed by a key here for an account whose original key is not here
  (one made online and rekeyed to this device), it gives the account back
  to whoever holds that original key, and is red.
- Known networks are Algorand MainNet, TestNet and BetaNet and Voi,
  matched by genesis hash (and genesis id, when present). LocalNet
  (`dockernet-v1`, formerly `sandnet-v1`) is matched by genesis id alone,
  since each LocalNet creates its own genesis hash; a public network's hash
  under a LocalNet id is still treated as unknown. Anything else gets the
  unknown-network warning, and its amounts are shown in ALGO: Voi is the
  only network with another base coin.
- The group id of every atomic group is recomputed from the transactions in
  the file. A group with a member missing is flagged, because the missing
  transactions would execute together with the signed ones.
- Text taken from the file has control characters replaced with `?`
  before it reaches the screen (`Printable` in
  [review.go](../signer/internal/review/review.go)): C0 and C1 controls,
  DEL, invalid UTF-8, every Unicode format character (category Cf, which
  includes the bidirectional overrides and isolates, zero-width spaces and
  joiners, the word joiner and the byte order mark), and the line and
  paragraph separators. Bidirectional overrides could show a name on the
  phone in a different order from its bytes; zero-width characters could
  make two different names look the same. On the stick, text is measured
  as its console draws it when it is wrapped
  ([ui.go](../signer/internal/tui/ui.go), `Cells`): the Linux console of
  the image's kernel does not combine characters, so every character takes
  one cell, combining marks included, or two in its wide (East Asian)
  ranges. A line of wide characters or of combining marks therefore cannot
  run past the edge and scroll the domain, the warnings or the prompt out
  of view. As a second guard, every line is clipped to the screen when it
  is drawn, and the console's automatic wrapping is turned off
  ([terminal.go](../signer/internal/tui/terminal.go)). Every screen is also written through one filter
  (`Safe` in [ui.go](../signer/internal/tui/ui.go)) that lets through no
  control sequence but the interface's own colors, so text that arrives by
  another path, such as a file name inside an error message, cannot move
  the cursor or change the console's palette. (It lets any color sequence
  through; request text never carries one, because `Printable` and `Wrap`
  replace the escape character first.)
- After signing, each signature is verified against the public key before it
  is written out.

### Signing in

A wallet may also ask for a sign-in, an ARC-60 data signature over a "Sign
in with Algorand" message ([arc60.go](../signer/internal/arc60/arc60.go),
[review/data.go](../signer/internal/review/data.go), `SignData` in
[core.go](../signer/internal/core/core.go)). It moves no funds, but it lets
a site treat the person as the account's owner.

- The device never signs bytes the wallet supplies. It parses the message,
  refuses anything but a SIWA object in canonical JSON for the domain the
  request names, with authenticator data bound to that domain, and computes
  `sha256(data) || sha256(authenticatorData)` itself. These 64 bytes cannot
  pass for a transaction: a transaction's bytes to sign are "TX" and a
  msgpack transaction, which with a sender and a genesis hash alone is over
  64 bytes. `Key.SignData` in [keys.go](../signer/internal/keys/keys.go)
  takes only those 64 bytes.
- Those 64 bytes are refused if they begin with `Program`, `PQProgram`,
  `MsigProgram` or `ProgData` (`CheckData` in [keys.go](../signer/internal/keys/keys.go),
  run when the request is checked and again in `SignData`, for every key
  type). The two hashes are the site's to choose, through the message's
  nonce, so with at most about 2^72 SHA-256 operations (the 7-byte tag
  alone sets a floor of 2^56), done once, someone could
  find a message whose 64 bytes read `Program` followed by a tiny program
  that always approves. Algorand verifies a delegated logic signature as an
  Ed25519 signature over `Program` and the program, with no address in it:
  one sign-in by any account would then let its holder spend everything in
  that account. `PQProgram` and `MsigProgram` (the same for a Falcon
  account and for a multisig account) and `ProgData` (data signed for a
  program's `ed25519verify`) put the account's address or the program's
  hash after the tag, so no grinding reaches them, and they are refused as
  a cheap backstop. `TX` is not refused, since no transaction is that
  short, and neither is `MX`, the prefix of the older message signing,
  which nothing on chain verifies. No prefix can protect an application
  that checks signatures with `ed25519verify_bare` or `falcon_verify`,
  which verify raw bytes: such an application could be handed a sign-in
  signature. A refused sign-in simply fails, and the site can ask again: a
  new one differs. Lute applies the same refusal to every sign-in it
  signs, airgapped or not.
- Every field of the message is shown, the account and the key that signs
  (when they differ) in full, with the message raw on Tab or Show raw. Two
  cautions stand on every sign-in: the device cannot see which site asked,
  so the person must check the domain; and it has no trusted clock, so the
  times it shows are not enforced. A chain it does not recognize raises a
  third.
- The request must suit the key that signs: its scheme, and for an HD
  account its derivation path. Every check runs again at signing, on the
  key derived for it, and the signature is verified before it is written.

The confirmation is the same as for transactions.

### Confirming a signature

[app.go](../signer/internal/app/app.go), `decide`. How much the last screen
asks for depends on what could be wrong:

| Situation                          | To sign          |
| ---------------------------------- | ---------------- |
| Nothing flagged, or cautions only  | Enter            |
| The review raised a red warning    | the word `yes`   |
| The keyboard may not be the user's | a six-digit code |

Yellow cautions are shown, on the transaction's screen and again in the
summary, and need nothing more.

The word guards against agreeing by habit. The code guards against blind
keystroke injection: a transfer stick with malicious firmware can present
itself as a keyboard and type, but it cannot read the screen, so it cannot
give a code that is generated for that one request and shown only there.
The word and the code each get one attempt; a wrong answer rejects the
request.

Each of these screens is answered only by keys pressed while it is on
view: keys typed before it appears, and in the moment after, are thrown
away ([terminal.go](../signer/internal/tui/terminal.go), `Discard`). Enter
pressed twice, or an approval typed ahead by a device while the request was
being read, therefore signs nothing.

The code is asked for when
[platform.go](../signer/internal/platform/platform.go) finds either of:

- an input device able to type that was not present when the passphrase
  was typed (the passphrase is something an injecting device cannot have
  typed, so the keyboards present at that moment are taken to be the
  user's). "Able to type" means any key the console can turn into input,
  not only Enter: keypad Enter, Ctrl+M and Alt with keypad digits type a
  carriage return too;
- such a device on the same USB device, or on the same port of the
  computer through any number of hubs, as a storage device other than the
  boot stick. The two halves of a USB 3 port, which Linux shows on two
  buses, count as one port when the firmware links them (the port's `peer`
  in sysfs). A computer with a hub inside that serves several of its ports
  asks for the code whenever a USB keyboard and a stick are both attached.

The devices are looked at each time keys arrive, as well as when a
decision is asked for, and a doubt, once found, lasts until the keys are
locked and unlocked again: a device that types and then disconnects, before the
signing screen looks, is still caught. The keyboard is looked at again
after the answer, so a doubt that arises while the screen is on view turns
Enter or `yes` into a request for the code.

This is a heuristic, and it is the weakest of the defenses here. A device
that injects keystrokes through a keyboard the user already trusts (a
compromised hub or KVM that both carries the real keyboard and types on its
own) is not detected, and would need only Enter for a request without
warnings. Opening the keystore and showing a recovery phrase always require
the passphrase, and so does every change to the keystore that a typing
device could use: restoring an account (which could plant a key the
attacker holds under a familiar name), removing one, renaming one (which
could swap the names of two accounts), and making auto-lock longer or
turning it off. Creating an account and adding one from a phrase
already on the device need no passphrase: the attacker cannot know those
keys.

### Why the transfer files are not on the boot stick

A third partition on the boot stick would save the user a second stick. It
is deliberately not offered. The boot stick would then be plugged into the
online computer for every transaction, and the online computer is the
assumed attacker. It could:

- replace the system on the boot partition with one that takes the
  passphrase at the next start and writes the keys to the transfer
  partition, to be collected on the stick's next trip back;
- copy the encrypted keystore and attack the passphrase offline, which
  otherwise takes physical theft;
- erase the keystore.

With two sticks the online computer influences only the contents of files
that a strict parser reads.

### Trusting the image, and updates

The first image is downloaded and written on an everyday computer, which
may be compromised; nothing on that computer can be relied on to check it,
including a checksum or signature check run there. Release files are signed
with a release key (minisign format), and the docs give its public key so a
download can be checked, ideally on a second computer. That is the one step
the device itself cannot vouch for.

After that, updates do not go through the everyday computer's judgment. The
update file travels on the transfer stick like a request, and the device
installs it only if it is signed by a release key built into the version
already running, names itself as an update (not an image) in the signed
comment, and is newer than the running version
([update.go](../signer/internal/app/update.go),
[release.go](../signer/internal/release/release.go)). The signature is
checked over the bytes held in memory, and those bytes are what is written.
A stick that started clean therefore only ever runs releases.

The boot partition is mounted only while an update is written, and only by
the signer. The new system file is written beside the old one, flushed,
read back and compared, then renamed over it. The read-back may come from
the kernel's cache rather than the stick, so it catches a short write, not
a stick that stores something else. The boot partition is FAT, where a
rename is not atomic: power lost at that moment can leave neither file in
place. There is no fallback system to start instead, and writing the image
again erases the keys partition, so the recovery phrases are the way back.
The keys partition is not touched by an update.

What this adds to the attack surface: whoever holds a release key can make
an update that every stick will accept, if its owner chooses to install it.
The key lives only in the release workflow's secrets and an offline backup.
The workflow uses it in a job of its own that runs none of the build's or
the tests' third-party code (npm, Gradle, Buildroot): the jobs that build
have no secrets, and only hand over what they built, which the signing job
takes by name into separate directories so one build cannot replace the
other's output. Each key is used only inside a container with no network:
the APK key by `apksigner`, which sees only the APK, and the release key
by this repository's Go tool, with the repository read-only
([release.yml](../.github/workflows/release.yml)). The signing job still
trusts the runner, Docker, the Go image (pinned by digest), the Go modules
(`go.sum`), and the Android image's JDK and build-tools (pinned by version
only). And a build job that was fed a bad Gradle plugin or Buildroot
download can still hand over a bad file to sign: the APK can be checked
against an independent build, the stick image not yet. See README, Releasing,
for that and for replacing the key. Version numbers only go up, so an
older signed release with a known flaw cannot be installed over a newer one.

### Locking

The session locks after a time without a key press, from any screen, and
forgets the opened keystore; the passphrase is needed again. The time is 5
minutes unless the owner picks 10 or 30, or turns auto-lock off, on the
Device menu ([settings.go](../signer/internal/app/settings.go)). Turning it
off is allowed on the stick because the machine is a dedicated one that
the owner powers off when done; it is the owner's choice, made once
unlocked. While a new recovery phrase is on screen the limit is at least
15 minutes, since writing 25 words takes time and the key is only saved
once they have been checked.

### Settings

`settings.json`, beside the keystore, holds the chosen text size and
auto-lock time in the clear, so that they apply before the passphrase is
typed. It holds nothing else, and a missing or damaged file, or an unknown
value, means the defaults.

### What leaves the device

Signed transactions, signed sign-ins and public addresses (with Falcon
public keys), written to the `lute-airgap` folder of the transfer stick. A
signed sign-in carries the message it signs, and so whatever the site put
in it. The transfer stick is mounted `noexec,nosuid,nodev`, only for the
duration of an operation, and unmounted before the user is told to remove
it. See [file-format.md](file-format.md).

## The phone

The phone app is an Android app (Android 8, API 26, or later) that is
never published in an app store. It is sideloaded from the project's
releases. Requests and signatures cross between it and Lute as animated
QR codes, and nothing crosses by file except updates.

It runs in one of two ways, from the same APK:

- **Tier 1, a plain install.** The app runs beside whatever else is on
  the phone.
- **Tier 2, locked down.** On a reset phone with no accounts, the app is
  made device owner (`dpm set-device-owner`). It then pins itself and
  restricts the phone ([Tier 2 lockdown](#tier-2-lockdown)).

The guide recommends tier 2, on a recent Google Pixel with no SIM card,
ideally running GrapheneOS. Before tier 2 it has the user bring the phone
fully up to date and then reset it, so that setup itself runs offline on
current security patches.

### Go decides, Kotlin lays out

The security-relevant code is the stick's own Go, built into the app with
gomobile: parsing, review, the keystore, signing, entropy, the update
check and the QR codec. [signer/mobile](../signer/mobile/signer.go) is
its API to the app.

- Seeds and the master key never leave Go. The app gets accounts,
  reviews and signed files, as JSON or bytes.
- A request, transactions or a sign-in, is signed only as it was
  reviewed: `Review` keeps the request and returns an id, and `Sign` takes
  that id, signs those bytes once, and forgets them. Kotlin cannot
  substitute other bytes. Only one review is held at a time: a new one
  discards the last.
- `Sign` also takes the number of red warnings the user acknowledged, and
  refuses unless it is all of them, as Go counted them. A bug in the UI
  that let the slide through early still signs nothing.
- The rules the stick applies are the same code, moved into
  [internal/core](../signer/internal/core/core.go): signing, the rule for
  when a review needs extra care, and the update check.
- Auto-lock is enforced in Go, on every call that touches keys, so a
  mistake in the UI cannot keep keys open past their deadline. Go refuses
  an auto-lock under one minute or over ten, so it cannot be turned off,
  and the deadline is checked by the wall clock as well as the monotonic
  one, which stops while the phone sleeps. A lock that comes while the
  passphrase is being checked wins: the keys do not open behind it.
- The airgap policy is checked in Go when keys are opened and before
  anything is signed, and again whenever the app reports a change of
  airplane mode or network, and every five seconds while keys are open; a
  phone that fails it cannot open keys or sign, and showing a recovery
  phrase, creating a key and restoring one each check it on fresh facts.
  Facts the app leaves out, or sends as `null`, count as failing, and so
  does a failure to gather them. Which accessibility services matter is
  Go's decision too: the app reports every enabled one and whether it is
  part of the system image.
- What Go cannot check is the app's honesty. The facts, and the number of
  warnings acknowledged, are the app's word: Go fails closed on what is
  missing and catches mistakes in the UI's logic, not a UI that lies.
  The app parses what Go sends strictly, so a review it cannot read in
  full is not shown at all
  ([Models.kt](../android/app/src/main/java/app/lute/airgap/Models.kt)).
- The package exports no variables, since gomobile would give the app
  setters for them; the running version, which the update check compares
  against, is fixed at build time.

What Kotlin does see: the passphrase and recovery words as they are typed
(on the app's own keyboard), recovery words while they are shown, the
key derived from the passphrase as it passes back from the
[KDF process](#keys-at-rest-on-the-phone), and that key after the
hardware step, on its way back to Go.

### Staying offline

The stick cannot reach a network because its kernel has no networking
code. Android has networking, radios and other apps, and the app cannot
remove them. It can refuse to use them itself, and refuse to open keys
when the phone is not offline:

| Layer      | Mechanism                                                                                                                                                                                                                                                                                                                                | Where                                                                           |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| Permission | The manifest has no `INTERNET` permission, so Android refuses the app any socket. `ACCESS_NETWORK_STATE` lets it see networks, not use them.                                                                                                                                                                                             | [AndroidManifest.xml](../android/app/src/main/AndroidManifest.xml)              |
| Check      | Before keys are opened or used, the app tries to open a socket, and reports whether airplane mode is on, whether the phone has any network, and the state of Wi-Fi, Bluetooth, NFC, USB debugging and accessibility services.                                                                                                            | [Facts.kt](../android/app/src/main/java/app/lute/airgap/Facts.kt)               |
| Policy     | Keys stay locked if the socket opens, airplane mode is off, the phone is on any network (other apps and the phone itself could use it), an accessibility service the owner installed is enabled, or USB or wireless debugging is on. Wi-Fi or Bluetooth radios on, NFC, and an accessibility service from the system image are warnings. | [policy.go](../signer/mobile/policy.go)                                         |
| Live       | A change of airplane mode or network while keys are open locks them at once, and the whole check is repeated every five seconds. Split screen is off, so leaving the app always locks.                                                                                                                                                   | [MainActivity.kt](../android/app/src/main/java/app/lute/airgap/MainActivity.kt) |
| Tier 2     | Wi-Fi, Bluetooth and mobile networks cannot be configured, Bluetooth is held off, and no other app can be installed or run: the app is pinned and is the phone's home screen, so a restart comes up in it.                                                                                                                               | [Lockdown.kt](../android/app/src/main/java/app/lute/airgap/Lockdown.kt)         |

This is a check, not a guarantee. The phone stays offline because its
owner keeps it so: no SIM, airplane mode on, Wi-Fi off, nothing else
installed. A phone taken online between uses, and offline again before
the app is opened, passes the check. What protects the keys then is
Android's app sandbox, and in tier 2 that no other app runs.

Airplane mode is not enforced in tier 2. Android's `DISALLOW_AIRPLANE_MODE`
does not hold it on: it forbids it, and switches it off. So the app checks
it on every use instead, and offers a button to the network settings
(quick settings are hidden in lock-task mode).

### The app itself

[MainActivity.kt](../android/app/src/main/java/app/lute/airgap/MainActivity.kt),
[Keyboard.kt](../android/app/src/main/java/app/lute/airgap/ui/Keyboard.kt).

- `FLAG_SECURE`: no screenshots, screen recording or app-switcher
  thumbnails. `allowBackup` is off, and the data extraction rules exclude
  everything from cloud backup and from device-to-device transfer, so the
  keystore does not move to a new phone.
- Touches are ignored while another app's window covers the point
  touched (`filterTouchesWhenObscured`), and, from Android 10, while one
  covers any part of this window (the partly-obscured flag, checked in
  `dispatchTouchEvent`), so an overlay cannot show a false review above
  the slider. From Android 12 other apps' overlays are hidden over the
  window altogether.
- Touches and keys from external input devices (USB or Bluetooth
  keyboards, mice and touch panels) are ignored, from Android 10, where
  Android says which devices are external.
- A passphrase typed and not yet sent is cleared, and masked again, when
  the keys lock or the screen goes off.
- The passphrase and recovery words are typed on an in-app keyboard. No
  system or third-party keyboard sees them.
- The keys lock when the app leaves the foreground or the screen turns
  off, and after 2, 5 (the default) or 10 minutes without a touch; 15
  minutes at least while a new recovery phrase is being written down. The
  screen is kept on while keys are open, so the app's deadline, not the
  phone's screen timeout, decides. Auto-lock cannot be turned off, unlike
  on the stick.
- Showing a recovery phrase and deleting an account each take the
  passphrase again.
- The app asks for memory tagging in sync mode (`memtagMode` in
  [AndroidManifest.xml](../android/app/src/main/AndroidManifest.xml)). On
  a phone whose hardware has it and where it is turned on (GrapheneOS on
  a supported Pixel, or a recent Pixel with memory tagging turned on in
  Developer options or by Advanced Protection), a use-after-free or
  out-of-bounds access in native code, such as the C Falcon
  implementation, stops the app at that access instead of corrupting
  memory. Elsewhere the attribute is ignored.

### Confirming on the phone

[Review.kt](../android/app/src/main/java/app/lute/airgap/ui/Review.kt),
[SlideToSign.kt](../android/app/src/main/java/app/lute/airgap/ui/SlideToSign.kt).
The review is the stick's, from the same Go: the same warnings, the same
red and yellow levels, addresses in full.

The stick's `yes` and six-digit code exist because a USB device can pose
as a keyboard and type. A phone accepts USB and Bluetooth keyboards, mice
and touch panels too, but the app ignores input from any external device
(Android 10 and later; see [The app itself](#the-app-itself)), so only the
phone's own screen can answer. It uses touch:

- Signing is a slide across the full track. Letting go early snaps back
  and signs nothing, and a tap on the track does nothing.
- The slide is enabled only once every transaction has been scrolled to
  its end, and a red warning must be acknowledged on its page first (the
  stick's `yes`).
- Reject is one tap, on every page.

What could tap for the user instead are accessibility services, which can
read the screen and perform gestures. Keys stay locked while any that is
not part of the system image is enabled, whether or not it is running at
that moment ([Facts.kt](../android/app/src/main/java/app/lute/airgap/Facts.kt)
reads the enabled list from Android's settings as well as asking which are
running); in tier 2, only the system's are permitted at all. USB and wireless
debugging lock the keys too: a computer with debugging allowed can read
the screen and inject taps (the dev build only warns, for emulators). In
tier 2 the lockdown turns debugging off before keys are first made.
Overlays are handled by `filterTouchesWhenObscured` above.

### Keys at rest on the phone

The keystore is the stick's ([keystore.go](../signer/internal/keystore/keystore.go)):
the same file format and the same Argon2id cost (512 MiB, 3 passes, 4
lanes), in the app's private storage, with one step added. The key that
wraps the master key is not Argon2id's output itself but HMAC-SHA256 of
it under a key in Android Keystore, made in StrongBox where the phone has
it and in the TEE otherwise, which never leaves that hardware
([hardware.go](../signer/mobile/hardware.go),
[HardwareKey.kt](../android/app/src/main/java/app/lute/airgap/HardwareKey.kt)).
The file records the binding (`"hw": "android-keystore"` in its KDF), and
it opens nowhere else:

- A copy of the file taken off the phone cannot be attacked with
  passphrase guesses on other machines alone: each guess needs one HMAC by
  this phone's hardware key, which only code running as the app can ask
  for. Such an attacker can run Argon2id for its guesses elsewhere, on
  hardware of its own, and use the phone only for the HMAC step, so for
  them the phone's rate is that of the HMAC, not of Argon2id; the guesses
  are limited by the hardware's speed and by staying on the phone, not by
  the passphrase's cost.
- Go decides: it makes the hardware key when the keystore is set up (and
  never over an existing keystore), refuses a keystore without the binding,
  and refuses a key Android reports as held in software (the dev build
  accepts one, for emulators). The Device page says where the key is held.
- The key does not depend on the screen lock, since tier 2 has none, so
  Android adds no rate limit of its own: the hardware makes guessing slow
  and local, not limited in number. A long passphrase is still what
  protects the keys.
- A phone that fails, is reset or has the app uninstalled loses the key,
  and with it the keystore. The recovery phrases are the backup, as they
  already are, since the keystore is excluded from every backup.

Argon2id runs in a separate, short-lived process
([Kdf.kt](../android/app/src/main/java/app/lute/airgap/Kdf.kt), `:kdf` in
the manifest), because Go on Android does not return freed memory to the
system until the process ends. The passphrase goes to that process and the
derived key comes back over Binder, in memory only; the process exits
after each derivation. It is not exported.

### Entropy on the phone

As on the stick ([entropy.go](../signer/internal/entropy/entropy.go)):
64 bytes from the kernel's `getrandom`, which Go's `crypto/rand` reads
directly on Android, mixed with the arrival time of every touch since the
app started (the time only, never where the finger was), where the stick
uses key presses.

### The QR channel

[qrstream](../signer/internal/qrstream/qrstream.go); the framing is
specified in [file-format.md](file-format.md#qr-transfer-la1). The camera
reads codes that the online computer controls:

- Camera frames are decoded by ZXing (Java), each code's text by
  `qrstream` (Go), which checks every frame's CRC, then the whole
  message's CRC, and inflates it within 4 MiB. The result is the same
  request file the stick reads, parsed by the same Go.
- All of that is memory-safe code, unlike the stick's kernel FAT and exFAT
  drivers, which parse a transfer stick the attacker wrote. In normal use
  the phone reads no attacker-supplied file system at all.
- Codes travel only one way at a time, and the phone sends only signed
  files and public account data. The QR layer adds no trust: the wallet
  checks that a signed file matches the request it holds in memory
  (`matchSignedToRequest` in the npm package,
  [js/src/format.ts](../js/src/format.ts)).

### Tier 2 lockdown

[Lockdown.kt](../android/app/src/main/java/app/lute/airgap/Lockdown.kt),
applied at every resume of the app, so anything lifted comes back:

- Lock-task mode: only the app runs, with the power menu and the phone's
  own screen lock where one is set.
- User restrictions, as the policy lists them
  ([policy.go](../signer/mobile/policy.go)): `no_config_wifi`,
  `no_config_bluetooth`, `no_bluetooth`, `no_config_mobile_networks`,
  `no_install_apps`, `no_install_unknown_sources`, `no_add_user`,
  `no_usb_file_transfer`, `no_physical_media` and
  `no_debugging_features`. Missing ones show as a warning, and the status
  says "Locked down" only when all are in force and the app is pinned.
- Only the system's accessibility services and keyboards are permitted,
  and screen capture is disabled.
- The Android lock screen is disabled (`setKeyguardDisabled`), so the
  phone wakes into the app, whose keys locked when the screen went off;
  this also hides the notifications shown there, which lock-task mode
  cannot dismiss. Android allows this only with no PIN, pattern or
  password set, so the guide has none set. Android's file-based
  encryption is then not tied to a credential, and the keystore's own
  encryption under the device passphrase is what protects the keys at
  rest, as on the stick.
- Factory reset is never restricted: the owner must always be able to
  wipe the phone.

"Release this phone" undoes all of it and gives up device ownership. It
takes the passphrase, but neither open keys nor a passing airgap check, so
a lockdown that goes wrong can be undone. Checking the passphrase needs the
keystore and the hardware key, so a phone that has lost either can only be
released by a factory reset, which is never restricted. It is on the Device
screen, and, kept out of the way, on the help page behind the Unlock
screen's **?**, which explains the lockdown.

### Updates and the first install

The first install is trusted on first use, as writing the stick is. The
guide has the user check the APK's minisign signature (trusted comment
`lute-airgap-android <version>`), and then compare the APK signing
certificate's SHA-256, which the app shows on its Device page, with the
published one
([release/lute-airgap-apk.sha256](../release/lute-airgap-apk.sha256)).
Both checks are only as good as the computer that runs them, and the
Device page is the app's own claim about itself: an app that was swapped
would show what it liked. So the guide has the signature checked on a
second computer, and the certificate is best checked from the APK file
there too (`apksigner verify --print-certs`).

Updates come on a USB stick, as `lute-airgap-android-update-<version>.tar`
([file-format.md](file-format.md#update-packages)),
and must pass two independent checks:

1. Go's ([tools.go](../signer/mobile/tools.go), `CheckUpdate`, and
   [core.go](../signer/internal/core/core.go)): signed by a release key
   built into the running version, with the kind `lute-airgap-android`
   (so a stick image or stick update can never pass), and newer than the
   running version.
2. Android's: the same APK signing key as the installed app, and a version
   code that is not lower. Requiring a newer version is the app's own check.

In tier 2 the app lifts only what each step needs, only while it needs
it ([Update.kt](../android/app/src/main/java/app/lute/airgap/Update.kt)):
`no_physical_media` and `no_usb_file_transfer` while the file is read
(Android mounts no USB disk while either is set), then
`no_install_apps` and `no_install_unknown_sources` while the checked APK
is installed. Each goes back as soon as its step ends, whatever the
result, and at every resume. The file is read into memory within a 96 MiB
cap, and the bytes checked are the bytes installed.

The release APK is reproducible: built unsigned with no build-specific
data, then signed with APK Signature Scheme v2 and v3 only, which leave
the zip entries as built. `android/build.sh verify-apk` rebuilds it from
source and compares every entry, after checking the certificate (README,
Android app signing). The signing key cannot be replaced: if it were lost,
no update could install over the app, and uninstalling deletes the keys.
It is kept like the release key.

### Stick and phone compared

|                                  | Stick                                                            | Phone, tier 1                                                       | Phone, tier 2                                       |
| -------------------------------- | ---------------------------------------------------------------- | ------------------------------------------------------------------- | --------------------------------------------------- |
| Network                          | No networking code in the kernel                                 | The app has no network permission; keys lock if the phone is online | As tier 1, and radios cannot be configured          |
| Other software beside the signer | None                                                             | Whatever the owner installs                                         | None can run or be installed                        |
| Attacker-written input           | A FAT/exFAT file system, parsed by the kernel, every transaction | QR codes, parsed by memory-safe code                                | QR codes; a USB file system only for updates        |
| Keystroke injection              | Possible over USB; detected heuristically, answered with a code  | No such channel; accessibility services lock the keys               | No such channel; only system accessibility services |
| Code that must be trusted        | Linux, BusyBox, the signer                                       | Android, the phone maker's software, the app                        | The same                                            |
| Tamper resistance                | None (Secure Boot off)                                           | Android's verified boot, if the bootloader is locked                | The same                                            |
| Copied keystore                  | Guessable offline, anywhere                                      | Opens only with this phone's StrongBox or TEE key                   | The same                                            |
| Build                            | Not yet reproducible                                             | Reproducible APK                                                    | Reproducible APK                                    |

### Limits of the phone

In addition to the general limits below (the device is trusted, smart
contract calls cannot be fully explained, memory hygiene is best effort,
no independent review):

1. **Staying offline is the owner's job.** Nothing in the app can stop
   Android connecting. The check catches a phone that is online when the
   keys are used, not one that was online in between.
2. **A general-purpose OS.** Android, the phone maker's software and its
   drivers are far more code than the stick runs, and their flaws are the
   app's. In tier 1, other apps run beside it; Android's sandbox is all
   that separates them from the keys.
3. **Radios are present.** Wi-Fi, Bluetooth, NFC and the modem exist and
   have firmware of their own. Airplane mode and the tier 2 restrictions
   switch them off through Android, which is trusted to do so.
4. **The camera and QR decoder are attack surface**, though memory-safe.
5. **Updates bring back a USB file system** for the moment one is read,
   parsed by Android, in tier 2 as in tier 1.
6. **External pointer movement is not filtered.** Touches and key presses
   from external devices are ignored, but hover and scroll events from an
   external mouse are not yet. They cannot press a button or slide, but
   they can scroll a review page to its end.

## Limits

These are real, and some of them matter more than the defenses above.
The phone has further limits of its own, listed in
[Limits of the phone](#limits-of-the-phone).

1. **The boot stick is not tamper-evident.** The image is not signed for
   UEFI Secure Boot, which must be turned off to start it. Someone with
   physical access to the stick can replace the system on it with one that
   leaks keys. Keep the stick as you would keep the keys, and never plug it
   into a running online computer after creating it.
2. **The offline computer is trusted.** Malicious firmware, a hardware
   keylogger or a camera over your shoulder defeat any software. Prefer a
   machine that is used for nothing else.
3. **Prebuilt compilers.** The signer and the kernel are compiled from
   source, but by compilers that are downloaded as binaries: the official Go
   toolchain image and a Bootlin C toolchain, which also supplies the C
   library BusyBox uses. They are pinned by tag or SHA-256, not rebuilt
   here. The stick image is not yet verified to be bit-for-bit
   reproducible; the phone's APK is (see
   [Updates and the first install](#updates-and-the-first-install)).
4. **The first download is checked on the computer that may be
   compromised.** See "Trusting the image" above. Checking the signature on
   a second computer helps; UEFI Secure Boot support, which would let the
   offline computer's firmware check the system at every start, is not yet
   available.
5. **The signer runs as root** inside the appliance. There is nothing else on
   the system to separate it from, but a flaw in file parsing is not
   contained by privilege separation.
6. **The transfer stick's filesystem is parsed by the kernel.** A crafted
   FAT or exFAT image could target a kernel bug. Without a network the
   attacker still needs a way to get data out, which the signed file and the
   accounts file are too constrained to offer easily, but this is defense by
   difficulty, not proof.
7. **Smart contract calls cannot be fully explained.** The signer shows the
   application id, arguments and references, the state schemas and extra
   pages of a new application with the balance they lock, and warns. It
   cannot say what
   the contract will do.
8. **Memory hygiene is best effort.** Seeds and private keys are held in
   byte arrays that are zeroed after use, memory is locked and core dumps
   are off. The passphrase and recovery phrases still pass through strings,
   which the Go runtime does not let a program erase, and the cryptographic
   libraries leave working copies of their own that are not wiped: Argon2id's
   memory, hash states, and the Falcon key generator's buffers. On the phone
   the passphrase and the words also pass through Java strings, and the key
   Argon2id derives crosses Binder. Power the machine off when you are done.
9. **No independent review.** None of this has been audited.

## Reporting a problem

Please report vulnerabilities privately, following Lute's
[security policy](https://github.com/GalaxyPay/lute/blob/main/SECURITY.md),
rather than opening a public issue.
