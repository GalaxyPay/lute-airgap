// Writes the QR codes of the documentation site's animated demo:
// DIR/qr.json holds the frames of DIR/request.json (Lute's request, as Lute
// shows it) and of DIR/signed.json (the signed file, as the phone shows
// it). docs/demo/build.sh runs it with DIR set; run by hand with:
// pnpm demo-qr DIR
//
// Each frame is stored twice: as the text the code carries, and as its
// modules, drawn as drawQr draws them (ECC level L, a border of 2), so the
// docs site can draw the codes without a QR library. The stream ids are
// fixed, so the same files give the same frames and a rebuild changes
// nothing it need not. Each loop is checked by decoding it back.
import encodeQR from "qr";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { QrDecoder, QrEncoder, compress } from "../src/qr.ts";

/** The code's modules, row by row, packed 8 to a byte, in base64. */
function modules(text: string) {
  const m = encodeQR(text, "raw", { ecc: "low", border: 2 });
  const n = m.length;
  const bits = new Uint8Array(Math.ceil((n * n) / 8));
  m.forEach((row, y) =>
    row.forEach((on, x) => {
      const i = y * n + x;
      if (on) bits[i >> 3]! |= 0x80 >> (i & 7);
    })
  );
  return { size: n, bits: Buffer.from(bits).toString("base64") };
}

const dir = process.argv[2] ?? "";
if (!dir) throw new Error("usage: demo-qr DIR");

async function loop(file: string, stream: number) {
  const payload = new Uint8Array(readFileSync(join(dir, file)));
  const enc = new QrEncoder(await compress(payload), undefined, stream);
  // Twice round the blocks, and at least a few seconds' worth.
  const frames = Array.from({ length: Math.max(enc.blocks * 2, 36) }, () =>
    enc.next()
  );
  const dec = new QrDecoder();
  for (const f of frames) dec.add(f);
  const out = await dec.payload();
  if (Buffer.compare(Buffer.from(out), Buffer.from(payload)) !== 0)
    throw new Error(`${file}: the frames do not decode to the file`);
  return { blocks: enc.blocks, frames, codes: frames.map(modules) };
}

writeFileSync(
  join(dir, "qr.json"),
  JSON.stringify(
    {
      request: await loop("request.json", 0x4c555445),
      response: await loop("signed.json", 0x4c555446),
    },
    null,
    1
  ) + "\n"
);
