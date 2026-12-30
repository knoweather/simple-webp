// Differential test: this repo's Go WASM codec vs Node-side WebP packages.
// Run via ./run.sh (Linux/macOS), ./run.ps1 (Windows) or:
//   node diff.mjs --goroot "$(go env GOROOT)" [--with-jsquash]
//
// Assertions:
//   1. Every testdata/*.webp decodes to byte-identical straight RGBA in both
//      this WASM module and sharp (native libvips + libwebp).
//   2. Lossless interop both ways: our encoder -> sharp decode is bit-exact;
//      sharp encoder -> our decode is bit-exact except for hidden RGB under
//      A=0 pixels (libwebp zeroes those on encode).
//   3. Lossy q80 from our encoder decodes cleanly in sharp with sane PSNR.
//
// Optional --with-jsquash adds @jsquash/webp (libwebp compiled to WASM) as a
// third decoder; note its bundled libwebp is an old ~1.1.x snapshot.

import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const argv = {};
const rawArgs = process.argv.slice(2);
for (let i = 0; i < rawArgs.length; i++) {
  const m = rawArgs[i].match(/^--([^=]+)(?:=(.*))?$/);
  if (!m) continue;
  argv[m[1]] = m[2] !== undefined ? m[2]
    : (rawArgs[i + 1] && !rawArgs[i + 1].startsWith("--") ? rawArgs[++i] : true);
}
const here = path.dirname(new URL(import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1"));
const wasmPath = path.resolve(here, argv.wasm || "../example/main.wasm");
const testdata = path.resolve(here, argv.testdata || "../../testdata");
const goroot = argv.goroot || process.env.GOROOT || "";
const withJsquash = Boolean(argv["with-jsquash"]);

globalThis.require = require;
globalThis.fs = fs;
globalThis.path = path;
globalThis.TextEncoder = require("node:util").TextEncoder;
globalThis.TextDecoder = require("node:util").TextDecoder;
globalThis.performance ??= require("node:perf_hooks").performance;
globalThis.crypto ??= require("node:crypto");

let jsquashDecode = null;
if (withJsquash) {
  // Must initialise before loading wasm_exec.js, which replaces global fetch
  // with a Node-incompatible implementation.
  const mod = await import("@jsquash/webp/decode.js");
  await mod.init({ wasmBinary: fs.readFileSync(path.join(here, "node_modules/@jsquash/webp/codec/dec/webp_dec.wasm")) });
  jsquashDecode = mod.default;
}

const execJs = path.join(goroot, "lib/wasm/wasm_exec.js");
if (!fs.existsSync(execJs)) {
  console.error(`wasm_exec.js not found at ${execJs}; pass --goroot "$(go env GOROOT)"`);
  process.exit(2);
}
require(execJs);
const go = new Go();
go.argv = [wasmPath];
go.env = { TMPDIR: require("node:os").tmpdir() };
go.exit = (code) => process.exit(code);
const inst = await WebAssembly.instantiate(fs.readFileSync(wasmPath), go.importObject);
go.run(inst.instance);
await new Promise((r) => setTimeout(r, 100));

const sharp = (await import("sharp")).default;
let failures = 0;
function check(cond, msg) {
  if (!cond) { failures++; console.error("FAIL:", msg); }
}

function callGo(name, ...args) {
  const res = globalThis[name](...args);
  if (res && typeof res === "object" && "error" in res) throw new Error(`${name}: ${res.error}`);
  return res;
}

function decodeGo(buf) {
  const r = callGo("webpDecode", new Uint8Array(buf));
  return { data: new Uint8Array(r.rgba), width: r.width, height: r.height };
}

async function decodeSharp(buf) {
  const { data, info } = await sharp(buf, { animated: false }).ensureAlpha().raw().toBuffer({ resolveWithObject: true });
  return { data: new Uint8Array(data), width: info.width, height: info.height };
}

async function decodeJsquash(buf) {
  const ab = buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength);
  const img = await jsquashDecode(ab);
  return { data: new Uint8Array(img.data), width: img.width, height: img.height };
}

function stats(a, b, w, h) {
  const n = w * h * 4;
  if (a.length !== n || b.length !== n) return { err: `length ${a.length} vs ${b.length} vs ${n}` };
  let exact = 0, diffPx = 0, maxDiff = 0, sumSq = 0;
  for (let i = 0; i < n; i += 4) {
    let pxSame = true;
    for (let c = 0; c < 4; c++) {
      const d = Math.abs(a[i + c] - b[i + c]);
      if (d === 0) exact++;
      else { pxSame = false; sumSq += d * d; if (d > maxDiff) maxDiff = d; }
    }
    if (!pxSame) diffPx++;
  }
  const psnr = sumSq === 0 ? Infinity : 10 * Math.log10(255 * 255 / (sumSq / n));
  return { exact: exact / n, diffPx, maxDiff, psnr };
}

const bufOf = (u8) => Buffer.from(u8.buffer, u8.byteOffset, u8.byteLength);
const files = fs.readdirSync(testdata).filter((f) => f.endsWith(".webp")).sort();

console.log(`wasm: ${wasmPath}`);
console.log(`testdata: ${testdata} (${files.length} files)`);

// ---- 1) decode differential ----
for (const f of files) {
  const buf = fs.readFileSync(path.join(testdata, f));
  const s = await decodeSharp(buf);
  const g = decodeGo(buf);
  const d = stats(s.data, g.data, s.width, s.height);
  check(d.err === undefined && d.exact === 1, `decode ${f}: go-vs-sharp ${JSON.stringify(d)}`);
  if (jsquashDecode && f !== "anim.webp") {
    try {
      const j = await decodeJsquash(buf);
      const jd = stats(s.data, j.data, s.width, s.height);
      check(jd.exact === 1, `decode ${f}: jsquash-vs-sharp ${JSON.stringify(jd)}`);
    } catch (e) {
      check(false, `decode ${f}: jsquash failed: ${e.message}`);
    }
  }
}
console.log(`1) decode: ${files.length} files checked (go vs sharp${withJsquash ? " vs jsquash" : ""})`);

// ---- 2) encode interop ----
function synthetic(w, h) {
  const rgba = new Uint8Array(w * h * 4);
  let seed = 12345;
  const rnd = () => ((seed = (seed * 1664525 + 1013904223) >>> 0) >> 24);
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      const o = (y * w + x) * 4;
      const checker = ((x >> 4) + (y >> 4)) & 1 ? 40 : 0;
      const noise = rnd() & 15;
      rgba[o] = Math.min(255, (x * 255 / w + checker + noise) | 0);
      rgba[o + 1] = Math.min(255, (y * 255 / h + noise) | 0);
      rgba[o + 2] = (128 + ((x ^ y) & 127)) & 255;
      rgba[o + 3] = ((x + y) % 97 === 0) ? 0 : 255;
    }
  }
  return { width: w, height: h, data: rgba };
}

