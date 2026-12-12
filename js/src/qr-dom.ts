// Animated QR codes in a browser: drawing a request as a loop of codes on a
// canvas, and reading the device's loop from a camera, with qr
// (paulmillr/qr). Only this entry point loads it. What a scan delivers is
// only bytes; pass it to a request's submit or to parseAccountsFile, which
// check it as a file read from the stick would be.
import encodeQR from "qr";
import { decodeQR } from "qr/decode.js";
import { MAX_FILE_BYTES } from "./format.ts";
import { type Codec, QrDecoder, QrEncoder } from "./qr.ts";

/** Codes per second a wallet can offer. Slower suits poor light and older phones. */
export const QR_SPEEDS = [2, 4, 6, 8, 12] as const;
export const DEFAULT_QR_SPEED = 12;

/**
 * Draws one code on a canvas, size CSS pixels square, sharp at the
 * device's pixel ratio. Drawn rather than shown as an image, because some
 * content security policies (a browser extension's) block blob: images.
 */
export function drawQr(canvas: HTMLCanvasElement, text: string, size = 280) {
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  const modules = encodeQR(text, "raw", { ecc: "low", border: 2 });
  const px = Math.round(size * (globalThis.devicePixelRatio || 1));
  if (canvas.width !== px) canvas.width = canvas.height = px;
  const cell = px / modules.length;
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, px, px);
  ctx.fillStyle = "#000";
  modules.forEach((row, y) =>
    row.forEach((dark, x) => {
      // Rounding outwards leaves no hairline gaps between neighboring modules.
      if (dark)
        ctx.fillRect(
          Math.floor(x * cell),
          Math.floor(y * cell),
          Math.ceil(cell),
          Math.ceil(cell)
        );
    })
  );
}

export interface QrLoopOptions {
  /** Codes per second. */
  speed?: number;
  /** CSS pixels square. */
  size?: number;
  /** Bytes of message per code. */
  block?: number;
  codec?: Codec;
}

export interface QrLoop {
  /** Codes needed to read the payload over a clean channel. */
  readonly blocks: number;
  setSpeed(codesPerSecond: number): void;
  stop(): void;
}

/**
 * Shows payload, a file's bytes, as an endless loop of codes on canvas.
 * Rejects if the payload is too large for QR codes; then use a file.
 */
export async function showQrLoop(
  canvas: HTMLCanvasElement,
  payload: Uint8Array,
  options: QrLoopOptions = {}
): Promise<QrLoop> {
  const encoder = await QrEncoder.create(payload, options);
  const size = options.size ?? 280;
  let timer: ReturnType<typeof setInterval> | undefined;
  let stopped = false;
  const start = (speed: number) => {
    clearInterval(timer);
    if (stopped) return;
    drawQr(canvas, encoder.next(), size);
    timer = setInterval(
      () => drawQr(canvas, encoder.next(), size),
      1000 / speed
    );
  };
  start(options.speed ?? DEFAULT_QR_SPEED);
  return {
    blocks: encoder.blocks,
    setSpeed: (speed) => {
      if (!(speed > 0)) throw new RangeError("QR speed must be positive");
      start(speed);
    },
    stop: () => {
      stopped = true;
      clearInterval(timer);
    },
  };
}

export interface ScanProgress {
  /** Independent codes read, and how many are needed. 0 of 0 before the first. */
  known: number;
  blocks: number;
  /** The last code seen was a QR code, but not one of the device's. */
  foreign: boolean;
  /**
   * The codes read did not make a file and the scan has started over. For
   * the user; the scan goes on.
   */
  retry?: string;
}

export interface ScanOptions {
  /** Largest payload accepted. Defaults to the largest file. */
  maxPayload?: number;
  onProgress?(progress: ScanProgress): void;
  /** Stops the scan and the camera; the result then rejects with the reason. */
  signal?: AbortSignal;
  codec?: Codec;
  /** Frames are scaled down to this width before decoding, to keep up. */
  maxWidth?: number;
  /** Least time between two decodes, in milliseconds. */
  interval?: number;
}

export interface QrScan {
  /** Resolves with the payload, a file's bytes. */
  readonly result: Promise<Uint8Array>;
  /** Stops the scan and the camera. The result rejects if still pending. */
  stop(): void;
}

/**
 * Why the camera could not start, as a kind a wallet can word its own help
 * for (an extension, for one, must send the user to a tab to allow it):
 * - `denied`: the user or the browser refused camera access;
 * - `not-found`: no camera, or none that fits;
 * - `in-use`: another app holds the camera;
 * - `other`: anything else.
 */
export type CameraFailure = "denied" | "not-found" | "in-use" | "other";

