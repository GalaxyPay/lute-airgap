// The files exchanged with a Lute Airgap device, specified in
// technical/file-format.md.
//
// The signer is written in Go and has its own reader and writer. Its interop
// test signs a request written by this module and this package's tests read
// the result back, so a change to the format must be made on both sides.
// Imports nothing but algosdk and touches neither Node nor the DOM.
import {
  addressFromPQKey,
  addressFromPQSig,
  base64ToBytes,
  bytesToBase64,
  decodeAddress,
  decodeSignedTransaction,
  decodeUnsignedTransaction,
  encodeMsgpack,
  FALCON_1024_SCHEME,
  isValidAddress,
  type SignedTransaction,
  type Transaction,
} from "algosdk";

export const TXNS_FORMAT = "lute-airgap/txns";
/** A sign-in request: one ARC-60 data signature. */
export const DATA_FORMAT = "lute-airgap/data";
export const ACCOUNTS_FORMAT = "lute-airgap/accounts";
export const FORMAT_VERSION = 1;

/** Folder on the transfer stick that both sides read and write. */
export const TRANSFER_DIR = "lute-airgap";
/**
 * A request file, lute-<id>.json, is renamed lute-<id>.signed.json when the
 * device signs it. Transaction and sign-in requests are named alike: readers
 * go by the contents, not the name.
 */
export const UNSIGNED_SUFFIX = ".json";
export const SIGNED_SUFFIX = ".signed.json";
export const ACCOUNTS_FILE = "accounts.json";

/** Largest file either side reads, and largest payload a QR transfer carries. */
export const MAX_FILE_BYTES = 4 * 1024 * 1024;
export const MAX_TXNS = 256;
/** Largest ARC-60 message, and authenticator data, a data request carries. */
export const MAX_DATA_BYTES = 16 * 1024;
export const MAX_AUTHENTICATOR_BYTES = 1024;

/**
 * falcon25 and algo25 keys come from 25-word Algorand phrases; xhd keys are
 * Ed25519 keys derived along m/44'/283'/account'/0/index from a 24-word
 * BIP-39 phrase, as HD wallets such as Lute and Pera derive them (ARC-52).
 */
export type AirgapKeyType = "falcon25" | "algo25" | "xhd";

/**
 * What the online wallet says about an asset. The signer cannot check any of
 * it, so it only ever shows these next to the raw on-chain values.
 */
export interface AssetHint {
  name?: string;
  unit?: string;
  decimals: number;
}

export interface TxnItem {
  /** Base64 canonical msgpack of the unsigned transaction. */
  txn: string;
  /**
   * Address whose key must sign: the sender, or its auth address when
   * rekeyed. Null for a transaction included only so its group can be
   * reviewed in full.
   */
  signer: string | null;
  /**
   * Added by the device: base64 canonical msgpack of the SignedTransaction.
   * Absent where it did not sign.
   */
  stxn?: string;
}

/** A request, before or after the device has added its signatures. */
export interface TxnsFile {
  format: typeof TXNS_FORMAT;
  v: typeof FORMAT_VERSION;
  /** Ties the signed file back to this request. */
  id: string;
  created?: string;
  /** Who built the request, e.g. "Lute 2.2.0". For troubleshooting only. */
  origin?: string;
  txns: TxnItem[];
  /** Keyed by asset id. */
  assets?: Record<string, AssetHint>;
}

export interface AirgapAccount {
  addr: string;
  type: AirgapKeyType;
  name?: string;
  /** Base64 Falcon-1024 public key; present for falcon25. */
  falconPk?: string;
  /** Where an xhd account lies under its phrase: m/44'/283'/account'/0/index. Present for xhd. */
  account?: number;
  index?: number;
}

export interface AccountsFile {
  format: typeof ACCOUNTS_FORMAT;
  v: typeof FORMAT_VERSION;
  accounts: AirgapAccount[];
}

