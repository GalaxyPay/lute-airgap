// Writes ../xhd_vectors.json: what @algorandfoundation/xhd-wallet-api
// computes for many inputs, in two versions that must agree byte for byte:
// 1.0.3, the last built on libsodium, and 2.0.0-canary.3, built on noble,
// which Lute pins. The signer's Go port (../../xhd.go) is tested against
// every byte. The phrases also go through @scure/bip39 (which Lute uses) and
// bip39 (which 1.0.3 uses), and those must agree too.
//
// Inputs come from a fixed SHA-256 stream, so running this again writes the
// same file. Run it with ./gen.sh; it is never part of a build.
import { createHash, createHmac } from "node:crypto";
import { writeFileSync } from "node:fs";
import * as scure from "@scure/bip39";
import { wordlist } from "@scure/bip39/wordlists/english.js";
import bip39 from "bip39";
import * as v1 from "xhd-v1";
import * as v2 from "xhd-v2";

const out = new URL("../xhd_vectors.json", import.meta.url);

// --- deterministic input stream -------------------------------------------

let counter = 0;
function bytes(n) {
  const parts = [];
  let have = 0;
  while (have < n) {
    const h = createHash("sha256").update(`lute-airgap xhd vectors ${counter++}`).digest();
    parts.push(h);
    have += h.length;
  }
  return new Uint8Array(Buffer.concat(parts).subarray(0, n));
}
function below(n) {
  // n <= 2^31; bias is irrelevant here.
  return Buffer.from(bytes(4)).readUInt32LE(0) % n;
}

const hex = (b) => Buffer.from(b).toString("hex");
function same(what, ...values) {
  const first = hex(values[0]);
  for (const v of values.slice(1)) {
    if (hex(v) !== first) throw new Error(`libraries disagree on ${what}: ${first} vs ${hex(v)}`);
  }
  return first;
}

// --- the libraries ---------------------------------------------------------

const api1 = new v1.XHDWalletAPI();
const api2 = new v2.XHDWalletAPI();
const H = 0x80000000;
const PEIKERT = 9;
const KHOVRATOVICH = 32;
const type = (g) => (g === PEIKERT ? v2.BIP32DerivationType.Peikert : v2.BIP32DerivationType.Khovratovich);
const addressPath = (account, index) => [H + 44, H + 283, H + account, 0, index];

function root(seed) {
  return same("root key", v1.fromSeed(Buffer.from(seed)), v2.fromSeed(new Uint8Array(seed)));
}

// How many times fromSeed rehashed before kL was usable. Computed here only
// to make sure the vectors cover the loop; the libraries are what is tested.
function retries(seed) {
  let k = createHash("sha512").update(seed).digest();
  let n = 0;
  while ((k[31] & 0x20) !== 0) {
    k = createHmac("sha512", k.subarray(0, 32)).update(k.subarray(32)).digest();
    n++;
  }
  return n;
}

async function derive(rootKey, path, g) {
  const r = Buffer.from(rootKey, "hex");
  return same(
    `key at ${path}`,
    await api1.deriveKey(new Uint8Array(r), path, true, type(g)),
    await api2.deriveKey(new Uint8Array(r), path, true, type(g)),
  );
}

async function publicKey(rootKey, account, index, g) {
  const r = Buffer.from(rootKey, "hex");
  return same(
    `public key ${account}/${index}`,
    await api1.keyGen(new Uint8Array(r), v1.KeyContext.Address, account, index, type(g)),
    await api2.keyGen(new Uint8Array(r), v2.KeyContext.Address, account, index, type(g)),
  );
}

// rawSign is private in TypeScript only. Version 1's signData refuses
// messages that begin with any of about forty protocol tags and validates a
// schema, so its rawSign is the comparable function; version 2's signData
// is rawSign with nothing added, and signAlgoTransaction requires "TX".
async function sign(rootKey, account, index, msg, g) {
  const r = () => new Uint8Array(Buffer.from(rootKey, "hex"));
  const path = addressPath(account, index);
  const sigs = [
    await api1.rawSign(r(), path, msg, type(g)),
    await api2.rawSign(r(), path, msg, type(g)),
    await api2.signData(r(), v2.KeyContext.Address, account, index, msg, type(g)),
  ];
  if (msg.length >= 2 && msg[0] === 0x54 && msg[1] === 0x58) {
    sigs.push(await api2.signAlgoTransaction(r(), v2.KeyContext.Address, account, index, msg, type(g)));
  }
  return same(`signature by ${account}/${index}`, ...sigs);
}

async function publicChild(xpub, index, g) {
  const x = Buffer.from(xpub, "hex");
  return same(
    `public child ${index}`,
    await v1.deriveChildNodePublic(new Uint8Array(x), index, g),
    await v2.deriveChildNodePublic(new Uint8Array(x), index, g),
  );
}

// --- the vectors -----------------------------------------------------------

const PHRASES = 64;
const SEEDS = 256;
const DEPTHS = 4;
const MAX = H - 1;

