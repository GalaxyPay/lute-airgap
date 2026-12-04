// Airgapped keys in the Algorand Foundation keystore
// (@algorandfoundation/keystore-core, wallet-provider-extensions): a key
// whose secret is on a Lute Airgap device signs through key.store.sign like
// any other, and the round trip to the device happens inside the call.
//
// Two pieces plug into an unchanged keystore:
//
// - withAirgap(driver) wraps the platform's storage driver. For an airgap
//   key, driver.use() hands the engine a key handle instead of material:
//   nothing secret exists on this side. The handle carries the caller's
//   per-operation context, which says how to reach the device.
// - airgapShim adds the "Lute-Airgap" algorithm to the keystore's Subtle.
//   Its sign() recognizes the handle and runs the exchange.
//
// The device reviews whole atomic groups, so pass the group in the context
// as an AirgapBatch: every sign() and batchSign() call that carries it is
// answered from a single trip. Without one, each call is its own request of
// one transaction, and the device warns that the rest of its group is
// missing.
//
// keystore-core is not a dependency: the few shapes used here are declared
// below and checked against the real engine by this package's tests.
import {
  base64ToBytes,
  decodeAddress,
  decodeSignedTransaction,
  decodeUnsignedTransaction,
  type Transaction,
} from "algosdk";
import {
  type AirgapAccount,
  type AirgapKeyType,
  FormatError,
  sameBytes,
} from "./format.ts";
import {
  type Presenter,
  type RequestOptions,
  requestSignatures,
  type Signers,
} from "./session.ts";

/** The key type airgap keys are recorded under. */
export const AIRGAP_KEY_TYPE = "lute-airgap";
/** The Subtle algorithm airgap keys sign with. */
export const AIRGAP_ALGORITHM = "Lute-Airgap";

// ----- the keystore's shapes ---------------------------------------------------

/** keystore-core's Key, as far as it is used here. */
export interface KeystoreKey {
  id: string;
  type: string;
  algorithm: string;
  keyUsages?: KeyUsage[];
  publicKey?: Uint8Array;
  extractable: boolean;
  metadata?: Record<string, unknown>;
  version?: number;
}

/** keystore-core's DriverMaterial. */
export type DriverMaterial =
  | { kind: "cryptokey"; privateKey: CryptoKey; publicKey?: CryptoKey }
  | { kind: "bytes"; bytes: Uint8Array };

/** keystore-core's KeyStoreDriver. */
export interface KeyStoreDriver<Ctx = unknown> {
  readonly capabilities: {
    readonly nativeCryptoKey: boolean;
    readonly interactiveUnlock: boolean;
    readonly authFactors: readonly string[];
  };
  readonly ready?: Promise<void>;
  put(id: string, material: DriverMaterial, ctx?: Ctx): Promise<void>;
  use<T>(
    id: string,
    ctx: Ctx | undefined,
    fn: (material: DriverMaterial) => T | Promise<T>
  ): Promise<T>;
  remove(id: string, ctx?: Ctx): Promise<void>;
  clear?(ctx?: Ctx): Promise<void>;
  putMeta(key: KeystoreKey): Promise<void>;
  getMeta(id: string): Promise<KeystoreKey | undefined>;
  listMeta(): Promise<KeystoreKey[]>;
}

/** The keystore's reactive store (@tanstack/store), as far as it is used here. */
export interface KeystoreStateStore {
  setState(
    updater: (state: { keys: KeystoreKey[] } & Record<string, any>) => any
  ): void;
}

/** keystore-core's SubtleShim. */
export interface SubtleShim {
  (host: SubtleCrypto): SubtleCrypto;
  algorithm?: string;
}

// ----- context -------------------------------------------------------------------

/** What a sign() call may say about reaching the device. */
export interface AirgapSignOptions {
  /** The whole group being signed; see AirgapBatch. */
  batch?: AirgapBatch;
  /** Overrides the driver's presenter for this call. */
  present?: Presenter;
  /** Cancels the request; it then rejects with the reason. */
  signal?: AbortSignal;
}

/** The per-operation context of a keystore whose driver is wrapped by withAirgap. */
export interface AirgapContext {
  airgap?: AirgapSignOptions;
}

