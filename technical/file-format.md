# Files that cross the airgap

Three kinds of file travel on the transfer stick, all in its `lute-airgap`
folder. Each is UTF-8 JSON with a `format` name and a version `v`. A reader
must refuse a file whose `format` or `v` it does not know.

The signer reads and writes these in
[signer/internal/format](../signer/internal/format/format.go). Lute does so in
`src/utils/airgapFormat.ts`. The two are written in different languages and
held together by a shared fixture: a request written by Lute, which the
signer must accept and sign, and whose signed answer Lute must accept in
turn ([signer/internal/interop](../signer/internal/interop/interop_test.go)).

| File                      | Written by | Read by | Contains                  |
| ------------------------- | ---------- | ------- | ------------------------- |
| `accounts.json`           | signer     | Lute    | public addresses          |
| `lute-<id>.unsigned.json` | Lute       | signer  | transactions to sign      |
| `lute-<id>.signed.json`   | signer     | Lute    | the same, with signatures |

Nothing secret is ever written to the transfer stick.

## Request: `lute-airgap/unsigned`

```json
{
  "format": "lute-airgap/unsigned",
  "v": 1,
  "id": "k3m9x2pq7h",
  "created": "2026-11-28T10:00:00.000Z",
  "origin": "Lute 2.2.0",
  "txns": [
    { "txn": "<base64>", "signer": "<address>" },
    { "txn": "<base64>", "signer": null }
  ],
  "assets": {
    "31566704": { "name": "USDC", "unit": "USDC", "decimals": 6 }
  }
}
```

- `id`: 4 to 64 characters from `A-Z a-z 0-9 _ -`. Chosen at random by the
  wallet; it ties the signed file back to this request.
- `txns[].txn`: base64 of the canonical msgpack encoding of an unsigned
  transaction. A non-canonical encoding is refused.
- `txns[].signer`: the address whose key must sign. This is the sender, or
  the sender's auth address when the account is rekeyed. `null` marks a
  transaction that is included only so the person signing can see the whole
  atomic group.
- `assets`: optional, keyed by asset id. `decimals` is required in each entry.
- `created`, `origin`: optional and informational.
- At most 256 transactions and 4 MiB.

A wallet must put **every** transaction of an atomic group in the file, in
group order, whether or not the device signs it. The signer recomputes each
group id from the transactions present, and warns loudly when a group is
incomplete: the missing members would execute together with what is signed,
unseen.

### What the signer trusts

Only the transaction bytes. `origin` is shown as a claim. Asset names and
decimals are shown as "Wallet says", beside the amount in base units and the
asset id, which are what is actually signed. A compromised online computer
can lie in the hints, but cannot change what the raw values show.

## Answer: `lute-airgap/signed`

```json
{
  "format": "lute-airgap/signed",
  "v": 1,
  "id": "k3m9x2pq7h",
  "stxns": ["<base64>", null]
}
```

- `id`: copied from the request.
- `stxns`: one entry per request transaction, in the same order. Each is
  base64 of the canonical msgpack `SignedTransaction`, or `null` where the
  device did not sign: the entry was context only, or the device holds no
  key for its `signer`.

An ed25519 signature is carried in `sig`, a Falcon-1024 signature in `pqsig`
together with its scheme, salt and public key. When the signing key is not
the sender's own, `sgnr` is set.

A wallet accepting this file must check that the `id` and length match its
request and that the transaction inside each signed entry is byte-identical
to the one it sent. `matchSignedToRequest` does this.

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
    { "addr": "<address>", "type": "algo25", "name": "Spending" }
  ]
}
```

- `type`: `falcon25` (Falcon-1024, deterministic) or `algo25` (ed25519).
  Both come from a 25-word Algorand mnemonic; the same words give a
  different address for each type.
- `falconPk`: required for `falcon25`. The address is a hash of this key, so
  a wallet must derive the address from it and refuse a mismatch. Lute needs
  the key to shape fee simulations before any signature exists.

## Key derivation

Both key types come from the 32-byte seed that a 25-word Algorand mnemonic
encodes.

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
