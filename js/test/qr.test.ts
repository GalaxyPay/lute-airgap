// Animated QR transfer, held to the Go signer's own frames by
// signer/internal/qrstream/testdata/vectors.json, written by the signer's
// tests (signer/internal/qrstream, run with -update).
import { readFileSync } from "node:fs";
import { deflateSync, Inflate } from "fflate";
import { deflateRawSync, inflateRawSync } from "node:zlib";
import { describe, expect, it } from "vitest";
import {
  base45Decode,
  type Codec,
  base45Encode,
  crc32,
  mix,
  PREFIX,
  QrDecoder,
  QrEncoder,
} from "../src/qr.ts";

interface Vector {
  name: string;
  stream: number;
  block: number;
  payload: string;
  message: string;
  mixes: number[][];
  frames: string[];
}

const vectors: Vector[] = JSON.parse(
  readFileSync(
    new URL(
      "../../signer/internal/qrstream/testdata/vectors.json",
      import.meta.url
    ),
    "utf8"
  )
);
const b64 = (s: string) => new Uint8Array(Buffer.from(s, "base64"));
const text = new TextEncoder();
const MB = 1 << 20;

function random(n: number, seed: number): Uint8Array {
  // Incompressible and repeatable.
  const out = new Uint8Array(n);
  let x = seed >>> 0 || 1;
  for (let i = 0; i < n; i++) {
    x ^= x << 13;
    x ^= x >>> 17;
    x ^= x << 5;
    out[i] = x & 0xff;
  }
  return out;
}

async function receive(
  enc: QrEncoder,
  keep: (i: number) => boolean,
  limit: number
) {
  const dec = new QrDecoder(MB);
  for (let i = 0; i < limit; i++) {
    const frame = enc.next();
    if (!keep(i)) continue;
    dec.add(frame);
    if (dec.progress.complete)
      return { payload: await dec.payload(), sent: i + 1 };
  }
  throw new Error(`not complete after ${limit} frames`);
}

describe("base45", () => {
  it("matches RFC 9285", () => {
    for (const [raw, enc] of [
      ["AB", "BB8"],
      ["Hello!!", "%69 VD92EX0"],
      ["base-45", "UJCLQE7W581"],
      ["ietf!", "QED8WEX0"],
      ["", ""],
    ] as const) {
      expect(base45Encode(text.encode(raw))).toBe(enc);
      expect(new TextDecoder().decode(base45Decode(enc))).toBe(raw);
    }
    for (const bad of ["GGW", "A", "ABCD", "ab", "GG"])
      expect(base45Decode(bad)).toBeUndefined();
  });

  it("round-trips every length", () => {
    for (let n = 0; n < 64; n++) {
      const raw = random(n, n + 1);
      expect(base45Decode(base45Encode(raw))).toEqual(raw);
    }
  });
});

describe("crc32", () => {
  it("is the IEEE CRC", () => {
    expect(crc32(text.encode("123456789"))).toBe(0xcbf43926);
  });
});

describe("the Go signer's vectors", () => {
  for (const v of vectors) {
    it(`${v.name}: picks the same blocks`, () => {
      const k = v.frames.length - 12;
      v.mixes.forEach((want, seq) =>
        expect(mix(v.stream, seq, k)).toEqual(want)
      );
    });

    it(`${v.name}: makes the same frames`, () => {
      const enc = new QrEncoder(b64(v.message), v.block, v.stream);
      for (const want of v.frames) expect(enc.next()).toBe(want);
    });

    it(`${v.name}: decodes its frames, mixed ones first`, async () => {
      const dec = new QrDecoder(MB);
      const k = v.frames.length - 12;
      for (const f of [...v.frames.slice(k), ...v.frames.slice(0, k)]) {
        dec.add(f);
        if (dec.progress.complete) break;
      }
      expect(await dec.payload()).toEqual(b64(v.payload));
    });
  }
});

