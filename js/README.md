# @galaxypay/lute-airgap

Sign Algorand transactions, and ARC-60 sign-ins ("Sign in with Algorand"),
with keys kept on a [Lute Airgap](https://airgap.lute.app) device: a USB stick that boots a PC
with no networking, or an Android phone kept offline. Ed25519 and
Falcon-1024 keys are supported. The wallet holds only addresses. Requests and
signatures cross the airgap as files on a USB stick or as animated QR codes.

This package is the wallet side of that exchange. The device is in the
[same repository](https://github.com/GalaxyPay/lute-airgap), and the files are
specified in
[technical/file-format.md](https://github.com/GalaxyPay/lute-airgap/blob/main/technical/file-format.md).

```sh
npm install @galaxypay/lute-airgap algosdk
```

`algosdk` 3.9 or later is a peer dependency.

It needs WebCrypto (`crypto.subtle`) with SHA-256 and Ed25519, which
verifies the device's Ed25519 signatures: current Chrome, Edge, Firefox and
Safari on a secure (https) page, and Node 20 or later. Where it is missing,
checking a signature fails with a `FormatError` (`cannot-verify`); a
signature is never passed unchecked for want of it.

## Entry points

| Import                            | What                                                                  | Runs in    |
| --------------------------------- | --------------------------------------------------------------------- | ---------- |
| `@galaxypay/lute-airgap`          | `format`, `qr` and `session` together                                 | WebCrypto  |
| `@galaxypay/lute-airgap/format`   | Read and write request, signed and accounts files; check signed files | WebCrypto  |
| `@galaxypay/lute-airgap/qr`       | The animated QR codes as text: `QrEncoder`, `QrDecoder`               | anywhere\* |
| `@galaxypay/lute-airgap/session`  | A signing or sign-in request: build, present, accept the answer       | WebCrypto  |
| `@galaxypay/lute-airgap/web`      | Save to and read from the transfer stick, download, file picker       | browser    |
| `@galaxypay/lute-airgap/qr-dom`   | Draw the QR loop on a canvas; scan the device's loop with a camera    | browser    |
| `@galaxypay/lute-airgap/keystore` | Airgap keys in the Algorand Foundation keystore, via `key.store.sign` | WebCrypto  |

\* The QR codes are compressed with `CompressionStream` by default. Where
that is missing, as on React Native, pass a `Codec` (see below).

## Signing a group

Put **every** transaction of the atomic group in the request, in order, and
name the address whose key signs each one (`null` for context only). The
device reviews the whole group and warns when part of it is missing. For a
rekeyed account, name the auth address: that is the key the device holds.

```ts
import { createSigningRequest } from "@galaxypay/lute-airgap/session";

const request = createSigningRequest(group, [airgapAddr, null, airgapAddr], {
  origin: "My Wallet 1.4.0",
  assets: { "31566704": { name: "USDC", unit: "USDC", decimals: 6 } },
  // Needed when a signer may be a Falcon account (see below).
  verifyFalcon: (message, signature, publicKey) =>
    verifyCompressed(publicKey, signature, message),
});

// Show your dialog. It carries request.text (or request.bytes) to the device
// and passes back what the device returned:
await request.submit(signedFileText); // rejects with FormatError and stays open if it does not match
// or the user gives up:
request.cancel(); // result rejects with RejectedError (code 4001)

const signed = await request.result; // SignedTransaction bytes by group index; null for context
```

A `FormatError`'s message is written for the user and speaks of files. Its
`code` says what went wrong, so a wallet can word its own message, as for a
transfer over QR codes: `wrong-request` (a signed file for another request,
such as one already sent), `unsigned` (the request itself, not yet signed),
`missing-signature`, `mismatch`, `wrong-format`, `unreadable` and others; see
`FormatErrorCode`. The QR codes and the keystore adapter throw it too, for
what a user can run into: `too-big-for-qr` (send a file instead),
`unreadable` (scanned codes that hold no file), `missing-signature` and
`not-a-transaction` (a key asked to sign something else). A plain `Error`
means the calling code is wrong.

```ts
try {
  await request.submit(await scan.result);
} catch (err) {
  if (err instanceof FormatError && err.code === "wrong-request")
    show("That code is for a different request.");
  else throw err;
}
```

`submit` compares every returned transaction byte for byte with the request
the wallet holds, never with the transactions written in the returned file.
It then checks each signature is the kind the device makes, by the key asked
for: one Ed25519 signature, verified here, or one Falcon signature whose
public key hashes to the signer's address, verified with the `verifyFalcon`
you pass (this package has no Falcon of its own); a multisig or logic
signature is refused, and `sgnr` must name the signer exactly when it is not
the sender. So what you put into a multisig, or send, has been checked.

Without `verifyFalcon`, a Falcon signature is refused with `cannot-verify`:
nothing passes unverified by default. A wallet with no Falcon verifier that
sends the result straight to the network, which checks it, can say so with
`allowUnverifiedFalcon: true`; the signature bytes are then not checked
here.

Lengths (names, units, origin) are counted in UTF-8 bytes, as the device
counts them, and addresses must be in their standard spelling
(`isCanonicalAddress`), so `createSigningRequest` refuses a request the
device would refuse.

`requestSignatures(group, signers, present, options)` does the same in one
call, given a `Presenter`: a function that opens your dialog for a request
and settles it. `assetHints(group, lookup)` builds the `assets` hints from
your own asset lookup. The device shows them only as "Wallet says", beside the
raw amounts it can vouch for.

### Over a USB stick, in a browser

```ts
import {
  canSaveToFolder,
  download,
  loadFromFolder,
  pickFile,
  saveToFolder,
} from "@galaxypay/lute-airgap/web";

// On a click: write the request into the stick's lute-airgap folder, or
// download it where folders are not available.
let folder: FileSystemDirectoryHandle | undefined;
if (canSaveToFolder()) folder = await saveToFolder(request);
else download(request);

// Later, on another click: read the signed file back from the same folder,
// which also deletes the request's files from the stick ...
const done = folder && (await loadFromFolder(request, folder));
// ... or let the user pick it (null: fall back to an <input type="file">).
if (!done) {
  const text = await pickFile();
  if (text) await request.submit(text);
}
```

The folder functions need the File System Access API (Chrome and Edge on the
desktop). `braveWithoutFolders()` tells you when the user can turn it on in
Brave (`BRAVE_FLAG`).

### Over QR codes, in a browser

```ts
import { scanQrLoop, showQrLoop } from "@galaxypay/lute-airgap/qr-dom";

const loop = await showQrLoop(canvas, request.bytes, { speed: 12 });
// The user scans it with the phone, signs, and the phone shows its own loop.
loop.stop();

const scan = scanQrLoop(video, {
  onProgress: ({ known, blocks }) => render(`${known} of ${blocks} read`),
});
await request.submit(await scan.result); // rejects with CameraError if there is no camera
```

A `CameraError` has a `reason`, `denied`, `not-found`, `in-use` or `other`,
for a wallet that words its own help: a browser extension's side panel, for
one, cannot ask for the camera, so on `denied` it must send the user to a tab
of its own to allow it.

## Signing in (ARC-60)

A sign-in request carries one ARC-60 `signData` call with the AUTH scope:
a "Sign in with Algorand" message. Give ARC-60's `StdSigData` and metadata,
with `signer` as the address of the key that signs rather than the public
key: for an ed25519 key the address of its public key, for a Falcon
account its address.

```ts
import { createDataRequest } from "@galaxypay/lute-airgap/session";

const request = createDataRequest({
  signer: airgapAddr,
  data: stdSigData.data, // base64 of the SIWA message, canonical JSON
  domain: stdSigData.domain,
  authenticatorData: bytesToBase64(stdSigData.authenticatorData),
  requestId: stdSigData.requestId,
  hdPath: stdSigData.hdPath,
  scheme: stdSigData.scheme, // omit for ed25519
  scope: metadata.scope, // 1
  encoding: metadata.encoding, // "base64"
});

// Carry it as a transaction request is carried, then:
const signature = await request.submit(signedFileText); // it verifies
```

The device checks the request as Lute does: AUTH scope, base64 encoding,
authenticator data that starts with `sha256(domain)`, a SIWA message in
canonical JSON (RFC 8785) for that domain, and a scheme that matches the
key. It shows the message and signs `sha256(data) || sha256(authenticatorData)`.
It cannot see which site asked; the wallet must check the domain against
the site, as Lute does. `submit` checks that every field the device signs
or shows came back as it was sent and that an ed25519 signature verifies
(`bad-signature` if not). For a Falcon account (`scheme:
"falcon-1024-det"`), pass `verify` in the options, a function of the 64
bytes signed and the signature, with the account's public key in it: then
a bad Falcon signature leaves the request open too. Without `verify`,
`createDataRequest` refuses a Falcon sign-in (`cannot-verify`) unless you
pass `allowUnverifiedFalcon: true`, and it refuses any other scheme. The
web and QR transports take a sign-in request as they take a transaction
request.

## Adding the device's accounts

The device exports an accounts file (`accounts.json`, or a QR loop):

```ts
import { parseAccountsFile } from "@galaxypay/lute-airgap/format";

const { accounts } = parseAccountsFile(textOrBytes);
// [{ addr, type: "falcon25" | "algo25" | "xhd", name?, falconPk?, account?, index? }]
```

A Falcon account must carry the public key its address is a hash of, and a
mismatched pair is refused. So is a file that lists an address or a name
twice, or a name with invisible characters or a space at either end. Names
that differ only by look-alike letters of another script cannot be caught:
show the address beside the name wherever the user chooses an account. An `xhd` account (an HD wallet's, from a
24-word phrase) signs as Ed25519 and carries the `account` and `index` of
its path, m/44'/283'/account'/0/index. Keep `falconPk`: you need it to simulate
transactions before any signature exists.

## With the Algorand Foundation keystore

[`@algorandfoundation/keystore`](https://github.com/algorandfoundation/wallet-provider-extensions/tree/main/keystore)
signs by key id through `key.store.sign`. This package plugs airgap keys into
it without changing it. Wrap the platform's storage driver with `withAirgap`,
and add `airgapShim` to the keystore's shims. Every other key works as before.

```ts
import {
  createKeyStore,
  createDefaultShims,
} from "@algorandfoundation/keystore-core";
import {
  addAirgapKeys,
  AirgapBatch,
  airgapShim,
  withAirgap,
} from "@galaxypay/lute-airgap/keystore";

const driver = withAirgap(platformDriver, {
  present: openAirgapDialog, // your Presenter
  // verifyFalcon is needed for Falcon keys, as in createSigningRequest.
  request: { origin: "My Wallet 1.4.0", verifyFalcon },
});
const keystore = createKeyStore({
  driver,
  store,
  shims: async () => [...(await createDefaultShims()), airgapShim],
});

// Record the device's accounts. Nothing secret is stored.
const [keyId] = await addAirgapKeys(driver, store, accounts);

// Sign a group in one trip to the device: every call that carries the same
// batch in its context is answered from one request. (keystore.batchSign
// with the same context does the same.)
const batch = new AirgapBatch(group, [airgapAddr, null, airgapAddr]);
const ctx = { airgap: { batch } };
const sigs = await Promise.all([
  keystore.sign(keyId, group[0].bytesToSign(), undefined, ctx),
  keystore.sign(keyId, group[2].bytesToSign(), undefined, ctx),
]);
// sigs are bare signatures (64-byte ed25519, or Falcon's compressed signature).
// Or take the device's SignedTransactions whole:
const blobs = await batch.signedTransactions();
```

Through the keystore, keys sign only transactions, given as `bytesToSign()`
("TX" and the transaction); sign-ins go through `createDataRequest`. Without a batch, each `sign` call becomes its own request for
one transaction, and the device warns that the rest of its group is missing.
The context can also carry a `present` of its own, which overrides the
driver's, and a `signal` to cancel. A Falcon key's signature is verified
with the `verifyFalcon` in the driver's `request` options before `sign`
returns, and refused without one (or pass `allowUnverifiedFalcon`).
`keystore.verify` checks ed25519 signatures only.

How it works: for an airgap key, the wrapped driver's `use()` gives the
engine a key handle instead of key material, and that handle carries the
call's context. The shim adds the `Lute-Airgap` algorithm, whose `sign()`
recognizes the handle and runs the exchange. The engine's `import()` takes
only keys with secret material, so `addAirgapKeys` writes the records through
the driver and the reactive store, as the engine itself does.

## React Native

`format`, `session`, `qr` and `keystore` have no DOM dependencies. Draw and
scan the QR codes with your own camera and QR components: `QrEncoder.next()`
gives the text of each code to show, and `QrDecoder.add(text)` takes each
code scanned. Hermes has no `CompressionStream`, so pass a `Codec` doing raw
DEFLATE, for example with [fflate](https://github.com/101arrowz/fflate).
`inflate` must stop once the output passes `max`: the codes come from outside
the wallet, and a small message can inflate to gigabytes. It should also
return `undefined` for a message with bytes after the end of the DEFLATE
stream, as the default codec and the device do.

```ts
import { deflateSync, Inflate } from "fflate";
import { QrDecoder, QrEncoder, type Codec } from "@galaxypay/lute-airgap/qr";

const codec: Codec = {
  deflate: async (p) => deflateSync(p),
  inflate: async (m, max) => {
    const chunks: Uint8Array[] = [];
    let size = 0;
    const inflater = new Inflate((chunk) => {
      size += chunk.length;
      if (size <= max) chunks.push(chunk);
    });
    try {
      // In small pieces, so a bomb is caught early.
      for (let i = 0; i < m.length && size <= max; i += 1024)
        inflater.push(m.subarray(i, i + 1024), i + 1024 >= m.length);
    } catch {
      return undefined;
    }
    if (size > max) return undefined;
    const out = new Uint8Array(size);
    let o = 0;
    for (const c of chunks) (out.set(c, o), (o += c.length));
    return out;
  },
};
const encoder = await QrEncoder.create(request.bytes, { codec });
const decoder = new QrDecoder(undefined, codec);
```

## Changes

### 0.6.0

Stricter checks, some of which change what callers must pass:

- **Falcon signatures are no longer accepted unverified by default.**
  `matchSignedToRequest`, `SigningRequest.submit` and the keystore adapter
  refuse a Falcon signature with the new `FormatError` code `cannot-verify`
  unless given `verifyFalcon`, or `allowUnverifiedFalcon: true`.
  `createDataRequest` refuses a Falcon sign-in without `verify` (or
  `allowUnverifiedFalcon: true`), and any scheme other than `ed25519` and
  `falcon-1024-det` (`DATA_SCHEMES`).
- A runtime without WebCrypto Ed25519 gets `cannot-verify`, not a plain
  error.
- Addresses must be in their standard spelling; `isCanonicalAddress` is
  exported. Base64 must be padded and encode back to itself.
- `buildDataFile` and `createDataRequest` check `origin` and `created`, and
  copy no other extra keys.
- `parseAccountsFile` refuses duplicate names, names with a space at either
  end, more invisible characters, and non-standard addresses.
  `MAX_ACCOUNTS` and `MAX_ACCOUNT_NAME_BYTES` are exported.
- A file given as a string is measured in UTF-8 bytes.
- `qr` is pinned to an exact version.

## License

[MIT](LICENSE). The rest of the repository, including the device's signer,
is AGPL-3.0.
