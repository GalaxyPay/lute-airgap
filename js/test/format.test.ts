// The contract with the Go signer. request.unsigned.json is written by this
// package (scripts/make-request.ts); request.signed.json and accounts.json
// are what the signer wrote for it, checked by its interop test. Here they
// are read the way a wallet would read them from the transfer stick.
import {
  addressFromPQKey,
  decodeSignedTransaction,
  FALCON_1024_SCHEME,
} from "algosdk";
import { verifyCompressed } from "falcon-1024";
import { describe, expect, it } from "vitest";
import {
  buildAccountsFile,
  buildTxnsFile,
  byteLength,
  FormatError,
  MAX_FILE_BYTES,
  matchSignedToRequest,
  parseAccountsFile,
  parseTxnsFile,
  serialize,
  serializeBytes,
  truncateBytes,
} from "../src/format.ts";
import { ED25519, FALCON, signerFile, verifyFalcon, XHD } from "./helpers.ts";

const fixture = (name: string) => signerFile(`interop/testdata/${name}`);

describe("files written by the Go signer", () => {
  const request = parseTxnsFile(fixture("request.unsigned.json"));
  const signed = parseTxnsFile(fixture("request.signed.json"));

  it("answer the request that was made", async () => {
    const blobs = await matchSignedToRequest(request.file, signed, {
      verifyFalcon,
    });
    expect(blobs.map((b) => !!b)).toEqual([true, true, true, false]);
  });

  it("keep the whole request, so it can be signed again", () => {
    const { txns, ...rest } = signed.file;
    const { txns: sent, ...header } = request.file;
    expect(rest).toEqual(header);
    expect(txns.map(({ txn, signer }) => ({ txn, signer }))).toEqual(sent);
  });

  it("carry valid Falcon signatures, with sgnr for a rekeyed sender", () => {
    for (const i of [0, 2]) {
      const stxn = decodeSignedTransaction(signed.items[i]!.signed!.blob);
      const pq = stxn.pqsig!;
      expect(
        addressFromPQKey(FALCON_1024_SCHEME, pq.pk).address.toString()
      ).toBe(FALCON);
      expect(
        verifyCompressed(pq.pk, pq.sig, request.items[i]!.txn.bytesToSign())
      ).toBe(true);
      expect(stxn.sgnr?.toString()).toBe(i === 2 ? FALCON : undefined);
    }
  });

  it("carry a valid ed25519 signature", async () => {
    const stxn = decodeSignedTransaction(signed.items[1]!.signed!.blob);
    const key = await crypto.subtle.importKey(
      "raw",
      stxn.txn.sender.publicKey as BufferSource,
      { name: "Ed25519" },
      false,
      ["verify"]
    );
    expect(stxn.txn.sender.toString()).toBe(ED25519);
    expect(
      await crypto.subtle.verify(
        { name: "Ed25519" },
        key,
        stxn.sig! as BufferSource,
        request.items[1]!.txn.bytesToSign() as BufferSource
      )
    ).toBe(true);
    expect(stxn.sgnr).toBeUndefined();
  });

  it("list the device's accounts", () => {
    const { accounts } = parseAccountsFile(fixture("accounts.json"));
    expect(accounts.map((a) => [a.addr, a.type])).toEqual([
      [FALCON, "falcon25"],
      [ED25519, "algo25"],
      [XHD, "xhd"],
    ]);
    expect(accounts[0]!.falconPk).toBeTruthy();
    expect([accounts[2]!.account, accounts[2]!.index]).toEqual([1, 2]);
    expect(accounts[1]!.account).toBeUndefined();
  });

  it("read the same as bytes as they do as text", () => {
    const text = fixture("request.signed.json");
    expect(parseTxnsFile(new TextEncoder().encode(text))).toEqual(
      parseTxnsFile(text)
    );
  });
});

