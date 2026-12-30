<p align="center">
  <img src="docs/logo.svg" width="180" alt="The Go gopher wearing a red scarf, holding up a framed picture">
</p>

# simple-webp

Pure-Go **WebP decode + encode** — VP8 lossy, VP8L lossless, ALPH, animation —
plus a **WebAssembly (WASM)** decoder for the browser and Node.js.
No cgo, no libwebp: the codec is written from scratch and returns standard
`image.Image` (registered with `image.RegisterFormat`), and the only third-party
module is `github.com/pkg/errors` for error wrapping.

<p>
<a href="https://github.com/knoweather/simple-webp/actions/workflows/ci.yml"><img src="https://github.com/knoweather/simple-webp/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
<a href="https://goreportcard.com/report/github.com/knoweather/simple-webp"><img src="https://goreportcard.com/badge/github.com/knoweather/simple-webp" alt="Go Report Card"></a>
<a href="https://scorecard.dev/viewer/?uri=github.com/knoweather/simple-webp"><img src="https://img.shields.io/ossf-scorecard/github.com/knoweather/simple-webp?label=openssf%20scorecard" alt="OpenSSF Scorecard"></a>
<a href="https://pkg.go.dev/github.com/knoweather/simple-webp"><img src="https://pkg.go.dev/badge/github.com/knoweather/simple-webp.svg" alt="Go Reference"></a>
<a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/knoweather/simple-webp" alt="Go version"></a>
<a href="LICENSE"><img src="https://img.shields.io/github/license/knoweather/simple-webp" alt="License"></a>
<a href="https://github.com/knoweather/simple-webp/tags"><img src="https://img.shields.io/github/v/tag/knoweather/simple-webp?sort=semver" alt="Latest tag"></a>
<img src="https://img.shields.io/badge/CGO-disabled-success" alt="CGO disabled">
<img src="https://img.shields.io/badge/WASM-browser%20%26%20node-blueviolet" alt="WASM">
</p>

**English** | [简体中文](./README.zh-CN.md)

```go
img, err := webp.Decode(r)          // VP8 lossy, VP8L lossless, ALPH
if err != nil {
    return err
}

var out bytes.Buffer
if err := webp.Encode(&out, img, &webp.EncodeOptions{}); err != nil { // lossless
    return err
}
// lossy instead: webp.EncodeLossy(&out, img, &webp.LossyOptions{Quality: 75})
```

- **Byte-exact rewriting**: parse → edit (`SetImage` / `AddFrame` / `AddRawChunk` /
  `DeleteRawChunk`) → write; unknown chunks and untouched pixels survive unchanged,
  metadata chunks (ICCP/EXIF/XMP) are carried through and never re-encoded.
- **Complete codec**: VP8/VP8L/ALPH/animation decoding plus an encoder with loop
  filter, target-size rate control, per-segment quantization, color transform,
  color cache, meta-Huffman groups and animation output.
- **WebAssembly (WASM)**: the decoder compiled to WASM for the browser and
  Node.js — decode WebP to RGBA for `<canvas>` with no libwebp and no cgo
  (`wasm/`).
- **Strict when you want it**: `ParseOptions.Strict` enforces the container spec's
  MUST rules (chunk order, VP8X first, reserved bits, canvas and frame geometry,
  flags matching the payload); the default stays lenient.

