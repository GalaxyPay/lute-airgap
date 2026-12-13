// What a wallet must not be fooled by: signatures of the wrong kind or by
// the wrong key, signatures nobody checked, addresses and base64 in
// spellings the device reads differently, and names that look alike.
import {
  decodeAddress,
  decodeSignedTransaction,
  encodeAddress,
  encodeMsgpack,
  LogicSigAccount,
  signLogicSigTransactionObject,
  signMultisigTransaction,
  SignedTransaction,
} from "algosdk";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  addSignatures,
  buildAccountsFile,
  buildDataFile,
  fileFormat,
  isCanonicalAddress,
  matchSignedToRequest,
  MAX_FILE_BYTES,
  parseAccountsFile,
  parseDataFile,
  parseTxnsFile,
  serialize,
  type AirgapAccount,
  type DataFields,
} from "../src/format.ts";
import {
  cameraErrorMessage,
  cameraFailure,
  CameraError,
} from "../src/qr-dom.ts";
import { createDataRequest, createSigningRequest } from "../src/session.ts";
import { readFileBytes } from "../src/web.ts";
import {
  deviceSigns,
  ed,
  edAddr,
  falconAddr,
  other,
  pay,
  signerFile,
  verifyFalcon,
} from "./helpers.ts";

const fixture = (name: string) => signerFile(`interop/testdata/${name}`);

/** The request's file answered with these signed blobs. */
const answer = (text: string, blobs: (Uint8Array | null)[]) =>
  serialize(addSignatures(parseTxnsFile(text).file, blobs));

/** Another spelling of the same address: the last character's spare bits set. */
function alias(addr: string) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const last = alphabet.indexOf(addr.at(-1)!);
  const other = addr.slice(0, -1) + alphabet[last ^ 1];
  // The same key, and valid to algosdk, but not what it would write.
  expect(decodeAddress(other).publicKey).toEqual(decodeAddress(addr).publicKey);
  expect(other).not.toBe(addr);
  return other;
}

describe("the kind of signature", () => {
  it("must not be a multisig or a logic signature", async () => {
    const txn = pay(edAddr, 1);
    const req = createSigningRequest([txn], [edAddr]);
    const msig = signMultisigTransaction(
      txn,
      { version: 1, threshold: 1, addrs: [edAddr] },
      ed.sk
    ).blob;
    const lsig = signLogicSigTransactionObject(
      txn,
      new LogicSigAccount(new Uint8Array([10, 0x81, 1]))
    ).blob;
    for (const blob of [msig, lsig]) {
      await expect(req.submit(answer(req.text, [blob]))).rejects.toMatchObject({
        code: "missing-signature",
      });
      expect(req.settled).toBe(false);
    }
  });

  it("names the signer of a rekeyed sender, and no one otherwise", async () => {
    // The sender is rekeyed to the device's ed25519 key.
    const rekeyed = pay(other, 1);
    const req = createSigningRequest([rekeyed], [edAddr]);
    const good = decodeSignedTransaction(rekeyed.signTxn(ed.sk));
    expect(good.sgnr?.toString()).toBe(edAddr);
    // Without sgnr the network would check the signature under the sender.
    const missing = encodeMsgpack(
      new SignedTransaction({ txn: rekeyed, sig: good.sig })
    );
    await expect(req.submit(answer(req.text, [missing]))).rejects.toMatchObject(
      { code: "mismatch" }
    );
    const wrong = encodeMsgpack(
      new SignedTransaction({
        txn: rekeyed,
        sig: good.sig,
        sgnr: decodeAddress(falconAddr),
      })
    );
    await expect(req.submit(answer(req.text, [wrong]))).rejects.toMatchObject({
      code: "mismatch",
    });
    await expect(
      req.submit(answer(req.text, [encodeMsgpack(good)]))
    ).resolves.toHaveLength(1);

    // A sender that signs for itself: sgnr has no place.
    const own = pay(edAddr, 1);
    const req2 = createSigningRequest([own], [edAddr]);
    const sig = decodeSignedTransaction(own.signTxn(ed.sk)).sig;
    for (const sgnr of [edAddr, other]) {
      const blob = encodeMsgpack(
        new SignedTransaction({ txn: own, sig, sgnr: decodeAddress(sgnr) })
      );
      await expect(
        req2.submit(answer(req2.text, [blob]))
      ).rejects.toMatchObject({ code: "mismatch" });
    }
  });
});