/**
 * Why a FormatError was thrown, for a wallet that words its own message:
 * the default messages speak of files, which reads wrongly when the file
 * came over QR codes.
 *
 * - `too-big`: larger than MAX_FILE_BYTES.
 * - `too-big-for-qr`: a request too large to send as QR codes; a file
 *   still works.
 * - `unreadable`: not UTF-8 text, not JSON, or not a JSON object; or QR
 *   codes that did not hold a file.
 * - `wrong-format`: another kind of file, such as an accounts file where a
 *   transaction file was expected.
 * - `unsupported-version`: a format version this package does not read.
 * - `malformed`: the right kind of file, but something in it is invalid.
 * - `wrong-request`: a signed file for a different request, such as one
 *   already answered.
 * - `unsigned`: the request itself, not yet signed by the device.
 * - `missing-signature`: a transaction the device was asked to sign came
 *   back without a signature, as when it does not hold the key, or with
 *   another kind of signature than the device makes (a multisig or logic
 *   signature, or two at once).
 * - `not-a-transaction`: the keystore adapter was asked to sign bytes that
 *   are not a transaction, which an airgapped key never signs.
 * - `mismatch`: what came back is not what was requested: a different
 *   number of transactions, or a signature over another transaction.
 * - `key-mismatch`: a Falcon account whose address is not its public key's.
 * - `bad-signature`: a signature that does not verify under the signer's
 *   key: on a sign-in, or on a transaction (an Ed25519 signature that fails,
 *   a Falcon signature by another key, or one the wallet's Falcon verifier
 *   rejects).
 * - `nothing-to-sign`: a request built with no transaction to sign.
 * - `closed`: a file submitted to a request already answered or cancelled.
 */
export type FormatErrorCode =
  | "too-big"
  | "too-big-for-qr"
  | "unreadable"
  | "wrong-format"
  | "unsupported-version"
  | "malformed"
  | "wrong-request"
  | "unsigned"
  | "missing-signature"
  | "not-a-transaction"
  | "mismatch"
  | "key-mismatch"
  | "bad-signature"
  | "nothing-to-sign"
  | "closed";

/**
 * A file that is not what it should be. The message is meant for the user;
 * `code` says what went wrong, for a wallet that words its own.
 */
export class FormatError extends Error {
  readonly code: FormatErrorCode;
  constructor(message: string, code: FormatErrorCode) {
    super(message);
    this.name = "FormatError";
    this.code = code;
  }
}

const ID_RE = /^[A-Za-z0-9_-]{4,64}$/;
const ID_ALPHABET = "abcdefghjkmnpqrstuvwxyz23456789";

/**
 * A new request id. `random` must be a CSPRNG; it defaults to
 * crypto.getRandomValues.
 */
export function newRequestId(
  random: (bytes: Uint8Array) => Uint8Array = (b) => crypto.getRandomValues(b)
) {
  const bytes = random(new Uint8Array(10));
  let id = "";
  for (const b of bytes) id += ID_ALPHABET[b % ID_ALPHABET.length];
  return id;
}

export function unsignedFileName(id: string) {
  return `lute-${id}${UNSIGNED_SUFFIX}`;
}

export function signedFileName(id: string) {
  return `lute-${id}${SIGNED_SUFFIX}`;
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

/** Accepts the file as text or as the bytes read from the stick or a QR transfer. */
export type FileContents = string | Uint8Array;

function asText(contents: FileContents, what: string) {
  if (typeof contents === "string") return contents;
  if (contents.length > MAX_FILE_BYTES)
    throw new FormatError(`${what} is too big`, "too-big");
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(contents);
  } catch {
    throw new FormatError(`${what} is not UTF-8 text`, "unreadable");
  }
}

function parseJson(contents: FileContents, what: string) {
  const text = asText(contents, what);
  if (text.length > MAX_FILE_BYTES)
    throw new FormatError(`${what} is too big`, "too-big");
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    throw new FormatError(`${what} is not valid JSON`, "unreadable");
  }
  if (!isObject(data))
    throw new FormatError(`${what} is not a JSON object`, "unreadable");
  return data;
}