> [!NOTE]
> 🚀 **Initial release, canary testing in progress.** If you hit any problem, please open an [issue](https://github.com/knoweather/simple-webp/issues)!

`webpDecoder` mirrors the architecture of
[simple-png](https://github.com/knoweather/simple-png): chunked, raw bytes
preserved, byte-exact write back.

## Supported

| Capability | Status | Notes |
|---|---|---|
| RIFF/WEBP container | ✅ | `VP8 `/`VP8L`/`VP8X`/`ALPH`/`ANIM`/`ANMF`/`ICCP`/`EXIF`/`XMP `, incl. padding |
| Strict parsing | ✅ | `ParseOptions.Strict` checks the spec MUST rules (chunk order, VP8X first, VP8X/ALPH/ANMF reserved bits, canvas area, frame inside canvas, exactly one image chunk, VP8X flags matching the data, no ALPH on VP8L, zero padding); the default stays lenient |
| VP8L lossless decode | ✅ | 4 transforms (predictor/color/subtract-green/color-indexing), meta-Huffman, LZ77, color cache |
| VP8 lossy decode | ✅ | bool decoder, keyframe header, partitions, coefficient trees, 16x16/8x8/4x4 prediction, WHT+IDCT, loop filter |
| ALPH transparency | ✅ | uncompressed (3 row filters) and VP8L-compressed alpha |
| Animation | ✅ | `ANIM`/`ANMF`, dispose/blend compositing, canvas-sized frame sequence, per-frame `FrameIndex` metadata (offsets/lengths, no pixel decode), and `FrameAt` / `DecodeOptions{Frame}` direct decoding of a full-canvas non-blended frame |
| image interface | ✅ | `ToImage()`, `*Webp` implements `image.Image`, `image.RegisterFormat("webp", ...)`, `PixelFormatYCbCr` for lossy stills, `DecodeWebp` decodes straight from an `io.Reader`, `DecodeInto` reuses a caller buffer |
| Metadata editing | ✅ | rewrite with `ICCP`/`EXIF`/`XMP ` chunks, **pixels never re-encoded**, byte-exact when untouched; new chunks land where the spec puts their type |
| Container editing | ✅ | `NewWebp` + `SetImage` build a file from scratch, `AddFrame`/`RemoveFrame` edit animations, `DeleteRawChunk` removes consumed chunks, `InvalidateCache` drops the decode cache |
| VP8L lossless encode | ✅ | color-indexing / subtract-green / predictor / **color transform** / **color cache** (cache_bits chosen by estimate) / **meta-Huffman groups** / LZ77 with **two dimensional distance codes** / **package-merge length limited Huffman**; the cheaper of the predictor variants is kept |
| VP8 lossy encode | ✅ | intra only: rate-distortion mode decision, 16x16 or 4x4 luma modes, 8x8 chroma modes, **loop filter**, **target-size rate control**, **per-segment quantization** (`LossyOptions.Segment`); lossy + alpha (`VP8X`+`ALPH`) |
| Animation encode | ✅ | `EncodeAnimation` writes `VP8X`+`ANIM`+`ANMF`, lossless or lossy frames, per-frame `ALPH` |

## Install

```bash
go get github.com/knoweather/simple-webp
```

## Usage

### Parse + decode

```go
f, _ := os.Open("a.webp")
w, err := simple_webp.ParseWebp(f)
if err != nil {
    panic(err)
}
log.Println(w.Width, w.Height, w.HasAlpha, w.HasAnimation, len(w.ANMFs))

img, err := w.ToImage() // image.Image (*image.NRGBA)
```

### Standard library

The format is registered in `init()`, so `image.Decode` works out of the box:

```go
img, format, err := image.Decode(r)  // format == "webp"
cfg, err := image.DecodeConfig(r)    // header only, no pixels touched
```

### Use directly as an image.Image

```go
var img image.Image = w // Bounds / ColorModel / At (lazy decode, cached)
draw.Draw(dst, dst.Bounds(), w, image.Point{}, draw.Src)
```

### Edit metadata, lossless write back

```go
w.XMP = &simple_webp.XMP{Data: []byte(xmpPacket)}
w.DeleteRawChunk("EXIF")

var buf bytes.Buffer
_, err := w.WriteTo(&buf) // untouched chunks are copied byte for byte, pixels not re-encoded
```

New chunks go where the container spec puts their type: `VP8X` first, `ICCP`
right after it and before `ANIM`, `ANMF` and the image data, `ANIM` before the
first `ANMF`, `ALPH` before `VP8 `/`VP8L`, and `EXIF`, `XMP` or unknown types at
the end. A single-instance chunk that is already present is refused (a second
copy would make the file invalid), and so is a chunk combination the spec
forbids — `VP8` next to `VP8L`, `ALPH` next to `VP8L`. `DeleteRawChunk` also
removes the chunks parsing already consumed (`ALPH`, `ANIM`, `ANMF`, `VP8X`,
`VP8`, `VP8L`) and clears the matching `VP8X` flags. A removal that would leave
the file invalid — the only image data, `ANIM` while frames remain, `VP8X`
while an extended feature remains — is refused: nothing is deleted and the call
returns 0. Unknown sub-chunks inside an `ANMF` frame keep their original
position, so frame-level application data survives a parse/write cycle. An
`ICCP`/`EXIF`/`XMP`/`ALPH`/`ANIM` assigned directly to its struct is written
even when the source file had none; `WriteTo` returns an error for an odd frame
position, a duration beyond 24 bits, an `ANIM` without frames or an `ALPH` next
to a `VP8L`.

### Decode straight from a stream

```go
img, err := simple_webp.DecodeWebp(resp.Body, simple_webp.DecodeOptions{})
```

`DecodeWebp` parses and decodes from any `io.Reader` — a file, a network
response or a `bytes.Reader` — streaming the container in chunk by chunk, so the
caller never has to hold the whole file in memory first. `(*Webp).DecodeInto`
decodes one still image into an `*image.NRGBA` you already own, which saves the
result allocation when a pipeline decodes image after image; a size mismatch,
a nil buffer or an animation is an error and leaves the buffer untouched.

### Strict parsing

```go
w, err := simple_webp.ParseWebpWith(r, simple_webp.ParseOptions{Strict: true, VerifySize: true})
```

`Strict` enables the spec MUST checks and reports the first violation; the
default (and `ParseWebp`) stays lenient so real world files that break the rules
still parse. The checks cover the order of the reconstructing chunks, the
reserved bits of `VP8X`, `ALPH` and `ANMF`, the canvas area, the frame
rectangles, the "exactly one image chunk" rule and the agreement between the
`VP8X` feature flags and the data in the file.

Two things are deliberately *not* rejected, because the spec allows them:
metadata and unknown chunks may appear out of order, and an `ANIM` chunk
without the animation flag must be ignored rather than treated as an error.

### Decode to YCbCr

```go
img, err := w.ToImageWith(simple_webp.DecodeOptions{Format: simple_webp.PixelFormatYCbCr})
```

Lossy stills hand back the decoder's `*image.YCbCr` without the YUV to RGB
conversion. Lossless bitstreams, alpha planes and animations have no YCbCr form
and return `ErrUnsupported`.

### Encode with metadata

```go
err := simple_webp.Encode(out, img, &simple_webp.EncodeOptions{
    ICCP: iccProfile,
    EXIF: exifPacket,
    XMP:  xmpPacket,
})
```

The metadata turns into a flagged `VP8X` plus the chunks in container order; an
encode without metadata stays byte identical to before. `LossyOptions` carries
the same three fields.

### Lossy + alpha, and animation

```go
err := simple_webp.EncodeLossy(out, img, &simple_webp.LossyOptions{
    Quality:      80,
    FilterLevel:  20,              // VP8 loop filter 0..63; 0 derives it from the quality
    TargetBytes:  0,               // >0: pick the quality closest to a size
    AlphaFilter:  simple_webp.ALPHFilterGradient,
    Segment:      true,            // per-segment quantisation, can only shrink the file
})
```

A transparent input is written as `VP8X`(alpha) + `ALPH` + `VP8 `; the alpha plane
is lossless. Animations are written from a canvas and a frame list:

```go
err := simple_webp.EncodeAnimation(out, &simple_webp.Animation{
    CanvasWidth: 320, CanvasHeight: 240,
    LoopCount: 0,
    Frames: []simple_webp.Frame{{Image: frame, Duration: 100, Blend: true}},
}, &simple_webp.AnimationOptions{Lossy: true})
```

### Build or edit a container

```go
w := simple_webp.NewWebp(0, 0)
w.SetImage(img, &simple_webp.ImageOptions{Lossy: true})
_ = w.AddFrame(frame)          // animations: append a frame
_ = w.RemoveFrame(0)           // …and drop one
w.InvalidateCache()            // after mutating parsed structs directly
out, err := w.MarshalBytes()
```

`AddFrame` and `RemoveFrame` are serialized with frame readers (`FrameAt`,
`Frames`, `FrameIndex`, `AnimationInfo`, `Image` and `At`) by the container's
read-write lock, so those calls may run concurrently. Direct mutation of the
exported structs still needs external synchronization; call `InvalidateCache`
after changing pixels.

### Animation

```go
frames, durations, err := w.Frames(0) // 0 = default pixel budget (1<<27)
for i, f := range frames {
    log.Println(i, durations[i], f.Bounds())
}
```

`Frames` rejects a canvas larger than the pixel budget with `ErrImageTooLarge`,
and because it returns every frame at once it also bounds `canvas pixels ×
frames` through `FrameOptions.MaxTotalPixels`; `FramesWith(FrameOptions{...})`
sets both, and the canvas is checked before any pixel buffer is allocated.

To take one frame by number, address it directly:

```go
frame, duration, err := w.FrameAt(20, simple_webp.FrameOptions{})
img, err := w.ToImageWith(simple_webp.DecodeOptions{Frame: 20})
index, err := w.FrameIndex() // metadata and bitstream offsets, no pixels
```

`ANMF` frames are scanned while the container is parsed, so the index (`X`/`Y`,
size, duration, blend/dispose, VP8 vs VP8L, alpha, and the absolute offset and
length of the `VP8`/`VP8L` and `ALPH` payloads) is available without decoding
pixels. `FrameIndex` describes the stream that was parsed: frames added after
parsing report offset 0, and offsets are not rewritten for later edits.

`FrameAt` and `DecodeOptions{Frame}` use a direct path when the frame covers the
whole canvas (`X=Y=0`, frame size equals canvas) and `Blend=false`: only that
frame's bitstream is decoded, because it overwrites every canvas pixel. For
partial rectangles, blending, alpha compositing, and dispose they fall back to
the sequential path, producing the same pixels as `Frames`. `FrameAt` still
charges `MaxTotalPixels` over the first `i+1` frames. Each frame decoder's
pixel budget is the smallest of the caller's budget, the canvas pixels and the
frame header's declared pixels. The VP8/VP8L dimensions must equal the ANMF
header; a mismatch or an over-budget frame is rejected before any pixel buffer
is allocated. The VP8X animation flag (`HasAnimation`) is authoritative for
every animation entry point; stray ANMF chunks without that flag are not
treated as an animation.

The index is in memory only: no custom chunk is written, so browsers and other
standard WebP readers still play the file as a normal animation. Frame
selection is a reader-side operation (Go, the WASM reader, or a server-side
extraction), not something an HTML `<img>` can do for a single frame. Dynamic
WebP has no per-frame EXIF/XMP; per-frame business metadata belongs in a
sidecar.

### Encode

```go
err := simple_webp.Encode(out, img, &simple_webp.EncodeOptions{
    Lossless: true,
    Method:   2, // 0 no transforms / 1 +color cache+distance codes+predictor race / 2 +color transform+cost based LZ77
})
```

Lossy output goes through the VP8 encoder:

```go
err := simple_webp.EncodeLossy(out, img, &simple_webp.LossyOptions{
    Quality: 80, // 0 (smallest) .. 100 (best); 0 means the default, 75
})
```

A transparent input makes the lossy encoder write the extended format
(`VP8X` with the alpha flag, `ALPH`, `VP8 `) with a lossless alpha plane; use
`EncodeBytes` when you want lossless pixels instead.

The lossy encoder chooses its modes by rate distortion. Every candidate mode
is predicted, transformed and quantized, and the candidates are scored on the
distortion of the reconstruction plus lambda times the number of bits their
tokens take; the cheapest one wins. The candidates are ranked by their absolute
prediction error first, and only the cheapest ones are scored in full: two of
the four 16×16 modes, and four of the ten 4×4 modes, which fall back to the
single cheapest one when its error is already below a flatness threshold. The
luma of a macroblock is either one 16×16 mode or sixteen 4×4 modes, whichever
comes out cheaper, and the chroma uses one of the four 8×8 modes. On a set of
five test images the size at matched PSNR drops by 6.7% against plain SAD mode
selection (a 320×240 photo −3%, a smooth gradient −14%, a sharp synthetic image
−38%, noise −0%).

### Custom chunks

The same extension point as simple-png:

```go
type myChunk struct{ Data []byte }

func (c *myChunk) ChunkName() simple_webp.FourCC { return simple_webp.FourCC("ABCD") }
func (c *myChunk) Parse(chunk *simple_webp.RawChunk) error { c.Data = chunk.Data; return nil }
```

## WebAssembly (WASM): decode WebP in the browser and Node

`wasm/` is a **decoder only** WebAssembly (WASM) build: a WebP decoder for the
browser and Node.js that turns a WebP byte stream into RGBA pixels ready for
`<canvas>`, with no libwebp, no cgo and no re-encoding. Encoding is out of
scope.

- Build: `wasm/build.ps1` (Windows) or `wasm/build.sh`; output is
  `wasm/example/main.wasm` plus a copied `wasm_exec.js`.
- JS API (installed on the global object by `wasm.Register()`):
  - `webpDecode(bytes) -> { width, height, hasAlpha, hasAnimation, rgba }`
    (returns `{ error }` on failure; first frame for animations)
  - `webpDecodeFrames(bytes) -> [ { width, height, duration, rgba }, … ]`
    (all animation frames at canvas size; a still image yields one frame)
  - `webpDecodeFrame(bytes, index) -> { width, height, duration, rgba }`
    (one animation frame by zero-based index; a still image accepts index 0)
  - `webpFrameIndex(bytes) -> [ { x, y, width, height, duration, blend,
    dispose, lossless, hasAlpha, dataOffset, dataLength, alphaOffset,
    alphaLength }, … ]` (per-frame metadata and bitstream offsets in the parsed
    stream, no pixel decode; a still image is an error)
  - `webpInfo(bytes) -> { width, height, hasAlpha, hasAnimation, hasICC,
    hasEXIF, hasXMP, frameCount }` (no pixel decode; VP8X flags + frame count)
  - `bytes` may be a `Uint8Array` or `ArrayBuffer`; `rgba` is a straight-alpha
    `Uint8Array` that must be consumed synchronously (Go-managed memory). Any
    other JS type returns `{ error }` without throwing or killing the instance.
- Decoding covers the full extended format: VP8X alpha (lossless and lossy
  `VP8X+ALPH`), animation (`VP8X+ANIM+ANMF`), and the ICC/EXIF/XMP metadata
  flags. Full demo: `wasm/example/index.html` and `wasm/README.md`.

## Layout

```
webp.go        Webp struct / ParseWebp / chunk consumption & in-order snapshot
riff.go        RIFF primitives: FourCC, little-endian lengths, padding, R/W
chunk.go       VP8X / VP8 / VP8L / ALPH / ANIM / ANMF / ICCP / EXIF / XMP
strict.go      spec MUST validation behind ParseOptions.Strict
edit.go        NewWebp / SetImage / AddFrame / RemoveFrame / InvalidateCache
writer.go      WriteTo / MarshalBytes (in-order write back, lengths & padding recomputed)
container_write.go  RIFF assembly shared by the encoders
decode.go      ToImage / ToImageWith / lossy & lossless dispatch / YCbCr output
alpha.go       ALPH inflate, alpha row-filter inverse transform, compositing
alpha_encode.go  ALPH payload: filtering and VP8L compression of alpha
animation.go   ANMF frame compositing (blend / dispose), FrameAt fast path / FrameIndex / AnimationInfo
animation_encode.go  animation writer (VP8X + ANIM + ANMF)
vp8.go         VP8 → NRGBA (9:3:3:1 fancy upsampling + fixed-point BT.601)
image.go       image.RegisterFormat / Decode / DecodeConfig / image.Image
encode.go      image.Image → VP8L → RIFF
encode_lossy.go  image.Image → VP8 (+ ALPH) → RIFF
internal/vp8/  VP8 lossy decoder + encoder (bool coder, prediction, IDCT, loop filter, RD mode decision, rate control, segment quantisation)
internal/vp8l/ VP8L lossless decoder + encoder (bitstream, Huffman, LZ77, transforms, colour cache, colour transform, meta-Huffman)
testdata/      fixtures generated against libwebp (.webp + .rgba references)
```

## Correctness

Fixtures are all generated by libwebp (Pillow) and compared pixel by pixel:

- lossless: gradients, random noise, palette, text, alpha, checkerboard, 1×1, 320×240
- lossy: smooth, sharp edges, noise, with alpha
- real data: 6778×6028 satellite image, 400×300 photo crop
- animation: 3 frames

**VP8/VP8L decode produces YUV/ARGB planes byte-identical to the reference
implementation** (loop filter and animation compositing included), and the
**final RGBA output is pixel-identical to libwebp** (fancy upsampling and
fixed-point BT.601 included). Encoded files (lossy, lossless, segmented, alpha
and high-quality q90) are validated three ways: decoding with this library,
strict container validation, and a cross-decode against libwebp through Pillow
12.2.0 — both decoders yield byte-identical RGBA.

## Benchmark

End-to-end comparison against **Pillow 12.2.0 / libwebp 1.6.0**, measured on
2026-12-30 with the `asm` branch (x86 code at commit `2185b34`; the x86 codec
path is unchanged since). Workload: four 5568×5568 RGB night-satellite images
(`advis`, `aerowaves`, `nightvis`, `thunderstorm`) and a 1281×721 crop of
`aerowaves`. Every number is the mean of three alternating Go / Pillow rounds
on one machine and the same physical core (Go runs with `GOMAXPROCS=1`).
`Speedup = Pillow mean ÷ Go mean`; above 1 means Go is faster. The measurement
harness, per-round data and the fifth host (Ryzen 9 3950X, measured under
background load) are in [`docs/benchmark-report.md`](docs/benchmark-report.md).

### Single-core benchmark (Ryzen 9 5950X, Zen3, AVX2, Linux)

| Benchmark | Go | Pillow (libwebp) | Speedup | Output (Go / Pillow) |
|---|---:|---:|---:|---:|
| Encode lossy, q75 (4 images) | **1233.9 ms** | 1436.6 ms | **1.16×** | 7,263,274 / 6,943,000 B (+4.6%) |
| Encode lossy, q50 (aerowaves) | 1410.1 ms | 1485.9 ms | 1.05× | 2,102,176 / 2,093,478 B (+0.4%) |
| Encode lossy, q90 (aerowaves) | 3929.4 ms | 6132.2 ms | 1.56× | 6,738,958 / 6,871,180 B (−1.9%) |
| Encode lossless, Method 1 (4 images) | 3622.1 ms | 4904.6 ms | 1.35× | 108,996,866 / 111,668,836 B (−2.4%) |
| Decode lossy (4 images) | 293.5 ms | 360.6 ms | 1.23× | — |
| Decode lossless (4 images) | 449.3 ms | 549.6 ms | 1.22× | — |
| Encode lossy, q75 (1281×721 crop) | 17.3 ms | 23.9 ms | 1.39× | 10,242 / 8,946 B (+14.5%) |
| Encode lossless, Method 1 (1281×721 crop) | 33.5 ms | 11.6 ms | 0.35× | 56,750 / 309,270 B (−81.7%) |

The 4-image rows report per-image mean times and total output over the four
images; the 1281×721 rows are the single crop. Parentheses give Go relative
to Pillow.

### Single-core speedup across machines (Pillow ÷ Go, >1 = Go faster)

| Benchmark | Ryzen 9 5950X (Zen3, AVX2) | Xeon E5-2682 v4 (Broadwell, AVX2) | Xeon Gold 6230 (AVX-512) | Ryzen 7 7840HS (Zen4, Windows) |
|---|---:|---:|---:|---:|
| Encode lossy q75 (4 images) | 1.16 | 1.17 | 1.11 | 2.73 |
| Encode lossy q50 (aerowaves) | 1.05 | 1.08 | 1.02 | 2.50 |
| Encode lossy q90 (aerowaves) | 1.56 | 1.56 | 1.51 | 4.02 |
| Encode lossy q75 (1281×721) | 1.39 | 2.63 | 1.43 | 3.14 |
| Encode lossless Method 1 (4 images) | 1.35 | 1.52 | 1.42 | 1.68 |
| Encode lossless Method 1 (1281×721) | 0.35 | 1.15 | 0.46 | 0.79 |
| Decode lossy (4 images) | 1.23 | 1.22 | 1.10 | 1.91 |
| Decode lossless (4 images) | 1.22 | 1.34 | 1.22 | 1.71 |

### Multi-core

Two modes, both on `aerowaves` 5568×5568, Go against Pillow:

1. **Single process, all cores**: Go leaves `GOMAXPROCS` at its default (all
   logical CPUs); Pillow runs one process (libwebp is single-threaded inside
   Pillow).
2. **Eight independent one-core jobs**: one process per job on eight distinct
   physical cores. Wall time runs from launching all eight to the last exit;
   the Go jobs pin a core and set `GOMAXPROCS=1`.

| Host | Workload | Go single core | Go multi-thread | Pillow single process | Go scaling | Speedup (Pillow ÷ Go) |
|---|---|---:|---:|---:|---:|---:|
| Ryzen 9 5950X | lossy q75 | 1549.9 ms | 1553.8 ms | 1704.1 ms | 1.00× | 1.10× |
| Xeon E5-2682 v4 | lossy q75 | 3971.5 ms | 3984.8 ms | 4202.2 ms | 1.00× | 1.05× |
| Xeon Gold 6230 | lossy q75 | 3473.0 ms | 3482.0 ms | 3568.4 ms | 1.00× | 1.02× |
| Ryzen 7 7840HS¹ | lossy q75 | 1654.0 ms | 1597.0 ms | 4160.7 ms | 1.04× | 2.61× |
| Ryzen 9 5950X | lossless Method 1 | 2235.8 ms | 1200.8 ms | 2409.7 ms | 1.86× | 2.01× |
| Xeon E5-2682 v4 | lossless Method 1 | 5325.0 ms | 2754.0 ms | 5918.6 ms | 1.93× | 2.15× |
| Xeon Gold 6230 | lossless Method 1 | 4521.8 ms | 2514.2 ms | 5118.5 ms | 1.80× | 2.04× |
| Ryzen 7 7840HS¹ | lossless Method 1 | 2335.0 ms | 1374.2 ms | 3225.7 ms | 1.70× | 2.35× |

| Host | Workload (8 jobs) | Go wall | Pillow wall | Speedup (Pillow ÷ Go) | Go parallel efficiency |
|---|---|---:|---:|---:|---:|
| Ryzen 9 5950X | 8 × lossy q75 | 1819.0 ms | 1856.2 ms | 1.02× | 0.92 |
| Xeon E5-2682 v4 | 8 × lossy q75 | 4142.4 ms | 4151.6 ms | 1.00× | 1.00 |
| Xeon Gold 6230 | 8 × lossy q75 | 3696.7 ms | 3712.2 ms | 1.00× | 1.00 |
| Ryzen 7 7840HS¹ | 8 × lossy q75 | 2014.8 ms | 5871.2 ms | 2.91× | 0.86 |
| Ryzen 9 5950X | 8 × lossless Method 1 | 4029.7 ms | 4275.2 ms | 1.06× | 0.61 |
| Xeon E5-2682 v4 | 8 × lossless Method 1 | 6234.7 ms | 9215.3 ms | 1.48× | 0.93 |
| Xeon Gold 6230 | 8 × lossless Method 1 | 6300.2 ms | 8905.2 ms | 1.41× | 0.77 |
| Ryzen 7 7840HS¹ | 8 × lossless Method 1 | 4597.7 ms | 10741.1 ms | 2.34× | 0.56 |

¹ 7840HS multi-core numbers come from the earlier same-code run (the `asm`
re-run covered only its single-core suite); the x86 code path is identical.
The Ryzen 9 3950X ran under background load (loadavg 26–39); its data is in
the benchmark report. Go's lossy encoder gains nothing from threads inside
one process (inner loops are mostly serial), its lossless encoder does (two
transform candidates, residual stripes); eight one-core processes scale close
to linearly for lossy. Parallel efficiency = single-core mean ÷ per-job mean.

### Compression and quality

| Case | Go bytes | Pillow bytes | Go vs Pillow |
|---|---:|---:|---:|
| Encode lossy q75, `advis` | 1,936,466 | 1,828,720 | +5.9% |
| Encode lossy q75, `aerowaves` | 3,105,992 | 3,052,208 | +1.8% |
| Encode lossy q75, `nightvis` | 1,057,762 | 975,360 | +8.4% |
| Encode lossy q75, `thunderstorm` | 1,163,054 | 1,086,712 | +7.0% |
| Encode lossy q75, 4 images | 7,263,274 | 6,943,000 | +4.6% |
| Encode lossy q50, `aerowaves` | 2,102,176 | 2,093,478 | +0.4% |
| Encode lossy q90, `aerowaves` | 6,738,958 | 6,871,180 | −1.9% |
| Encode lossless Method 1, 4 images | 108,996,866 | 111,668,836 | −2.4% |
| Encode lossy q75, 1281×721 crop | 10,242 | 8,946 | +14.5% |
| Encode lossless Method 1, 1281×721 crop | 56,750 | 309,270 | −81.7% |

- Quality: on `aerowaves` at q75 the Go PSNR is 33.404 dB vs libwebp 33.33 dB
  (0.08 dB below the previous Go baseline); q90 is 36.13 dB. Lossless
  bitstreams are bit-identical to the previous release.
- At q75 the lossy output is 1.8–8.4% larger per image than libwebp, 4.6% in
  total; at q90 it is 1.9% smaller.
- The 1281×721 lossless row is the one case where Go is slower on most hosts:
  Go Method 1 runs two full predictor/plain candidates and several colour-cache
  estimates (serial under `GOMAXPROCS=1`), while Pillow's `lossless=True,
  method=0` is libwebp's fastest, weakest setting — its file is 5.4× larger on
  that crop. `GOMAXPROCS=16` or Method 0 makes the small crop faster again; the
  report has the measured trade-off.

### Before and after the `asm` optimisations (Ryzen 9 5950X, single core)

| Benchmark | Before (vs Pillow) | After (vs Pillow) | Go time before → after |
|---|---:|---:|---:|
| Encode lossy q75 (4 images) | 0.73× | 1.16× | 1942.9 → 1233.9 ms |
| Encode lossy q50 (aerowaves) | 0.67× | 1.05× | 2207.0 → 1410.1 ms |
| Encode lossy q90 (aerowaves) | fails (first partition over 19-bit limit) | 1.56× | — → 3929.4 ms |
| Encode lossless Method 1 (4 images) | 1.33× | 1.35× | 3667.3 → 3622.1 ms |
| Decode lossy (4 images) | 0.82× | 1.23× | 450.1 → 293.5 ms |
| Decode lossless (4 images) | 0.69× | 1.22× | 808.3 → 449.3 ms |

### Notes

- Compare speedups within a machine only. On Windows the Pillow lossy baseline
  is slower than on Linux, so the 7840HS lossy speedups (2.5–4.0×) overstate
  the gap; the Go times themselves are close to the Ryzen 9 5950X.
- E5-2682 v4 and Gold 6230 are shared hosts with background load; treat
  differences under ~5% as noise.
- ARM64 phone comparison against the libwebp 1.6.0 C API (not Pillow, different
  inputs): [`docs/arm-asm-vs-libwebp.md`](docs/arm-asm-vs-libwebp.md).
- Correctness regression and QEMU runs (arm64 NEON, riscv64 RVV):
  [`docs/test-report.md`](docs/test-report.md). Full benchmark write-up:
  [`docs/benchmark-report.md`](docs/benchmark-report.md).
- In-repo microbenchmarks: `go test -run XXX -bench .`.

## SIMD kernels

A VP8 decode ends with two per-pixel loops: the 9:3:3:1 "fancy" chroma
upsampling and the BT.601 YUV to RGBA conversion. Together they were about a
third of a 400×300 decode on the machine used for this series, so both now
dispatch to a per-architecture kernel while the original loops stay in the
tree as the reference implementation and as the fallback.

- the seam: `decodeBand` hands a whole row to `yuvRowToNRGBA`, and
  `upsampleChromaRow` keeps its signature but runs a kernel over the interior
  samples, leaving the two horizontally clamped ends to scalar code
- amd64: AVX2 behind a CPUID + XGETBV probe rather than behind `GOAMD64`, so a
  single binary still runs on any x86-64 machine (`yuvrgb_amd64.s`,
  `chroma_amd64.s`)
- wasm: SIMD128 written as raw WebAssembly stack instructions over v128 locals
  (`yuvrgb_wasm.s`, `chroma_wasm.s`); there is no runtime probe, the host
  decides whether SIMD128 exists
- arm64: NEON is part of the ARMv8-A baseline, so no runtime probe is needed.
  NEON kernels cover chroma upsampling (`chroma_arm64.s`), YUV to RGBA
  (`yuvrgb_arm64.s`), the VP8 4x4 transforms, SAD/SSE/residual, 16x16 SAD and
  the loop filter (`internal/vp8/{block,fdct,idct,filter}_arm64.s`),
  sixteen-coefficient quantisation (`internal/vp8/quant_arm64.s`), the VP8L
  decode transforms (inverse subtract-green, inverse colour transform,
  ARGB to NRGBA reorder and the predictor rows that do not depend on the left
  pixel; `internal/vp8l/{addgreen,argb_nrgba,color,predictor_row}_arm64.s`),
  the encoder-side VP8L predictor cost/residual kernels
  (`internal/vp8l/predictor_arm64.s`) and the VP8L bucket prefetch
  (`internal/vp8l/prefetch_arm64.s`)
- riscv64: RVV 1.0 behind a `riscv_hwprobe` check for the V extension, falling
  back to scalar code when it is absent. RVV kernels cover the row kernels
  (`yuvrgb_riscv64.s`, `chroma_riscv64.s`), the VP8 4x4 transforms,
  SAD/SSE/residual, 16x16 SAD, quantisation and the loop filter
  (`internal/vp8/{block,fdct,idct,quant,filter}_riscv64.s`), the VP8L decode
  transforms (`internal/vp8l/{addgreen,argb_nrgba,color,predictor_row}_riscv64.s`)
  and the encoder-side VP8L predictor cost/residual kernels
  (`internal/vp8l/predictor_riscv64.s`)
- `GOEXPERIMENT=simd` builds use the `simd/archsimd` kernels in
  `internal/vp8l/transform_simd.go`: the VP8L inverse subtract-green and inverse
  colour transforms dispatch between 512 and 256 bit vectors at run time.
  Default builds use `transform_nosimd.go`, where the inverse subtract-green
  transform still takes the AVX2 kernel in `addgreen_amd64.s` on amd64 and the
  inverse colour transform stays scalar
- every other target, and any build with `-tags purego`, keeps the scalar loops
  (or the scalar reference implementations)

| Kernel, 1920-pixel row | scalar | AVX2 (amd64) | SIMD128 (wasm) |
|---|---|---|---|
| `upsampleChromaRow` | 3.1 µs | 0.23 µs (13.6×) | 0.52 µs (18×) |
| `yuvRowToNRGBA` | 8.9 µs | 0.68 µs (13×) | 1.53 µs (14×) |

End to end, `photo_real.webp` (400×300) decodes in 0.88 ms instead of 1.11 ms
on amd64 (1.26×); under Node 22 the same file drops from 6.75 ms to 2.38 ms
(2.8×). The same dispatch covers the hot encoder kernels as well: the VP8 4x4
forward/inverse transforms, 4x4 SAD, SSE and residual, and the VP8L predictor
cost search and residual fill, with every kernel checked bit for bit against
its scalar reference. The VP8L predictor kernels additionally have an AVX-512
tier (`AVX512F + AVX512BW + AVX512DQ` probe, one 64-byte ZMM per 16-pixel row) selected
before AVX2; the 4x4 kernels stay on AVX2 because their blocks are only 16
bytes wide. The lossy encoder also quantises sixteen coefficients per call in
`internal/vp8/quant_amd64.s`, returning the nonzero bitmap along with the
levels; its NRGBA to YCbCr 4:2:0 conversion has an AVX2 path in `ycbcr_amd64.s`
(two rows of eight pixels per iteration, byte-identical to `rgbToYCbCrLimited`);
LZ77 prefetches hash bucket heads and packs a pixel tag into every hash
chain link. The lossy encoder has three more AVX2 kernels: the normal loop
filter (`internal/vp8/filter_amd64.s`, one kernel each for the horizontal and
vertical edge orientations over a 2/4/6 pixel band), a fused
residual+forward-transform+quantise kernel (`internal/vp8/fused_amd64.s`, one
call per 4x4 block during the search, with the three-step fallback elsewhere)
and the 8x8 sum of absolute differences used by the chroma pre-filter
(`internal/vp8/enc_sad8_amd64.s`). The VP8L decoder has three: the inverse
subtract-green transform (`internal/vp8l/addgreen_amd64.s`), the ARGB to
NRGBA reorder (`internal/vp8l/argb_nrgba_amd64.s`) and whole-run
reconstruction for predictor mode 11, Select
(`internal/vp8l/predict_mode11_amd64.s`).

Output is unchanged: the decode fixtures still compare pixel for pixel, and
`TestYUVRowMatchesScalar` / `TestChromaRowMatchesScalar` compare every kernel
against its scalar reference across row lengths 1..257 and chroma widths
1..48. `go test -bench 'YUVRow|ChromaRow'` reproduces the kernel numbers, and
`-tags purego` reproduces the scalar path on any machine.

## Known limitations

- `EncodeOptions.Lossless` is accepted but ignored: `Encode` always writes
  lossless (VP8L) and `EncodeLossy` is the lossy path. The flag cannot be honoured
  as it stands because its zero value is `false`, so every caller that never set
  it would silently switch to lossy
- **Lossy encoding is intra only.** The VP8 encoder picks its modes by rate
  distortion: every candidate goes through prediction, the forward transform
  and quantisation, and the candidates are scored on the quantised distortion
  plus the exact number of bits their tokens would take. The luma uses either
  one 16x16 mode or sixteen 4x4 modes, whichever is cheaper and the chroma uses
  8x8 modes. The loop filter and a target-size rate control are in; the rate
  control moves the global quantiser only, and `LossyOptions.Segment` adds
  per-segment steps on top (opt-in, and the encoder races the segmented and
  unsegmented plans so it can only shrink a file), so the size at a given
  quality still depends on the content. The quality to quantiser curve itself
  follows libwebp's, so a given `Quality` selects about the same step as the
  matching `cwebp -q`
- Lossy encoding runs twice: the first pass collects token statistics and the
  second encodes with probabilities adapted to them, which costs about 1.8x the
  time of a single pass. The mode search runs only in the first pass, the
  second reuses the modes it found. With `Segment` on, the encoder races three
  plans (unsegmented, regular step, double step), so it costs up to three
  times that again
- The rate distortion search is what makes the encoder slow: every macroblock
  scores its 16x16 and 4x4 luma candidates and its chroma candidates, and each
  candidate runs prediction, the forward transform, quantisation and
  reconstruction. Candidates are pre-filtered and pruned by SAD first, but the
  search is still the main cost
- Lossless encoding runs several variants and keeps the shortest stream: from
  Method 1 it encodes with and without the predictor (the predictor pays off on
  content whose residuals repeat but can break the exact repetition the LZ77
  relied on), and Method 2 also races the colour transform, tries meta-Huffman
  groups and re-picks the LZ77 matches by bit cost, so Method 2 costs several
  times Method 1; the container tests only assert the decoded pixels, not the
  exact bytes. The variants run in parallel goroutines, and inside a variant the
  predictor mode search and the colour cache candidate estimates are split
  across cores as well, so a single `Encode` call uses several cores (capped at
  8 workers per stage)
- The meta-Huffman implementation uses two groups of 16×16 blocks clustered by
  their symbol histograms. It wins on content whose regions use different symbol
  sets, but with the Method 2 predictor a single tree set usually wins, in which
  case the stream is left unchanged
- `ALPH` `preprocessing=1` (level reduction) is passed through as-is, without
  the reference dithering; cwebp does not produce that mode by default. The
  encoder writes `preprocessing=0` and does not quantise alpha at all
- Lossless Huffman decodes through lookup tables (an 8 bit root table plus 7 bit
  secondary tables) and falls back to the bit-by-bit walk only for short
  windows, invalid entries or a truncated stream; both paths agree on the
  symbol, error and consumed bits (`m18_huffman_table_test.go`)
- `DeleteRawChunk` reports how many chunks it removed but not why a removal was
  refused: 0 means either no chunk of that type was present or the removal would
  have left the file invalid
- `DeleteRawChunk` cannot report an error because its signature returns an int;
  a refused removal therefore looks like "nothing removed"
- **WebP contains no VP9**: WebP's two codecs are VP8 (lossy, `VP8 ` chunk)
  and VP8L (lossless, `VP8L` chunk). VP9 is a different codec used in
  WebM/Matroska containers and unrelated to this library

## Roadmap

The lossy encoder is intra only by design, and the WebP bitstreams themselves are
conformant: the VP8 and VP8L encoders produce streams that an independent
decoder (`golang.org/x/image`, a port of libwebp) reproduces sample for sample.
What is left between this library and `cwebp` is listed below, ordered by
"how much it costs to fix" versus "how much it buys".

The quality to quantiser curve now follows libwebp's — a piecewise linear map
followed by a cube root — so a given `Quality` buys roughly the same step as the
matching `cwebp -q`. On a smooth 320×240 test image the same quality setting now
reaches about 1.5–3.7 dB more PSNR than the old linear rule did; both paths meet
at quality 100.

`LossyOptions.Segment` adds per-segment quantization on top: the frame is split
into four segments by macroblock activity and the flat side is quantised one or
two steps coarser while busy regions keep the base step. The encoder races the
unsegmented, regular-step and double-step plans and keeps the smallest stream,
so the option can only shrink a file, never grow it. The gain is content
dependent — flat regions are skipped outright by this encoder and gain nothing,
so the win shows on low amplitude texture (about 5 % on the noise fixture,
nothing on pure gradients).

| # | Item | Where it stands | Plan |
|---|---|---|---|
| 1 | **Cost model for token probability updates** | `adaptTokenProb` uses a flat 12 bit gain threshold and never looks at `tokenUpdateProb`. About 40 % of the table entries carry an update probability of 255, which RFC 6386 §13.5 marks as "never updated"; signalling those costs ~16 bits, not the ~9 the model assumes, so an update can end up making the stream larger | Price the signalling per entry, as libwebp does in `enc/frame_enc.c` |
| ~~2~~ | ~~**First partition size overflow**~~ | **Done.** `checkFirstPartition` rejects a first partition larger than `1<<19-1` with `ErrTooLarge` before writing the frame tag (`internal/vp8/encode.go`) | — |
| ~~3~~ | ~~**`LossyOptions.Sharpness`**~~ | **Done.** The field is exposed with cwebp's 0-sharpest / 7-least-sharp meaning, validated in 0..7, and shared by still and animation lossy encodes | — |
| ~~4~~ | ~~**Animation encoder ignores `AlphaFilter`**~~ | **Done.** Lossy animation frames now use every `LossyOpt` field: alpha filter/compression, filter level, simple filter, sharpness, segment and target size | — |
| ~~5~~ | ~~**Animation `Duration` overflow**~~ | **Done.** `EncodeAnimationBytes` rejects durations outside 0..`1<<24-1` before writing `ANMF`; the boundary value round-trips | — |
| ~~6~~ | ~~**VP8L colour indexing alpha**~~ | **Done.** The packed index image is written with alpha 255, matching the spec and libwebp | — |
| ~~7~~ | ~~**Duplicate VP8L transforms**~~ | **Done.** The decoder rejects a repeated transform type as a bad bitstream | — |
| ~~8~~ | ~~**VP8L two dimensional distance codes**~~ | **Done.** The encoder maps distances to the 120 entry neighbourhood codes (via an inverse of the decoder's table), so a one pixel distance takes the one bit code instead of the ~10 bit linear code; the plane code is also what the LZ77 cost model prices | — |
| 9 | **More Huffman groups and better clustering** | The meta prefix codes use two groups; libwebp clusters into more groups and also handles the mixed photo/text case that way | Cluster into more groups |
| 10 | **Animation frame differencing** | Every animation frame is encoded in full: there is no frame rectangle cropping and no inter-frame differencing | Add differencing and minimisation, as in libwebp's `WebPAnimEncoder` |
| 11 | **Multi-token partitions** | The frame still uses a single residual partition, which limits decoder parallelism but not size | Emit more than one partition |
| ~~12~~ | ~~**arm64 NEON kernels**~~ | **Done.** NEON versions of the decode row kernels (YUV to RGBA, chroma upsampling), the VP8 4x4 transforms, SAD/SSE/residual, 16x16 SAD, sixteen-coefficient quantisation, the VP8L predictor cost/residual kernels and the bucket prefetch (`*_arm64.s`, no runtime probe) | — |
| ~~13~~ | ~~**riscv64 RVV kernels**~~ | **Done.** RVV 1.0 versions of the decode row kernels (YUV to RGBA, chroma upsampling), the VP8 4x4 transforms, SAD/SSE/residual, 16x16 SAD, quantisation and the VP8L predictor cost/residual kernels (`*_riscv64.s`, V extension probed via `riscv_hwprobe`, scalar fallback without it) | — |

The kernels that are still amd64-only: the lossy loop filter, the fused kernel
and the 8x8 SAD, the NRGBA to YCbCr path in `ycbcr_amd64.s`, and the VP8L
inverse subtract-green transform, ARGB to NRGBA reorder and predictor mode 11.

On the performance side the remaining work is measured, not speculative. A
CPU profile of a 451×451 textured q=75 encode puts `predict4` at about 14%,
`buildMacroblock` at about 12%, `sadBlock4` at about 9% and `quantize` at about
8%, with the serial token writer around 10%. `buildMacroblock` used to re-run
prediction, the forward transform, quantisation and reconstruction after the
rate-distortion search had already computed the winning block. The first pass
now keeps the winner's levels and reconstructed pixels and skips that rebuild;
the 12% profile figure overstated the gain because most of the block cost is
prediction and IDCT, which the search already pays for. Same-machine interleaved
A/B on a 640×480 q=75 encode measures about 4–5% median improvement, and
`TestReuseSearchLevelsMatchesRecompute` checks that both paths write identical
bytes across flat, gradient, edge and noise inputs at several qualities, sizes,
segment settings and target sizes.
On amd64 the hottest per-block kernels now have AVX2 versions behind the same
CPUID probe (`fdct_amd64.s`, `idct_amd64.s`, `block_amd64.s`): the 4x4 forward
and inverse transforms, the 4x4 SAD and SSE and the residual; in the VP8L
encoder the 16x16 interior predictor cost search and residual fill are AVX2 too
(`internal/vp8l/predictor_amd64.s`), and the hash bucket head is prefetched in
LZ77. `predict4` stays pure Go and the colour conversion has its AVX2 path in
`ycbcr_amd64.s`; arm64 has NEON for the VP8 4x4 transforms, SAD/SSE/residual,
the quantiser and the VP8L predictor kernels, while wasm keeps scalar DCT. Every kernel has a
scalar reference and a test comparing the two bit for bit (plus a full-bitstream
equality test for the lossy kernels). Single-frame wavefront parallelism is
possible in principle — macroblocks on the same `x+y` diagonal are independent —
but the shared `encoder` scratch state makes it the largest refactor here. Amdahl's limit with the current 90/10 split is about 5× on ten cores, not
the 3–4× (70/30) quoted in `fix/fix4.md`; that document's §4/§8/§9 numbers and
its "SIMD absent" claim are stale and should be read against this section.

A few further libwebp capabilities are private to it and are not part of the
WebP bitstream, so the spec does not ask for them: `-near_lossless` source
pre-filtering, `-alpha_q` lossy alpha, `-sns` spatial noise shaping, `-pass`
multi-pass optimisation, `-partition_limit` and `-mt` multi-threading. On the
decode side the library streams the container from any `io.Reader`
(`DecodeWebp`) and can decode into a caller buffer (`DecodeInto`), but it has
no append-driven incremental decoder (libwebp's `WebPIDecoder`) and no scaled
or cropped decode yet.

## Safety / pixel budget

To guard against decompression bombs (test data includes a few-dozen-byte
malformed file claiming 16383×16383), every decode path checks the pixel
budget **after reading the header and before allocating pixel buffers**:

- `DecodeOptions.MaxPixels` (default `1<<27` ≈ 134M pixels ≈ 512 MB ARGB) is
  forwarded to `vp8.DecodeLimit` / `vp8l.DecodeARGBLimit`; exceeding it
  returns `ErrTooLarge` / `ErrImageTooLarge`
- a chunk payload is streamed into a growing buffer instead of being allocated
  from its declared length, so a tiny file whose only chunk claims 1 GB fails
  without that allocation; a chunk that promises more data than the stream
  holds is an error rather than a silent end of stream
- `ParseOptions.MaxChunkSize` (default `1<<30`) tightens the per-chunk cap for
  untrusted input; the nested sub-chunks inside an `ANMF` are bound by it too
- data after the RIFF File Size is ignored, as the spec allows; `verifySize`
  still rejects a stream whose size field does not match the actual length
- `Frames` checks the VP8X canvas against the budget before allocating it and
  bounds the total `canvas × frames` pixels, so a 16383×16383 canvas carrying a
  1×1 frame is rejected without the allocation
- `Frames`/`FrameAt` also cap every frame decoder at the smallest of the caller
  budget, the canvas pixels and the ANMF-declared frame pixels, and check the
  VP8/VP8L header dimensions against the ANMF header before allocating: a
  16×16 canvas cannot be made to allocate a 11584×11584 frame plane
- covered by `TestToImageWithDefaultBudget` and single-worker fuzzing: the
  worst-case bogus header is rejected with zero allocations, no OOM

Tighten the budget yourself, e.g. trust only small images:

```go
img, err := w.ToImageWith(simple_webp.DecodeOptions{MaxPixels: 4096 * 4096})
```

## Testing

```bash
go test ./...                 # unit tests + pixel-by-pixel fixture comparison
go test -tags purego ./...    # scalar kernels only (as on a machine without SIMD)
go test -run XXX -bench .     # benchmarks
go test -fuzz FuzzParseWebp   # fuzz (goal: no panic, no OOM)
```

`SW_LEGACY_REUSE=1 go test -bench BenchmarkEncodeLossyVGA ./internal/vp8` runs
the pre-optimisation encoder path for an A/B against the current one; the
equivalence test toggles the same switch in-process and compares the bytes.

The `internal/vp8` plane-level tests and `bench_test.go` use
`golang.org/x/image` as a comparison oracle — test-only, never a runtime
dependency.

## References

- [WebP Container Specification](https://developers.google.com/speed/webp/docs/riff_container)
- [WebP Lossless Bitstream Specification](https://developers.google.com/speed/webp/docs/webp_lossless_bitstream_specification)
- [RFC 6386 - VP8 Data Format and Decoding Guide](https://www.rfc-editor.org/rfc/rfc6386)
- The constant tables (coefficient probabilities, prediction-mode
  probabilities, dequantization tables) come from RFC 6386 / the WebP specs;
  the implementation is behavior-aligned with libwebp (fancy upsampling,
  fixed-point BT.601 coefficients, edge-pixel conventions).
- [`docs/optimization-log.md`](docs/optimization-log.md): the encode/decode
  optimization log (stages 0–13: mechanisms, trade-offs and measurements,
  including the current performance numbers)
- [`docs/lossy-optimization-guide.md`](docs/lossy-optimization-guide.md):
  maintainer guide to the lossy encoder changes
- [`docs/test-report.md`](docs/test-report.md): the `asm` branch test
  report (static checks, three host builds, cross-architecture builds and
  QEMU runs, decode coverage matrix)
- [`docs/benchmark-report.md`](docs/benchmark-report.md): the benchmark
  report against Pillow 12.2.0 / libwebp 1.6.0 (single-core, multi-thread
  single-process and 8-core throughput; lossy q50/q75/q90, lossless and
  decode on five hosts, plus the ARM64 phone comparison)

---

## Acknowledgements

Thanks to **[Tencent WorkBuddy](https://cloud.tencent.com/product/workbuddy)**
for the free quota of the **Step 5 Preview** model that made this project
possible.

The Go gopher was designed by [Renee French](https://reneefrench.blogspot.com/) and is
licensed under [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). The logo in
[`docs/logo.svg`](docs/logo.svg) is a derivative work based on that design.
