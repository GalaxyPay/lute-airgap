// One trip to the airgapped device: the wallet builds a request (a group of
// transactions, or a sign-in), carries it over by whatever means it offers
// (a file on a stick, QR codes), and hands back what the device returned. Nothing here knows how the request
// travels: see web for files in a browser and qr-dom for QR codes.
import type { Transaction } from "algosdk";
import {
  buildDataFile,
  buildTxnsFile,
  DATA_FORMAT,
  type DataFields,
  type DataFile,
  dataBytesToSign,
  type FalconVerifier,
  type SignatureCheck,
  fileFormat,
  FormatError,
  matchSignedData,
  matchSignedToRequest,
  parseDataFile,
  newRequestId,
  parseTxnsFile,
  serialize,
  signedFileName,
  type AssetHint,
  type FileContents,
  type TxnsFile,
  truncateBytes,
  unsignedFileName,
  verifyDataSignature,
} from "./format.ts";

/**
 * The user turned the request down. Carries ARC-1's code 4001, as `code`
 * and as `cause`, so a wallet can pass it on to a dApp unchanged.
 */
export class RejectedError extends Error {
  readonly code = 4001;
  constructor(message = "User Rejected Request") {
    super(message, { cause: 4001 });
    this.name = "RejectedError";
  }
}

export interface RequestOptions {
  /** Defaults to a fresh random id. */
  id?: string;
  /** Who built the request, e.g. "Lute 2.2.0". For troubleshooting only. */
  origin?: string;
  /** Defaults to now; false leaves it out. */
  created?: string | false;
  /** What the wallet knows about the assets moved, keyed by asset id. */
  assets?: Record<string, AssetHint>;
  /**
   * Verifies Falcon signatures before the request completes; see
   * SignatureCheck. A wallet with Falcon accounts must pass it: without it,
   * submit() refuses a Falcon signature with `cannot-verify`.
   */
  verifyFalcon?: FalconVerifier;
  /**
   * Takes Falcon signatures unverified when there is no verifyFalcon; see
   * SignatureCheck. Only the network then checks them.
   */
  allowUnverifiedFalcon?: boolean;
}

/**
 * Which address must sign each transaction of the group: an array by index,
 * null or undefined for context only, or a map from index to address.
 */
export type Signers =
  ReadonlyArray<string | null | undefined> | ReadonlyMap<number, string>;

function signerAt(signers: Signers, i: number) {
  if (Array.isArray(signers)) return signers[i] ?? null;
  return (signers as ReadonlyMap<number, string>).get(i) ?? null;
}

/** The earliest last valid round in the group: the request's deadline. */
export function lastValidOf(group: readonly Transaction[]): bigint {
  return group.reduce(
    (min, t) => (t.lastValid < min ? t.lastValid : min),
    group[0]!.lastValid
  );
}

/**
 * A request that is out for signing. The wallet shows it to the user,
 * carries `text` or `bytes` to the device, and passes what comes back to
 * submit(); `result` then resolves with the signed transactions.
 */
export class SigningRequest implements CarriedRequest {
  readonly file: TxnsFile;
  /** The file's text, exactly as written to the stick. */
  readonly text: string;
  /** The earliest last valid round of the group. Past it, nothing can be sent. */
  readonly lastValid: bigint;
  /**
   * Resolves with the signed transactions by group index, as canonical
   * msgpack SignedTransactions, null where the device was not asked to
   * sign. Rejects with RejectedError when canceled.
   */
  readonly result: Promise<(Uint8Array | null)[]>;
  private resolve!: (blobs: (Uint8Array | null)[]) => void;
  private reject!: (err: Error) => void;
  private done = false;
  private readonly check: SignatureCheck;

  constructor(
    readonly group: readonly Transaction[],
    signers: Signers,
    options: RequestOptions = {}
  ) {
    const items = group.map((txn, i) => ({
      txn,
      signer: signerAt(signers, i),
    }));
    if (!items.some((i) => i.signer))
      throw new FormatError(
        "Nothing in this request is for the device to sign",
        "nothing-to-sign"
      );
    const created =
      options.created === false
        ? undefined
        : (options.created ?? new Date().toISOString());
    this.file = buildTxnsFile(options.id ?? newRequestId(), items, {
      ...(options.origin ? { origin: options.origin } : {}),
      ...(created ? { created } : {}),
      ...(options.assets && Object.keys(options.assets).length
        ? { assets: options.assets }
        : {}),
    });
    this.text = serialize(this.file);
    this.lastValid = lastValidOf(group);
    this.check = {
      verifyFalcon: options.verifyFalcon,
      allowUnverifiedFalcon: options.allowUnverifiedFalcon,
    };
    this.result = new Promise((resolve, reject) => {
      this.resolve = resolve;
      this.reject = reject;
    });
    // A wallet that only awaits result through a presenter must not see an
    // unhandled rejection when the request is canceled before it does.
    this.result.catch(() => {});
  }