function checkHeader(
  data: Record<string, unknown>,
  format: string,
  what: string
) {
  if (data.format !== format)
    throw new FormatError(
      `Not ${what} (format is ${String(data.format)})`,
      "wrong-format"
    );
  if (data.v !== FORMAT_VERSION)
    throw new FormatError(
      `Unsupported ${what} version ${String(data.v)}; this software reads version ${FORMAT_VERSION}`,
      "unsupported-version"
    );
}

function checkId(id: unknown): string {
  if (typeof id !== "string" || !ID_RE.test(id))
    throw new FormatError("Missing or malformed request id", "malformed");
  return id;
}

/**
 * Length in UTF-8 bytes, which is how the device (in Go) counts every
 * length limit: a string under the limit in UTF-16 units can be over it in
 * bytes, and the device would refuse the request.
 */
export function byteLength(s: string) {
  return new TextEncoder().encode(s).length;
}

/** s cut to at most max UTF-8 bytes, never inside a character. */
export function truncateBytes(s: string, max: number) {
  if (byteLength(s) <= max) return s;
  let out = "";
  let n = 0;
  for (const ch of s) {
    const len = byteLength(ch);
    if (n + len > max) break;
    out += ch;
    n += len;
  }
  return out;
}

function optionalString(v: unknown, field: string, max: number) {
  if (v === undefined) return undefined;
  if (typeof v !== "string" || byteLength(v) > max)
    throw new FormatError(`Malformed ${field}`, "malformed");
  return v;
}

function b64(v: unknown, field: string): Uint8Array {
  if (typeof v !== "string" || !/^[A-Za-z0-9+/]*={0,2}$/.test(v))
    throw new FormatError(`${field} is not base64`, "malformed");
  try {
    return base64ToBytes(v);
  } catch {
    throw new FormatError(`${field} is not base64`, "malformed");
  }
}

export interface DecodedItem {
  txn: Transaction;
  /** The exact bytes from the file; signed output must carry these back. */
  bytes: Uint8Array;
  signer: string | null;
  /** What the device added, if it signed this one. */
  signed?: { blob: Uint8Array; stxn: SignedTransaction };
}

export interface DecodedTxns {
  file: TxnsFile;
  items: DecodedItem[];
}

/**
 * Reads a transaction file, signed or not. Validates everything, so callers
 * never see a half-formed request.
 */
export function parseTxnsFile(contents: FileContents): DecodedTxns {
  const data = parseJson(contents, "Transaction file");
  checkHeader(data, TXNS_FORMAT, "a Lute Airgap transaction file");
  const id = checkId(data.id);
  if (!Array.isArray(data.txns) || data.txns.length === 0)
    throw new FormatError("Request has no transactions", "malformed");
  if (data.txns.length > MAX_TXNS)
    throw new FormatError(
      `Request has more than ${MAX_TXNS} transactions`,
      "malformed"
    );

  const txns: TxnItem[] = [];
  const items: DecodedItem[] = [];
  data.txns.forEach((raw: unknown, i: number) => {
    const n = i + 1;
    if (!isObject(raw))
      throw new FormatError(`Transaction ${n} is malformed`, "malformed");
    const bytes = b64(raw.txn, `Transaction ${n}`);
    let txn: Transaction;
    try {
      txn = decodeUnsignedTransaction(bytes);
    } catch (err) {
      throw new FormatError(
        `Transaction ${n} cannot be decoded: ${(err as Error).message}`,
        "malformed"
      );
    }
    // A non-canonical encoding would be signed as its canonical form, and
    // the wallet's byte comparison would then reject the result.
    if (!sameBytes(txn.toByte(), bytes))
      throw new FormatError(
        `Transaction ${n} is not canonically encoded`,
        "malformed"
      );
    let signer: string | null;
    if (raw.signer === null || raw.signer === undefined) signer = null;
    else if (typeof raw.signer === "string" && isValidAddress(raw.signer))
      signer = raw.signer;
    else
      throw new FormatError(
        `Transaction ${n} has an invalid signer`,
        "malformed"
      );
    const entry: TxnItem = { txn: raw.txn as string, signer };
    const item: DecodedItem = { txn, bytes, signer };
    if (raw.stxn !== undefined && raw.stxn !== null) {
      const blob = b64(raw.stxn, `Signed transaction ${n}`);
      try {
        item.signed = { blob, stxn: decodeSignedTransaction(blob) };
      } catch (err) {
        throw new FormatError(
          `Signed transaction ${n} cannot be decoded: ${(err as Error).message}`,
          "malformed"
        );
      }
      entry.stxn = raw.stxn as string;
    }
    txns.push(entry);
    items.push(item);
  });

  const assets = checkAssets(data.assets);

  const file: TxnsFile = {
    format: TXNS_FORMAT,
    v: FORMAT_VERSION,
    id,
    created: optionalString(data.created, "created", 64),
    origin: optionalString(data.origin, "origin", 128),
    txns,
    assets,
  };
  return { file, items };
}