const cases = [
  ...["photo_real.webp", "alpha.webp", "checker.webp", "lossy_smooth.webp", "gradient.webp"].map((f) => ({ name: f, ref: fs.readFileSync(path.join(testdata, f)) })),
  { name: "synthetic 640x480", ref: null, raw: synthetic(640, 480) },
];

for (const c of cases) {
  const ref = c.raw || await decodeSharp(c.ref);
  const { width: w, height: h, data: rgba } = ref;
  const goLL = bufOf(callGo("webpEncodeLossless", rgba, w, h));
  const goLLDec = await decodeSharp(goLL);
  const d1 = stats(rgba, goLLDec.data, w, h);
  check(d1.err === undefined && d1.exact === 1, `${c.name}: Go lossless -> sharp ${JSON.stringify(d1)}`);

  const sharpLL = await sharp(bufOf(rgba), { raw: { width: w, height: h, channels: 4 } }).webp({ lossless: true }).toBuffer();
  const rev = decodeGo(sharpLL);
  const d2 = stats(rgba, rev.data, w, h);
  let nonTransparentDiff = 0;
  if (d2.diffPx > 0) {
    for (let i = 0; i < rgba.length; i += 4) {
      if (rgba[i] !== rev.data[i] || rgba[i + 1] !== rev.data[i + 1] || rgba[i + 2] !== rev.data[i + 2] || rgba[i + 3] !== rev.data[i + 3]) {
        if (rgba[i + 3] !== 0) nonTransparentDiff++;
      }
    }
  }
  check(d2.err === undefined && nonTransparentDiff === 0, `${c.name}: sharp lossless -> Go has ${nonTransparentDiff} non-transparent pixel diffs`);

  const goLossy = bufOf(callGo("webpEncodeLossy", rgba, w, h, 80));
  const goLossyDec = await decodeSharp(goLossy);
  const d3 = stats(rgba, goLossyDec.data, w, h);
  const sharpLossy = await sharp(bufOf(rgba), { raw: { width: w, height: h, channels: 4 } }).webp({ quality: 80 }).toBuffer();
  const sharpLossyDec = await decodeSharp(sharpLossy);
  const dRef = stats(rgba, sharpLossyDec.data, w, h);
  // Different encoders make different rate/distortion trade-offs at the same
  // quality setting; guard against broken output rather than require parity.
  check(d3.err === undefined && dRef.err === undefined && d3.psnr >= dRef.psnr - 12.0 && goLossy.length < sharpLossy.length * 4 + 1024,
    `${c.name}: Go lossy q80 ${goLossy.length} B ${d3.psnr} dB vs libwebp ${sharpLossy.length} B ${dRef.psnr} dB`);

  console.log(`  ${c.name.padEnd(20)} lossless ${goLL.length} B exact | reverse ${sharpLL.length} B (hidden-RGB only) | q80 ${goLossy.length} B ${d3.psnr.toFixed(2)} dB vs libwebp ${sharpLossy.length} B ${dRef.psnr.toFixed(2)} dB`);
}
console.log("2) encode interop: done");

// ---- 3) decode speed (informational) ----
{
  const samplePath = path.join(testdata, "photo_real.webp");
  if (fs.existsSync(samplePath)) {
    const sample = fs.readFileSync(samplePath);
    const times = [];
    for (const [name, fn] of [["go wasm", () => decodeGo(sample)], ["sharp native", () => decodeSharp(sample)]]) {
      for (let i = 0; i < 3; i++) await fn();
      const t0 = performance.now();
      for (let i = 0; i < 10; i++) await fn();
      times.push(`${name} ${((performance.now() - t0) / 10).toFixed(2)} ms`);
    }
    if (jsquashDecode) {
      for (let i = 0; i < 3; i++) await decodeJsquash(sample);
      const t0 = performance.now();
      for (let i = 0; i < 10; i++) await decodeJsquash(sample);
      times.push(`jsquash ${((performance.now() - t0) / 10).toFixed(2)} ms`);
    }
    const info = decodeGo(sample);
    console.log(`3) decode speed (${info.width}x${info.height}): ${times.join(" | ")}`);
  }
}

if (failures) {
  console.error(`\n${failures} check(s) failed`);
  process.exit(1);
}
console.log("\nALL DIFFERENTIAL CHECKS PASSED");
