import { decodeSignedTransaction } from "algosdk";
import { describe, expect, it } from "vitest";
import { FormatError, parseTxnsFile } from "../src/format.ts";
import {
  assetHints,
  createSigningRequest,
  RejectedError,
  requestSignatures,
} from "../src/session.ts";
import {
  deviceSigns,
  edAddr,
  falconAddr,
  group,
  other,
  pay,
  verifyFalcon,
} from "./helpers.ts";

describe("a signing request", () => {
  it("carries the whole group and comes back signed", async () => {
    const g = group(pay(falconAddr, 1), pay(other, 2), pay(edAddr, 3));
    const req = createSigningRequest(g, [falconAddr, null, edAddr], {
      origin: "test",
      verifyFalcon,
    });
    const sent = parseTxnsFile(req.bytes);
    expect(sent.items.map((i) => i.signer)).toEqual([falconAddr, null, edAddr]);
    expect(sent.file.origin).toBe("test");
    expect(req.fileName).toBe(`lute-${req.id}.json`);
    expect(req.signedFileName).toBe(`lute-${req.id}.signed.json`);
    expect(req.lastValid).toBe(1000n);

    await req.submit(await deviceSigns(req.text));
    const blobs = await req.result;
    expect(req.settled).toBe(true);
    expect(blobs[1]).toBeNull();
    expect(decodeSignedTransaction(blobs[0]!).pqsig).toBeTruthy();
    expect(decodeSignedTransaction(blobs[2]!).sig).toBeTruthy();
  });

  it("takes signers as a map", () => {
    const g = group(pay(other, 1), pay(edAddr, 2));
    const req = createSigningRequest(g, new Map([[1, edAddr]]));
    expect(req.file.txns.map((t) => t.signer)).toEqual([null, edAddr]);
  });

  it("stays open when the wrong file is submitted", async () => {
    const a = createSigningRequest([pay(edAddr, 1)], [edAddr]);
    const b = createSigningRequest([pay(edAddr, 1)], [edAddr]);
    await expect(a.submit(a.text)).rejects.toThrow(/not been signed/);
    const answerToB = await deviceSigns(b.text);
    await expect(a.submit(answerToB)).rejects.toThrow(FormatError);
    await expect(a.submit(answerToB)).rejects.toThrow(
      expect.objectContaining({ code: "wrong-request" })
    );
    expect(a.settled).toBe(false);
    const answer = await deviceSigns(a.text);
    await a.submit(answer);
    await expect(a.result).resolves.toHaveLength(1);
    await expect(a.submit(answer)).rejects.toThrow(
      expect.objectContaining({ code: "closed" })
    );
  });

  it("rejects with ARC-1's 4001 when canceled", async () => {
    const req = createSigningRequest([pay(edAddr, 1)], [edAddr]);
    req.cancel();
    req.cancel(new Error("ignored, already settled"));
    const err = await req.result.catch((e) => e);
    expect(err).toBeInstanceOf(RejectedError);
    expect(err.code).toBe(4001);
    expect(err.cause).toBe(4001);
  });

  it("refuses a request with nothing to sign", () => {
    expect(() => createSigningRequest([pay(other, 1)], [null])).toThrow(
      /Nothing in this request/
    );
    expect(() => createSigningRequest([pay(other, 1)], [null])).toThrow(
      expect.objectContaining({ code: "nothing-to-sign" })
    );
  });
});

describe("requestSignatures", () => {
  it("presents, waits for the answer, and resolves", async () => {
    const g = [pay(edAddr, 5)];
    const blobs = await requestSignatures(g, [edAddr], async (req) => {
      setTimeout(async () => req.submit(await deviceSigns(req.text)), 5);
    });
    expect(decodeSignedTransaction(blobs[0]!).txn.txID()).toBe(g[0]!.txID());
  });

  it("rejects when the presenter fails or the signal aborts", async () => {
    await expect(
      requestSignatures([pay(edAddr, 5)], [edAddr], () => {
        throw new Error("dialog failed");
      })
    ).rejects.toThrow("dialog failed");
    const ctl = new AbortController();
    const p = requestSignatures([pay(edAddr, 5)], [edAddr], () => {}, {
      signal: ctl.signal,
    });
    ctl.abort();
    // The app gave up, not the user: the signal's own reason.
    await expect(p).rejects.toMatchObject({ name: "AbortError" });
  });
});

describe("assetHints", () => {
  it("keeps what the lookup finds and skips what fails", async () => {
    const { makeAssetTransferTxnWithSuggestedParamsFromObject } =
      await import("algosdk");
    const axfer = (assetIndex: number) =>
      makeAssetTransferTxnWithSuggestedParamsFromObject({
        sender: edAddr,
        receiver: other,
        assetIndex,
        amount: 1,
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
    const hints = await assetHints(
      [axfer(1), axfer(2), axfer(3), pay(edAddr, 1)],
      async (id) => {
        if (id === 1n) return { decimals: 6, name: "USDC".repeat(30) };
        if (id === 2n) throw new Error("offline");
        return undefined;
      }
    );
    expect(hints).toEqual({ "1": { decimals: 6, name: "USDC".repeat(16) } });
  });
});
