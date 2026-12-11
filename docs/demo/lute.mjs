// Photographs Lute's side of the demo: Lute's own source, running on its
// Vite dev server at LUTE_URL, in headless Chromium. Lute holds the two
// interop test accounts on TestNet and asks for the demo request to be
// signed, by phone and by stick; each screen is saved as a PNG.
//
// usage: node lute.mjs WORK_DIR OUT_DIR
//
// WORK_DIR holds request.json and signed.json (TestDocsDemo in
// signer/mobile writes them). Writes OUT_DIR/<name>.png and
// OUT_DIR/lute.json, which lists the screens and where the QR code and the
// camera view sit on them. Run docs/demo/build.sh rather than this
// directly: it runs this in the Playwright container beside Lute.
//
// Nothing reaches a network: every request that is not to the dev server
// is answered here, with what a TestNet node would say about these
// accounts.
import { chromium } from "playwright";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const [work, out] = process.argv.slice(2);
const LUTE = process.env.LUTE_URL ?? "http://127.0.0.1:3031";
const request = JSON.parse(readFileSync(join(work, "request.json"), "utf8"));
const signed = readFileSync(join(work, "signed.json"), "utf8");
mkdirSync(out, { recursive: true });

const ACCOUNTS = [
  {
    addr: "ZEJ4BLG3XWAUUZQGCEDJLYIC6D2NCWHRSX5DJMDPE54PXXR7G3PCQTARXU",
    airgap: "falcon25",
    name: "Savings",
  },
  {
    addr: "PG2VMLUP4ZKPSQDYWEJORKMLU6IB7BJ242K35V7A4OIQXLIESZSCUKNU44",
    airgap: "algo25",
    name: "Spending",
  },
];
const USDC = 10458941;

// ----- a TestNet node, as far as Lute asks ------------------------------------

function account(addr) {
  const algo = addr === ACCOUNTS[0].addr ? 1_204_500_000 : 86_250_000;
  return {
    address: addr,
    amount: algo,
    "amount-without-pending-rewards": algo,
    "min-balance": 200_000,
    "pending-rewards": 0,
    rewards: 0,
    round: 1100,
    status: "Offline",
    "total-apps-opted-in": 0,
    "total-assets-opted-in": 1,
    "total-created-apps": 0,
    "total-created-assets": 0,
    assets: [{ "asset-id": USDC, amount: 250_000_000, "is-frozen": false }],
  };
}

const asset = {
  index: USDC,
  params: {
    creator: "UJBZPEMXLD6KZOLUBUDSZ3DXECXYDADZZLBH6O7CMYXHE2PLTCW44VK5T4",
    decimals: 6,
    "default-frozen": false,
    name: "USDC",
    "unit-name": "USDC",
    total: 9_000_000_000_000_000,
    url: "https://www.centre.io/usdc",
  },
};

const unanswered = new Set();
function answer(url) {
  const path = url.pathname;
  let m;
  if (path.endsWith("/v2/status"))
    return {
      "last-round": 1100,
      "time-since-last-round": 1000000000,
      "catchup-time": 0,
      "last-version": "",
      "next-version": "",
      "next-version-round": 1101,
      "next-version-supported": true,
      "stopped-at-unsupported-round": false,
    };
  if (path.endsWith("/v2/transactions/params"))
    return {
      "consensus-version": "",
      fee: 0,
      "genesis-hash": "SGO1GKSzyE7IEPItTxCByw9x8FmnrCDexi9/cOUJOiI=",
      "genesis-id": "testnet-v1.0",
      "last-round": 1100,
      "min-fee": 1000,
    };
  if ((m = path.match(/\/v2\/accounts\/([A-Z2-7]{58})$/))) {
    const a = account(m[1]);
    return url.host.includes("idx") ? { account: a, "current-round": 1100 } : a;
  }
  if ((m = path.match(/\/v2\/accounts\/([A-Z2-7]{58})\/assets$/)))
    return {
      assets: account(m[1]).assets.map((x) => ({
        ...x,
        "opted-in-at-round": 1,
      })),
      "current-round": 1100,
    };
  if (path.match(/\/v2\/assets\/10458941$/))
    return url.host.includes("idx") ? { asset, "current-round": 1100 } : asset;
  // No account is rekeyed to these; no names, no asset list.
  if (path.endsWith("/v2/accounts"))
    return { accounts: [], "current-round": 1100 };
  if (url.host === "asa-list.tinyman.org") return {};
  unanswered.add(`${url.host}${path}`);
  return null;
}

