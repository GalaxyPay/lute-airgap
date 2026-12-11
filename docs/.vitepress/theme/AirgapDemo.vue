<!--
  An animated walk through signing with Lute Airgap, by phone or by stick.

  It is a simulation for teaching, built from the real screens: Lute's, the
  phone app's and the stick's, each drawn by docs/demo/build.sh for one
  TestNet request signed by test keys, into public/demo. The QR codes are
  that request's and that signed file's real codes. Nothing here runs the
  software; it plays pictures of it on a timeline.

  <AirgapDemo flow="phone" /> or <AirgapDemo flow="stick" />. With
  ?demo-export in the page's address, it shows only the stage and waits:
  docs/demo/export.sh steps it with window.__airgapDemo.seek(ms) and
  photographs each frame into a video.
-->
<template>
  <figure
    ref="root"
    class="airgap-demo"
    :class="{ exporting }"
    :aria-label="title"
  >
    <!-- On the page the caption is text below, so the stage is cut short. -->
    <div
      class="stage-box"
      :style="{ height: `${(exporting ? 1080 : 935) * scale}px` }"
    >
      <div
        class="stage"
        :style="{ transform: `scale(${scale})` }"
        aria-hidden="true"
      >
        <!-- The computer with Lute. -->
        <div class="device laptop" :style="box(L.laptop)">
          <div class="bezel">
            <div class="screen" :style="size(L.laptop.screen)">
              <img v-if="lute" :src="asset(`lute/${state.lute}.png`)" alt="" />
              <canvas
                v-show="state.luteQr"
                ref="luteQr"
                class="overlay"
                :style="
                  overlay(luteBound(state.luteQr), L.laptop.screen.w / 1920)
                "
              />
              <canvas
                v-show="state.luteCamera"
                ref="luteCamera"
                class="overlay"
                :style="
                  overlay(luteBound(state.luteCamera), L.laptop.screen.w / 1920)
                "
              />
            </div>
          </div>
          <div class="deck" />
          <div class="label">Your computer, online, with Lute</div>
        </div>

        <!-- The offline phone. -->
        <div v-if="flow === 'phone'" class="device phone" :style="box(L.phone)">
          <div class="screen" :style="size(L.phone.screen)">
            <div class="status-bar">
              <span>9:41</span>
              <span class="plane" title="Airplane mode">✈</span>
            </div>
            <img
              v-if="phone"
              :src="asset(`phone/${state.phone}.png`)"
              alt=""
              class="phone-shot"
            />
            <canvas
              v-show="state.phoneQr"
              ref="phoneQr"
              class="overlay"
              :style="
                overlay(
                  phoneBound(state.phoneQr),
                  L.phone.screen.w / 1080,
                  STATUS_BAR
                )
              "
            />
            <canvas
              v-show="state.phoneCamera"
              ref="phoneCamera"
              class="overlay"
              :style="
                overlay(
                  phoneBound(state.phoneCamera),
                  L.phone.screen.w / 1080,
                  STATUS_BAR
                )
              "
            />
          </div>
          <div class="label">Phone, offline, in airplane mode</div>
        </div>

        <!-- The offline computer, started from the Lute Airgap stick. -->
        <div v-else class="device monitor" :style="box(L.monitor)">
          <div class="bezel">
            <div class="screen" :style="size(L.monitor.screen)">
              <img
                v-if="stick && state.stick !== null"
                :src="asset(`stick/${stick.frames[state.stick].file}`)"
                alt=""
              />
            </div>
          </div>
          <div class="neck" />
          <div class="foot">
            <svg class="boot" viewBox="0 0 120 44" width="120" height="44">
              <rect
                x="0"
                y="4"
                width="84"
                height="36"
                rx="8"
                fill="#7e4a94"
                stroke="#dea5f0"
                stroke-width="2"
              />
              <rect
                x="84"
                y="11"
                width="32"
                height="22"
                rx="2"
                fill="#c9c7cc"
              />
              <text
                x="42"
                y="27"
                text-anchor="middle"
                font-size="12"
                fill="#fff"
                font-family="sans-serif"
              >
                Lute Airgap
              </text>
            </svg>
          </div>
          <div class="label">
            Offline computer, started from the Lute Airgap stick
          </div>
        </div>

        <!-- The transfer stick, carried between the two computers. -->
        <svg
          v-if="flow === 'stick'"
          class="transfer"
          :style="{ left: `${state.stickX}px`, top: `${state.stickY}px` }"
          viewBox="0 0 120 44"
          width="120"
          height="44"
        >
          <rect
            x="34"
            y="4"
            width="84"
            height="36"
            rx="8"
            fill="#3c3a40"
            stroke="#8e8b90"
            stroke-width="2"
          />
          <rect x="4" y="11" width="32" height="22" rx="2" fill="#c9c7cc" />
          <rect x="10" y="17" width="7" height="4" fill="#3c3a40" />
          <rect x="22" y="17" width="7" height="4" fill="#3c3a40" />
          <text
            x="76"
            y="27"
            text-anchor="middle"
            font-size="13"
            fill="#edecee"
            font-family="sans-serif"
          >
            transfer
          </text>
        </svg>

        <!-- What links the two: light, or a stick in a hand; never a wire. -->
        <div v-if="state.beam" class="beam" :style="beam" />
        <div class="gap" :style="{ left: `${L.gap}px` }">
          <span>No network between them</span>
        </div>

        <div v-if="exporting" class="caption">
          <div class="step">{{ sceneIndex + 1 }} / {{ scenes.length }}</div>
          <p>{{ scenes[sceneIndex]?.caption }}</p>
        </div>
      </div>
    </div>

    <figcaption v-if="!exporting" class="controls">
      <p class="now" aria-live="polite">
        <span class="step">{{ sceneIndex + 1 }} / {{ scenes.length }}</span>
        {{ scenes[sceneIndex]?.caption }}
      </p>
      <button type="button" class="play" @click="toggle()">
        {{ playing ? "Pause" : ended ? "Play again" : "Play" }}
      </button>
      <button
        type="button"
        :disabled="sceneIndex === 0"
        @click="go(sceneIndex - 1)"
      >
        Back
      </button>
      <button
        type="button"
        :disabled="sceneIndex === scenes.length - 1"
        @click="go(sceneIndex + 1)"
      >
        Next
      </button>
      <ol class="dots">
        <li v-for="(s, i) in scenes" :key="i">
          <button
            type="button"
            :class="{ on: i === sceneIndex }"
            :aria-label="`Step ${i + 1}: ${s.caption}`"
            :aria-current="i === sceneIndex ? 'step' : undefined"
            @click="go(i)"
          />
        </li>
      </ol>
      <p class="note">
        A simulation made from the real screens, for one TestNet request signed
        with test keys.
      </p>
    </figcaption>
  </figure>