/** What kind of failure a getUserMedia error is. */
export function cameraFailure(err: unknown): CameraFailure {
  switch ((err as { name?: string })?.name) {
    case "NotAllowedError":
    case "SecurityError":
      return "denied";
    case "NotFoundError":
    case "OverconstrainedError":
      return "not-found";
    case "NotReadableError":
      return "in-use";
  }
  return "other";
}

/** Why the camera could not start: `message` in words for the user, `reason` for the wallet. */
export class CameraError extends Error {
  readonly reason: CameraFailure;
  constructor(
    message: string,
    readonly cause: unknown
  ) {
    super(message);
    this.name = "CameraError";
    this.reason = cameraFailure(cause);
  }
}

/** Turns a getUserMedia failure into words for the user. */
export function cameraErrorMessage(err: unknown): string {
  switch (cameraFailure(err)) {
    case "denied":
      return "Camera access was refused. Allow it in the browser's settings for this site, or use the USB stick instead.";
    case "not-found":
      return "No camera was found. Use the USB stick instead.";
    case "in-use":
      return "The camera is in use by another app. Close it and try again.";
  }
  return `The camera could not be started: ${(err as Error)?.message ?? err}`;
}

/**
 * Starts the camera into video and reads the device's loop of codes. The
 * result rejects with CameraError if the camera cannot be started, and with
 * the abort reason when stopped.
 */
export function scanQrLoop(
  video: HTMLVideoElement,
  options: ScanOptions = {}
): QrScan {
  const decoder = new QrDecoder(
    options.maxPayload ?? MAX_FILE_BYTES,
    options.codec
  );
  const maxWidth = options.maxWidth ?? 960;
  const interval = options.interval ?? 50;
  const work = document.createElement("canvas");
  let stream: MediaStream | undefined;
  let frame = 0;
  let last = 0;
  let busy = false;
  let done = false;
  let resolve!: (bytes: Uint8Array) => void;
  let reject!: (err: unknown) => void;
  const result = new Promise<Uint8Array>((res, rej) => {
    resolve = res;
    reject = rej;
  });

  const release = () => {
    done = true;
    cancelAnimationFrame(frame);
    stream?.getTracks().forEach((t) => t.stop());
    stream = undefined;
    video.srcObject = null;
  };

  const stop = (
    reason: unknown = new DOMException("Scan stopped", "AbortError")
  ) => {
    if (done) return;
    release();
    reject(reason);
  };

  const report = (retry?: string) =>
    options.onProgress?.({
      known: decoder.progress.known,
      blocks: decoder.progress.blocks,
      foreign: false,
      ...(retry ? { retry } : {}),
    });

  async function finish() {
    busy = true;
    try {
      const bytes = await decoder.payload();
      if (done) return;
      release();
      resolve(bytes);
    } catch (err) {
      // The decoder has started over; keep scanning.
      report((err as Error).message);
    } finally {
      busy = false;
    }
  }

  function tick(now: number) {
    if (done) return;
    frame = requestAnimationFrame(tick);
    if (busy || now - last < interval) return;
    if (video.readyState < 2 || !video.videoWidth) return;
    last = now;
    const scale = Math.min(1, maxWidth / video.videoWidth);
    const w = Math.round(video.videoWidth * scale);
    const h = Math.round(video.videoHeight * scale);
    if (work.width !== w || work.height !== h) {
      work.width = w;
      work.height = h;
    }
    const ctx = work.getContext("2d", { willReadFrequently: true });
    if (!ctx) return;
    ctx.drawImage(video, 0, 0, w, h);
    let text: string;
    try {
      text = decodeQR(ctx.getImageData(0, 0, w, h));
    } catch {
      return; // no code in this frame
    }
    const added = decoder.add(text);
    options.onProgress?.({
      known: decoder.progress.known,
      blocks: decoder.progress.blocks,
      foreign: added === "notOurs",
    });
    if (decoder.progress.complete) void finish();
  }

  async function start() {
    try {
      if (!navigator.mediaDevices?.getUserMedia)
        throw new DOMException("", "NotFoundError");
      const s = await navigator.mediaDevices.getUserMedia({
        audio: false,
        video: {
          facingMode: "environment",
          width: { ideal: 1280 },
          height: { ideal: 720 },
        },
      });
      if (done) {
        s.getTracks().forEach((t) => t.stop());
        return;
      }
      stream = s;
      video.srcObject = s;
      video.muted = true;
      video.playsInline = true;
      await video.play();
      frame = requestAnimationFrame(tick);
    } catch (err) {
      stop(new CameraError(cameraErrorMessage(err), err));
    }
  }

  const signal = options.signal;
  if (signal?.aborted) stop(signal.reason);
  else {
    signal?.addEventListener("abort", () => stop(signal.reason));
    void start();
  }
  return { result, stop: () => stop() };
}