function message() {
  const lengths = [0, 1, 2, 31, 32, 33, 64, 100, 255];
  const kind = below(4);
  if (kind === 0) return bytes(64); // the size of an ARC-60 payload
  if (kind === 1) return new Uint8Array([0x54, 0x58, ...bytes(below(200))]); // "TX" and bytes
  return bytes(lengths[below(lengths.length)]);
}

function pathsFor(n) {
  const fixed = [
    [0, 0],
    [0, 1],
    [1, 0],
  ];
  const special = [
    [MAX, MAX],
    [MAX, 0],
    [0, MAX],
  ];
  return [...fixed, special[n % special.length], [below(H), below(H)], [below(16), below(16)]];
}

const phrases = [];
for (let n = 0; n < PHRASES; n++) {
  const entropy = bytes(32);
  const mnemonic = scure.entropyToMnemonic(entropy, wordlist);
  if (bip39.entropyToMnemonic(Buffer.from(entropy)) !== mnemonic) throw new Error("BIP-39 libraries disagree on words");
  const seed = same("seed", scure.mnemonicToSeedSync(mnemonic, ""), bip39.mnemonicToSeedSync(mnemonic, ""));
  const rootKey = root(Buffer.from(seed, "hex"));

  const keys = [];
  for (const [account, index] of pathsFor(n)) {
    const xprv = await derive(rootKey, addressPath(account, index), PEIKERT);
    const pub = await publicKey(rootKey, account, index, PEIKERT);
    const khovratovich = await publicKey(rootKey, account, index, KHOVRATOVICH);
    keys.push({ account, index, xprv, pub, khovratovich });
  }

  const signatures = [];
  for (let s = 0; s < 4; s++) {
    const g = s === 3 ? KHOVRATOVICH : PEIKERT;
    const { account, index } = keys[below(keys.length)];
    const msg = message();
    signatures.push({ account, index, g, msg: hex(msg), sig: await sign(rootKey, account, index, msg, g) });
  }

  // Extended public key at m/44'/283'/account'/0, as Lute stores it, and
  // children derived from it without the private key.
  const account = below(8);
  const children = [];
  for (const g of [PEIKERT, KHOVRATOVICH]) {
    const r = () => new Uint8Array(Buffer.from(rootKey, "hex"));
    const path = [H + 44, H + 283, H + account, 0];
    const xpub = same(
      "extended public key",
      await api1.deriveKey(r(), path, false, type(g)),
      await api2.deriveKey(r(), path, false, type(g)),
    );
    const index = below(H);
    children.push({ account, g, xpub, index, child: await publicChild(xpub, index, g) });
  }

  phrases.push({ entropy: hex(entropy), mnemonic, seed, root: rootKey, retries: retries(Buffer.from(seed, "hex")), keys, signatures, publicChildren: children });
}

// Root keys alone, from 64-byte seeds, for many more inputs than the phrases
// above, plus the all-zero and all-one seeds.
const seeds = [];
for (const seed of [new Uint8Array(64), new Uint8Array(64).fill(0xff), ...Array.from({ length: SEEDS }, () => bytes(64))]) {
  seeds.push({ seed: hex(seed), root: root(seed), retries: retries(Buffer.from(seed)) });
}

// How far /0 can go below m/44'/283'/0'/0/0 before kL + 8*zL reaches 2^255.
const depths = [];
for (let n = 0; n < DEPTHS; n++) {
  const rootKey = phrases[n].root;
  const path = addressPath(0, 0);
  let levels = 0;
  for (;;) {
    let r1, r2;
    try {
      r1 = await api1.deriveKey(new Uint8Array(Buffer.from(rootKey, "hex")), [...path, ...Array(levels + 1).fill(0)], true, type(PEIKERT));
    } catch {
      r1 = null;
    }
    try {
      r2 = await api2.deriveKey(new Uint8Array(Buffer.from(rootKey, "hex")), [...path, ...Array(levels + 1).fill(0)], true, type(PEIKERT));
    } catch {
      r2 = null;
    }
    if ((r1 === null) !== (r2 === null)) throw new Error("libraries disagree on depth");
    if (r1 === null) break;
    same("deep key", r1, r2);
    levels++;
  }
  depths.push({ root: rootKey, extra: levels });
}

const counts = [...phrases, ...seeds].map((v) => v.retries);
for (const want of [0, 1, 2]) {
  if (!counts.includes(want)) throw new Error(`no vector rehashes the root ${want} times`);
}
if (!counts.some((c) => c >= 3)) throw new Error("no vector rehashes the root 3 or more times");

const file = {
  about:
    "Output of @algorandfoundation/xhd-wallet-api 1.0.3 and 2.0.0-canary.3, which agreed on every value, and of @scure/bip39 2.0.1 and bip39 3.1.0. Made by gen/gen.mjs; do not edit.",
  phrases,
  seeds,
  depths,
};
writeFileSync(out, JSON.stringify(file, null, 1) + "\n");
console.error(`wrote ${phrases.length} phrases, ${seeds.length} seeds, ${depths.length} depths`);