describe("transfer", () => {
  it("needs only the in-order frames on a clean channel", async () => {
    const enc = await QrEncoder.create(random(5000, 7));
    const { sent } = await receive(enc, () => true, 1000);
    expect(sent).toBe(enc.blocks);
  });

  it("fills gaps with a frame or two beyond the block count", async () => {
    let extra = 0;
    const runs = 20;
    for (let r = 0; r < runs; r++) {
      const payload = random(20000, r + 100);
      const enc = await QrEncoder.create(payload);
      let received = 0;
      const lose = random(enc.blocks, r + 500);
      const got = await receive(
        enc,
        (i) => {
          // Lose about a third of the in-order frames, then nothing.
          const keep = i >= enc.blocks || lose[i]! > 85;
          if (keep) received++;
          return keep;
        },
        10 * enc.blocks
      );
      expect(got.payload).toEqual(payload);
      extra += received - enc.blocks;
    }
    expect(extra / runs).toBeLessThan(4);
  });

  it("decodes codes shuffled and read many times over", async () => {
    const payload = random(4000, 3);
    const enc = await QrEncoder.create(payload);
    const frames = Array.from({ length: 3 * enc.blocks }, () =>
      enc.next()
    ).reverse();
    const dec = new QrDecoder(MB);
    for (const f of frames) {
      dec.add(f);
      dec.add(f);
      if (dec.progress.complete) break;
    }
    expect(await dec.payload()).toEqual(payload);
  });

  it("starts over when the sender does", async () => {
    const first = await QrEncoder.create(random(3000, 9));
    const second = random(3000, 10);
    const enc = await QrEncoder.create(second);
    const dec = new QrDecoder(MB);
    for (let i = 0; i < 5; i++) dec.add(first.next());
    expect(dec.progress.known).toBe(5);
    while (!dec.progress.complete) dec.add(enc.next());
    expect(await dec.payload()).toEqual(second);
  });

  it("tells codes not its own and damaged ones apart", async () => {
    const enc = await QrEncoder.create(text.encode("lute ".repeat(200)));
    const good = enc.next();
    const dec = new QrDecoder(MB);
    expect(dec.add("https://example.com")).toBe("notOurs");
    const i = PREFIX.length + 10;
    const damaged =
      good.slice(0, i) + (good[i] === "0" ? "1" : "0") + good.slice(i + 1);
    expect(dec.add(damaged)).toBe("damaged");
    expect(dec.add(good.slice(0, -3))).toBe("damaged");
    expect(dec.add(good.toLowerCase() + "\n")).toBe("used");
    expect(dec.add(good)).toBe("repeat");
  });

  it("refuses a payload that inflates past the limit", async () => {
    const enc = await QrEncoder.create(new Uint8Array(100000));
    const dec = new QrDecoder(99999);
    while (!dec.progress.complete) dec.add(enc.next());
    await expect(dec.payload()).rejects.toMatchObject({ code: "unreadable" });
    expect(dec.progress.complete).toBe(false);
  });

  it("refuses bytes after the end of the compressed stream", async () => {
    // As the Go signer does (TestBytesAfterTheStream): the two must agree
    // on which streams hold a payload.
    const message = new Uint8Array([
      ...deflateRawSync(text.encode("lute ".repeat(200))),
      1,
      2,
      3,
      4,
      5,
    ]);
    const enc = new QrEncoder(message);
    const dec = new QrDecoder(MB);
    while (!dec.progress.complete) dec.add(enc.next());
    await expect(dec.payload()).rejects.toMatchObject({ code: "unreadable" });
  });

  it("refuses a message too large for the loop", () => {
    expect(() => new QrEncoder(new Uint8Array(4097), 1)).toThrow(
      expect.objectContaining({ code: "too-big-for-qr" })
    );
  });

  it("refuses block sizes out of range", () => {
    expect(() => new QrEncoder(new Uint8Array(10), 2049)).toThrow();
    expect(() => new QrEncoder(new Uint8Array(4097), 1)).toThrow();
  });
});

describe("a codec of the wallet's own", () => {
  // As a React Native wallet would pass in, built on another DEFLATE.
  const zlibCodec: Codec = {
    deflate: async (p) => new Uint8Array(deflateRawSync(p)),
    inflate: async (m, max) => {
      try {
        return new Uint8Array(inflateRawSync(m, { maxOutputLength: max }));
      } catch {
        return undefined;
      }
    },
  };

  it("interoperates with the default in both directions", async () => {
    const payload = text.encode("lute airgap ".repeat(500));
    const mine = await QrEncoder.create(payload, { codec: zlibCodec });
    const dec = new QrDecoder();
    while (!dec.progress.complete) dec.add(mine.next());
    expect(await dec.payload()).toEqual(payload);

    const theirs = await QrEncoder.create(payload);
    const dec2 = new QrDecoder(MB, zlibCodec);
    while (!dec2.progress.complete) dec2.add(theirs.next());
    expect(await dec2.payload()).toEqual(payload);
  });
});

describe("the README's fflate codec", () => {
  // Kept identical to the React Native example in README.md.
  const codec: Codec = {
    deflate: async (p) => deflateSync(p),
    inflate: async (m, max) => {
      const chunks: Uint8Array[] = [];
      let size = 0;
      const inflater = new Inflate((chunk) => {
        size += chunk.length;
        if (size <= max) chunks.push(chunk);
      });
      try {
        // In small pieces, so a bomb is caught early.
        for (let i = 0; i < m.length && size <= max; i += 1024)
          inflater.push(m.subarray(i, i + 1024), i + 1024 >= m.length);
      } catch {
        return undefined;
      }
      if (size > max) return undefined;
      const out = new Uint8Array(size);
      let o = 0;
      for (const c of chunks) (out.set(c, o), (o += c.length));
      return out;
    },
  };

  it("round-trips with the default codec", async () => {
    const payload = random(30000, 42);
    const enc = await QrEncoder.create(payload, { codec });
    const dec = new QrDecoder(MB);
    while (!dec.progress.complete) dec.add(enc.next());
    expect(await dec.payload()).toEqual(payload);
    const enc2 = await QrEncoder.create(payload);
    const dec2 = new QrDecoder(MB, codec);
    while (!dec2.progress.complete) dec2.add(enc2.next());
    expect(await dec2.payload()).toEqual(payload);
  });

  it("stops a bomb at the limit", async () => {
    const bomb = deflateSync(new Uint8Array(64 * MB));
    expect(await codec.inflate(bomb, MB)).toBeUndefined();
    expect(await codec.inflate(new Uint8Array([1, 2, 3]), MB)).toBeUndefined();
  });
});
