// Sign-in (ARC-60) requests: the files the Go signer wrote for this
// package's requests (signer/internal/interop/testdata), and a session's
// checks on what comes back.
import { verifyCompressed } from "falcon-1024";
import { describe, expect, it } from "vitest";
import {
  dataBytesToSign,
  FormatError,
  matchSignedData,
  parseDataFile,
  parseTxnsFile,
  serialize,
  verifyDataSignature,
  type DataFile,
} from "../src/format.ts";
import { createDataRequest, RejectedError } from "../src/session.ts";
import { ED25519, FALCON, signerFile } from "./helpers.ts";

const fixture = (name: string) => signerFile(`interop/testdata/${name}`);

/** The device's answer to a request: the same file with a signature. */
function answered(file: DataFile, signature: string) {
  return serialize({ ...file, signature });
}

describe("sign-ins signed by the Go signer", () => {
  for (const [name, signer] of [
    ["data", ED25519],
    ["data-falcon", FALCON],
  ] as const) {
    it(`${name}: answers the request, with every field echoed`, () => {
      const request = parseDataFile(fixture(`${name}.unsigned.json`));
      const signed = parseDataFile(fixture(`${name}.signed.json`));
      expect(request.signer).toBe(signer);
      expect(request.signature).toBeUndefined();
      const sig = matchSignedData(request, signed);
      const { signature, ...rest } = signed;
      expect(rest).toEqual(request);
      expect(sig.length).toBeGreaterThan(0);
      expect(signature).toBeTruthy();
    });
  }

  it("carries a valid ed25519 signature", async () => {
    const signed = parseDataFile(fixture("data.signed.json"));
    const sig = matchSignedData(
      parseDataFile(fixture("data.unsigned.json")),
      signed
    );
    expect(await verifyDataSignature(signed, sig)).toBe(true);
    const tampered = sig.slice();
    tampered[0]! ^= 1;
    expect(await verifyDataSignature(signed, tampered)).toBe(false);
  });

  it("carries a valid Falcon signature", async () => {
    const signed = parseDataFile(fixture("data-falcon.signed.json"));
    const sig = matchSignedData(
      parseDataFile(fixture("data-falcon.unsigned.json")),
      signed
    );
    // The Falcon public key is in the accounts file the device wrote.
    const { accounts } = await import("../src/format.ts").then((f) =>
      f.parseAccountsFile(fixture("accounts.json"))
    );
    const pk = Buffer.from(
      accounts.find((a) => a.addr === FALCON)!.falconPk!,
      "base64"
    );
    expect(verifyCompressed(pk, sig, await dataBytesToSign(signed))).toBe(true);
    expect(await verifyDataSignature(signed, sig)).toBeUndefined();
  });

  it("is not a transaction file", () => {
    expect(() => parseTxnsFile(fixture("data.signed.json"))).toThrow(
      expect.objectContaining({ code: "wrong-format" })
    );
  });
});

describe("a Falcon sign-in request", () => {
  const unsigned = parseDataFile(fixture("data-falcon.unsigned.json"));
  const fields = {
    signer: unsigned.signer,
    data: unsigned.data,
    domain: unsigned.domain,
    authenticatorData: unsigned.authenticatorData,
    requestId: unsigned.requestId,
    scheme: unsigned.scheme,
    scope: unsigned.scope,
    encoding: unsigned.encoding,
  };

  it("is verified with the wallet's verifier, and stays open if it fails", async () => {
    const { accounts } = await import("../src/format.ts").then((f) =>
      f.parseAccountsFile(fixture("accounts.json"))
    );
    const pk = Buffer.from(
      accounts.find((a) => a.addr === FALCON)!.falconPk!,
      "base64"
    );
    const failing = createDataRequest(fields, {
      id: unsigned.id,
      created: false,
      verify: () => false,
    });
    await expect(
      failing.submit(fixture("data-falcon.signed.json"))
    ).rejects.toMatchObject({ code: "bad-signature" });
    expect(failing.settled).toBe(false);
    const req = createDataRequest(fields, {
      id: unsigned.id,
      created: false,
      verify: (m, sig) => verifyCompressed(pk, sig, m),
    });
    await expect(
      req.submit(fixture("data-falcon.signed.json"))
    ).resolves.toBeInstanceOf(Uint8Array);
    expect(req.settled).toBe(true);
  });
});

describe("a sign-in request", () => {
  const unsigned = parseDataFile(fixture("data.unsigned.json"));
  const signed = parseDataFile(fixture("data.signed.json"));
  const fields = {
    signer: unsigned.signer,
    data: unsigned.data,
    domain: unsigned.domain,
    authenticatorData: unsigned.authenticatorData,
    requestId: unsigned.requestId,
    scope: unsigned.scope,
    encoding: unsigned.encoding,
  };

  it("comes back signed, with the signature verified", async () => {
    const req = createDataRequest(fields, {
      id: unsigned.id,
      created: false,
      origin: "Lute interop fixture",
    });
    expect(req.text).toBe(fixture("data.unsigned.json"));
    expect(req.fileName).toBe("lute-interop-data.json");
    const sig = await req.submit(fixture("data.signed.json"));
    await expect(req.result).resolves.toEqual(sig);
    expect(req.settled).toBe(true);
    await expect(req.submit(fixture("data.signed.json"))).rejects.toMatchObject(
      { code: "closed" }
    );
  });

  it("stays open when the answer is wrong", async () => {
    const req = createDataRequest(fields, { id: unsigned.id, created: false });
    await expect(req.submit(req.text)).rejects.toMatchObject({
      code: "unsigned",
    });
    await expect(
      req.submit(fixture("request.signed.json"))
    ).rejects.toMatchObject({ code: "wrong-format" });
    // A field changed on the way back.
    await expect(
      req.submit(
        answered({ ...signed, domain: "evil.example" }, signed.signature!)
      )
    ).rejects.toMatchObject({ code: "mismatch" });
    // A signature that does not verify.
    const bad = Buffer.from(signed.signature!, "base64");
    bad[5]! ^= 1;
    await expect(
      req.submit(answered(signed, bad.toString("base64")))
    ).rejects.toMatchObject({
      code: "bad-signature",
    });
    const other = createDataRequest(fields);
    await expect(
      other.submit(fixture("data.signed.json"))
    ).rejects.toMatchObject({ code: "wrong-request" });
    expect(req.settled).toBe(false);
    req.cancel();
    await expect(req.result).rejects.toBeInstanceOf(RejectedError);
  });

  it("refuses malformed fields", () => {
    expect(() => createDataRequest({ ...fields, signer: "nope" })).toThrow(
      FormatError
    );
    expect(() => createDataRequest({ ...fields, data: "" })).toThrow(
      FormatError
    );
    expect(() => createDataRequest({ ...fields, domain: "" })).toThrow(
      FormatError
    );
    expect(() => createDataRequest({ ...fields, scope: 1.5 })).toThrow(
      FormatError
    );
    expect(() => createDataRequest({ ...fields, hdPath: "" })).toThrow(
      FormatError
    );
  });
});