/** Asset hints as the device reads them, or a FormatError. */
function checkAssets(v: unknown): Record<string, AssetHint> | undefined {
  if (v === undefined) return undefined;
  if (!isObject(v)) throw new FormatError("Malformed asset hints", "malformed");
  const assets: Record<string, AssetHint> = {};
  for (const [key, raw] of Object.entries(v)) {
    if (!/^\d{1,20}$/.test(key) || !isObject(raw))
      throw new FormatError("Malformed asset hints", "malformed");
    const decimals = raw.decimals;
    if (
      typeof decimals !== "number" ||
      !Number.isInteger(decimals) ||
      decimals < 0 ||
      decimals > 19
    )
      throw new FormatError(`Asset ${key} has invalid decimals`, "malformed");
    const name = optionalString(raw.name, "asset name", 64);
    const unit = optionalString(raw.unit, "asset unit", 16);
    assets[key] = {
      decimals,
      ...(name !== undefined ? { name } : {}),
      ...(unit !== undefined ? { unit } : {}),
    };
  }
  return assets;
}

/**
 * Builds a request, checked as the device will check it, so that a request
 * the device would refuse fails here, where the wallet can say why.
 */
export function buildTxnsFile(
  id: string,
  items: { txn: Transaction; signer: string | null }[],
  extra: Pick<TxnsFile, "origin" | "assets" | "created"> = {}
): TxnsFile {
  if (items.length === 0)
    throw new FormatError("Request has no transactions", "malformed");
  if (items.length > MAX_TXNS)
    throw new FormatError(
      `Request has more than ${MAX_TXNS} transactions`,
      "malformed"
    );
  items.forEach((item, i) => {
    if (item.signer !== null && !isValidAddress(item.signer))
      throw new FormatError(
        `Transaction ${i + 1} has an invalid signer`,
        "malformed"
      );
  });
  const created = optionalString(extra.created, "created", 64);
  const origin = optionalString(extra.origin, "origin", 128);
  const assets = checkAssets(extra.assets);
  return {
    format: TXNS_FORMAT,
    v: FORMAT_VERSION,
    id: checkId(id),
    ...(created !== undefined ? { created } : {}),
    ...(origin !== undefined ? { origin } : {}),
    ...(assets !== undefined ? { assets } : {}),
    txns: items.map((i) => ({
      txn: bytesToBase64(i.txn.toByte()),
      signer: i.signer,
    })),
  };
}

/**
 * What the device does to a request once signed: the same file, with a
 * SignedTransaction beside each transaction it signed. A wallet only reads
 * such files; this is for tests and tools.
 */
export function addSignatures(
  file: TxnsFile,
  stxns: (Uint8Array | null)[]
): TxnsFile {
  return {
    ...file,
    txns: file.txns.map((item, i) => {
      const s = stxns[i];
      return s ? { ...item, stxn: bytesToBase64(s) } : { ...item };
    }),
  };
}