/** The driver's own context, with AirgapContext added. */
export type WithAirgapContext<Ctx> = unknown extends Ctx
  ? AirgapContext
  : [Ctx] extends [void | undefined]
    ? AirgapContext
    : Ctx & AirgapContext;

// ----- keys ----------------------------------------------------------------------

/** Whether a key record is an airgap key. */
export function isAirgapKey(key: KeystoreKey | undefined): key is KeystoreKey {
  return key?.type === AIRGAP_KEY_TYPE;
}

/** The id an account's key is recorded under, unless another is chosen. */
export const airgapKeyId = (addr: string) => `lute-airgap:${addr}`;

/**
 * The keystore record for an account from the device's accounts file
 * (parseAccountsFile). It holds the address and public key, and nothing
 * secret.
 */
export function airgapKey(
  account: AirgapAccount,
  options: { id?: string } = {}
): KeystoreKey {
  const publicKey =
    account.type === "falcon25"
      ? base64ToBytes(account.falconPk!)
      : decodeAddress(account.addr).publicKey;
  return {
    id: options.id ?? airgapKeyId(account.addr),
    type: AIRGAP_KEY_TYPE,
    algorithm: account.type === "falcon25" ? "Falcon-1024" : "EdDSA",
    keyUsages: ["sign", "verify"],
    publicKey,
    extractable: false,
    metadata: {
      storage: "airgap",
      address: account.addr,
      keyType: account.type,
      ...(account.name ? { name: account.name } : {}),
      ...(account.type === "xhd"
        ? { account: account.account, index: account.index }
        : {}),
      signAlgorithm: { name: AIRGAP_ALGORITHM },
    },
    version: 1,
  };
}

/**
 * Records airgap keys in a keystore: persisted through its driver and shown
 * in its reactive store, as the engine does for keys it creates. The
 * engine's import() takes only keys with secret material, so this stands in
 * for it. Returns the key ids.
 */
export async function addAirgapKeys(
  driver: Pick<KeyStoreDriver, "putMeta">,
  store: KeystoreStateStore,
  accounts: AirgapAccount[]
): Promise<string[]> {
  const keys = accounts.map((a) => airgapKey(a));
  for (const key of keys) await driver.putMeta(key);
  const ids = new Set(keys.map((k) => k.id));
  store.setState((s) => ({
    ...s,
    keys: [...keys, ...s.keys.filter((k) => !ids.has(k.id))],
  }));
  return keys.map((k) => k.id);
}

function keyInfo(key: KeystoreKey) {
  const address = key.metadata?.address;
  const keyType = key.metadata?.keyType;
  if (
    typeof address !== "string" ||
    (keyType !== "falcon25" && keyType !== "algo25" && keyType !== "xhd")
  )
    throw new FormatError(
      `Key ${key.id} is not a well-formed airgap key`,
      "malformed"
    );
  return { address, keyType: keyType as AirgapKeyType };
}

// ----- batches -------------------------------------------------------------------

const TX = new Uint8Array([0x54, 0x58]); // "TX"

function startsWith(data: Uint8Array, prefix: Uint8Array) {
  return sameBytes(data.subarray(0, prefix.length), prefix);
}

/**
 * A whole atomic group, signed in one trip to the device by every sign()
 * call whose context carries it. Each call passes the bytes to sign of one
 * transaction ("TX" and the transaction, as algosdk's bytesToSign()) and
 * gets back its signature; the first call presents the request, the rest
 * wait for the same answer.
 *
 * @example
 * ```ts
 * const batch = new AirgapBatch(group, [falconAddr, null, falconAddr]);
 * const ctx = { airgap: { batch } };
 * const sigs = await keystore.batchSign(
 *   [keyId, keyId],
 *   [group[0].bytesToSign(), group[2].bytesToSign()],
 *   ctx,
 * );
 * // Or take the device's SignedTransactions whole:
 * const blobs = await batch.signedTransactions();
 * ```
 */
export class AirgapBatch {
  private pending?: Promise<(Uint8Array | null)[]>;

  /**
   * @param group every transaction of the group, in order
   * @param signers the address whose key signs each one, null for context
   */
  constructor(
    readonly group: readonly Transaction[],
    readonly signers: Signers,
    readonly options: RequestOptions = {}
  ) {}