</template>

<script setup lang="ts">
import { withBase } from "vitepress";
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
} from "vue";

const props = defineProps<{ flow: "phone" | "stick" }>();
const flow = props.flow;
const title =
  flow === "phone"
    ? "Animation: signing a request with the phone app"
    : "Animation: signing a request with the stick";

// ----- the pictures build.sh drew -----------------------------------------------

interface Bound {
  x: number;
  y: number;
  w: number;
  h: number;
}
interface Code {
  size: number;
  bits: string;
}
const lute = ref<{ bounds: Record<string, Bound> }>();
const phone = ref<{ bounds: Record<string, Bound> }>();
const stick = ref<{
  width: number;
  height: number;
  frames: { file: string; keys: string[] }[];
}>();
const codes = ref<{ request: Code[]; response: Code[] }>();

const asset = (path: string) => withBase(`/demo/${path}`);
const getJSON = async (path: string) => (await fetch(asset(path))).json();

// ----- layout, on a 1920 by 1080 stage ----------------------------------------

const STATUS_BAR = 28;
const STICK_W = 1056;
const STICK_H = 656;
const L =
  flow === "phone"
    ? {
        laptop: { x: 70, y: 60, screen: { w: 1152, h: 720 } },
        phone: {
          x: 1430,
          y: 20,
          screen: { w: 380, h: 380 * (2280 / 1080) + STATUS_BAR },
        },
        monitor: { x: 0, y: 0, screen: { w: 0, h: 0 } },
        gap: 1330,
      }
    : {
        laptop: { x: 100, y: 170, screen: { w: 760, h: 475 } },
        phone: { x: 0, y: 0, screen: { w: 0, h: 0 } },
        monitor: {
          x: 1000,
          y: 90,
          screen: { w: 840, h: 840 * (STICK_H / STICK_W) },
        },
        gap: 945,
      };

