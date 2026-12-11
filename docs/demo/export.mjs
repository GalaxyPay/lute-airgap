// Turns the docs site's animated demo into videos: serves the built site
// from SITE_DIR, opens each page with the demo in export mode, steps it a
// frame at a time with window.__airgapDemo.seek, and pipes the frames into
// ffmpeg.
//
// usage: node export.mjs SITE_DIR OUT_DIR [--stills MS,MS,...]
//
// Writes OUT_DIR/airgap-phone.mp4 and OUT_DIR/airgap-stick.mp4 (1920x1080,
// 30 frames a second, H.264). With --stills, writes only PNGs of the
// moments given instead, for checking the animation. Run
// docs/demo/export.sh rather than this directly.
import { chromium } from "playwright";
import { spawn } from "node:child_process";
import { createReadStream, existsSync, mkdirSync, statSync } from "node:fs";
import { createServer } from "node:http";
import { extname, join, normalize } from "node:path";

const [site, out, flag, list] = process.argv.slice(2);
const stills = flag === "--stills" ? list.split(",").map(Number) : null;
const FPS = 30;
mkdirSync(out, { recursive: true });

const TYPES = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
};
const server = createServer((req, res) => {
  let path = normalize(
    decodeURIComponent(new URL(req.url, "http://x").pathname)
  ).replace(/^(\.\.[/\\])+/, "");
  let file = join(site, path);
  if (existsSync(file) && statSync(file).isDirectory())
    file = join(file, "index.html");
  else if (!existsSync(file) && existsSync(`${file}.html`))
    file = `${file}.html`;
  if (!existsSync(file)) return res.writeHead(404).end();
  res.writeHead(200, {
    "content-type": TYPES[extname(file)] ?? "application/octet-stream",
  });
  createReadStream(file).pipe(res);
});
await new Promise((r) => server.listen(4173, "127.0.0.1", r));

const browser = await chromium.launch();
const page = await browser.newPage({
  viewport: { width: 1920, height: 1200 },
  deviceScaleFactor: 1,
});
page.on("pageerror", (e) => console.error("page error:", e.message));

for (const [flow, path] of [
  ["phone", "/use-the-phone"],
  ["stick", "/user-guide"],
]) {
  await page.goto(`http://127.0.0.1:4173${path}?demo-export`, {
    waitUntil: "networkidle",
  });
  await page.waitForFunction(() => window.__airgapDemoReady === true, null, {
    timeout: 60_000,
  });
  const stage = page.locator(".airgap-demo .stage-box").first();
  await stage.scrollIntoViewIfNeeded();
  const duration = await page.evaluate(() => window.__airgapDemo.duration);
  const seek = (ms) => page.evaluate((ms) => window.__airgapDemo.seek(ms), ms);

  if (stills) {
    for (const ms of stills) {
      await seek(ms);
      await stage.screenshot({ path: join(out, `${flow}-${ms}.png`) });
    }
    continue;
  }

  const file = join(out, `airgap-${flow}.mp4`);
  const ffmpeg = spawn(
    "ffmpeg",
    [
      "-y",
      "-loglevel",
      "error",
      "-f",
      "image2pipe",
      "-framerate",
      String(FPS),
      "-i",
      "-",
      "-c:v",
      "libx264",
      "-preset",
      "slow",
      "-crf",
      "20",
      "-pix_fmt",
      "yuv420p",
      "-movflags",
      "+faststart",
      file,
    ],
    { stdio: ["pipe", "inherit", "inherit"] }
  );
  const frames = Math.ceil((duration / 1000) * FPS) + FPS; // and a second's hold
  for (let i = 0; i < frames; i++) {
    await seek((i * 1000) / FPS);
    const png = await stage.screenshot({ type: "png" });
    if (!ffmpeg.stdin.write(png))
      await new Promise((r) => ffmpeg.stdin.once("drain", r));
  }
  ffmpeg.stdin.end();
  await new Promise((r, j) =>
    ffmpeg.on("close", (c) => (c ? j(new Error(`ffmpeg exited ${c}`)) : r()))
  );
  console.log(`wrote ${file} (${frames} frames)`);
}

await browser.close();
server.close();