  get id() {
    return this.file.id;
  }

  /** The file's bytes, exactly as written to the stick or sent as QR codes. */
  get bytes() {
    return new TextEncoder().encode(this.text);
  }

  /** The name to save the request under. */
  get fileName() {
    return unsignedFileName(this.id);
  }

  /** The name the device gives the file once it has signed it. */
  get signedFileName() {
    return signedFileName(this.id);
  }

  /** Whether the request has been answered or canceled. */
  get settled() {
    return this.done;
  }

  /**
   * Checks a file from the device against this request and, if it answers
   * it, completes the request with its signatures, each verified (a Falcon
   * one by the options' verifyFalcon). Rejects with FormatError, leaving
   * the request open, if it does not: the user can try another.
   */
  async submit(contents: FileContents): Promise<(Uint8Array | null)[]> {
    if (this.done)
      throw new FormatError("This request is already closed", "closed");
    const blobs = await matchSignedToRequest(
      this.file,
      parseTxnsFile(contents),
      this.check
    );
    if (this.done)
      throw new FormatError("This request is already closed", "closed");
    this.done = true;
    this.resolve(blobs);
    return blobs;
  }

  /** Gives up on the request. Does nothing once it is settled. */
  cancel(reason: Error = new RejectedError()) {
    if (this.done) return;
    this.done = true;
    this.reject(reason);
  }
}

/**
 * What carrying a request needs, whatever it asks for: its text, the names
 * of its file before and after signing, and a way to hand back the answer.
 * The transports in ./web and ./qr-dom take either kind of request.
 */
export interface CarriedRequest {
  readonly id: string;
  readonly text: string;
  readonly bytes: Uint8Array;
  readonly fileName: string;
  readonly signedFileName: string;
  readonly settled: boolean;
  /** Checks what the device returned; throws FormatError if it does not answer the request. */
  submit(contents: FileContents): unknown;
  cancel(reason?: Error): void;
}

/**
 * Verifies a sign-in signature that is not ed25519 (a Falcon account's)
 * over the 64 bytes the device signs. The wallet knows the account's public
 * key; this package does not.
 */
export type DataVerifier = (
  message: Uint8Array,
  signature: Uint8Array
) => boolean | Promise<boolean>;

export interface DataRequestOptions extends Omit<
  RequestOptions,
  "assets" | "verifyFalcon"
> {
  /**
   * Checks a Falcon signature before the request completes, so a bad one
   * leaves it open for another try, as a bad ed25519 one does. A Falcon
   * sign-in (scheme "falcon-1024-det") needs it: without it the request
   * cannot be built, unless allowUnverifiedFalcon is set.
   */
  verify?: DataVerifier;
}

/**
 * A sign-in (ARC-60, AUTH scope) out for signing. The device signs
 * sha256(data) || sha256(authenticatorData) with the signer's key, after
 * showing the message. submit() resolves with the signature once it is
 * checked: every field the device signs or shows must come back as it was
 * sent, and the signature must verify (ed25519 here; Falcon with the
 * options' verify, or not at all when allowUnverifiedFalcon is set).
 * `result` then resolves with the same signature.
 */
export class DataSigningRequest implements CarriedRequest {
  readonly file: DataFile;
  readonly text: string;
  /** Resolves with the signature; rejects with RejectedError when canceled. */
  readonly result: Promise<Uint8Array>;
  private resolve!: (sig: Uint8Array) => void;
  private reject!: (err: Error) => void;
  private done = false;
  private readonly verify?: DataVerifier;
  private readonly allowUnverified: boolean;

  constructor(fields: DataFields, options: DataRequestOptions = {}) {
    this.verify = options.verify;
    this.allowUnverified = options.allowUnverifiedFalcon === true;
    const created =
      options.created === false
        ? undefined
        : (options.created ?? new Date().toISOString());
    this.file = buildDataFile(options.id ?? newRequestId(), fields, {
      ...(options.origin ? { origin: options.origin } : {}),
      ...(created ? { created } : {}),
    });
    // Said now, not after the trip to the device: this request could never
    // be completed.
    if (
      (this.file.scheme ?? "ed25519") !== "ed25519" &&
      !this.verify &&
      !this.allowUnverified
    )
      throw new FormatError(
        "A Falcon sign-in needs a verifier: pass verify, or allowUnverifiedFalcon",
        "cannot-verify"
      );
    this.text = serialize(this.file);
    this.result = new Promise((resolve, reject) => {
      this.resolve = resolve;
      this.reject = reject;
    });
    this.result.catch(() => {});
  }