/**
 * Verifies a deterministic Falcon-1024 signature (in compressed form) over
 * message under publicKey. This package has no Falcon of its own; a wallet
 * that has one passes it in.
 */
export type FalconVerifier = (
  message: Uint8Array,
  signature: Uint8Array,
  publicKey: Uint8Array
) => boolean | Promise<boolean>;

export interface SignatureCheck {
  /**
   * Checks Falcon signatures. Without it, a Falcon signature is only
   * checked to be by the signer's key (its public key hashes to the
   * signer's address), and the network checks the rest.
   */
  verifyFalcon?: FalconVerifier;
}

/** Ed25519 with the host's own WebCrypto. */
async function ed25519Verify(
  publicKey: Uint8Array,
  message: Uint8Array,
  signature: Uint8Array
) {
  if (signature.length !== 64) return false;
  const key = await crypto.subtle.importKey(
    "raw",
    publicKey as BufferSource,
    { name: "Ed25519" },
    false,
    ["verify"]
  );
  return crypto.subtle.verify(
    { name: "Ed25519" },
    key,
    signature as BufferSource,
    message as BufferSource
  );
}

/**
 * The wallet's check that a signed file answers the request it made: same
 * id, same length, every signed transaction byte-identical to the one sent
 * out, and signed by the key asked for. Returns the signed blobs by index,
 * null where there was no signer.
 *
 * Everything is compared with the request the wallet holds, never with the
 * transactions written in the file, which could have been changed.
 *
 * Each signature must be the one kind the device makes for its signer: a
 * single Ed25519 signature (`sig`) or a single Falcon signature (`pqsig`),
 * with `sgnr` naming the signer exactly when it is not the sender. An
 * Ed25519 signature is verified here; a Falcon one must be by the key whose
 * hash is the signer's address, and is verified when `check.verifyFalcon`
 * is given. So what a wallet puts into a multisig or sends on is a
 * signature it has checked, not one it trusts the file for.
 */
export async function matchSignedToRequest(
  request: TxnsFile,
  signed: DecodedTxns,
  check: SignatureCheck = {}
): Promise<(Uint8Array | null)[]> {
  if (signed.file.id !== request.id)
    throw new FormatError(
      "This file is for a different request. Pick the file whose name matches the one you saved.",
      "wrong-request"
    );
  if (signed.items.length !== request.txns.length)
    throw new FormatError("Signed file does not match the request", "mismatch");
  if (signed.items.every((item) => !item.signed))
    throw new FormatError(
      "This request has not been signed yet. Take it to the airgapped device and sign it there first.",
      "unsigned"
    );
  const out: (Uint8Array | null)[] = [];
  for (const [i, item] of request.txns.entries()) {
    const entry = signed.items[i]!.signed;
    if (!item.signer) {
      out.push(null);
      continue;
    }
    if (!entry)
      throw new FormatError(
        `Transaction ${i + 1} was not signed. The airgapped device may not hold the key for ${item.signer}.`,
        "missing-signature"
      );
    // The transaction is compared after decoding, but the blob is what gets
    // sent, so the blob must be exactly the canonical encoding of what was
    // decoded: no unknown fields, duplicate keys or other encodings of the
    // same values that a decoder might read another way.
    if (!sameBytes(encodeMsgpack(entry.stxn), entry.blob))
      throw new FormatError(
        `Signed transaction ${i + 1} is not in the standard encoding`,
        "mismatch"
      );
    if (!sameBytes(entry.stxn.txn.toByte(), base64ToBytes(item.txn)))
      throw new FormatError(
        `Signed transaction ${i + 1} is not the transaction that was requested`,
        "mismatch"
      );
    const { txn, sig, pqsig, msig, lsig, sgnr } = entry.stxn;
    if (msig || lsig || (sig && pqsig) || (!sig && !pqsig))
      throw new FormatError(
        `Transaction ${i + 1} does not carry a signature by the key of ${item.signer}`,
        "missing-signature"
      );
    const authorizer =
      item.signer === txn.sender.toString() ? undefined : item.signer;
    if (sgnr?.toString() !== authorizer)
      throw new FormatError(
        `Signed transaction ${i + 1} names another signer than the one asked for`,
        "mismatch"
      );
    const message = txn.bytesToSign();
    const bad = () =>
      new FormatError(
        `The signature on transaction ${i + 1} is not by the key of ${item.signer}. Sign the request on the device again.`,
        "bad-signature"
      );
    if (sig) {
      if (
        !(await ed25519Verify(
          decodeAddress(item.signer).publicKey,
          message,
          sig
        ))
      )
        throw bad();
    } else {
      let by: string;
      try {
        by = addressFromPQSig(pqsig!).toString();
      } catch {
        throw bad();
      }
      if (by !== item.signer) throw bad();
      if (
        check.verifyFalcon &&
        !(await check.verifyFalcon(message, pqsig!.sig, pqsig!.pk))
      )
        throw bad();
    }
    out.push(entry.blob);
  }
  return out;
}

