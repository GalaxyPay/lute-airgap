# Files that cross the airgap

Two kinds of file travel on the transfer stick, in its `lute-airgap` folder.
Each is UTF-8 JSON with a `format` name and a version `v`. A reader must
refuse a file whose `format` or `v` it does not know.

The signer reads and writes these in
[signer/internal/format](../signer/internal/format/format.go). Lute does so in
`src/utils/airgapFormat.ts`. The two are written in different languages and
held together by a shared fixture: a request written by Lute, which the
signer must accept and sign, and whose signed form Lute must accept in turn
([signer/internal/interop](../signer/internal/interop/interop_test.go)).

| File                    | Written by | Read by | Contains                       |
| ----------------------- | ---------- | ------- | ------------------------------ |
| `accounts.json`         | signer     | Lute    | public addresses               |
| `lute-<id>.json`        | Lute       | signer  | transactions to sign           |
| `lute-<id>.signed.json` | signer     | Lute    | the same file, with signatures |

There is one file per request. The signer adds its signatures to the
request, writes it as `lute-<id>.signed.json`, and then deletes
`lute-<id>.json`. If signing is cut short between the two steps, both may
be present; they are the same request, and the signed one wins. The name
tells the user which state a file is in, but a reader goes by its contents.

Nothing secret is ever written to the transfer stick.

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
`matchSignedToRequest` does this.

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