const box = (d: { x: number; y: number }) => ({
  left: `${d.x}px`,
  top: `${d.y}px`,
});
const size = (s: { w: number; h: number }) => ({
  width: `${s.w}px`,
  height: `${s.h}px`,
});
function overlay(b: Bound | undefined, k: number, top = 0) {
  if (!b) return {};
  return {
    left: `${b.x * k}px`,
    top: `${b.y * k + top}px`,
    width: `${b.w * k}px`,
    height: `${b.h * k}px`,
  };
}
const luteBound = (name: string | null) =>
  name ? lute.value?.bounds[name] : undefined;
const phoneBound = (name: string | null) =>
  name ? phone.value?.bounds[name] : undefined;

// Where the transfer stick sits: in the laptop's side, in the right end of
// the offline computer's foot, or in a hand between the two. Each device's
// frame adds its bezel (18 or 16 px a side, and a 2 px border).
const laptopRight = L.laptop.x + L.laptop.screen.w + 40;
const deckY = L.laptop.y + L.laptop.screen.h + 40;
const monitorMid = L.monitor.x + L.monitor.screen.w / 2 + 18;
const footY = L.monitor.y + L.monitor.screen.h + 36 + 60;
const AT_LAPTOP = { x: laptopRight + 56, y: deckY - 9 };
const AT_MONITOR = { x: monitorMid + 210, y: footY - 11 };
const AWAY = { x: L.gap - 60, y: 800 };

// ----- the script -----------------------------------------------------------------

interface View {
  lute: string;
  phone: string;
  stick: number | null;
  luteQr: string | null;
  luteCamera: string | null;
  phoneQr: string | null;
  phoneCamera: string | null;
  beam: "" | "to-phone" | "to-laptop";
  stickX: number;
  stickY: number;
}
interface Scene {
  caption: string;
  ms: number;
  /** The view at u ms into the scene. */
  view: (u: number) => Partial<View>;
}

/** Steps through shots, each held for ms, the last held to the end. */
const steps =
  <T,>(list: [T, number][]) =>
  (u: number) => {
    for (const [shot, ms] of list) {
      if (u < ms) return shot;
      u -= ms;
    }
    return list[list.length - 1]![0];
  };
/**
 * The transfer stick at fraction f of the way from a to b, eased, along a
 * curve that dips below the desks, as a hand carries it.
 */
const lerp = (
  a: { x: number; y: number },
  b: { x: number; y: number },
  f: number
) => {
  const e = f < 0 ? 0 : f > 1 ? 1 : f * f * (3 - 2 * f);
  const dip = a.x === b.x && a.y === b.y ? 0 : 4 * e * (1 - e) * 110;
  return { stickX: a.x + (b.x - a.x) * e, stickY: a.y + (b.y - a.y) * e + dip };
};

const phoneScenes: Scene[] = [
  {
    caption:
      "Lute, on your computer, knows only your public addresses. The keys are on a phone kept offline, in airplane mode, with Lute Airgap.",
    ms: 5000,
    view: () => ({ lute: "home", phone: "unlock-0" }),
  },
  {
    caption:
      "A request to sign three transactions arrives in Lute. Lute cannot sign them: the keys are not on this computer.",
    ms: 5000,
    view: () => ({ lute: "review", phone: "unlock-0" }),
  },
  {
    caption:
      "Lute shows the request as a loop of QR codes. On the phone, unlock Lute Airgap with its passphrase.",
    ms: 5500,
    view: (u) => ({
      lute: "phone-1",
      luteQr: "phone-qr",
      phone: steps<string>([
        ["unlock-0", 1500],
        ["unlock-1", 1200],
        ["unlock-2", 1300],
        ["home", 1],
      ])(u),
    }),
  },
  {
    caption:
      "Tap Sign and point the phone's camera at Lute's screen. The codes are the only thing that crosses over.",
    ms: 5000,
    view: () => ({
      lute: "phone-1",
      luteQr: "phone-qr",
      phone: "scan",
      phoneCamera: "scanner",
      beam: "to-phone",
    }),
  },
  {
    caption:
      "The phone shows what each transaction does, read from the request itself. This is the screen to trust: check every detail here.",
    ms: 11000,
    view: (u) => ({
      lute: "phone-2",
      phone: steps<string>([
        ["review-1", 2400],
        ["review-1-end", 1600],
        ["review-2", 1800],
        ["review-2-end", 1000],
        ["review-3", 1600],
        ["review-3-end", 1000],
        ["review-4", 1],
      ])(u),
    }),
  },
  {
    caption: "Once every transaction has been read, slide to sign.",
    ms: 3500,
    view: (u) => ({
      lute: "phone-2",
      phone: steps<string>([
        ["review-4-end", 1500],
        ["slide-1", 500],
        ["slide-2", 1],
      ])(u),
    }),
  },
  {
    caption:
      "The phone shows the signatures as QR codes, and Lute reads them with the computer's camera.",
    ms: 6000,
    view: () => ({
      lute: "phone-3",
      luteCamera: "phone-camera",
      phone: "signed",
      phoneQr: "qr",
      beam: "to-laptop",
    }),
  },
  {
    caption:
      "Lute sends the signed transactions on. The keys never left the phone, and the phone never went online.",
    ms: 5000,
    view: () => ({ lute: "home", phone: "signed", phoneQr: "qr" }),
  },
];

