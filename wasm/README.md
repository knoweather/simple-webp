# simple-webp · WebAssembly (WASM) WebP decoder

A small WebAssembly (WASM) module that decodes **WebP** into RGBA pixels in the
**browser** and in **Node.js**, with no libwebp, no cgo and no pixel
re-encoding. Encoding is intentionally out of scope — this is a decoder only.

## Build

From the repository root:

```bash
# Windows (PowerShell)
pwsh wasm/build.ps1

# Linux / macOS
./wasm/build.sh
```

This produces `wasm/example/main.wasm` and copies the Go runtime glue
(`wasm_exec.js`) next to it. Both scripts use the `go` found on `PATH`; set
`GO_BIN` to a full `go` path to pick a specific toolchain.

To serve the demo locally (a server is required — `file://` blocks WASM
fetching):

```bash
cd wasm/example
python3 -m http.server 8080
# open http://localhost:8080/
```

## JavaScript API

Once `main.wasm` is instantiated with `wasm_exec.js`'s `Go` runtime, five
functions are installed on the global object by `wasm.Register()`:

```js
// bytes: Uint8Array or ArrayBuffer
const res = webpDecode(bytes);
// success: { width, height, hasAlpha, hasAnimation, rgba }
//   rgba is a Uint8ClampedArray-ready Uint8Array, straight alpha, row-major,
//   length === width * height * 4. Animated files decode to the first frame.
// failure: { error: "..." }

const frames = webpDecodeFrames(bytes);
// success: [ { width, height, duration, rgba }, ... ]
//   every frame of an animation, at canvas size; a still image yields one
//   frame with duration 0. duration is the display time in milliseconds.
// failure: { error: "..." }

const frame = webpDecodeFrame(bytes, 20);
// success: { width, height, duration, rgba }
//   one frame by zero-based index, composited at canvas size. A still image
//   only accepts index 0.
// failure: { error: "..." }

const index = webpFrameIndex(bytes);
// success: [ { x, y, width, height, duration, blend, dispose, lossless,
//   hasAlpha, dataOffset, dataLength, alphaOffset, alphaLength }, ... ]
//   per-frame metadata and bitstream offsets in the parsed stream; no pixel
//   decode. Offsets point at the VP8/VP8L or ALPH payload (after the 8 byte
//   chunk header). A non-animated file returns { error }.
// failure: { error: "..." }

const info = webpInfo(bytes);
// { width, height, hasAlpha, hasAnimation, hasICC, hasEXIF, hasXMP, frameCount }
//   (no pixel decode). frameCount is 0 for still images.

// RGBA (straight alpha, w*h*4 bytes) -> WebP bytes, mainly for differential
// testing against libwebp:
const lossless = webpEncodeLossless(rgba, w, h);          // Uint8Array | { error }
const lossy = webpEncodeLossy(rgba, w, h, 80);            // Uint8Array | { error }
```

`bytes` must be a `Uint8Array` or an `ArrayBuffer`. Any other JavaScript value
(string, number, `null`, `undefined`, plain object, another typed array, ...)
returns an `{ error }` object from every entry point without throwing or
terminating the WASM instance.

`rgba` is a zero-copy view over Go-managed memory. Use it synchronously — e.g.
`new ImageData(new Uint8ClampedArray(res.rgba), res.width, res.height)` —
and do not retain the reference across further wasm calls, as the backing
memory may be reused.

`webpInfo` reads container metadata, including the **VP8X extended-format
flags** (`hasICC` / `hasEXIF` / `hasXMP`) and the animation `frameCount`,
without touching pixels — handy for deciding whether to call `webpDecodeFrames`.

## Package layout

| File | Purpose |
|---|---|
| `wasm/api.go` | framework-independent decode/encode logic (`Decode`, `DecodeFrames`, `DecodeFrame`, `FrameIndex`, `Info`, `EncodeRGBA`) — unit tested on the host |
| `wasm/wasm.go` | `//go:build js && wasm` `syscall/js` bindings + `Register()` |
| `wasm/main/main.go` | `//go:build js && wasm` entry point (build target) |
| `wasm/api_test.go` | host Go tests (no browser needed) |
| `wasm/example/index.html` | browser demo |
| `wasm/build.ps1` / `wasm/build.sh` | build helpers |
| `wasm/difftest/` | Node.js differential test vs `sharp` (native libwebp) and optionally `@jsquash/webp` |

## Differential test (Node.js)

Compares this WASM module's decode/encode output against Node-side WebP
libraries on all `testdata/*.webp` files plus a synthetic image:

```bash
./wasm/difftest/run.sh             # Linux / macOS / Git Bash
pwsh wasm/difftest/run.ps1         # Windows
./wasm/difftest/run.sh --with-jsquash   # also cross-check @jsquash/webp
```

`run.sh` / `run.ps1` build `wasm/example/main.wasm`, install the npm dev
dependencies on first run, then execute `wasm/difftest/diff.mjs`. Any pixel
mismatch or invalid WebP output makes the script exit non-zero. The only
tolerated difference is hidden RGB under fully transparent (`A=0`) pixels when
decoding libwebp lossless images, because libwebp's encoder zeroes those bytes.
