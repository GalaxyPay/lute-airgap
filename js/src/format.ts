// The files exchanged with a Lute Airgap device, specified in
// technical/file-format.md.
//
// The signer is written in Go and has its own reader and writer. Its interop
// test signs a request written by this module and this package's tests read
// the result back, so a change to the format must be made on both sides.
// Imports nothing but algosdk and touches neither Node nor the DOM.
import {
  addressFromPQKey,
  base64ToBytes,
  bytesToBase64,
  decodeSignedTransaction,
  decodeUnsignedTransaction,
  FALCON_1024_SCHEME,
  isValidAddress,
  type SignedTransaction,
  type Transaction,
} from "algosdk";

export const TXNS_FORMAT = "lute-airgap/txns";
export const ACCOUNTS_FORMAT = "lute-airgap/accounts";
export const FORMAT_VERSION = 1;

/** Folder on the transfer stick that both sides read and write. */
export const TRANSFER_DIR = "lute-airgap";
/**
 * A transaction file, lute-<id>.json, is renamed lute-<id>.signed.json when
 * the device signs it. Readers go by the contents, not the name.
 */
export const UNSIGNED_SUFFIX = ".json";
export const SIGNED_SUFFIX = ".signed.json";
export const ACCOUNTS_FILE = "accounts.json";

/** Largest file either side reads, and largest payload a QR transfer carries. */
export const MAX_FILE_BYTES = 4 * 1024 * 1024;
export const MAX_TXNS = 256;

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
 *   another kind of signature than its key makes.
 * - `not-a-transaction`: the keystore adapter was asked to sign bytes that
 *   are not a transaction, which an airgapped key never signs.
 * - `mismatch`: what came back is not what was requested: a different
 *   number of transactions, or a signature over another transaction.
 * - `key-mismatch`: a Falcon account whose address is not its public key's.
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

function optionalString(v: unknown, field: string, max: number) {
  if (v === undefined) return undefined;
  if (typeof v !== "string" || v.length > max)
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

  let assets: Record<string, AssetHint> | undefined;
  if (data.assets !== undefined) {
    if (!isObject(data.assets))
      throw new FormatError("Malformed asset hints", "malformed");
    assets = {};
    for (const [key, raw] of Object.entries(data.assets)) {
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
      assets[key] = {
        decimals,
        name: optionalString(raw.name, "asset name", 64),
        unit: optionalString(raw.unit, "asset unit", 16),
      };
    }
  }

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
  return {
    format: TXNS_FORMAT,
    v: FORMAT_VERSION,
    id: checkId(id),
    ...extra,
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
 * The wallet's check that a signed file answers the request it made: same
 * id, same length, and every signed transaction byte-identical to the one
 * sent out. Returns the signed blobs by index, null where there was no
 * signer.
 *
 * Everything is compared with the request the wallet holds, never with the
 * transactions written in the file, which could have been changed.
 *
 * It does not verify signatures; the network does, and a bad one can only
 * be rejected, never accepted for a different transaction.
 */
export function matchSignedToRequest(
  request: TxnsFile,
  signed: DecodedTxns
): (Uint8Array | null)[] {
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
  return request.txns.map((item, i) => {
    const entry = signed.items[i]!.signed;
    if (!item.signer) return null;
    if (!entry)
      throw new FormatError(
        `Transaction ${i + 1} was not signed. The airgapped device may not hold the key for ${item.signer}.`,
        "missing-signature"
      );
    if (!sameBytes(entry.stxn.txn.toByte(), base64ToBytes(item.txn)))
      throw new FormatError(
        `Signed transaction ${i + 1} is not the transaction that was requested`,
        "mismatch"
      );
    const { sig, pqsig, msig, lsig } = entry.stxn;
    if (!sig && !pqsig && !msig && !lsig)
      throw new FormatError(
        `Transaction ${i + 1} carries no signature`,
        "missing-signature"
      );
    return entry.blob;
  });
}

export function buildAccountsFile(accounts: AirgapAccount[]): AccountsFile {
  return { format: ACCOUNTS_FORMAT, v: FORMAT_VERSION, accounts };
}

/**
 * Reads the accounts file the device writes. A Falcon entry must carry the
 * public key its address is a hash of, so a mismatched pair is refused here
 * instead of producing an account that can never be signed for.
 */
export function parseAccountsFile(contents: FileContents): AccountsFile {
  const data = parseJson(contents, "Accounts file");
  checkHeader(data, ACCOUNTS_FORMAT, "a Lute Airgap accounts file");
  if (!Array.isArray(data.accounts) || data.accounts.length > 1024)
    throw new FormatError("Accounts file has no account list", "malformed");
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
    const acct: AirgapAccount = { addr: raw.addr, type: raw.type };
    const name = optionalString(raw.name, "account name", 64);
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
export function serialize(file: TxnsFile | AccountsFile) {
  return JSON.stringify(file, null, 2) + "\n";
}

/** The file's bytes, exactly as written to the stick or sent as QR codes. */
export function serializeBytes(file: TxnsFile | AccountsFile) {
  return new TextEncoder().encode(serialize(file));
}