// Landmarks among the stick's frames, found by the keys read on each:
// the passphrase typed a key at a time and sent with Enter, the menu, each
// review page, and the frames shown while it worked, which read no key.
const marks = computed(() => {
  const f = stick.value?.frames ?? [];
  const enters = f.flatMap((x, i) => (x.keys.includes("Enter") ? [i] : []));
  const unlock = enters[0] ?? 0;
  const menu = enters[1] ?? 0;
  const reviews = enters.slice(2);
  const signing = (reviews[reviews.length - 1] ?? 0) + 1;
  return { unlock, menu, reviews, signing, done: f.length - 1 };
});

const stickScenes: Scene[] = [
  {
    caption:
      "Lute, on your computer, knows only your public addresses. The keys are on a Lute Airgap stick, which starts a spare computer with no network at all.",
    ms: 5000,
    view: () => ({ lute: "home", stick: 0, ...lerp(AWAY, AWAY, 0) }),
  },
  {
    caption:
      "A request to sign three transactions arrives in Lute. Lute cannot sign them: the keys are not on this computer.",
    ms: 5000,
    view: () => ({ lute: "review", stick: 0, ...lerp(AWAY, AT_LAPTOP, 0) }),
  },
  {
    caption:
      "Plug in a second USB stick, the transfer stick, and save the request to it.",
    ms: 5000,
    view: (u) => ({
      lute: u < 2500 ? "stick-1" : "stick-1-saved",
      stick: 0,
      ...lerp(AWAY, AT_LAPTOP, u / 1500),
    }),
  },
  {
    caption:
      "Carry the transfer stick to the offline computer and unlock the signer with its passphrase.",
    ms: 6000,
    view: (u) => {
      // The passphrase typed a key at a time, then checked.
      const m = marks.value;
      const typed = Math.min(Math.floor(Math.max(u - 2300, 0) / 90), m.unlock);
      return {
        lute: "stick-2",
        stick: u < 4600 ? typed : u < 5000 ? m.unlock + 1 : m.menu,
        ...lerp(AT_LAPTOP, AT_MONITOR, u / 2000),
      };
    },
  },
  {
    caption:
      "Choose Sign a request. The offline computer's screen shows what each transaction does. This is the screen to trust: check every detail here.",
    ms: 11000,
    view: (u) => {
      const m = marks.value;
      return {
        lute: "stick-2",
        stick: steps<number>([
          [m.menu, 1500],
          [m.menu + 1, 500],
          ...m.reviews.map((r, i) => [r, i ? 2200 : 2600] as [number, number]),
        ])(u),
        ...lerp(AT_MONITOR, AT_MONITOR, 0),
      };
    },
  },
  {
    caption:
      "Enter signs. The signatures are added to the file on the transfer stick, and the stick is safely ejected.",
    ms: 5000,
    view: (u) => ({
      lute: "stick-2",
      stick: u < 1200 ? marks.value.signing : marks.value.done,
      ...lerp(AT_MONITOR, AT_MONITOR, 0),
    }),
  },
  {
    caption: "Take the transfer stick back to Lute and click Load signed file.",
    ms: 5000,
    view: (u) => ({
      lute: "stick-3",
      stick: marks.value.done,
      ...lerp(AT_MONITOR, AT_LAPTOP, u / 2000),
    }),
  },
  {
    caption:
      "Lute sends the signed transactions on. The keys never left the offline computer, and it never went online.",
    ms: 5000,
    view: (u) => ({
      lute: "home",
      stick: marks.value.done,
      ...lerp(AT_LAPTOP, AWAY, u / 1500),
    }),
  },
];

