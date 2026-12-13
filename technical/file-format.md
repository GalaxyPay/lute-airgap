# Files that cross the airgap

Three kinds of file travel on the transfer stick, in its `lute-airgap`
folder: requests to sign transactions, requests to sign in (ARC-60), and
the list of accounts.
Each is UTF-8 JSON with a `format` name and a version `v`. A reader must
refuse a file whose `format` or `v` it does not know.

The signer reads and writes these in
[signer/internal/format](../signer/internal/format/format.go). Wallets do so
with the npm package `@galaxypay/lute-airgap`
([js/src/format.ts](../js/src/format.ts)). The two are written in different
languages and held together by a shared fixture: a request written by the
package, which the signer must accept and sign, and whose signed form the
package must accept in turn
([signer/internal/interop](../signer/internal/interop/interop_test.go)).

| File                    | Written by | Read by | Contains                       |
| ----------------------- | ---------- | ------- | ------------------------------ |
| `accounts.json`         | signer     | wallet  | public addresses               |
| `lute-<id>.json`        | wallet     | signer  | transactions, or a sign-in     |
| `lute-<id>.signed.json` | signer     | wallet  | the same file, with signatures |

There is one file per request. The signer adds its signatures to the
request, writes it as `lute-<id>.signed.json`, and then deletes
`lute-<id>.json`. If signing is cut short between the two steps, both may
be present; they are the same request. The signer then lists it once and
reads the unsigned file, the original, so it can be signed again; a wallet
reads the signed one and removes both. The name tells the user which state
a file is in, but a reader goes by its contents.

Nothing secret is ever written to the transfer stick.