  private signerAt(i: number) {
    if (Array.isArray(this.signers)) return this.signers[i] ?? null;
    return (this.signers as ReadonlyMap<number, string>).get(i) ?? null;
  }

  /** Whether the request has gone out. */
  get started() {
    return !!this.pending;
  }

  /**
   * Presents the request, once, and resolves with the device's signed
   * transactions by group index. The batch's own options win over defaults.
   */
  run(
    present: Presenter,
    signal?: AbortSignal,
    defaults: Omit<RequestOptions, "id"> = {}
  ) {
    this.pending ??= requestSignatures(this.group, this.signers, present, {
      ...defaults,
      ...this.options,
      ...(signal ? { signal } : {}),
    });
    return this.pending;
  }

  /**
   * The device's signed transactions by group index, once a sign() call has
   * sent the request out.
   */
  signedTransactions(): Promise<(Uint8Array | null)[]> {
    if (!this.pending)
      return Promise.reject(new Error("This batch has not been signed yet"));
    return this.pending;
  }

  /** The group index whose bytes to sign are data, for the key at address. */
  indexOf(address: string, data: Uint8Array): number {
    const i = this.group.findIndex(
      (t, i) => this.signerAt(i) === address && sameBytes(t.bytesToSign(), data)
    );
    if (i < 0)
      throw new Error(
        `The data to sign is not a transaction of this batch for ${address}`
      );
    return i;
  }
}

/** The bare signature a SignedTransaction carries for the key type. */
function signatureOf(blob: Uint8Array, keyType: AirgapKeyType): Uint8Array {
  const stxn = decodeSignedTransaction(blob);
  const sig = keyType === "falcon25" ? stxn.pqsig?.sig : stxn.sig;
  if (!sig)
    throw new FormatError(
      `The airgapped device returned no ${keyType === "falcon25" ? "Falcon" : "ed25519"} signature`,
      "missing-signature"
    );
  return sig;
}

async function signWithDevice(
  key: KeystoreKey,
  data: Uint8Array,
  opts: AirgapSignOptions,
  defaultPresent: Presenter | undefined,
  requestOptions: RequestOptions
): Promise<Uint8Array> {
  const { address, keyType } = keyInfo(key);
  const present = opts.present ?? defaultPresent;
  if (!present)
    throw new Error(
      "No way to reach the airgapped device: give withAirgap a presenter, or pass one in the context"
    );
  let batch = opts.batch;
  if (!batch) {
    // A request of its own, for one transaction.
    if (!startsWith(data, TX))
      throw new FormatError(
        "An airgapped key signs only transactions: pass the bytes to sign of one",
        "not-a-transaction"
      );
    let txn: Transaction;
    try {
      txn = decodeUnsignedTransaction(data.subarray(TX.length));
    } catch {
      throw new FormatError(
        "An airgapped key signs only transactions: pass the bytes to sign of one",
        "not-a-transaction"
      );
    }
    batch = new AirgapBatch([txn], [address]);
  }
  const i = batch.indexOf(address, data);
  const blobs = await batch.run(present, opts.signal, requestOptions);
  const blob = blobs[i];
  if (!blob)
    throw new FormatError(
      "The airgapped device left a transaction unsigned",
      "missing-signature"
    );
  return signatureOf(blob, keyType);
}

// ----- the driver ------------------------------------------------------------------

export interface WithAirgapOptions {
  /** Shows a request to the user and carries it to the device. */
  present?: Presenter;
  /** Defaults for each request, such as origin. */
  request?: Omit<RequestOptions, "id">;
}

/** The handles the driver gives the engine, and what each one does. */
const handles = new WeakMap<
  object,
  | { type: "private"; sign(data: Uint8Array): Promise<Uint8Array> }
  | { type: "public"; key: KeystoreKey }
>();

function handle(type: "private" | "public", usages: KeyUsage[]): CryptoKey {
  return Object.freeze({
    type,
    extractable: false,
    algorithm: { name: AIRGAP_ALGORITHM },
    usages,
  }) as CryptoKey;
}

/**
 * Wraps a keystore's storage driver so that airgap keys sign on the device.
 * Every other key goes to the wrapped driver untouched. Build the keystore
 * with this driver and with airgapShim among its shims.
 */