describe("a Falcon signature", () => {
  const request = parseTxnsFile(fixture("request.unsigned.json"));
  const signed = parseTxnsFile(fixture("request.signed.json"));

  it("is refused when the wallet cannot verify it", async () => {
    await expect(matchSignedToRequest(request.file, signed)).rejects.toThrow(
      expect.objectContaining({ code: "cannot-verify" })
    );
    const req = createSigningRequest([pay(falconAddr, 1)], [falconAddr]);
    await expect(req.submit(await deviceSigns(req.text))).rejects.toMatchObject(
      { code: "cannot-verify" }
    );
    expect(req.settled).toBe(false);
  });

  it("passes unverified only when the wallet says so", async () => {
    await expect(
      matchSignedToRequest(request.file, signed, {
        allowUnverifiedFalcon: true,
      })
    ).resolves.toHaveLength(4);
    // Still by the signer's key: garbage under the right public key passes
    // only because nothing checks it, which is what the option means.
    const req = createSigningRequest([pay(falconAddr, 1)], [falconAddr], {
      allowUnverifiedFalcon: true,
    });
    await expect(req.submit(await deviceSigns(req.text))).resolves.toHaveLength(
      1
    );
    // A verifier wins over the option.
    const strict = createSigningRequest([pay(falconAddr, 1)], [falconAddr], {
      allowUnverifiedFalcon: true,
      verifyFalcon: () => false,
    });
    await expect(
      strict.submit(await deviceSigns(strict.text))
    ).rejects.toMatchObject({ code: "bad-signature" });
  });

  it("is verified with the wallet's verifier", async () => {
    const req = createSigningRequest([pay(falconAddr, 1)], [falconAddr], {
      verifyFalcon,
    });
    await expect(req.submit(await deviceSigns(req.text))).resolves.toHaveLength(
      1
    );
  });
});

describe("a sign-in's signature scheme", () => {
  const unsigned = parseDataFile(fixture("data-falcon.unsigned.json"));
  const { format: _f, v: _v, id, created: _c, origin: _o, ...rest } = unsigned;
  const fields = rest as DataFields;

  it("must be one the device knows", () => {
    expect(() =>
      createDataRequest({ ...fields, scheme: "foo" }, { verify: () => true })
    ).toThrow(expect.objectContaining({ code: "malformed" }));
  });

  it("needs a verifier when it is Falcon", async () => {
    expect(() => createDataRequest(fields)).toThrow(
      expect.objectContaining({ code: "cannot-verify" })
    );
    // An ed25519 key's address with the Falcon scheme is no way around it.
    const ed25519 = parseDataFile(fixture("data.unsigned.json"));
    expect(() =>
      createDataRequest({ ...fields, signer: ed25519.signer })
    ).toThrow(expect.objectContaining({ code: "cannot-verify" }));
    const req = createDataRequest(fields, {
      id,
      created: false,
      allowUnverifiedFalcon: true,
    });
    await expect(
      req.submit(fixture("data-falcon.signed.json"))
    ).resolves.toBeInstanceOf(Uint8Array);
  });
});

describe("Ed25519 in a runtime without it", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("is an error, not a pass", async () => {
    const req = createSigningRequest([pay(edAddr, 1)], [edAddr]);
    const signedText = await deviceSigns(req.text);
    // An insecure page: no crypto.subtle at all.
    vi.stubGlobal("crypto", {
      getRandomValues: crypto.getRandomValues.bind(crypto),
    });
    await expect(req.submit(signedText)).rejects.toMatchObject({
      code: "cannot-verify",
    });
    // A browser whose WebCrypto has no Ed25519.
    vi.stubGlobal("crypto", {
      subtle: {
        importKey: async () => {
          throw new DOMException("Unrecognized name.", "NotSupportedError");
        },
      },
    });
    await expect(req.submit(signedText)).rejects.toMatchObject({
      code: "cannot-verify",
    });
    expect(req.settled).toBe(false);
    vi.unstubAllGlobals();
    await expect(req.submit(signedText)).resolves.toHaveLength(1);
  });
});