/**
 * A sign-in request (ARC-60, AUTH scope), before or after the device has
 * signed it. The fields are ARC-60's StdSigData and metadata, with the
 * signer given as the address of the key that signs. The device checks the
 * message as Lute does, shows it, and signs
 * sha256(data) || sha256(authenticatorData). See technical/file-format.md.
 */
export interface DataFile {
  format: typeof DATA_FORMAT;
  v: typeof FORMAT_VERSION;
  id: string;
  created?: string;
  origin?: string;
  /**
   * Address of the key asked to sign: the address of an ed25519 public key,
   * or the address of a Falcon account.
   */
  signer: string;
  /** Base64 of the message: a SIWA object as canonical JSON (RFC 8785). */
  data: string;
  domain: string;
  /** Base64; starts with sha256(domain). */
  authenticatorData: string;
  requestId?: string;
  /** For an xhd account, its path, m/44'/283'/account'/0/index. */
  hdPath?: string;
  /** "ed25519" (the default) or "falcon-1024-det". */
  scheme?: string;
  /** 1, AUTH: the only scope the device signs. */
  scope: number;
  /** "base64": the only encoding the device reads. */
  encoding: string;
  /** Added by the device: base64 of the signature. */
  signature?: string;
}

/** The fields a wallet supplies for a sign-in request. */
export type DataFields = Omit<
  DataFile,
  "format" | "v" | "id" | "signature" | "created" | "origin"
>;

/** The format a file declares, such as TXNS_FORMAT or DATA_FORMAT, or undefined. */
export function fileFormat(contents: FileContents): string | undefined {
  try {
    const f = parseJson(contents, "File").format;
    return typeof f === "string" ? f : undefined;
  } catch {
    return undefined;
  }
}

function checkDataFields(f: DataFields) {
  if (!isValidAddress(f.signer))
    throw new FormatError("The request has an invalid signer", "malformed");
  const data = b64(f.data, "The data to sign");
  if (data.length === 0 || data.length > MAX_DATA_BYTES)
    throw new FormatError(
      "The data to sign is missing or too big",
      "malformed"
    );
  if (typeof f.domain !== "string" || !f.domain || byteLength(f.domain) > 255)
    throw new FormatError("Missing or malformed domain", "malformed");
  if (
    b64(f.authenticatorData, "The authenticator data").length >
    MAX_AUTHENTICATOR_BYTES
  )
    throw new FormatError("The authenticator data is too big", "malformed");
  for (const [k, max] of [
    ["requestId", 128],
    ["hdPath", 64],
    ["scheme", 32],
  ] as const) {
    const v = f[k];
    if (v !== undefined && (typeof v !== "string" || !v || byteLength(v) > max))
      throw new FormatError(`Malformed ${k}`, "malformed");
  }
  if (!Number.isInteger(f.scope))
    throw new FormatError("The request has no scope", "malformed");
  if (
    typeof f.encoding !== "string" ||
    !f.encoding ||
    byteLength(f.encoding) > 32
  )
    throw new FormatError("Missing or malformed encoding", "malformed");
}

