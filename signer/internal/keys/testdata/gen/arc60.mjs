// Writes ../../../arc60/testdata/arc60_vectors.json: ARC-60 sign-in
// signatures as Lute makes them, for the signer's Go to match byte for byte
// (../../../arc60/vectors_test.go). Each vector is a SIWA message written by
// canonicalize 5.1.0 (Lute's RFC 8785 library), its authenticator data, the
// 64 bytes Lute signs, sha256(data) || sha256(authenticatorData), and the
// signature of each kind of key:
//
// - algo25: Ed25519 from the 32-byte seed (Lute's ed25519Sign);
// - xhd: XHDWalletAPI.signData of @algorandfoundation/xhd-wallet-api
//   2.0.0-canary.3 at m/44'/283'/account'/0/index (Lute's HdWallet.sign);
// - falcon25: falcon-1024 0.2.0's signCompressed with the key from
//   SHA-512/256("PQK" || "f1" || seed), as algosdk's pq25WordMnemonicToSeed
//   makes it (Lute's Signer.signFalconBytes).
//
// The messages' text fields are drawn from characters canonicalize escapes
// and ones it leaves alone, so the vectors also test the Go canonical writer.
// Inputs come from a fixed SHA-256 stream; run it with ./gen.sh.
import { createHash, createPrivateKey, sign as edSign } from "node:crypto";
import { mkdirSync, writeFileSync } from "node:fs";
import canonicalize from "canonicalize";
import { generateKey, signCompressed, verifyCompressed } from "falcon-1024";
import * as scure from "@scure/bip39";
import { wordlist } from "@scure/bip39/wordlists/english.js";
import * as v2 from "xhd-v2";

const outDir = new URL("../../../arc60/testdata/", import.meta.url);
mkdirSync(outDir, { recursive: true });
const out = new URL("arc60_vectors.json", outDir);

let counter = 0;
function bytes(n) {
  const parts = [];
  let have = 0;
  while (have < n) {
    const h = createHash("sha256").update(`lute-airgap arc60 vectors ${counter++}`).digest();
    parts.push(h);
    have += h.length;
  }
  return new Uint8Array(Buffer.concat(parts).subarray(0, n));
}
const below = (n) => Buffer.from(bytes(4)).readUInt32LE(0) % n;
const hex = (b) => Buffer.from(b).toString("hex");
const b64 = (b) => Buffer.from(b).toString("base64");
const sha256 = (b) => createHash("sha256").update(b).digest();

// --- Algorand addresses ------------------------------------------------------