describe("addresses", () => {
  it("are taken in their standard spelling only", () => {
    const twin = alias(edAddr);
    expect(isCanonicalAddress(edAddr)).toBe(true);
    expect(isCanonicalAddress(twin)).toBe(false);
    expect(isCanonicalAddress(42)).toBe(false);
    expect(encodeAddress(decodeAddress(twin).publicKey)).toBe(edAddr);

    expect(() => createSigningRequest([pay(edAddr, 1)], [twin])).toThrow(
      /invalid signer/
    );
    const req = createSigningRequest([pay(edAddr, 1)], [edAddr]);
    expect(() =>
      parseTxnsFile(
        req.text.replace(`"signer": "${edAddr}"`, `"signer": "${twin}"`)
      )
    ).toThrow(/invalid signer/);

    const data = parseDataFile(fixture("data.unsigned.json"));
    expect(() =>
      parseDataFile(serialize({ ...data, signer: alias(data.signer) }))
    ).toThrow(/invalid signer/);

    // One account listed under two spellings is one account listed twice.
    const accounts: AirgapAccount[] = [
      { addr: edAddr, type: "algo25", name: "Savings" },
      { addr: twin, type: "algo25", name: "Spending" },
    ];
    expect(() =>
      parseAccountsFile(serialize(buildAccountsFile(accounts)))
    ).toThrow(/invalid address/);
  });
});

describe("base64", () => {
  const data = parseDataFile(fixture("data.unsigned.json"));

  it("is taken as the device writes it: padded, with no stray bits", () => {
    // "QQ" lacks its padding; "QR==" decodes to the same byte as "QQ==".
    for (const bad of ["QQ", "QR==", "QUI", "QUJ="])
      expect(() => parseDataFile(serialize({ ...data, data: bad }))).toThrow(
        /base64/
      );
    expect(() =>
      parseDataFile(serialize({ ...data, authenticatorData: "QR==" }))
    ).toThrow(/base64/);
  });
});

describe("a sign-in request's notes and lengths", () => {
  const data = parseDataFile(fixture("data.unsigned.json"));
  const { format: _f, v: _v, id, created: _c, origin: _o, ...rest } = data;
  const fields = rest as DataFields;

  it("checks origin and created as the device does", () => {
    expect(() =>
      createDataRequest(fields, { origin: "x".repeat(129) })
    ).toThrow(/origin/);
    expect(() => createDataRequest(fields, { origin: "é".repeat(65) })).toThrow(
      /origin/
    );
    expect(() =>
      createDataRequest(fields, { created: "1".repeat(65) })
    ).toThrow(/created/);
    expect(
      createDataRequest(fields, { origin: "é".repeat(64) }).file.origin
    ).toBe("é".repeat(64));
  });

  it("copies nothing else into the file", () => {
    const file = buildDataFile(id, fields, {
      origin: "Lute",
      extra: "smuggled",
    } as Parameters<typeof buildDataFile>[2]);
    expect("extra" in file).toBe(false);
    expect(file.origin).toBe("Lute");
  });

  it("counts its fields in UTF-8 bytes", () => {
    // 128 bytes of request id and 255 of domain are the device's limits.
    expect(() =>
      createDataRequest({ ...fields, requestId: "é".repeat(65) })
    ).toThrow(/requestId/);
    expect(
      createDataRequest({ ...fields, requestId: "é".repeat(64) }).file.requestId
    ).toBe("é".repeat(64));
    expect(() =>
      createDataRequest({ ...fields, domain: "署".repeat(86) })
    ).toThrow(/domain/);
    expect(() =>
      createDataRequest({ ...fields, hdPath: "é".repeat(33) })
    ).toThrow(/hdPath/);
  });
});