/** Builds a sign-in request. Only its shape is checked here; the device checks the rest. */
export function buildDataFile(
  id: string,
  fields: DataFields,
  extra: Pick<DataFile, "origin" | "created"> = {}
): DataFile {
  checkDataFields(fields);
  const file: DataFile = {
    format: DATA_FORMAT,
    v: FORMAT_VERSION,
    id: checkId(id),
    ...extra,
    signer: fields.signer,
    data: fields.data,
    domain: fields.domain,
    authenticatorData: fields.authenticatorData,
    // In the order the device writes them.
    ...(fields.requestId !== undefined ? { requestId: fields.requestId } : {}),
    ...(fields.hdPath !== undefined ? { hdPath: fields.hdPath } : {}),
    ...(fields.scheme !== undefined ? { scheme: fields.scheme } : {}),
    scope: fields.scope,
    encoding: fields.encoding,
  };
  return file;
}

/** Reads a sign-in request, signed or not, checking the shape of every field. */
export function parseDataFile(contents: FileContents): DataFile {
  const data = parseJson(contents, "Data request");
  checkHeader(data, DATA_FORMAT, "a Lute Airgap data request");
  const fields = data as unknown as DataFields;
  checkDataFields(fields);
  const file = buildDataFile(checkId(data.id), fields, {
    ...(data.created !== undefined
      ? { created: optionalString(data.created, "created", 64) }
      : {}),
    ...(data.origin !== undefined
      ? { origin: optionalString(data.origin, "origin", 128) }
      : {}),
  });
  if (data.signature !== undefined) {
    const sig = b64(data.signature, "The signature");
    if (sig.length === 0 || sig.length > 2048)
      throw new FormatError("The signature is malformed", "malformed");
    file.signature = data.signature as string;
  }
  return file;
}

/** The fields the device echoes back, which must come back unchanged. */
const ECHOED = [
  "signer",
  "data",
  "domain",
  "authenticatorData",
  "requestId",
  "hdPath",
  "scheme",
  "scope",
  "encoding",
] as const;

/**
 * The wallet's check that a signed sign-in answers the request it made:
 * same id, every field as it was sent, and a signature. Returns the
 * signature. It does not verify it: see verifyDataSignature.
 */
export function matchSignedData(request: DataFile, signed: DataFile) {
  if (signed.id !== request.id)
    throw new FormatError(
      "This file is for a different request. Pick the file whose name matches the one you saved.",
      "wrong-request"
    );
  if (!signed.signature)
    throw new FormatError(
      "This sign-in has not been signed yet. Take it to the airgapped device and sign it there first.",
      "unsigned"
    );
  for (const k of ECHOED)
    if (signed[k] !== request[k])
      throw new FormatError(
        "The signed file does not match the sign-in that was requested",
        "mismatch"
      );
  return base64ToBytes(signed.signature);
}

async function sha256(bytes: Uint8Array) {
  return new Uint8Array(
    await crypto.subtle.digest("SHA-256", bytes as BufferSource)
  );
}

/** What the device signs: sha256(data) || sha256(authenticatorData), 64 bytes. */
export async function dataBytesToSign(file: DataFile) {
  const out = new Uint8Array(64);
  out.set(await sha256(base64ToBytes(file.data)), 0);
  out.set(await sha256(base64ToBytes(file.authenticatorData)), 32);
  return out;
}

/**
 * Whether an ed25519 signature on a sign-in verifies under the signer's
 * key, with the host's own Ed25519. A Falcon signature (scheme
 * "falcon-1024-det") is not checked here: undefined.
 */