// ----- the browser -------------------------------------------------------------

const browser = await chromium.launch({
  args: [
    "--use-fake-ui-for-media-stream",
    "--use-fake-device-for-media-stream",
  ],
});
const context = await browser.newContext({
  viewport: { width: 1280, height: 800 },
  deviceScaleFactor: 1.5,
  colorScheme: "dark",
  permissions: ["camera"],
});
// The transfer stick is a folder in the page's own private storage: Save
// request writes there, and the signed file is put there for Load signed
// file to find, as the stick's signer would.
await context.addInitScript(() => {
  window.showDirectoryPicker = async () => {
    const root = await navigator.storage.getDirectory();
    const stick = await root.getDirectoryHandle("TRANSFER", { create: true });
    await stick.getDirectoryHandle("lute-airgap", { create: true });
    return stick;
  };
});
await context.route(/^https?:\/\//, (route) => {
  const url = new URL(route.request().url());
  if (url.origin === new URL(LUTE).origin) return route.continue();
  const body = answer(url);
  if (body === null)
    return route.fulfill({
      status: 404,
      contentType: "application/json",
      body: '{"message":"not found"}',
    });
  return route.fulfill({
    status: 200,
    contentType: "application/json",
    body: JSON.stringify(body),
  });
});

const page = await context.newPage();
page.on("pageerror", (e) => console.error("page error:", e.message));

// Vite may optimize dependencies on the first visit and reload; wait it out.
async function load() {
  await page.goto(LUTE, { waitUntil: "networkidle" });
  await page.waitForFunction(
    () => document.querySelector("#app")?.__vue_app__,
    null,
    { timeout: 60_000 }
  );
  await page.waitForTimeout(1500);
}

await load();
await page.evaluate(async (accounts) => {
  const db = await import("/src/dbLute.ts");
  await db.set("app", "accounts", accounts);
  await db.set("app", "networkName", "TestNet");
}, ACCOUNTS);
await load();

const shots = [];
const bounds = {};
async function shot(name) {
  await page.waitForTimeout(700);
  await page.screenshot({ path: join(out, `${name}.png`) });
  shots.push(name);
}
async function bound(name, selector) {
  const b = await page.locator(selector).first().boundingBox();
  const s = 1.5;
  bounds[name] = { x: b.x * s, y: b.y * s, w: b.width * s, h: b.height * s };
}

await shot("home");

// Opens the signing dialog on the demo request, as Lute does when a dapp
// asks: Lute's own review of the group first.
async function ask() {
  await page.evaluate(async (req) => {
    // Lute's own copies of its modules, as its components import them.
    const urlOf = async (src, name) => {
      const code = await (await fetch(src)).text();
      const m = code.match(
        new RegExp(
          `from "(/node_modules/\\.vite/deps/${name}\\.js\\?v=[0-9a-f]+)"`
        )
      );
      if (!m) throw new Error(`no ${name} in ${src}`);
      return m[1];
    };
    const algosdk = await import(
      await urlOf("/src/classes/LuteTxns.ts", "algosdk")
    );
    const { default: LuteTxns } = await import("/src/classes/LuteTxns.ts");
    const { useAppStore } = await import("/src/stores/app.ts");
    const store = useAppStore();
    window.__demoGroup = req.txns.map((t) =>
      algosdk.decodeUnsignedTransaction(algosdk.base64ToBytes(t.txn))
    );
    // ARC-1's form: context-only transactions have no signers, and one
    // whose sender was rekeyed names the key that signs it.
    const txns = req.txns.map((t, i) => {
      const sender = window.__demoGroup[i].sender.toString();
      if (!t.signer) return { txn: t.txn, signers: [] };
      return t.signer === sender
        ? { txn: t.txn }
        : { txn: t.txn, authAddr: t.signer };
    });
    window.__demoReq = req;
    store.luteTxns = new LuteTxns(txns);
  }, request);
  await page.waitForTimeout(2000);
}

