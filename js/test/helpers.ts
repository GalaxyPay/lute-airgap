import {
  addressFromPQKey,
  addressWithSignersFromRawFalcon1024Signer,
  assignGroupID,
  FALCON_1024_SCHEME,
  generateAccount,
  makePaymentTxnWithSuggestedParamsFromObject,
  type Transaction,
} from "algosdk";
import { generateKey, signCompressed, verifyCompressed } from "falcon-1024";
import { readFileSync } from "node:fs";
import {
  addSignatures,
  parseTxnsFile,
  serialize,
  type AirgapAccount,
} from "../src/format.ts";

/** A file the Go signer reads or writes, from its testdata. */
export const signerFile = (path: string) =>
  readFileSync(
    new URL(`../../signer/internal/${path}`, import.meta.url),
    "utf8"
  );

// The accounts of the seed 01 02 .. 20, as the package's tests and the Go
// signer both derive them from the same 25 words.
export const FALCON =
  "ZEJ4BLG3XWAUUZQGCEDJLYIC6D2NCWHRSX5DJMDPE54PXXR7G3PCQTARXU";
export const ED25519 =
  "PG2VMLUP4ZKPSQDYWEJORKMLU6IB7BJ242K35V7A4OIQXLIESZSCUKNU44";
// The same 32 bytes as the entropy of a 24-word phrase, at
// m/44'/283'/1'/0/2, as the Go signer derives it (signer/internal/keys,
// checked against @algorandfoundation/xhd-wallet-api).
export const XHD = "SHLCH2A66CEXNLPMRDBLDDPKK6XXYA5KVDD3PJ4OOM2OTVNNM5T6KWYM6E";

/** Keys standing in for a device's. */
export const falcon = generateKey(new Uint8Array(32).fill(5));
export const falconAddr = addressFromPQKey(
  FALCON_1024_SCHEME,
  falcon.publicKey
).address.toString();
export const ed = generateAccount();
export const edAddr = ed.addr.toString();
export const other = generateAccount().addr.toString();

export const deviceAccounts: AirgapAccount[] = [
  {
    addr: falconAddr,
    type: "falcon25",
    falconPk: Buffer.from(falcon.publicKey).toString("base64"),
  },
  { addr: edAddr, type: "algo25", name: "Spending" },
];

export function pay(sender: string, amount: number, note?: string) {
  return makePaymentTxnWithSuggestedParamsFromObject({
    sender,
    receiver: other,
    amount,
    ...(note ? { note: new TextEncoder().encode(note) } : {}),
    suggestedParams: {
      fee: 1000,
      minFee: 1000,
      flatFee: true,
      firstValid: 1,
      lastValid: 1000,
      genesisID: "testnet-v1.0",
      genesisHash: new Uint8Array(32).fill(1),
    },
  });
}

/** The wallet's Falcon verifier, as it passes one to a request. */
export const verifyFalcon = (
  message: Uint8Array,
  signature: Uint8Array,
  publicKey: Uint8Array
) => verifyCompressed(publicKey, signature, message);

export const group = (...txns: Transaction[]) => assignGroupID(txns);

/**
 * What the device does with a request: signs each item whose signer it
 * holds a key for, and writes the file back.
 */
export async function deviceSigns(text: string | Uint8Array): Promise<string> {
  const { items, file } = parseTxnsFile(text);
  const stxns = await Promise.all(
    items.map(async (item) => {
      if (item.signer === falconAddr) {
        const s = addressWithSignersFromRawFalcon1024Signer(
          {
            falcon1024PublicKey: falcon.publicKey,
            falcon1024Signer: async (b) => signCompressed(falcon.privateKey, b),
          },
          item.txn.sender
        );
        return (await s.txnSigner([item.txn], [0]))[0]!;
      }
      if (item.signer === edAddr) return item.txn.signTxn(ed.sk);
      return null;
    })
  );
  return serialize(addSignatures(file, stxns));
}