With the phone app, the same files can travel as animated QR codes instead;
see [QR transfer](#qr-transfer-la1). Besides requests, the only files that
go from the online computer to the device are updates; see
[Update packages](#update-packages).

## Transactions: `lute-airgap/txns`

```json
{
  "format": "lute-airgap/txns",
  "v": 1,
  "id": "k3m9x2pq7h",
  "created": "2026-11-28T10:00:00.000Z",
  "origin": "Lute 2.2.0",
  "txns": [
    { "txn": "<base64>", "signer": "<address>", "stxn": "<base64>" },
    { "txn": "<base64>", "signer": null }
  ],
  "assets": {
    "31566704": { "name": "USDC", "unit": "USDC", "decimals": 6 }
  }
}
```

This is a request after signing. Before signing there is no `stxn`.

- `id`: 4 to 64 characters from `A-Z a-z 0-9 _ -`. Chosen at random by the
  wallet; it ties the signed file back to this request.
- `txns[].txn`: base64 of the canonical msgpack encoding of an unsigned
  transaction. A non-canonical encoding is refused.
- `txns[].signer`: the address whose key must sign. This is the sender, or
  the sender's auth address when the account is rekeyed. `null` marks a
  transaction that is included only so the person signing can see the whole
  atomic group.
- `txns[].stxn`: added by the signer; see [Signatures](#signatures).
- `assets`: optional, keyed by asset id (1 to 20 digits). `decimals` is
  required in each entry, an integer from 0 to 19; `name` is at most 64
  bytes and `unit` at most 16.
- `created`, `origin`: optional, for troubleshooting, at most 64 and 128
  bytes. Neither is shown when the request is reviewed.
- At most 256 transactions and 4 MiB.

Every length limit in these files, the 4 MiB of the file itself included,
is in bytes of UTF-8, as the signer (in Go) counts them, not in characters:
a name of 30 CJK characters is 90 bytes.

Addresses are written in their standard spelling. The last character of an
address carries two unused bits, so some decoders accept four spellings of
each address; both sides refuse all but the one an encoder writes, so that
two spellings can never stand for two accounts. Base64 is the standard
alphabet with padding, and must be what an encoder would write for the
bytes it decodes to: unpadded text, or stray bits in the last character,
are refused.

A wallet must put **every** transaction of an atomic group in the file, in
group order, whether or not the device signs it. The signer recomputes each
group id from the transactions present, and warns loudly when a group is
incomplete: the missing members would execute together with what is signed,
unseen.

### What the signer trusts

Only the transaction bytes. Asset names and decimals are shown as "Wallet
says", beside the amount in base units and the asset id, which are what is
actually signed. A compromised online computer can lie in the hints, but
cannot change what the raw values show. Signatures already in the file are
ignored: a signed request can be reviewed and signed again, and the new
signatures replace the old.

### Signatures

The signer writes the request back with every field described here as it
was (a field it does not know is dropped), adding to each transaction it
signed a `stxn`: base64 of the canonical msgpack
`SignedTransaction`. A transaction has no `stxn` where the device did not
sign it: it was context only, or the device holds no key for its `signer`.

An ed25519 signature is carried in `sig`, a Falcon-1024 signature in `pqsig`
together with its scheme, salt and public key. When the signing key is not
the sender's own, `sgnr` is set.

The whole `SignedTransaction` is carried, rather than the bare signature,
because a Falcon signature is more than one value, and because it keeps the
Go SDK the only code that encodes one: the wallet compares bytes and
verifies the signature, without building anything, and any Algorand tool
can send the result as it is.

A wallet accepting this file must check that the `id` and length match its
request, that each `stxn` is the canonical encoding of what it decodes to
(so the bytes it sends are the bytes it checked), and that the transaction
inside each `stxn` is byte-identical to the one it sent. It compares with
the request it holds itself, not with the `txn` fields of the returned
file, which a compromised stick could change. It should then check the
signature: exactly one of `sig` and `pqsig`, never `msig` or `lsig`;
`sgnr` set to the requested signer exactly when that is not the sender; an
Ed25519 signature that verifies under the signer's address; a Falcon
signature whose public key hashes to the signer's address, and that
verifies. `matchSignedToRequest` in the npm package
([js/src/format.ts](../js/src/format.ts)) does all of this, and
`SigningRequest.submit` calls it. The package has no Falcon code of its
own, so the wallet passes in a verifier; without one a Falcon signature is
refused, unless the wallet asks to accept it unverified
(`allowUnverifiedFalcon`) and leaves the check to the network.

## Sign-ins: `lute-airgap/data`

One ARC-60 data signature, in the only scope wallets support: AUTH, a "Sign
in with Algorand" (SIWA) message. It is a format of its own rather than an
entry in a transaction file: a signer that predates it would ignore an
unknown field and sign the transactions, but it refuses an unknown format.

```json
{
  "format": "lute-airgap/data",
  "v": 1,
  "id": "k3m9x2pq7h",
  "created": "2026-11-28T10:00:00.000Z",
  "origin": "Lute 2.2.0",
  "signer": "<address>",
  "data": "<base64>",
  "domain": "app.example.com",
  "authenticatorData": "<base64>",
  "requestId": "<text>",
  "hdPath": "m/44'/283'/0'/0/0",
  "scheme": "ed25519",
  "scope": 1,
  "encoding": "base64",
  "signature": "<base64>"
}
```

This is a request after signing. Before signing there is no `signature`.
The fields are ARC-60's `StdSigData` and metadata, except `signer`:

- `id`, `created`, `origin`: as in a transaction file.
- `signer`: the address of the key asked to sign. ARC-60 gives a public
  key; for an ed25519 key this is the address of that key, for a Falcon
  account the account's address (a hash of its public key).
- `data`: base64 of the message, a SIWA object written as canonical JSON
  (RFC 8785), at most 16 KiB.
- `domain`: the site asking, at most 255 bytes.
- `authenticatorData`: base64, at most 1024 bytes, starting with
  `sha256(domain)`.
- `requestId`, `hdPath`, `scheme`: optional, at most 128, 64 and 32 bytes.
  `scheme` is `ed25519` (the default) or `falcon-1024-det`; the npm package
  refuses to build a request with any other.
- `scope`: `1` (AUTH). `encoding`: `base64`.
- `signature`: added by the signer: a bare 64-byte Ed25519 signature, or a
  compressed Falcon-1024 signature, base64. The npm package refuses one
  over 2048 bytes.

### What the signer checks

[signer/internal/arc60](../signer/internal/arc60/arc60.go) makes the checks
Lute makes (`src/classes/LuteData.ts`), and some of its own, in this order:

1. `encoding` is `base64` and `scope` is 1.
2. `authenticatorData` is at least 32 bytes and starts with `sha256(domain)`.
3. `data` is UTF-8 and one JSON object with only SIWA's fields, of the right
   types: `domain`, `account_address`, `uri`, `version`, `chain_id` and
   `type` required; `statement`, `nonce`, `issued-at`, `expiration-time`,
   `not-before` and `request-id` optional text; `resources` an optional
   list of text. `account_address` must be an address. Each field is at
   most 1024 bytes (`uri` and each resource 2048), with at most 32
   resources.
4. `data` is exactly its canonical form, so no duplicate key, spacing or
   alternative escape can hide anything from the review.
5. The message's `domain` is the request's `domain`, its `type` is the
   request's `scheme`, and the scheme is the key's: `ed25519` for `algo25`
   and `xhd`, `falcon-1024-det` for `falcon25`.
6. `hdPath`, when present, is the xhd account's own path; it is refused for
   other keys.
7. The 64 bytes to sign, `sha256(data) || sha256(authenticatorData)`, do
   not begin with `Program`, `PQProgram`, `MsigProgram` or `ProgData`, the
   prefixes under which Algorand verifies an account's signature for a
   logic signature or a program. A site that could grind its message to one of
   them would get a sign-in signature that authorizes spending; see
   [security-model.md, Signing in](security-model.md#signing-in). Lute
   refuses the same prefixes for every sign-in.

The signer then signs `sha256(data) || sha256(authenticatorData)`, 64
bytes it computes itself, as Lute and Pera do. ARC-60 is still a draft, and
its prose and its formula differ; every implementation follows the formula.
Unlike Lute, the signer cannot compare `domain` with the site that asked:
it shows the domain instead.

A wallet accepting the signed file must check that the `id` and every
field the signer signs or shows (`signer`, `data`, `domain`,
`authenticatorData`, `requestId`, `hdPath`, `scheme`, `scope` and
`encoding`) are as it sent them, and must verify the signature. `created`
and `origin` are notes, and are not compared. In the npm package,
`matchSignedData` compares the fields and `verifyDataSignature` verifies an
Ed25519 signature. It cannot verify a Falcon one, since the file does not
carry the public key: the wallet, which has the key from the accounts file,
passes a verifier to `DataSigningRequest`, whose `submit` makes all of
these checks. Without a verifier the package refuses to build a Falcon
sign-in, unless the wallet asks to accept the signature unverified.

## Accounts: `lute-airgap/accounts`

```json
{
  "format": "lute-airgap/accounts",
  "v": 1,
  "accounts": [
    {
      "addr": "<address>",
      "type": "falcon25",
      "name": "Savings",
      "falconPk": "<base64>"
    },
    { "addr": "<address>", "type": "algo25", "name": "Spending" },
    {
      "addr": "<address>",
      "type": "xhd",
      "name": "HD",
      "account": 0,
      "index": 0
    }
  ]
}
```

- `type`: `falcon25` (Falcon-1024, deterministic), `algo25` (ed25519) or
  `xhd` (ed25519, hierarchical deterministic). The first two come from a
  25-word Algorand mnemonic, and the same words give a different address
  for each; `xhd` comes from a 24-word BIP39 mnemonic. A wallet signs for
  an `xhd` account exactly as for an `algo25` one.
- `account`, `index`: required for `xhd`, absent otherwise. The account's
  path under its phrase is m/44'/283'/`account`'/0/`index`; both are
  integers from 0 to 2^31 - 1. A wallet may show them, so the user can
  tell which of a phrase's accounts each is. The signer now makes and
  restores accounts at `index` 0 only, telling a phrase's accounts apart by
  `account` alone; signer 0.15 and earlier could choose another index, and
  such accounts still load and sign, so a wallet must accept any.
- `falconPk`: required for `falcon25`. The address is a hash of this key, so
  a wallet must derive the address from it and refuse a mismatch, as the npm
  package's `parseAccountsFile` does. A wallet needs the key to shape fee
  simulations before any signature exists.
- `name`: optional, at most 64 bytes (the signer allows 40 characters and
  64 bytes).
  Names are unique on a device, compared without regard to case or
  compatibility forms (NFKC), and have no space at either end. The npm
  package refuses a file that lists an address or a name twice, an address
  not in its standard spelling, or a name with a space at either end or
  with control or invisible characters: format characters, line and
  paragraph separators, spaces other than U+0020, the Hangul fillers, the
  braille blank and variation selectors. Names that differ only by
  look-alike letters of another script are not caught, so a wallet should
  show the address with the name.
- `accounts` is always a list: `[]` for a device with no account yet. The
  npm package reads at most 1024 accounts.

## QR transfer: `LA1`

The phone app moves the same two files as animated QR codes instead of on a
stick: the wallet shows the request and scans the signed file and the
accounts file back; the phone does the reverse. The payload is the file's bytes,
exactly as it would be written to the stick, and is checked the same way on
arrival. The QR layer adds no trust; it only carries bytes.

The signer implements it in
[signer/internal/qrstream](../signer/internal/qrstream/qrstream.go) and the
npm package in [js/src/qr.ts](../js/src/qr.ts). Golden vectors
([testdata/vectors.json](../signer/internal/qrstream/testdata/vectors.json))
pin the two to the same frames.

**Message.** The payload compressed with raw DEFLATE (RFC 1951, no zlib or
gzip header). The message is cut into `K = ceil(length / B)` blocks of `B`
bytes each, the last padded with zeros. `B` is at most 2048 and `K` at
most 4096. A message shorter than `B` is sent with `B` set to its length.

**Frame.** Each QR code holds the text `LA1:` followed by the base45
(RFC 9285) encoding of these bytes, all big-endian:

| Bytes | Field  | Meaning                                               |
| ----- | ------ | ----------------------------------------------------- |
| 4     | stream | random per transfer; a new one starts the reader over |
| 4     | seq    | frame number, from 0                                  |
| 4     | length | message length in bytes                               |
| 2     | B      | block size                                            |
| 4     | crc    | CRC-32 (IEEE) of the whole message                    |
| B     | data   | the frame's block, or XOR of blocks                   |
| 4     | check  | CRC-32 (IEEE) of all the bytes above                  |

The text uses only the QR alphanumeric set, so QR encoders pick
alphanumeric mode and every scanner returns it as plain text. Readers
upper-case it and trim whitespace first.

**Which blocks a frame carries.** Frame `seq < K` carries block `seq`.
Frame `seq >= K` carries the XOR of a pseudo-random subset, each block in or
out with even odds: a random linear fountain code, which any `K` independent
frames solve. The subset is drawn from a 32-bit generator, all arithmetic
modulo 2^32:

```text
state = stream XOR (seq * 0x85EBCA6B)
next():  state = state + 0x9E3779B9
         z = state
         z = (z XOR (z >> 16)) * 0x21F0AAAD
         z = (z XOR (z >> 15)) * 0x735A2D97
         return z XOR (z >> 15)
```

For `w = 0, 1, ...` while `32w < K`, draw `x = next()`; block `32w + b` is
in the subset when bit `b` of `x` (least significant first) is set, for each
`b < 32` with `32w + b < K`. An empty subset is replaced by block `seq mod K`.

**Sending.** The sender shows frames `0, 1, 2, ...` in a loop that never
repeats a `seq`, about 12 frames a second by default. Over a clean channel the first `K`
frames are the message in order. Any frames missed are made up by the
mixed frames that follow: on average a frame or two beyond `K` in all,
whichever were missed.

**Receiving.** The reader ignores codes that do not start with `LA1:` or
fail their check, and frames repeating a `seq` already used. It solves for
the blocks by Gaussian elimination over GF(2) as frames arrive. With all `K`
blocks, it cuts the message to `length`, checks its `crc`, and inflates it
within the size the payload may have (4 MiB). The message must be the
DEFLATE stream and nothing more: bytes after the end of the stream are an
error. A message that fails any of these checks starts the reader over.

## Update packages

An update is one tar file, published with each release and carried to
the device on a USB stick: the transfer stick for the stick, any stick
for the phone. The device reads it whole into memory and does not unpack
it on the stick.

| File                                 | For       | Payload                            | Signed as                      |
| ------------------------------------ | --------- | ---------------------------------- | ------------------------------ |
| `lute-airgap-stick-update-<v>.tar`   | the stick | `lute-airgap-stick-update-<v>.efi` | `lute-airgap-stick-update <v>` |
| `lute-airgap-android-update-<v>.tar` | the phone | `lute-airgap-android-<v>.apk`      | `lute-airgap-android <v>`      |

**Container.** A POSIX ustar archive with fixed owner (0), group (0), mode
(0644) and time (0), so the same inputs always give the same bytes. It is
made by [os/pack-update.sh](../os/pack-update.sh).

**Contents.** Exactly two regular files: the payload, and its minisign
signature under the same name plus `.minisig`. Directory entries are
skipped and paths are reduced to their base names; any other entry, a
repeated name, a third file, or a signature over 4 KiB makes the file
not an update. The payload is recognized by its extension, `.efi` on the
stick and `.apk` on the phone, so neither device accepts the other's
package.

**Signature.** The `.minisig` is minisign's (Ed25519 over BLAKE2b-512) by
a release key built into the running version. Its trusted comment, which
the signature covers, is the kind and the version, separated by one
space. A device accepts only its own kind, so a signature made for an
image, or for the other device, never passes, and only a version newer
than its own. The checks are in
[core.go](../signer/internal/core/core.go) (`UnpackUpdate`,
`CheckUpdate`) and [release.go](../signer/internal/release/release.go).

**Size.** The phone refuses a file over 96 MiB before reading further.

The payload installed is the one held in memory that the signature was
checked over, not a second read of the file. On the phone, Android then
also requires the APK to carry the same signing certificate as the
installed app, and a higher version code.

## Key derivation

`algo25` and `falcon25` keys come from the 32-byte seed that a 25-word
Algorand mnemonic encodes.

- `algo25`: the seed is the ed25519 seed, as for any Algorand account.
- `falcon25`: the Falcon key seed is SHA-512/256 of `"PQK"`, the scheme id
  `"f1"` and the 32-byte seed, in that order. Falcon-1024 deterministic key
  generation turns it into the key pair, and the address is the scheme, the
  canonical salt and the public key hashed as the Algorand SDKs define.

The signer computes the Falcon key seed itself (`falconSeed` in
[keys.go](../signer/internal/keys/keys.go), the same hash as the Go SDK's
`mnemonic.ToPQSeed`, taken from the seed without writing out the words)
and uses the Go SDK for the rest (`crypto.Falcon1024AccountFromPQSeed` and
the account's `Address`). Lute uses the JavaScript SDK
(`pq25WordMnemonicToSeed`, `addressFromPQKey`). Fixed vectors
in [keys_test.go](../signer/internal/keys/keys_test.go) pin the two to the
same results, so an account created on the device can be restored in Lute
from its recovery phrase, and the other way round.

`xhd` keys come from a 24-word BIP39 mnemonic, which encodes 32 bytes of
entropy and a checksum, and are derived as ARC-52 and
[@algorandfoundation/xhd-wallet-api](https://github.com/algorandfoundation/xHD-Wallet-API-ts)
define them, with Peikert's amendment (9 bits of each step cleared):

- The BIP39 seed is PBKDF2-HMAC-SHA512 of the words, with the salt
  `"mnemonic"`, no passphrase, and 2048 rounds.
- The root key is BIP32-Ed25519's, from that seed, rehashing rather than
  discarding a seed whose third-highest bit is set, as the library does.
- The account's key is derived along m/44'/283'/account'/0/index, hardened
  where marked. Its scalar signs without RFC 8032's key expansion; the
  signature verifies as ordinary ed25519 by the address's public key.

The signer stores the 32 bytes of entropy and the path, and derives the
key when it signs. [xhd.go](../signer/internal/keys/xhd.go) ports the
library's code, citing its lines; the tests in
[xhd_test.go](../signer/internal/keys/xhd_test.go) hold it to the bytes two
versions of the library produce, so a phrase gives the same accounts on
the device as in Lute or Pera. That is for moving accounts out, in an
emergency: the user docs tell users to restore on the device only phrases
that Lute Airgap made, as a phrase that has been online stays exposed.