// Sends the request out, as pressing Sign does for an airgap account, but
// with the demo request's id, so its file names match the stick's.
async function sign() {
  await page.evaluate(async () => {
    const urlOf = async (src, name) => {
      const code = await (await fetch(src)).text();
      const m = code.match(
        new RegExp(
          `from "(/node_modules/\\.vite/deps/${name}\\.js\\?v=[0-9a-f]+)"`
        )
      );
      if (!m) throw new Error(`no ${name} in ${src}`);
      return m[1];
    };
    const session = await import(
      await urlOf("/src/services/Airgap.ts", "@galaxypay_lute-airgap_session")
    );
    const { markRaw } = await import(
      await urlOf("/src/services/Airgap.ts", "vue")
    );
    const { useAppStore } = await import("/src/stores/app.ts");
    const store = useAppStore();
    const req = window.__demoReq;
    const signers = new Map();
    req.txns.forEach((t, i) => t.signer && signers.set(i, t.signer));
    store.airgap = markRaw(
      session.createSigningRequest(window.__demoGroup, signers, {
        id: req.id,
        origin: "Lute",
        assets: req.assets,
      })
    );
  });
  await page.waitForTimeout(1500);
}

const button = (text) => page.getByRole("button", { name: text, exact: true });

// ----- by phone ------------------------------------------------------------------

await ask();
await shot("review");
await sign();
await button("Phone").click();
await shot("phone-1");
await bound("phone-qr", ".airgap canvas");
await button("Next").click();
await shot("phone-2");
await button("Next").click();
await page.waitForTimeout(1500);
await shot("phone-3");
await bound("phone-camera", ".airgap video");
await page.evaluate(async (text) => {
  const { useAppStore } = await import("/src/stores/app.ts");
  useAppStore().airgap.submit(text);
}, signed);
await page.waitForTimeout(500);
await page.evaluate(async () => {
  const { useAppStore } = await import("/src/stores/app.ts");
  const store = useAppStore();
  store.airgap = undefined;
  store.luteTxns = undefined;
});

// ----- by stick ------------------------------------------------------------------

await load();
await ask();
await sign();
await button("USB stick").click();
await shot("stick-1");
await button("Save request").click();
await shot("stick-1-saved");
await button("Next").click();
await shot("stick-2");
await button("Next").click();
await shot("stick-3");
// The stick's signer renames the request and adds the signatures.
await page.evaluate(async (text) => {
  const root = await navigator.storage.getDirectory();
  const dir = await (
    await root.getDirectoryHandle("TRANSFER")
  ).getDirectoryHandle("lute-airgap");
  await dir.removeEntry(`lute-${window.__demoReq.id}.json`);
  const file = await dir.getFileHandle(
    `lute-${window.__demoReq.id}.signed.json`,
    { create: true }
  );
  const w = await file.createWritable();
  await w.write(text);
  await w.close();
}, signed);
await button("Load signed file").click();
await page.waitForTimeout(1500);
const settled = await page.evaluate(async () => {
  const { useAppStore } = await import("/src/stores/app.ts");
  return useAppStore().airgap?.settled ?? "gone";
});
console.error("stick request settled:", settled);

await browser.close();
writeFileSync(
  join(out, "lute.json"),
  JSON.stringify({ shots, bounds, width: 1920, height: 1200 }, null, 1) + "\n"
);
if (unanswered.size) console.error("answered 404:", [...unanswered].join(" "));
