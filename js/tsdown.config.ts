import { defineConfig } from "tsdown";

export default defineConfig({
  entry: [
    "src/index.ts",
    "src/format.ts",
    "src/qr.ts",
    "src/session.ts",
    "src/web.ts",
    "src/qr-dom.ts",
    "src/keystore.ts",
  ],
  dts: true,
  fixedExtension: false,
  clean: true,
  format: ["cjs", "esm"],
  outputOptions: { exports: "named" },
  inputOptions: { checks: { pluginTimings: false } },
});