const scenes = flow === "phone" ? phoneScenes : stickScenes;
const starts = scenes.reduce<number[]>(
  (a, s, i) => [...a, i ? a[i - 1]! + scenes[i - 1]!.ms : 0],
  []
);
const total = starts[starts.length - 1]! + scenes[scenes.length - 1]!.ms;

// ----- the clock ----------------------------------------------------------------

const t = ref(0);
const playing = ref(false);
const ended = computed(() => t.value >= total);
const sceneIndex = computed(() => {
  let i = 0;
  while (i + 1 < scenes.length && t.value >= starts[i + 1]!) i++;
  return i;
});
const state = computed<View>(() => {
  const i = sceneIndex.value;
  return {
    lute: "home",
    phone: "unlock-0",
    stick: null,
    luteQr: null,
    luteCamera: null,
    phoneQr: null,
    phoneCamera: null,
    beam: "",
    stickX: AWAY.x,
    stickY: AWAY.y,
    ...scenes[i]!.view(Math.min(t.value, total) - starts[i]!),
  };
});

let raf = 0;
let last = 0;
function frame(now: number) {
  if (!playing.value) return;
  t.value = Math.min(t.value + (now - last), total);
  last = now;
  if (ended.value) playing.value = false;
  else raf = requestAnimationFrame(frame);
}
function play() {
  if (ended.value) t.value = 0;
  playing.value = true;
  last = performance.now();
  raf = requestAnimationFrame(frame);
}
function pause() {
  playing.value = false;
  cancelAnimationFrame(raf);
}
const toggle = () => (playing.value ? pause() : play());
function go(i: number) {
  t.value = starts[Math.max(0, Math.min(i, scenes.length - 1))]!;
}

// ----- the QR codes, drawn as Lute and the phone draw them -----------------------

const luteQr = ref<HTMLCanvasElement>();
const luteCamera = ref<HTMLCanvasElement>();
const phoneQr = ref<HTMLCanvasElement>();
const phoneCamera = ref<HTMLCanvasElement>();
const PER_SECOND = 12;
const unpacked = new Map<Code, Uint8Array>();

function draw(
  canvas: HTMLCanvasElement | undefined,
  code: Code | undefined,
  framed: boolean
) {
  if (!canvas || !code) return;
  const w = canvas.clientWidth;
  const h = canvas.clientHeight;
  if (!w || !h) return;
  const dpr = 2;
  canvas.width = w * dpr;
  canvas.height = h * dpr;
  const g = canvas.getContext("2d")!;
  g.scale(dpr, dpr);
  let side = Math.min(w, h);
  let x = (w - side) / 2;
  let y = (h - side) / 2;
  if (framed) {
    // A camera's view of the other screen: the code, smaller, on the dark
    // of the room around it.
    g.fillStyle = "#1b1a1e";
    g.fillRect(0, 0, w, h);
    side *= 0.62;
    x = (w - side) / 2;
    y = (h - side) / 2;
    g.fillStyle = "#000";
    g.fillRect(x - side * 0.08, y - side * 0.08, side * 1.16, side * 1.16);
  }
  let bits = unpacked.get(code);
  if (!bits) {
    bits = Uint8Array.from(atob(code.bits), (c) => c.charCodeAt(0));
    unpacked.set(code, bits);
  }
  const n = code.size;
  const cell = side / n;
  g.fillStyle = "#fff";
  g.fillRect(x, y, side, side);
  g.fillStyle = "#000";
  for (let r = 0; r < n; r++)
    for (let c = 0; c < n; c++) {
      const i = r * n + c;
      if (bits[i >> 3]! & (0x80 >> (i & 7)))
        g.fillRect(x + c * cell, y + r * cell, cell + 0.4, cell + 0.4);
    }
}

