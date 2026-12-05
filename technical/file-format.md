# Files that cross the airgap

Two kinds of file travel on the transfer stick, in its `lute-airgap` folder.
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
| `lute-<id>.json`        | wallet     | signer  | transactions to sign           |
| `lute-<id>.signed.json` | signer     | wallet  | the same file, with signatures |

There is one file per request. The signer adds its signatures to the
request, writes it as `lute-<id>.signed.json`, and then deletes
`lute-<id>.json`. If signing is cut short between the two steps, both may
be present; they are the same request, and the signed one wins. The name
tells the user which state a file is in, but a reader goes by its contents.

Nothing secret is ever written to the transfer stick.

With the phone app, the same files can travel as animated QR codes instead;
see [QR transfer](#qr-transfer-la1). The only files that go the other way,
from the online computer to the device, are updates; see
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
- `assets`: optional, keyed by asset id. `decimals` is required in each entry.
- `created`, `origin`: optional, for troubleshooting. Neither is shown when
  the request is reviewed.
- At most 256 transactions and 4 MiB.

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

The signer writes the request back with everything it said, adding to each
transaction it signed a `stxn`: base64 of the canonical msgpack
`SignedTransaction`. A transaction has no `stxn` where the device did not
sign it: it was context only, or the device holds no key for its `signer`.

An ed25519 signature is carried in `sig`, a Falcon-1024 signature in `pqsig`
together with its scheme, salt and public key. When the signing key is not
the sender's own, `sgnr` is set.

The whole `SignedTransaction` is carried, rather than the bare signature,
because a Falcon signature is more than one value, and because it keeps the
Go SDK the only code that encodes one: the wallet only compares bytes, and
any Algorand tool can send the result as it is.

A wallet accepting this file must check that the `id` and length match its
request, and that the transaction inside each `stxn` is byte-identical to
the one it sent. It compares with the request it holds itself, not with the
`txn` fields of the returned file, which a compromised stick could change.
`matchSignedToRequest` in the npm package ([js/src/format.ts](../js/src/format.ts))
does this, and `SigningRequest.submit` calls it.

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
    { "addr": "<address>", "type": "xhd", "name": "HD", "account": 0, "index": 0 }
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
repeats a `seq`, at a few frames a second. Over a clean channel the first `K`
frames are the message in order. Any frames missed are made up by the
mixed frames that follow: on average a frame or two beyond `K` in all,
whichever were missed.

**Receiving.** The reader ignores codes that do not start with `LA1:` or
fail their check, and frames repeating a `seq` already used. It solves for
the blocks by Gaussian elimination over GF(2) as frames arrive. With all `K`
blocks, it cuts the message to `length`, checks its `crc`, and inflates it
within the size the payload may have (4 MiB). A message that fails either
check starts the reader over.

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

The signer uses the Go SDK for this (`mnemonic.ToPQSeed`,
`crypto.Falcon1024AccountFromPQSeed`, `crypto.PQAddress`) and Lute the
JavaScript SDK (`pq25WordMnemonicToSeed`, `addressFromPQKey`). Fixed vectors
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
