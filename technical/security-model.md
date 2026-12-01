# Security model

This page says what Lute Airgap defends against, how, and where it stops.
It is written to be checked: each claim points at the file that makes it
true.

## What is being protected

The private keys of Algorand accounts, and the owner's intent: a signature
should exist only for a transaction the owner has read and agreed to.

## Assumed attacker

- Controls the **online computer** completely: malware in the browser, a
  malicious Lute build, a hostile dapp, a compromised network.
- May control the contents of the **transfer stick**, since it is written by
  the online computer.
- May later obtain the **boot stick** (loss or theft), while it is powered
  off.

Not assumed: an attacker who can modify the boot stick or the offline
computer and then have the owner use it again. See
[Limits](#limits).

## Defences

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

### Keys at rest

[keystore.go](../signer/internal/keystore/keystore.go). The keystore is a file on the
boot stick's second partition.

- A random 256-bit master key encrypts each account's 32-byte seed with
  AES-256-GCM. The account type and address are bound in as associated
  data, so a record moved under another address fails to decrypt.
- The master key is wrapped under a key derived from the passphrase with
  Argon2id: 512 MiB, 3 passes, 4 lanes, random 16-byte salt.
- On use, the address is re-derived from the decrypted seed and compared
  with the record before anything is signed.
- Writes go to a temporary file, are flushed, and renamed into place. The
  previous generation is kept as `keystore.json.bak`.

A stolen stick therefore gives an attacker an offline guessing attack
against the passphrase, at about one guess per second per 512 MiB of memory
they commit. The passphrase should be several random words.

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
  which is shown and needs nothing more.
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
- Text taken from the file is stripped of control characters before it
  reaches the terminal.
- After signing, each signature is verified against the public key before it
  is written out.

### Confirming a signature

[app.go](../signer/internal/app/app.go), `decide`. How much the last screen
asks for depends on what could be wrong:

| Situation                          | To sign          |
| ---------------------------------- | ---------------- |
| Nothing flagged                    | Enter            |
| The review raised any warning      | the word `yes`   |
| The keyboard may not be the user's | a six-digit code |

The word guards against agreeing by habit. The code guards against blind
keystroke injection: a transfer stick with malicious firmware can present
itself as a keyboard and type, but it cannot read the screen, so it cannot
give a code that is generated for that one request and shown only there.
The word and the code each get one attempt; a wrong answer rejects the
request.

The code is asked for when
[platform.go](../signer/internal/platform/platform.go) finds either of:

- an input device able to send Enter that was not present when the
  passphrase was typed (the passphrase is something an injecting device
  cannot have typed, so the keyboards present at that moment are taken to
  be the user's);
- such a device on the same USB device, or behind the same hub, as a
  storage device other than the boot stick.

This is a heuristic, and it is the weakest of the defenses here. A device
that injects keystrokes through a keyboard the user already trusts (a
compromised hub or KVM that both carries the real keyboard and types on its
own) is not detected, and would need only Enter for a request without
warnings. Opening the keystore and showing a recovery phrase always require
the passphrase.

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
the signer. The new system file is written beside the old one, read back,
then renamed over it, so a failure leaves the old system in place. The keys
partition is not touched.

What this adds to the attack surface: whoever holds a release key can make
an update that every stick will accept, if its owner chooses to install it.
The key lives only in the release workflow's secrets and an offline backup;
see README, Releasing, for replacing it. Version numbers only go up, so an
older signed release with a known flaw cannot be installed over a newer one.

### Locking

The session locks after 5 minutes without a key press, from any screen,
and forgets the opened keystore; the passphrase is needed again. While a
new recovery phrase is on screen the limit is 15 minutes, since writing 25
words takes time and the key is only saved once they have been checked.

### Settings

`settings.json`, beside the keystore, holds the chosen text size in the
clear so that it applies before the passphrase is typed. It holds nothing
else, and a missing or damaged file means defaults.

### What leaves the device

Signed transactions and public addresses (with Falcon public keys), written
to the `lute-airgap` folder of the transfer stick. The transfer stick is
mounted `noexec,nosuid,nodev`, only for the duration of an operation, and
unmounted before the user is told to remove it. See
[file-format.md](file-format.md).

## Limits

These are real, and some of them matter more than the defenses above.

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
   here. Builds are not yet verified to be bit-for-bit reproducible.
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
   application id, arguments and references, and warns. It cannot say what
   the contract will do.
8. **Memory hygiene is best effort.** Seeds and private keys are held in
   byte arrays that are zeroed after use, memory is locked and core dumps
   are off. The passphrase and recovery phrases still pass through strings,
   which the Go runtime does not let a program erase. Power the machine off
   when you are done.
9. **No independent review.** None of this has been audited.

## Reporting a problem

Please report vulnerabilities privately, following Lute's
[security policy](https://github.com/GalaxyPay/lute/blob/main/SECURITY.md),
rather than opening a public issue.