export async function verifyDataSignature(
  file: DataFile,
  signature: Uint8Array
): Promise<boolean | undefined> {
  if ((file.scheme ?? "ed25519") !== "ed25519") return undefined;
  return ed25519Verify(
    decodeAddress(file.signer).publicKey,
    await dataBytesToSign(file),
    signature
  );
}

export function buildAccountsFile(accounts: AirgapAccount[]): AccountsFile {
  return { format: ACCOUNTS_FORMAT, v: FORMAT_VERSION, accounts };
}

/**
 * Reads the accounts file the device writes. A Falcon entry must carry the
 * public key its address is a hash of, so a mismatched pair is refused here
 * instead of producing an account that can never be signed for. An address
 * may appear once, and a name may hold no control or invisible formatting
 * characters, which could make two names look alike or reorder the text
 * around them.
 */
export function parseAccountsFile(contents: FileContents): AccountsFile {
  const data = parseJson(contents, "Accounts file");
  checkHeader(data, ACCOUNTS_FORMAT, "a Lute Airgap accounts file");
  if (!Array.isArray(data.accounts) || data.accounts.length > 1024)
    throw new FormatError("Accounts file has no account list", "malformed");
  const seen = new Set<string>();
  const accounts = data.accounts.map((raw: unknown, i: number) => {
    const n = i + 1;
    if (!isObject(raw))
      throw new FormatError(`Account ${n} is malformed`, "malformed");
    if (typeof raw.addr !== "string" || !isValidAddress(raw.addr))
      throw new FormatError(`Account ${n} has an invalid address`, "malformed");
    if (raw.type !== "falcon25" && raw.type !== "algo25" && raw.type !== "xhd")
      throw new FormatError(
        `Account ${n} has an unknown key type`,
        "malformed"
      );
    if (seen.has(raw.addr))
      throw new FormatError(
        `Account ${raw.addr} is listed twice. Export the accounts from the device again.`,
        "malformed"
      );
    seen.add(raw.addr);
    const acct: AirgapAccount = { addr: raw.addr, type: raw.type };
    const name = optionalString(raw.name, "account name", 64);
    if (name && /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(name))
      throw new FormatError(
        `Account ${n} has a name with control or invisible characters`,
        "malformed"
      );
    if (name) acct.name = name;
    if (raw.type === "falcon25") {
      const pk = b64(raw.falconPk, `Account ${n} public key`);
      let derived: string;
      try {
        derived = addressFromPQKey(FALCON_1024_SCHEME, pk).address.toString();
      } catch {
        throw new FormatError(
          `Account ${n} has an invalid public key`,
          "malformed"
        );
      }
      if (derived !== raw.addr)
        throw new FormatError(
          `Account ${raw.addr} does not match its public key. Export the accounts from the device again.`,
          "key-mismatch"
        );
      acct.falconPk = raw.falconPk as string;
    }
    if (raw.type === "xhd") {
      acct.account = pathLevel(raw.account, `Account ${n} account number`);
      acct.index = pathLevel(raw.index, `Account ${n} index`);
    }
    return acct;
  });
  return { format: ACCOUNTS_FORMAT, v: FORMAT_VERSION, accounts };
}

/** A non-hardened BIP-44 level: an integer from 0 to 2^31 - 1. */
function pathLevel(v: unknown, what: string): number {
  if (typeof v !== "number" || !Number.isInteger(v) || v < 0 || v >= 2 ** 31)
    throw new FormatError(`${what} is missing or invalid`, "malformed");
  return v;
}

export function sameBytes(a: Uint8Array, b: Uint8Array) {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

/** The file's text, exactly as written to the stick. */
export function serialize(file: TxnsFile | DataFile | AccountsFile) {
  return JSON.stringify(file, null, 2) + "\n";
}

/** The file's bytes, exactly as written to the stick or sent as QR codes. */
export function serializeBytes(file: TxnsFile | DataFile | AccountsFile) {
  return new TextEncoder().encode(serialize(file));
}
