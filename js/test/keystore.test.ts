// The adapter against the real keystore engine: keystore-core's
// createKeyStore over an in-memory driver, wrapped by withAirgap, with the
// airgap shim. Nothing in keystore-core is changed or mocked.
import {
  createKeyStore,
  type DriverMaterial,
  type Key,
  type KeyStoreDriver,
  type KeyStoreState,
} from "@algorandfoundation/keystore-core";
import { Store } from "@tanstack/store";
import { verifyCompressed } from "falcon-1024";
import { describe, expect, it, vi } from "vitest";
import { parseTxnsFile } from "../src/format.ts";
import {
  addAirgapKeys,
  AIRGAP_ALGORITHM,
  AIRGAP_KEY_TYPE,
  AirgapBatch,
  airgapKeyId,
  airgapShim,
  withAirgap,
  type AirgapContext,
} from "../src/keystore.ts";
import type { SigningRequest } from "../src/session.ts";
import {
  deviceAccounts,
  deviceSigns,
  edAddr,
  falcon,
  falconAddr,
  group,
  other,
  pay,
  verifyFalcon,
} from "./helpers.ts";

function memoryDriver(): KeyStoreDriver<void> {
  const materials = new Map<string, DriverMaterial>();
  const meta = new Map<string, Key>();
  return {
    capabilities: {
      nativeCryptoKey: true,
      interactiveUnlock: false,
      authFactors: [],
    },
    async put(id, material) {
      materials.set(id, material);
    },
    async use(id, _ctx, fn) {
      const m = materials.get(id);
      if (!m) throw new Error(`no material for ${id}`);
      return fn(m);
    },
    async remove(id) {
      materials.delete(id);
      meta.delete(id);
    },
    async putMeta(key) {
      meta.set(key.id, key);
    },
    async getMeta(id) {
      return meta.get(id);
    },
    async listMeta() {
      return [...meta.values()];
    },
  };
}

/** A presenter standing in for the wallet's dialog and the trip to the device. */
function device() {
  const seen: SigningRequest[] = [];
  const present = vi.fn(async (req: SigningRequest) => {
    seen.push(req);
    await req.submit(await deviceSigns(req.bytes));
  });
  return { present, seen };
}

async function setup(accounts = deviceAccounts) {
  const { present, seen } = device();
  const inner = memoryDriver();
  const driver = withAirgap(inner, {
    present,
    request: { origin: "keystore test", verifyFalcon },
  });
  const store = new Store<KeyStoreState>({
    keys: [],
    status: "idle",
    algorithms: [],
  });
  const keystore = createKeyStore<AirgapContext>({
    driver,
    store,
    shims: [airgapShim],
  });
  await keystore.ready;
  const ids = await addAirgapKeys(driver, store, accounts);
  return { keystore, store, driver, present, seen, ids };
}

const ed25519Verify = async (
  pk: Uint8Array,
  sig: Uint8Array,
  data: Uint8Array
) =>
  crypto.subtle.verify(
    { name: "Ed25519" },
    await crypto.subtle.importKey(
      "raw",
      pk as BufferSource,
      { name: "Ed25519" },
      false,
      ["verify"]
    ),
    sig as BufferSource,
    data as BufferSource
  );