function drawCodes() {
  const c = codes.value;
  if (!c) return;
  const s = state.value;
  const k = Math.floor(
    ((t.value - starts[sceneIndex.value]!) * PER_SECOND) / 1000
  );
  const pick = (list: Code[]) => list[k % list.length];
  if (s.luteQr) draw(luteQr.value, pick(c.request), false);
  if (s.phoneCamera) draw(phoneCamera.value, pick(c.request), true);
  if (s.phoneQr) draw(phoneQr.value, pick(c.response), false);
  if (s.luteCamera) draw(luteCamera.value, pick(c.response), true);
}
watch([t, codes], () => nextTick(drawCodes));

// The light that carries the codes, from one screen to the other camera.
const beam = computed(() => {
  const lx = laptopRight + 10;
  const ly = L.laptop.y + L.laptop.screen.h / 2;
  const px = L.phone.x - 10;
  const shift =
    ((t.value / 8) % 48) * (state.value.beam === "to-phone" ? 1 : -1);
  return {
    left: `${lx}px`,
    top: `${ly - 4}px`,
    width: `${px - lx}px`,
    backgroundPosition: `${shift}px 0`,
  };
});

// ----- the page -----------------------------------------------------------------

const root = ref<HTMLElement>();
const scale = ref(0.5);
const exporting = ref(false);
let resize: ResizeObserver | undefined;

/** Resolves once every picture on the stage has loaded. */
async function settled() {
  await nextTick();
  const imgs = [...(root.value?.querySelectorAll("img") ?? [])];
  await Promise.all(
    imgs.map((i) =>
      i.complete ? Promise.resolve() : i.decode().catch(() => {})
    )
  );
  drawCodes();
}

onMounted(async () => {
  exporting.value = new URLSearchParams(location.search).has("demo-export");
  resize = new ResizeObserver(([e]) => {
    scale.value = exporting.value ? 1 : e!.contentRect.width / 1920;
  });
  resize.observe(root.value!);
  const [c, s, l, p] = await Promise.all([
    getJSON("qr.json"),
    flow === "stick" ? getJSON("stick/stick.json") : Promise.resolve(undefined),
    getJSON("lute/lute.json"),
    flow === "phone" ? getJSON("phone/phone.json") : Promise.resolve(undefined),
  ]);
  codes.value = { request: c.request.codes, response: c.response.codes };
  stick.value = s;
  lute.value = l;
  phone.value = p;
  // Every picture once, so none flickers in on first showing.
  const files = [
    ...[
      "home",
      "review",
      "phone-1",
      "phone-2",
      "phone-3",
      "stick-1",
      "stick-1-saved",
      "stick-2",
      "stick-3",
    ].map((n) => `lute/${n}.png`),
    ...((p?.shots ?? []) as string[]).map((n) => `phone/${n}.png`),
    ...((s?.frames ?? []) as { file: string }[]).map((f) => `stick/${f.file}`),
  ];
  await Promise.all(
    files.map((f) => {
      const i = new Image();
      i.src = asset(f);
      return i.decode().catch(() => {});
    })
  );
  if (exporting.value) {
    (window as any).__airgapDemo = {
      duration: total,
      async seek(ms: number) {
        t.value = Math.min(ms, total);
        await settled();
      },
    };
    await settled();
    (window as any).__airgapDemoReady = true;
  } else if (!matchMedia("(prefers-reduced-motion: reduce)").matches) {
    // Starts when scrolled into view, not before.
    const seen = new IntersectionObserver(
      ([e]) => {
        if (e!.isIntersecting) {
          play();
          seen.disconnect();
        }
      },
      { threshold: 0.5 }
    );
    seen.observe(root.value!);
  }
  drawCodes();
});

onBeforeUnmount(() => {
  pause();
  resize?.disconnect();
});
</script>