export function withAirgap<Ctx>(
  inner: KeyStoreDriver<Ctx>,
  options: WithAirgapOptions = {}
): KeyStoreDriver<WithAirgapContext<Ctx>> {
  const requestOptions = options.request ?? {};
  return {
    capabilities: {
      ...inner.capabilities,
      interactiveUnlock: true,
      authFactors: [...inner.capabilities.authFactors, "airgap"],
    },
    ...(inner.ready ? { ready: inner.ready } : {}),
    put: (id, material, ctx) => inner.put(id, material, ctx as Ctx),
    async use(id, ctx, fn) {
      const key = await inner.getMeta(id);
      if (!isAirgapKey(key)) return inner.use(id, ctx as Ctx, fn);
      const opts = (ctx as AirgapContext | undefined)?.airgap ?? {};
      const privateKey = handle("private", ["sign"]);
      const publicKey = handle("public", ["verify"]);
      handles.set(privateKey, {
        type: "private",
        sign: (data) =>
          signWithDevice(key, data, opts, options.present, requestOptions),
      });
      handles.set(publicKey, { type: "public", key });
      return fn({ kind: "cryptokey", privateKey, publicKey });
    },
    remove: (id, ctx) => inner.remove(id, ctx as Ctx),
    ...(inner.clear
      ? { clear: (ctx?: WithAirgapContext<Ctx>) => inner.clear!(ctx as Ctx) }
      : {}),
    putMeta: (key) => inner.putMeta(key),
    getMeta: (id) => inner.getMeta(id),
    listMeta: () => inner.listMeta(),
  };
}

// ----- the shim --------------------------------------------------------------------

const algorithmName = (a: AlgorithmIdentifier) =>
  typeof a === "string" ? a : a.name;

function toBytes(data: BufferSource): Uint8Array {
  if (data instanceof Uint8Array) return data;
  if (ArrayBuffer.isView(data))
    return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  return new Uint8Array(data);
}

function toBuffer(bytes: Uint8Array): ArrayBuffer {
  return bytes.slice().buffer as ArrayBuffer;
}

/**
 * Adds the Lute-Airgap algorithm to a Subtle: sign() on a handle from
 * withAirgap runs the exchange with the device, and verify() checks an
 * ed25519 signature with the host's own Ed25519. Falcon signatures are
 * checked by the network, not here. Anything else falls through to host.
 */
export function withSubtleAirgap(host: SubtleCrypto): SubtleCrypto {
  return new Proxy(host, {
    get(target, prop) {
      if (prop === "sign")
        return async (
          algorithm: AlgorithmIdentifier,
          key: CryptoKey,
          data: BufferSource
        ) => {
          const h = handles.get(key);
          if (algorithmName(algorithm) !== AIRGAP_ALGORITHM || !h)
            return target.sign(algorithm, key, data);
          if (h.type !== "private")
            throw new DOMException("Not a signing key", "InvalidAccessError");
          return toBuffer(await h.sign(toBytes(data)));
        };
      if (prop === "verify")
        return async (
          algorithm: AlgorithmIdentifier,
          key: CryptoKey,
          signature: BufferSource,
          data: BufferSource
        ) => {
          const h = handles.get(key);
          if (algorithmName(algorithm) !== AIRGAP_ALGORITHM || !h)
            return target.verify(algorithm, key, signature, data);
          if (h.type !== "public" || !h.key.publicKey)
            throw new DOMException("Not a verifying key", "InvalidAccessError");
          if (keyInfo(h.key).keyType === "falcon25")
            throw new DOMException(
              "Falcon signatures from an airgapped key are not verified here",
              "NotSupportedError"
            );
          const pk = await target.importKey(
            "raw",
            toBuffer(h.key.publicKey),
            { name: "Ed25519" },
            false,
            ["verify"]
          );
          return target.verify({ name: "Ed25519" }, pk, signature, data);
        };
      const value = Reflect.get(target, prop, target);
      return typeof value === "function" ? value.bind(target) : value;
    },
  });
}

/** withSubtleAirgap as a keystore shim, tagged with its algorithm. */
export const airgapShim: SubtleShim = Object.assign(
  (host: SubtleCrypto) => withSubtleAirgap(host),
  { algorithm: AIRGAP_ALGORITHM }
);