describe("account names", () => {
  const acct = (name: string, addr = edAddr): AirgapAccount => ({
    addr,
    type: "algo25",
    name,
  });
  const parse = (...accounts: AirgapAccount[]) =>
    parseAccountsFile(serialize(buildAccountsFile(accounts)));

  it("may not repeat, whatever their case or form", () => {
    expect(() => parse(acct("Savings"), acct("Savings", other))).toThrow(
      /Two accounts are named/
    );
    expect(() => parse(acct("Savings"), acct("SAVINGS", other))).toThrow(
      /Two accounts are named/
    );
    // Fullwidth letters are the same name to the device (NFKC).
    expect(() => parse(acct("Savings"), acct("Ｓａｖｉｎｇｓ", other))).toThrow(
      /Two accounts are named/
    );
    expect(
      parse(acct("Savings"), acct("Spending", other)).accounts
    ).toHaveLength(2);
  });

  it("may hold nothing invisible, and no space at either end", () => {
    for (const name of [
      "Sav ings",
      "Savings　",
      "Savᅟings",
      "Sav⠀ings",
      "Savings️",
      "ㅤ",
    ])
      expect(() => parse(acct(name))).toThrow(/invisible/);
    for (const name of [" Savings", "Savings "])
      expect(() => parse(acct(name))).toThrow(/space at its start or end/);
    expect(() => parse(acct("́́"))).toThrow(/nothing to read/);
    expect(parse(acct("My savings 2")).accounts[0]!.name).toBe("My savings 2");
  });

  it("are counted in bytes, and a device may have no account yet", () => {
    expect(() => parse(acct("é".repeat(33)))).toThrow(/account name/);
    expect(parse(acct("é".repeat(32))).accounts[0]!.name).toBe("é".repeat(32));
    expect(parse().accounts).toEqual([]);
    const many = Array.from({ length: 1025 }, () => acct("x"));
    expect(() => parse(...many)).toThrow(/more than 1024/);
  });
});

describe("the size limit", () => {
  it("counts a string in UTF-8 bytes", () => {
    // Under the limit in UTF-16 units, three times over it in bytes.
    const big = `{"format":"x","pad":"${"署".repeat(MAX_FILE_BYTES / 2)}"}`;
    expect(big.length).toBeLessThan(MAX_FILE_BYTES);
    expect(fileFormat(big)).toBeUndefined();
    expect(() => parseTxnsFile(big)).toThrow(
      expect.objectContaining({ code: "too-big" })
    );
  });

  it("is checked before a file is read", async () => {
    let read = false;
    const huge = {
      size: MAX_FILE_BYTES + 1,
      arrayBuffer: async () => ((read = true), new ArrayBuffer(0)),
    } as unknown as Blob;
    await expect(readFileBytes(huge)).rejects.toMatchObject({
      code: "too-big",
    });
    expect(read).toBe(false);
    expect(await readFileBytes(new Blob(["abc"]))).toEqual(
      new TextEncoder().encode("abc")
    );
  });
});

describe("a camera that will not start", () => {
  it("says what kind of failure it was", () => {
    const named = (name: string) => new DOMException("x", name);
    expect(cameraFailure(named("NotAllowedError"))).toBe("denied");
    expect(cameraFailure(named("SecurityError"))).toBe("denied");
    expect(cameraFailure(named("NotFoundError"))).toBe("not-found");
    expect(cameraFailure(named("OverconstrainedError"))).toBe("not-found");
    expect(cameraFailure(named("NotReadableError"))).toBe("in-use");
    expect(cameraFailure(named("AbortError"))).toBe("other");
    expect(cameraFailure(undefined)).toBe("other");
    const cause = named("NotAllowedError");
    const err = new CameraError(cameraErrorMessage(cause), cause);
    expect(err.reason).toBe("denied");
    expect(err.cause).toBe(cause);
    expect(err.message).toMatch(/refused/);
  });
});