<style scoped>
.airgap-demo {
  margin: 24px 0;
}
.stage-box {
  position: relative;
  overflow: hidden;
  border-radius: 12px;
  background: #0c0b0d;
}
/* Exporting, the stage covers the window at full size, for its picture. */
.exporting {
  position: fixed;
  left: 0;
  top: 0;
  z-index: 1000;
  width: 1920px;
  margin: 0;
}
.exporting .stage-box {
  border-radius: 0;
}
.stage {
  position: absolute;
  left: 0;
  top: 0;
  width: 1920px;
  height: 1080px;
  transform-origin: 0 0;
  background: radial-gradient(ellipse at 50% 35%, #1f1b24 0%, #0c0b0d 70%);
  font-family:
    Roboto,
    "Segoe UI",
    system-ui,
    -apple-system,
    sans-serif;
  color: #edecee;
}
.device {
  position: absolute;
}
.screen {
  position: relative;
  overflow: hidden;
  background: #000;
}
.screen img {
  display: block;
  width: 100%;
  height: 100%;
}
.overlay {
  position: absolute;
}
.label {
  margin-top: 14px;
  text-align: center;
  font-size: 22px;
  color: #8e8b90;
}

/* A laptop: a screen in a bezel, on a keyboard deck. */
.laptop .bezel {
  padding: 18px;
  border-radius: 22px 22px 6px 6px;
  background: #2a282d;
  border: 2px solid #3c3a40;
}
.laptop .deck {
  height: 26px;
  margin: 0 -60px;
  border-radius: 4px 4px 18px 18px;
  background: linear-gradient(#4a484f, #2a282d);
}

/* A phone: one rounded body around the screen. */
.phone .screen {
  border-radius: 40px;
  border: 12px solid #2a282d;
  outline: 2px solid #3c3a40;
  box-sizing: content-box;
  background: #0c0b0d;
}
.status-bar {
  display: flex;
  justify-content: space-between;
  height: 28px;
  box-sizing: border-box;
  padding: 4px 26px 0;
  font-size: 15px;
  color: #edecee;
}
.plane {
  font-size: 17px;
}
.phone-shot {
  height: auto !important;
}

/* A monitor on a stand; the Lute Airgap stick sits in its foot. */
.monitor .bezel {
  padding: 16px;
  border-radius: 14px;
  background: #2a282d;
  border: 2px solid #3c3a40;
}
.monitor .neck {
  width: 90px;
  height: 60px;
  margin: 0 auto;
  background: linear-gradient(90deg, #2a282d, #3c3a40, #2a282d);
}
.monitor .foot {
  position: relative;
  width: 420px;
  height: 22px;
  margin: 0 auto;
  border-radius: 8px 8px 4px 4px;
  background: #3c3a40;
}
.boot {
  position: absolute;
  left: -116px;
  top: -11px;
}
.transfer {
  position: absolute;
  filter: drop-shadow(0 6px 10px rgba(0, 0, 0, 0.5));
}

.gap {
  position: absolute;
  top: 40px;
  height: 820px;
  border-left: 3px dashed #4a484f;
}
.gap span {
  position: absolute;
  top: 50%;
  left: 0;
  transform: translate(-50%, -50%) rotate(-90deg);
  white-space: nowrap;
  padding: 6px 16px;
  font-size: 20px;
  letter-spacing: 0.04em;
  color: #8e8b90;
  background: #141216;
  border-radius: 6px;
}
.beam {
  position: absolute;
  height: 8px;
  border-radius: 4px;
  opacity: 0.7;
  background-size: 48px 8px;
  background-image: linear-gradient(
    90deg,
    transparent 0 40%,
    #dea5f0 40% 60%,
    transparent 60%
  );
}

.caption {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  height: 170px;
  display: flex;
  align-items: center;
  gap: 28px;
  padding: 0 80px;
  background: linear-gradient(transparent, rgba(12, 11, 13, 0.92) 30%);
}
.caption .step {
  flex: none;
  font-size: 22px;
  color: #dea5f0;
  font-variant-numeric: tabular-nums;
}
.caption p {
  margin: 0;
  font-size: 34px;
  line-height: 1.35;
}

.controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  margin-top: 12px;
}
.controls > button {
  padding: 4px 14px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  font-size: 14px;
}
.controls > button:disabled {
  opacity: 0.4;
}
.controls .play {
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
  border-color: transparent;
}
.dots {
  display: flex;
  gap: 6px;
  margin: 0 0 0 8px !important;
  padding: 0 !important;
  list-style: none;
}
.dots li {
  margin: 0 !important;
}
.dots button {
  width: 12px;
  height: 12px;
  border-radius: 50%;
  background: var(--vp-c-divider);
}
.dots button.on {
  background: var(--vp-c-brand-1);
}
.note {
  flex-basis: 100%;
  margin: 0 !important;
  font-size: 13px;
  color: var(--vp-c-text-2);
}
.now {
  flex-basis: 100%;
  min-height: 3.2em;
  margin: 0 0 4px !important;
  line-height: 1.6;
}
.now .step {
  margin-right: 8px;
  color: var(--vp-c-brand-1);
  font-variant-numeric: tabular-nums;
}
</style>