describe("airgap keys in the keystore", () => {
  it("are listed, with no secret, and the shim is reported", async () => {
    const { store, ids } = await setup();
    expect(ids).toEqual([airgapKeyId(falconAddr), airgapKeyId(edAddr)]);
    const keys = store.state.keys.filter((k) => k.type === AIRGAP_KEY_TYPE);
    expect(keys.map((k) => k.metadata?.address)).toEqual([falconAddr, edAddr]);
    expect(keys[0]!.publicKey).toEqual(falcon.publicKey);
    expect(keys.every((k) => !k.extractable)).toBe(true);
    expect((store.state.algorithms ?? []).map((a) => a.algorithm)).toContain(
      AIRGAP_ALGORITHM
    );
  });

  it("sign a whole group in one trip through batchSign", async () => {
    const { keystore, present, seen, ids } = await setup();
    const g = group(
      pay(falconAddr, 1),
      pay(other, 2),
      pay(edAddr, 3),
      pay(falconAddr, 4)
    );
    const batch = new AirgapBatch(g, [falconAddr, null, edAddr, falconAddr]);
    const [falconId, edId] = ids as [string, string];
    const sigs = await keystore.batchSign!(
      [falconId, edId, falconId],
      [g[0]!.bytesToSign(), g[2]!.bytesToSign(), g[3]!.bytesToSign()],
      { airgap: { batch } }
    );
    expect(present).toHaveBeenCalledTimes(1);
    // The device saw the whole group, context included.
    const sent = parseTxnsFile(seen[0]!.text);
    expect(sent.items.map((i) => i.signer)).toEqual([
      falconAddr,
      null,
      edAddr,
      falconAddr,
    ]);
    expect(sent.file.origin).toBe("keystore test");

    expect(
      verifyCompressed(falcon.publicKey, sigs[0]!, g[0]!.bytesToSign())
    ).toBe(true);
    expect(
      verifyCompressed(falcon.publicKey, sigs[2]!, g[3]!.bytesToSign())
    ).toBe(true);
    expect(
      await ed25519Verify(g[2]!.sender.publicKey, sigs[1]!, g[2]!.bytesToSign())
    ).toBe(true);
    // And the device's SignedTransactions are there whole.
    const blobs = await batch.signedTransactions();
    expect(blobs.map((b) => !!b)).toEqual([true, false, true, true]);
  });

  it("sign a lone transaction as a request of its own", async () => {
    const { keystore, present, ids } = await setup();
    const txn = pay(edAddr, 9);
    const sig = await keystore.sign(ids[1]!, txn.bytesToSign());
    expect(present).toHaveBeenCalledTimes(1);
    expect(
      await ed25519Verify(txn.sender.publicKey, sig, txn.bytesToSign())
    ).toBe(true);
  });

  it("sign a group in one trip through concurrent sign calls", async () => {
    // As the README shows it.
    const { keystore, present, ids } = await setup();
    const g = group(pay(falconAddr, 1), pay(other, 2), pay(falconAddr, 3));
    const batch = new AirgapBatch(g, [falconAddr, null, falconAddr]);
    const ctx = { airgap: { batch } };
    const sigs = await Promise.all([
      keystore.sign(ids[0]!, g[0]!.bytesToSign(), undefined, ctx),
      keystore.sign(ids[0]!, g[2]!.bytesToSign(), undefined, ctx),
    ]);
    expect(present).toHaveBeenCalledTimes(1);
    expect(
      verifyCompressed(falcon.publicKey, sigs[0], g[0]!.bytesToSign())
    ).toBe(true);
    expect(
      verifyCompressed(falcon.publicKey, sigs[1], g[2]!.bytesToSign())
    ).toBe(true);
  });

  it("take the presenter from the context over the driver's", async () => {
    const { keystore, present, ids } = await setup();
    const own = device();
    const txn = pay(falconAddr, 9);
    await keystore.sign(ids[0]!, txn.bytesToSign(), undefined, {
      airgap: { present: own.present },
    });
    expect(own.present).toHaveBeenCalledTimes(1);
    expect(present).not.toHaveBeenCalled();
  });

  it("refuse anything but a transaction of the batch", async () => {
    const { keystore, present, ids } = await setup();
    await expect(
      keystore.sign(ids[1]!, new TextEncoder().encode("hello"))
    ).rejects.toMatchObject({ code: "not-a-transaction" });
    const g = [pay(edAddr, 1)];
    const batch = new AirgapBatch(g, [edAddr]);
    await expect(
      keystore.sign(ids[1]!, pay(edAddr, 2).bytesToSign(), undefined, {
        airgap: { batch },
      })
    ).rejects.toThrow(/not a transaction of this batch/);
    // The Falcon key is not the signer the batch names.
    await expect(
      keystore.sign(ids[0]!, g[0]!.bytesToSign(), undefined, {
        airgap: { batch },
      })
    ).rejects.toThrow(/not a transaction of this batch/);
    expect(present).not.toHaveBeenCalled();
  });

  it("reject when the user turns the request down", async () => {
    const { keystore, ids } = await setup();
    await expect(
      keystore.sign(ids[1]!, pay(edAddr, 1).bytesToSign(), undefined, {
        airgap: { present: (req) => req.cancel() },
      })
    ).rejects.toMatchObject({ code: 4001 });
  });

  it("verify ed25519 signatures through the keystore", async () => {
    const { keystore, ids } = await setup();
    const txn = pay(edAddr, 9);
    const sig = await keystore.sign(ids[1]!, txn.bytesToSign());
    expect(await keystore.verify(ids[1]!, txn.bytesToSign(), sig)).toBe(true);
    expect(
      await keystore.verify(ids[1]!, pay(edAddr, 8).bytesToSign(), sig)
    ).toBe(false);
  });

  it("sign and verify with an xhd account as with any ed25519 one", async () => {
    const { keystore, store, ids } = await setup([
      { addr: edAddr, type: "xhd", name: "HD", account: 2, index: 5 },
    ]);
    const key = store.state.keys.find((k) => k.id === ids[0])!;
    expect(key.algorithm).toBe("EdDSA");
    expect(key.metadata).toMatchObject({
      keyType: "xhd",
      account: 2,
      index: 5,
    });
    const txn = pay(edAddr, 9);
    const sig = await keystore.sign(ids[0]!, txn.bytesToSign());
    expect(await keystore.verify(ids[0]!, txn.bytesToSign(), sig)).toBe(true);
  });

  it("leave the keystore's own keys alone", async () => {
    const { keystore, present } = await setup();
    const id = await keystore.generate({
      type: "ed25519",
      algorithm: "EdDSA",
      extractable: false,
      keyUsages: ["sign", "verify"],
    });
    const data = new TextEncoder().encode("not for the device");
    const sig = await keystore.sign(id, data);
    expect(await keystore.verify(id, data, sig)).toBe(true);
    expect(present).not.toHaveBeenCalled();
  });
});