const B32 = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
function address(pk) {
  const check = createHash("sha512-256").update(pk).digest().subarray(28);
  const all = Buffer.concat([pk, check]);
  let bits = 0;
  let value = 0;
  let s = "";
  for (const byte of all) {
    value = (value << 8) | byte;
    bits += 8;
    while (bits >= 5) {
      s += B32[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
  }
  if (bits > 0) s += B32[(value << (5 - bits)) & 31];
  return s;
}

// --- the keys --------------------------------------------------------------

function ed25519Key(seed) {
  // PKCS#8 wrapping of a raw Ed25519 seed.
  const der = Buffer.concat([Buffer.from("302e020100300506032b657004220420", "hex"), Buffer.from(seed)]);
  return createPrivateKey({ key: der, format: "der", type: "pkcs8" });
}

function algo25(seed, msg) {
  const key = ed25519Key(seed);
  const pub = key.export({ format: "jwk" }).x;
  return { publicKey: hex(Buffer.from(pub, "base64url")), signature: hex(edSign(null, msg, key)) };
}

const api = new v2.XHDWalletAPI();
async function xhd(entropy, account, index, msg) {
  const phrase = scure.entropyToMnemonic(entropy, wordlist);
  const root = v2.fromSeed(scure.mnemonicToSeedSync(phrase, ""));
  const pub = await api.keyGen(new Uint8Array(root), v2.KeyContext.Address, account, index, v2.BIP32DerivationType.Peikert);
  const sig = await api.signData(new Uint8Array(root), v2.KeyContext.Address, account, index, msg, v2.BIP32DerivationType.Peikert);
  return { publicKey: hex(pub), signature: hex(sig) };
}

function falcon(seed, msg) {
  const keySeed = createHash("sha512-256")
    .update(Buffer.concat([Buffer.from("PQK"), Buffer.from("f1"), Buffer.from(seed)]))
    .digest();
  const { publicKey, privateKey } = generateKey(new Uint8Array(keySeed));
  const signature = signCompressed(privateKey, msg);
  if (!verifyCompressed(publicKey, signature, msg)) throw new Error("Falcon signature does not verify");
  // Deterministic Falcon: signing again gives the same bytes.
  if (hex(signCompressed(privateKey, msg)) !== hex(signature)) throw new Error("Falcon signing is not deterministic");
  privateKey.fill(0);
  return { publicKey: hex(publicKey), signature: hex(signature) };
}

// --- the messages ----------------------------------------------------------

// Characters canonicalize escapes, and ones it must leave as they are.
const POOL = ["a", "Z", "0", " ", "/", "<", "&", '"', "\\", "\n", "\t", "\b", "\f", "\r", "\u0000", "\u001f", "\u007f", "é", "ß", " ", " ", "😀", "日本"];
function text(max) {
  let s = "";
  const n = below(max + 1);
  for (let i = 0; i < n; i++) s += POOL[below(POOL.length)];
  return s;
}

const CHAINS = ["algorand:wGHE2Pwdvd7S12BL5FaOP20EGYesN73k", "algorand:SGO1GKSzyE7IEPItTxCByw9x8FmnrCDe", "algorand:localnet", "283"];

function siwa(domain, accountAddress, type) {
  const m = {
    domain,
    account_address: accountAddress,
    uri: `https://${domain}/${text(6)}`,
    version: "1",
    chain_id: CHAINS[below(CHAINS.length)],
    type,
  };
  const optional = ["statement", "nonce", "issued-at", "expiration-time", "not-before", "request-id"];
  for (const k of optional) if (below(2)) m[k] = k === "statement" ? text(40) : text(12);
  if (below(2)) m.resources = Array.from({ length: below(4) }, () => text(10));
  // Insertion order is shuffled: canonicalize sorts it.
  const keys = Object.keys(m).sort(() => (below(2) ? 1 : -1));
  return Object.fromEntries(keys.map((k) => [k, m[k]]));
}

const vectors = [];
for (let n = 0; n < 48; n++) {
  const kind = ["algo25", "xhd", "falcon25"][n % 3];
  const seed = bytes(32);
  const account = kind === "xhd" ? below(4) : 0;
  const index = kind === "xhd" ? below(3) : 0;
  const domain = ["example.com", "app.example.org", "localhost:5173", `${hex(bytes(3))}.test`][below(4)];
  const authenticatorData = Buffer.concat([sha256(domain), Buffer.from(bytes(below(3) * 18))]);

  // The account signing in: an ed25519 address of its own, as a rekeyed
  // account or a Falcon account's sign-in still names one.
  const accountAddress = address(Buffer.from(bytes(32)));
  const type = kind === "falcon25" ? "falcon-1024-det" : "ed25519";
  const data = Buffer.from(canonicalize(siwa(domain, accountAddress, type)), "utf8");
  const toSign = Buffer.concat([sha256(data), sha256(authenticatorData)]);

  const signed =
    kind === "algo25" ? algo25(seed, toSign) : kind === "xhd" ? await xhd(seed, account, index, toSign) : falcon(seed, toSign);
  vectors.push({
    type: kind,
    seed: hex(seed),
    ...(kind === "xhd" ? { account, index } : {}),
    domain,
    data: b64(data),
    authenticatorData: b64(authenticatorData),
    toSign: hex(toSign),
    ...signed,
  });
}

const file = {
  about:
    "ARC-60 sign-in signatures as Lute makes them: canonicalize 5.1.0, node:crypto Ed25519, @algorandfoundation/xhd-wallet-api 2.0.0-canary.3 signData, falcon-1024 0.2.0 signCompressed. Made by signer/internal/keys/testdata/gen/arc60.mjs; do not edit.",
  vectors,
};
writeFileSync(out, JSON.stringify(file, null, 1) + "\n");
console.error(`wrote ${vectors.length} ARC-60 vectors`);