  get id() {
    return this.file.id;
  }

  get bytes() {
    return new TextEncoder().encode(this.text);
  }

  get fileName() {
    return unsignedFileName(this.id);
  }

  get signedFileName() {
    return signedFileName(this.id);
  }

  get settled() {
    return this.done;
  }

  /**
   * Checks a file from the device against this request and, if it answers
   * it, completes the request with its signature. Rejects with FormatError,
   * leaving the request open, if it does not.
   */
  async submit(contents: FileContents): Promise<Uint8Array> {
    if (this.done)
      throw new FormatError("This request is already closed", "closed");
    if (fileFormat(contents) !== DATA_FORMAT)
      throw new FormatError(
        "This file is not the answer to a sign-in. Pick the file whose name matches the one you saved.",
        "wrong-format"
      );
    const sig = matchSignedData(this.file, parseDataFile(contents));
    let ok = await verifyDataSignature(this.file, sig);
    if (ok === undefined)
      ok = this.verify
        ? await this.verify(await dataBytesToSign(this.file), sig)
        : this.allowUnverified;
    if (!ok)
      throw new FormatError(
        "The signature on this sign-in does not verify. Sign it on the device again.",
        "bad-signature"
      );
    if (this.done)
      throw new FormatError("This request is already closed", "closed");
    this.done = true;
    this.resolve(sig);
    return sig;
  }

  cancel(reason: Error = new RejectedError()) {
    if (this.done) return;
    this.done = true;
    this.reject(reason);
  }
}

/**
 * Builds a sign-in request from ARC-60's StdSigData and metadata, with the
 * signer as the address of its key (for a Falcon account, the account's
 * address). The device signs only AUTH scope, base64 encoding and a SIWA
 * message in canonical JSON, as Lute checks it.
 */
export function createDataRequest(
  fields: DataFields,
  options?: DataRequestOptions
) {
  return new DataSigningRequest(fields, options);
}

/**
 * Builds a request for a whole atomic group. Put every transaction of the
 * group in it, in order, including those the device does not sign: it
 * reviews the group as a whole and warns when part of it is missing.
 */
export function createSigningRequest(
  group: readonly Transaction[],
  signers: Signers,
  options?: RequestOptions
) {
  return new SigningRequest(group, signers, options);
}

/**
 * Shows a request to the user and carries it to the device: the wallet's
 * own dialog. It settles the request by calling submit() or cancel(); it may
 * return as soon as the dialog is open.
 */
export type Presenter = (request: SigningRequest) => void | Promise<void>;

/**
 * Builds a request, presents it, and waits for the device's answer.
 * Resolves with the signed transactions by group index.
 */
export async function requestSignatures(
  group: readonly Transaction[],
  signers: Signers,
  present: Presenter,
  options?: RequestOptions & { signal?: AbortSignal }
): Promise<(Uint8Array | null)[]> {
  const request = createSigningRequest(group, signers, options);
  const signal = options?.signal;
  if (signal) {
    if (signal.aborted) request.cancel(abortReason(signal));
    else
      signal.addEventListener("abort", () =>
        request.cancel(abortReason(signal))
      );
  }
  if (!request.settled) {
    try {
      await present(request);
    } catch (err) {
      request.cancel(err instanceof Error ? err : new Error(String(err)));
    }
  }
  return request.result;
}

function abortReason(signal: AbortSignal) {
  return signal.reason instanceof Error ? signal.reason : new RejectedError();
}

/**
 * The asset hints for a group, from the wallet's own lookup. A lookup that
 * fails or finds nothing leaves that asset without a hint, instead of
 * failing the request: the device shows hints only beside the raw values.
 */
export async function assetHints(
  group: readonly Transaction[],
  lookup: (assetId: bigint) => Promise<AssetHint | undefined>
): Promise<Record<string, AssetHint> | undefined> {
  const ids = new Set(
    group.flatMap((t) => (t.assetTransfer ? [t.assetTransfer.assetIndex] : []))
  );
  const hints: Record<string, AssetHint> = {};
  for (const id of ids) {
    const hint = await lookup(id).catch(() => undefined);
    if (!hint) continue;
    hints[id.toString()] = {
      decimals: hint.decimals,
      // The device's limits are in UTF-8 bytes.
      ...(hint.name !== undefined
        ? { name: truncateBytes(hint.name, 64) }
        : {}),
      ...(hint.unit !== undefined
        ? { unit: truncateBytes(hint.unit, 16) }
        : {}),
    };
  }
  return Object.keys(hints).length ? hints : undefined;
}
