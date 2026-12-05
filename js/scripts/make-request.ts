// Writes signer/internal/interop/testdata/request.unsigned.json, the request
// the signer's interop test signs, and the sign-in requests beside it,
// data.unsigned.json (ed25519) and data-falcon.unsigned.json. Run with:
// pnpm make-request
//
// After changing it, regenerate the signer's golden output
// (signer/go.sh test ./internal/interop/ -update) and run this package's
// tests, which read that output back.
import {
  assignGroupID,
  base64ToBytes,
  makeAssetTransferTxnWithSuggestedParamsFromObject,
  makePaymentTxnWithSuggestedParamsFromObject,
} from "algosdk";
import { writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { buildDataFile, buildTxnsFile, serialize } from "../src/format.ts";
import { ED25519, FALCON } from "../test/helpers.ts";

const OTHER = "7ZUECA7HFLZTXENRV24SHLU4AVPUTMTTDUFUBNBD64C73F3UHRTHAIOF6Q";

const suggestedParams = {
  fee: 1000,
  minFee: 1000,
  flatFee: true,
  firstValid: 1000,
  lastValid: 2000,
  genesisID: "testnet-v1.0",
  genesisHash: base64ToBytes("SGO1GKSzyE7IEPItTxCByw9x8FmnrCDexi9/cOUJOiI="),
};

const group = assignGroupID([
  makePaymentTxnWithSuggestedParamsFromObject({
    sender: FALCON,
    receiver: OTHER,
    amount: 2_500_000,
    note: new TextEncoder().encode("interop"),
    suggestedParams,
  }),
  makeAssetTransferTxnWithSuggestedParamsFromObject({
    sender: ED25519,
    receiver: OTHER,
    assetIndex: 10458941,
    amount: 12_500_000,
    suggestedParams,
  }),
  // Sent by an account rekeyed to the Falcon key.
  makePaymentTxnWithSuggestedParamsFromObject({
    sender: OTHER,
    receiver: FALCON,
    amount: 1,
    suggestedParams,
  }),
  // Context only: someone else signs it.
  makePaymentTxnWithSuggestedParamsFromObject({
    sender: OTHER,
    receiver: ED25519,
    amount: 2,
    suggestedParams,
  }),
]);

const file = buildTxnsFile(
  "interop0001",
  [
    { txn: group[0]!, signer: FALCON },
    { txn: group[1]!, signer: ED25519 },
    { txn: group[2]!, signer: FALCON },
    { txn: group[3]!, signer: null },
  ],
  {
    origin: "Lute interop fixture",
    assets: { "10458941": { name: "USDC", unit: "USDC", decimals: 6 } },
  }
);

writeFileSync(
  new URL(
    "../../signer/internal/interop/testdata/request.unsigned.json",
    import.meta.url
  ),
  serialize(file)
);

// A SIWA message, its keys in sorted order and its values plain ASCII: the
// canonical JSON (RFC 8785) the device requires.
function signIn(account: string, type: string) {
  return JSON.stringify({
    account_address: account,
    chain_id: "algorand:SGO1GKSzyE7IEPItTxCByw9x8FmnrCDe",
    domain: "app.example.com",
    "issued-at": "2026-12-01T12:00:00Z",
    nonce: "a1b2c3d4",
    resources: ["https://app.example.com/terms"],
    statement: "Sign in to Example",
    type,
    uri: "https://app.example.com",
    version: "1",
  });
}

const authenticatorData = createHash("sha256")
  .update("app.example.com")
  .digest()
  .toString("base64");
for (const [name, signer, scheme] of [
  ["data", ED25519, "ed25519"],
  ["data-falcon", FALCON, "falcon-1024-det"],
] as const) {
  const data = buildDataFile(
    `interop-${name}`,
    {
      signer,
      data: Buffer.from(signIn(ED25519, scheme)).toString("base64"),
      domain: "app.example.com",
      authenticatorData,
      requestId: "req-42",
      ...(scheme === "ed25519" ? {} : { scheme }),
      scope: 1,
      encoding: "base64",
    },
    { origin: "Lute interop fixture" }
  );
  writeFileSync(
    new URL(
      `../../signer/internal/interop/testdata/${name}.unsigned.json`,
      import.meta.url
    ),
    serialize(data)
  );
}