describe("checks", () => {
  const request = parseTxnsFile(fixture("request.unsigned.json"));
  const signed = parseTxnsFile(fixture("request.signed.json"));

  /** The signed file with item i's signed blob changed by edit. */
  const withBlob = (i: number, edit: (blob: Uint8Array) => Uint8Array) =>
    parseTxnsFile(
      serialize({
        ...signed.file,
        txns: signed.file.txns.map((t, j) =>
          j === i
            ? {
                ...t,
                stxn: Buffer.from(edit(signed.items[i]!.signed!.blob)).toString(
                  "base64"
                ),
              }
            : t
        ),
      })
    );

  it("verify an Ed25519 signature", async () => {
    // Flip a bit of the signature itself: same encoding, wrong signature.
    const sig = decodeSignedTransaction(signed.items[1]!.signed!.blob).sig!;
    const bad = withBlob(1, (blob) => {
      const out = blob.slice();
      const at = Buffer.from(out).indexOf(Buffer.from(sig));
      out[at + 10]! ^= 1;
      return out;
    });
    await expect(
      matchSignedToRequest(request.file, bad, { verifyFalcon })
    ).rejects.toThrow(expect.objectContaining({ code: "bad-signature" }));
  });

  it("verify Falcon signatures with the wallet's verifier", async () => {
    await expect(
      matchSignedToRequest(request.file, signed, { verifyFalcon })
    ).resolves.toHaveLength(4);
    await expect(
      matchSignedToRequest(request.file, signed, { verifyFalcon: () => false })
    ).rejects.toThrow(expect.objectContaining({ code: "bad-signature" }));
  });

  it("refuse a signature by another key than the one asked for", async () => {
    // The request asks the ed25519 account to sign item 0, which the device
    // signed with the Falcon key.
    const asked = {
      ...request.file,
      txns: request.file.txns.map((t, i) =>
        i === 0 ? { ...t, signer: ED25519 } : t
      ),
    };
    await expect(
      matchSignedToRequest(asked, signed, { verifyFalcon })
    ).rejects.toThrow(FormatError);
  });

  it("refuse a signed file for another request", async () => {
    const other = parseTxnsFile(
      serialize({ ...signed.file, id: "someotherid" })
    );
    await expect(
      matchSignedToRequest(request.file, other, { verifyFalcon })
    ).rejects.toThrow(/different request/);
  });

  it("refuse a request that has not been signed", async () => {
    await expect(
      matchSignedToRequest(request.file, request, { verifyFalcon })
    ).rejects.toThrow(/not been signed/);
  });

  it("refuse a signature over a different transaction", async () => {
    // The device signed item 0 and the file claims it for item 1.
    const swapped = parseTxnsFile(
      serialize({
        ...signed.file,
        txns: signed.file.txns.map((t, i) =>
          i === 1 ? { ...t, stxn: signed.file.txns[0]!.stxn } : t
        ),
      })
    );
    await expect(
      matchSignedToRequest(request.file, swapped, { verifyFalcon })
    ).rejects.toThrow(/not the transaction that was requested/);
  });

  it("compare with the request held, not the file's own transactions", async () => {
    // A stick that rewrites both the transaction and its signature.
    const forged = parseTxnsFile(
      serialize({
        ...signed.file,
        txns: signed.file.txns.map((t, i) =>
          i === 1 ? { ...signed.file.txns[0]!, signer: t.signer } : t
        ),
      })
    );
    await expect(
      matchSignedToRequest(request.file, forged, { verifyFalcon })
    ).rejects.toThrow(FormatError);
  });

  it("refuse a signed transaction that is not canonically encoded", async () => {
    // The same map, its header written as map16 instead of fixmap: it
    // decodes to the same transaction, but the bytes sent would differ
    // from the ones checked.
    const blob = signed.items[1]!.signed!.blob;
    expect(blob[0]! & 0xf0).toBe(0x80);
    const wide = new Uint8Array([0xde, 0, blob[0]! & 0x0f, ...blob.slice(1)]);
    const recoded = parseTxnsFile(
      serialize({
        ...signed.file,
        txns: signed.file.txns.map((t, i) =>
          i === 1 ? { ...t, stxn: Buffer.from(wide).toString("base64") } : t
        ),
      })
    );
    await expect(
      matchSignedToRequest(request.file, recoded, { verifyFalcon })
    ).rejects.toThrow(/standard encoding/);
  });

  it("refuse an accounts file with an address twice or a hidden character", () => {
    const { accounts } = parseAccountsFile(fixture("accounts.json"));
    expect(() =>
      parseAccountsFile(
        serialize(buildAccountsFile([accounts[0]!, accounts[0]!]))
      )
    ).toThrow(/listed twice/);
    for (const name of ["Sav\u202eings", "Sav\u200bings", "Sav\nings"])
      expect(() =>
        parseAccountsFile(
          serialize(buildAccountsFile([{ ...accounts[1]!, name }]))
        )
      ).toThrow(/invisible/);
    expect(
      parseAccountsFile(
        serialize(
          buildAccountsFile([{ ...accounts[1]!, name: "Épargne 貯金" }])
        )
      ).accounts[0]!.name
    ).toBe("Épargne 貯金");
  });

  it("count lengths in UTF-8 bytes, as the device does", () => {
    expect(byteLength("é署")).toBe(5);
    expect(truncateBytes("ab署名", 6)).toBe("ab署");
    expect(truncateBytes("ab署名", 4)).toBe("ab");
    const items = request.items.map(({ txn, signer }) => ({ txn, signer }));
    const build = (extra: Parameters<typeof buildTxnsFile>[2]) =>
      buildTxnsFile(request.file.id, items, extra);
    expect(build({ origin: "é".repeat(64) }).origin).toBe("é".repeat(64));
    expect(() => build({ origin: "é".repeat(65) })).toThrow(/origin/);
    expect(() =>
      build({ assets: { "31566704": { decimals: 6, name: "署".repeat(22) } } })
    ).toThrow(/asset name/);
    expect(() => build({ assets: { "31566704": { decimals: 20 } } })).toThrow(
      /decimals/
    );
    expect(() =>
      buildTxnsFile(request.file.id, [{ ...items[0]!, signer: "NOTANADDRESS" }])
    ).toThrow(/invalid signer/);
  });

  it("refuse a Falcon account whose key is not its address", () => {
    const { accounts } = parseAccountsFile(fixture("accounts.json"));
    const bad = serialize(
      buildAccountsFile([{ ...accounts[0]!, addr: ED25519 }])
    );
    expect(() => parseAccountsFile(bad)).toThrow(
      /does not match its public key/
    );
  });

  it("refuse an xhd account without a valid path", () => {
    const { accounts } = parseAccountsFile(fixture("accounts.json"));
    const hd = accounts[2]!;
    for (const bad of [
      { ...hd, account: undefined },
      { ...hd, index: -1 },
      { ...hd, index: 1.5 },
      { ...hd, account: 2 ** 31 },
      { ...hd, account: "1" as unknown as number },
    ]) {
      expect(() =>
        parseAccountsFile(serialize(buildAccountsFile([bad])))
      ).toThrow(/missing or invalid/);
    }
  });

  it("refuse unknown formats and versions", () => {
    const text = fixture("request.unsigned.json");
    expect(() => parseTxnsFile(text.replace('"v": 1', '"v": 2'))).toThrow(
      /version 2/
    );
    expect(() => parseAccountsFile(text)).toThrow(/Not a Lute Airgap accounts/);
    expect(() => parseTxnsFile(new Uint8Array([0xff, 0xfe]))).toThrow(
      /not UTF-8/
    );
  });

  it("say why in a code, for a wallet that words its own message", async () => {
    const codeOf = async (fn: () => unknown) => {
      try {
        await fn();
      } catch (err) {
        expect(err).toBeInstanceOf(FormatError);
        return (err as FormatError).code;
      }
    };
    const text = fixture("request.unsigned.json");
    const other = parseTxnsFile(
      serialize({ ...signed.file, id: "someotherid" })
    );
    const swapped = parseTxnsFile(
      serialize({
        ...signed.file,
        txns: signed.file.txns.map((t, i) =>
          i === 1 ? { ...t, stxn: signed.file.txns[0]!.stxn } : t
        ),
      })
    );
    const { accounts } = parseAccountsFile(fixture("accounts.json"));
    const falcon = buildAccountsFile([{ ...accounts[0]!, addr: ED25519 }]);
    expect({
      big: await codeOf(() =>
        parseTxnsFile(new Uint8Array(MAX_FILE_BYTES + 1))
      ),
      utf8: await codeOf(() => parseTxnsFile(new Uint8Array([0xff, 0xfe]))),
      json: await codeOf(() => parseTxnsFile("{")),
      format: await codeOf(() => parseAccountsFile(text)),
      version: await codeOf(() =>
        parseTxnsFile(text.replace('"v": 1', '"v": 2'))
      ),
      id: await codeOf(() =>
        parseTxnsFile(text.replace(/"id": "[^"]*"/, '"id": "!"'))
      ),
      other: await codeOf(() =>
        matchSignedToRequest(request.file, other, { verifyFalcon })
      ),
      unsigned: await codeOf(() =>
        matchSignedToRequest(request.file, request, { verifyFalcon })
      ),
      swapped: await codeOf(() =>
        matchSignedToRequest(request.file, swapped, { verifyFalcon })
      ),
      falcon: await codeOf(() => parseAccountsFile(serialize(falcon))),
    }).toEqual({
      big: "too-big",
      utf8: "unreadable",
      json: "unreadable",
      format: "wrong-format",
      version: "unsupported-version",
      id: "malformed",
      other: "wrong-request",
      unsigned: "unsigned",
      swapped: "mismatch",
      falcon: "key-mismatch",
    });
  });

  it("write files as the device expects them", () => {
    const text = fixture("request.unsigned.json");
    expect(JSON.parse(serialize(request.file))).toEqual(JSON.parse(text));
    // Indented by two spaces and ending in a newline, as the Go side writes.
    expect(serialize(request.file)).toMatch(/^\{\n {2}"format"[^]*\n\}\n$/);
    expect(new TextDecoder().decode(serializeBytes(request.file))).toBe(
      serialize(request.file)
    );
  });
});
