<p align="center">
  <img src="docs/logo.svg" width="180" alt="戴红围巾、抱着相框的 Go gopher">
</p>

# simple-webp

纯 Go 的 **WebP 解码 + 编码** —— VP8 有损、VP8L 无损、ALPH 透明通道、动画。
无 cgo、不依赖 libwebp：编解码全部自己实现，输出标准 `image.Image`
（已注册 `image.RegisterFormat`），唯一的第三方模块是 `github.com/pkg/errors`（仅用于错误包裹）。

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

[English](./README.md) | **简体中文**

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

- **字节级回写**：解析 → 编辑（`SetImage` / `AddFrame` / `AddRawChunk` /
  `DeleteRawChunk`）→ 写回；未知 chunk 与未改动的像素原样保留，ICCP/EXIF/XMP 等
  元数据只是搬运、绝不重编码图像数据。
- **编解码完整**：VP8 / VP8L / ALPH / 动画解码，外加带 loop filter、目标体积码率控制、
  逐段量化、color transform、color cache、meta-Huffman 分组与动画输出的编码器。
- **WebAssembly（WASM）**：同一套解码器编译成 WASM，浏览器与 Node.js 都能用——
  把 WebP 解成 `<canvas>` 可用的 RGBA，不需要 libwebp、不需要 cgo（`wasm/`）。
- **需要时可严格**：`ParseOptions.Strict` 校验容器规范的 MUST（chunk 顺序、VP8X 必须最前、
  保留位、画布与帧矩形、标志与实际数据一致）；默认仍宽松。

> [!NOTE]
> 🚀 **首次发版，灰度测试中。** 有任何问题或建议，欢迎提 [issue](https://github.com/knoweather/simple-webp/issues)！

架构与 [simple-png](https://github.com/knoweather/simple-png) 保持一致：
chunk 化、原始字节保留、可字节级回写。

## 支持范围

| 能力 | 状态 | 说明 |
|---|---|---|
| RIFF/WEBP 容器 | ✅ | `VP8 `/`VP8L`/`VP8X`/`ALPH`/`ANIM`/`ANMF`/`ICCP`/`EXIF`/`XMP `，含 padding |
| 严格解析 | ✅ | `ParseOptions.Strict` 校验规范 MUST（chunk 顺序、VP8X 必须最前、VP8X/ALPH/ANMF 保留位、画布面积、帧矩形、只能有一个图像数据块、VP8X 标志与实际数据一致、VP8L 不带 ALPH、填充字节为 0）；默认仍宽松 |
| VP8L 无损解码 | ✅ | 4 种变换（predictor/color/subtract-green/color-indexing）、meta-Huffman、LZ77、color cache |
| VP8 有损解码 | ✅ | bool 解码器、关键帧头、分区、系数树、16x16/8x8/4x4 预测、WHT+IDCT、loop filter |
| ALPH 透明通道 | ✅ | 未压缩（3 种行滤波）与 VP8L 压缩两种 alpha |
| 动画 | ✅ | `ANIM`/`ANMF`，dispose/blend 合成；`FrameIndex` 不解码像素给出逐帧元数据与码流偏移/长度；整画布且不混合的帧由 `FrameAt`/`DecodeOptions{Frame}` 直接解码 |
| image 接口 | ✅ | `ToImage()`、`*Webp` 实现 `image.Image`、`image.RegisterFormat("webp", ...)`；有损图可输出 `PixelFormatYCbCr`；`DecodeWebp` 直接从 `io.Reader` 解码，`DecodeInto` 可复用调用方缓冲 |
| 元数据编辑 | ✅ | 追加 `ICCP`/`EXIF`/`XMP ` 后回写，**不重编码像素**，未改动时字节级还原；新 chunk 按类型落到规范位置 |
| 容器编辑 | ✅ | `NewWebp` + `SetImage` 从零构造，`AddFrame`/`RemoveFrame` 编辑动画，`DeleteRawChunk` 删已消费 chunk，`InvalidateCache` 清解码缓存 |
| VP8L 无损编码 | ✅ | 色彩索引 / subtract-green / predictor / **颜色变换** / **颜色缓存**（cache_bits 按估算挑选） / **meta-Huffman 分组** / LZ77（含**二维邻域距离码**） / **package-merge 限长 Huffman**，预测器开/关取较短者 |
| VP8 有损编码 | ✅ | 仅帧内：率失真模式决策、16x16 或 4×4 亮度模式、8×8 色度模式、**环路滤波**、**目标体积码率控制**、**逐段量化**（`LossyOptions.Segment`）；支持有损 + alpha（`VP8X`+`ALPH`） |
| 动画编码 | ✅ | `EncodeAnimation` 写 `VP8X`+`ANIM`+`ANMF`，帧可有损或无损，透明帧自带 `ALPH` |

## 安装

```bash
go get github.com/knoweather/simple-webp
```

## 用法

### 解析 + 解码

```go
f, _ := os.Open("a.webp")
w, err := simple_webp.ParseWebp(f)
if err != nil {
    panic(err)
}
log.Println(w.Width, w.Height, w.HasAlpha, w.HasAnimation, len(w.ANMFs))

img, err := w.ToImage()   // image.Image（*image.NRGBA）
```

### 标准库直读

`init()` 里注册了格式，`image.Decode` 直接可用：

```go
img, format, err := image.Decode(r)   // format == "webp"
cfg, err := image.DecodeConfig(r)     // 只读头，不碰像素
```

### 直接当 image.Image 用

```go
var img image.Image = w            // Bounds / ColorModel / At（懒解码并缓存）
draw.Draw(dst, dst.Bounds(), w, image.Point{}, draw.Src)
```

### 改元数据、无损回写

```go
w.XMP = &simple_webp.XMP{Data: []byte(xmpPacket)}
w.DeleteRawChunk("EXIF")

var buf bytes.Buffer
_, err := w.WriteTo(&buf)   // 未改动的 chunk 逐字节复制，像素数据不重编码
```

新 chunk 按容器规范给该类型规定的位置插入：`VP8X` 最前，`ICCP` 紧随其后、排在
`ANIM`、`ANMF` 与图像数据之前，`ANIM` 在第一个 `ANMF` 之前，`ALPH` 在 `VP8 `/`VP8L`
之前，`EXIF`、`XMP` 与未知类型排在末尾。流里已存在的单实例 chunk 拒绝重复插入
（两份会让文件非法），规范禁止的组合（`VP8` 配 `VP8L`、`ALPH` 配 `VP8L`）同样拒绝。
`DeleteRawChunk` 也能删掉解析时已被消费的 `ALPH`、`ANIM`、`ANMF`、`VP8X`、`VP8`、
`VP8L`，并同步清除 `VP8X` 的标志位；会让文件变成非法流的删除（唯一的图像数据、
还有帧时删 `ANIM`、还有扩展特性时删 `VP8X`）一律不生效：什么都不删，返回 0。
`ANMF` 帧内的未知子 chunk 保持原位置，帧级应用数据经解析、写回后不丢。直接赋值给
结构体的 `ICCP`/`EXIF`/`XMP`/`ALPH`/`ANIM` 即使原文件没有也会写出；奇数帧坐标、
超出 24 位的时长、没有帧的 `ANIM`、`VP8L` 旁的 `ALPH` 都会让 `WriteTo` 返回错误。

### 动画

```go
frames, durations, err := w.Frames(0)   // 0 = 默认像素预算（1<<27）
for i, f := range frames {
    log.Println(i, durations[i], f.Bounds())
}
```

`Frames` 会按像素预算拒绝过大的画布（返回 `ErrImageTooLarge`）；因为它一次性返回
全部帧，还会用 `FrameOptions.MaxTotalPixels` 约束「画布像素 × 帧数」总量。
`FramesWith(FrameOptions{...})` 可以同时设置两者，画布在分配任何像素缓冲之前就被检查。
`FrameAt(i, FrameOptions{})` 与 `DecodeOptions{Frame:i}` 用于按帧号取帧；
`AnimationInfo()` 一次给出画布尺寸、循环次数、背景色与帧数。

按帧号取某一帧时可以直接寻址：

```go
frame, duration, err := w.FrameAt(20, simple_webp.FrameOptions{})
img, err := w.ToImageWith(simple_webp.DecodeOptions{Frame: 20})
index, err := w.FrameIndex() // 只读容器元数据，不解码像素
```

解析容器时会扫描每个 `ANMF`，因此索引（`X`/`Y`、尺寸、时长、blend/dispose、
VP8/VP8L 类型、alpha，以及 `VP8`/`VP8L` 与 `ALPH` 载荷的绝对偏移和长度）不需要
解码像素就能拿到。`FrameIndex` 描述的是解析时的输入流：解析后追加的帧偏移为 0，
之后的编辑不会重算偏移。

`FrameAt` 与 `DecodeOptions{Frame}` 在帧覆盖整块画布（`X=Y=0`、帧尺寸等于画布）
且 `Blend=false` 时走直接路径：只解码该帧的码流，因为它会覆盖画布上的每个像素。
部分矩形、混合、alpha 合成与 dispose 仍走顺序合成，像素结果与 `Frames` 一致。
`FrameAt` 的 `MaxTotalPixels` 仍按前 `i+1` 帧计算。每帧解码器的像素预算是调用方
预算、画布像素数与帧头声明像素数三者中的最小值。VP8/VP8L 的尺寸必须与 ANMF 帧头
一致；尺寸不符或超出预算的帧在分配任何像素缓冲之前就被拒绝。VP8X 的动画标志位
（`HasAnimation`）对所有动画入口都是准绳；没有该标志位的游离 ANMF 不视为动画。

索引只存在于内存，不写任何自定义 chunk，浏览器与其它标准 WebP 读取器仍按普通
动画播放。按帧号取是读取侧的操作（Go 读取器、WASM 读取器或服务端抽帧），HTML 的
`<img>` 只能整段播放。动态 WebP 没有逐帧 EXIF/XMP，逐帧业务元数据应放在 sidecar 中。

### 从流里直接解码

```go
img, err := simple_webp.DecodeWebp(resp.Body, simple_webp.DecodeOptions{})
```

`DecodeWebp` 从任意 `io.Reader` 解析并解码——文件、网络响应、`bytes.Reader` 都行，
容器按 chunk 逐个流入，调用方不需要先把整个文件读进内存。`(*Webp).DecodeInto` 把
一张静态图解进调用方自己的 `*image.NRGBA`，连续解码多张图时省掉结果分配；尺寸不符、
nil 缓冲或动画文件都返回错误，且不会改动缓冲内容。

### 严格解析

```go
w, err := simple_webp.ParseWebpWith(r, simple_webp.ParseOptions{Strict: true, VerifySize: true})
```

`Strict` 打开规范 MUST 校验，发现第一条违规就报错；默认（以及 `ParseWebp`）保持宽松，
真实世界里不合规的文件仍能解析。校验覆盖重建类 chunk 的顺序、`VP8X`/`ALPH`/`ANMF`
的保留位、画布面积、帧矩形、「只能有一个图像数据块」以及 `VP8X` 特性标志与文件里
实际数据是否一致。

有两类情况刻意**不**报错，因为规范允许它们：元数据与未知 chunk 的顺序是自由的；
没有置动画标志时，`ANIM` chunk 应当被忽略，而不是判为非法。

### 解码成 YCbCr

```go
img, err := w.ToImageWith(simple_webp.DecodeOptions{Format: simple_webp.PixelFormatYCbCr})
```

有损静态图直接返回解码器的 `*image.YCbCr`，不做 YUV→RGB；无损码流、带 alpha 的图与
动画没有 YCbCr 表示，返回 `ErrUnsupported`。

### 编码时带元数据

```go
err := simple_webp.Encode(out, img, &simple_webp.EncodeOptions{
    ICCP: iccProfile,
    EXIF: exifPacket,
    XMP:  xmpPacket,
})
```

元数据会写成带标志位的 `VP8X` 加对应 chunk，顺序按容器规范；不带元数据时输出与以前
逐字节一致。`LossyOptions` 有同样三个字段。

### 有损 + alpha、动图编码

```go
err := simple_webp.EncodeLossy(out, img, &simple_webp.LossyOptions{
    Quality:     80,
    FilterLevel: 20,   // VP8 环路滤波 0..63；0 = 按质量自动
    TargetBytes: 0,    // >0：挑最接近该体积的质量
    AlphaFilter: simple_webp.ALPHFilterGradient,
    Segment:     true, // 逐段量化，只会让体积变小
})
```

带透明度的输入写成 `VP8X`（alpha 位）+ `ALPH` + `VP8 `，alpha 平面无损。动图从画布
与帧列表写出：

```go
err := simple_webp.EncodeAnimation(out, &simple_webp.Animation{
    CanvasWidth: 320, CanvasHeight: 240,
    LoopCount: 0,
    Frames: []simple_webp.Frame{{Image: frame, Duration: 100, Blend: true}},
}, &simple_webp.AnimationOptions{Lossy: true})
```

### 从零构造 / 编辑容器

```go
w := simple_webp.NewWebp(0, 0)
w.SetImage(img, &simple_webp.ImageOptions{Lossy: true})
_ = w.AddFrame(frame)   // 动图：追加一帧
_ = w.RemoveFrame(0)    // …删掉一帧
w.InvalidateCache()     // 直接改过解析结构体后清解码缓存
out, err := w.MarshalBytes()
```

`AddFrame`/`RemoveFrame` 与读帧入口（`FrameAt`、`Frames`、`FrameIndex`、
`AnimationInfo`、`Image`、`At`）由容器的读写锁串行化，可以并发调用。直接修改
导出的结构体字段仍需调用方自行同步；改过像素后调用 `InvalidateCache`。

### 编码

```go
err := simple_webp.Encode(out, img, &simple_webp.EncodeOptions{
    Lossless: true,
    Method:   2, // 0 无变换 / 1 +颜色缓存+邻域距离码+预测器赛跑 / 2 +颜色变换+按比特成本选 LZ77 匹配
})
```

有损输出走 VP8 编码器：

```go
err := simple_webp.EncodeLossy(out, img, &simple_webp.LossyOptions{
    Quality: 80, // 0（体积最小）.. 100（质量最高）；0 表示取默认值 75
})
```

带透明度的输入会写成扩展格式（`VP8X` 的 alpha 位、`ALPH`、`VP8 `），alpha 平面
无损；只想要无损像素时仍用 `EncodeBytes`。

有损编码器按率失真选模式：候选先按绝对预测误差排序，只让最便宜的几个走一遍
预测、变换、量化（16×16 亮度两个，4×4 亮度最多四个；误差已经低于平坦阈值时
4×4 直接只评最便宜的一个），再按「重建失真 + 权衡系数 × 码长」打分，码长取
系数 token 实际要花的比特数，取代价最小的一个。宏块的亮度要么用整块 16×16 模式，要么用十六个 4×4 模式，看哪条路
更便宜；色度用四种 8×8 模式之一。帧头现在会写真实的环路滤波参数，`TargetBytes`
打开目标体积码率控制（只调全局量化）；`LossyOptions.Segment` 在此之上打开逐段
量化——按宏块活动度分四段，平坦侧比基础量化粗一档或两档，编码器会同时试分段与
不分段的方案并只保留更小的，所以只会省体积、不会增体积。

### 自定义 chunk

与 simple-png 相同的扩展点：

```go
type myChunk struct{ Data []byte }

func (c *myChunk) ChunkName() simple_webp.FourCC { return simple_webp.FourCC("ABCD") }
func (c *myChunk) Parse(chunk *simple_webp.RawChunk) error { c.Data = chunk.Data; return nil }
```

---

## WebAssembly（WASM）：在浏览器与 Node.js 里解码 WebP

`wasm/` 是**仅解码**的 WebAssembly（WASM）构建：浏览器与 Node.js 里的 WebP 解码器，
把 WebP 字节流转成 `<canvas>` 可用的 RGBA 像素，不需要 libwebp、不需要 cgo，
也不重编码，编码不在范围内。

- 构建：`wasm/build.ps1`（Windows）/ `wasm/build.sh`；产物为
  `wasm/example/main.wasm` 与复制好的 `wasm_exec.js`。
- JS API（由 `wasm.Register()` 安装到全局对象）：
  - `webpDecode(bytes) -> { width, height, hasAlpha, hasAnimation, rgba }`
    （失败返回 `{ error }`；动画取第一帧）
  - `webpDecodeFrames(bytes) -> [ { width, height, duration, rgba }, … ]`
    （全部动画帧，按画布尺寸；静态图返回一帧）
  - `webpDecodeFrame(bytes, index) -> { width, height, duration, rgba }`
    （按从 0 起的帧号取一帧；静态图只接受 0）
  - `webpFrameIndex(bytes) -> [ { x, y, width, height, duration, blend,
    dispose, lossless, hasAlpha, dataOffset, dataLength, alphaOffset,
    alphaLength }, … ]`（逐帧元数据与解析流中的码流偏移，不解码像素；
    静态图返回错误）
  - `webpInfo(bytes) -> { width, height, hasAlpha, hasAnimation, hasICC,
    hasEXIF, hasXMP, frameCount }`（不解码像素；VP8X 标志位 + 帧数）
  - `bytes` 可传 `Uint8Array` 或 `ArrayBuffer`；其他 JS 类型统一返回 `{ error }`，
    不抛异常、不终止实例。`rgba` 为直通 alpha 的 `Uint8Array`，须同步消费（Go 托管内存）。
- 解码覆盖完整扩展格式：VP8X alpha（无损与有损 `VP8X+ALPH`）、动画（`VP8X+ANIM+ANMF`），
  以及 ICC/EXIF/XMP 元数据标志。完整示例：`wasm/example/index.html` 与 `wasm/README.md`。

---

## 目录结构

```
simple-webp/
├── webp.go        Webp 结构体 / ParseWebp / chunk 消费与原序快照
├── riff.go        RIFF 原语：FourCC、小端长度、padding、读写
├── chunk.go       VP8X / VP8 / VP8L / ALPH / ANIM / ANMF / ICCP / EXIF / XMP
├── strict.go      ParseOptions.Strict 背后的规范 MUST 校验
├── edit.go        NewWebp / SetImage / AddFrame / RemoveFrame / InvalidateCache
├── writer.go      WriteTo / MarshalBytes（原序回写，重算长度与 padding）
├── container_write.go  编码器共用的 RIFF 组装
├── decode.go      ToImage / ToImageWith / 有损无损调度 / YCbCr 输出
├── alpha.go       ALPH 解压、alpha 行滤波逆变换、合成
├── alpha_encode.go  ALPH 载荷：过滤与 VP8L 压缩
├── animation.go   ANMF 帧合成（blend / dispose）、FrameAt 快路径 / FrameIndex / AnimationInfo
├── animation_encode.go  动图编码（VP8X + ANIM + ANMF）
├── vp8.go         VP8 → NRGBA（9:3:3:1 fancy upsampling + BT.601 定点转换）
├── image.go       image.RegisterFormat / Decode / DecodeConfig / image.Image
├── encode.go      image.Image → VP8L → RIFF
├── encode_lossy.go  image.Image → VP8（+ ALPH）→ RIFF
├── internal/vp8/  VP8 有损解码器 + 编码器（bool 编解码、预测、IDCT、loop filter、率失真、码率控制、逐段量化）
├── internal/vp8l/ VP8L 无损解码器 + 编码器（位流、Huffman、LZ77、变换、颜色缓存、颜色变换、meta-Huffman）
└── testdata/      与 libwebp 对照的 fixture（.webp + .rgba 基准）
```

---

## 正确性

fixture 全部由 libwebp（Pillow）生成，逐像素对照：

- 无损：渐变、随机噪声、调色板、文字、alpha、棋盘、1×1、320×240
- 有损：平滑、锐边、噪声、带 alpha
- 真实数据：6778×6028 卫星图、400×300 照片裁切
- 动画：3 帧

结论：

- **VP8 / VP8L 解码的 YUV / ARGB 平面与参考实现逐字节一致**（含 loop filter、动画合成）
- **最终 RGBA 输出与 libwebp 逐像素一致**（含 fancy upsampling 与 BT.601 定点转换）
- 编码产物（有损 / 无损 / 分段 / alpha / q90 高质等）既用本库解码和严格容器校验，
  也与 libwebp（Pillow 12.2.0）互相解码校验：Go 与 Pillow 解码出的 RGBA 逐字节一致。

---

## Benchmark

2026-12-30 用 `asm` 分支（x86 代码为 commit `2185b34`，之后 x86 路径未改）实测的
端到端对照，对照实现 **Pillow 12.2.0 / libwebp 1.6.0**。样本为 4 张 5568×5568 RGB
夜间卫星图（`advis`、`aerowaves`、`nightvis`、`thunderstorm`）以及 `aerowaves`
裁出的 1281×721 小图。数字均为同机、同一物理核、Go 与 Pillow 交替 3 轮取均值
（Go 侧 `GOMAXPROCS=1`）；`加速比 = Pillow 均值 ÷ Go 均值`，>1 表示 Go 更快。
测量脚本、逐轮数据与第五台主机（Ryzen 9 3950X，高负载下测得）见
[`docs/benchmark-report.md`](docs/benchmark-report.md)。

### 单核基准（Ryzen 9 5950X，Zen3，AVX2，Linux）

| 测试项 | Go | Pillow（libwebp） | 加速比 | 输出体积（Go / Pillow） |
|---|---:|---:|---:|---:|
| 有损编码 q75（4 图） | **1233.9 ms** | 1436.6 ms | **1.16×** | 7,263,274 / 6,943,000 B（+4.6%） |
| 有损编码 q50（aerowaves） | 1410.1 ms | 1485.9 ms | 1.05× | 2,102,176 / 2,093,478 B（+0.4%） |
| 有损编码 q90（aerowaves） | 3929.4 ms | 6132.2 ms | 1.56× | 6,738,958 / 6,871,180 B（−1.9%） |
| 无损编码 Method 1（4 图） | 3622.1 ms | 4904.6 ms | 1.35× | 108,996,866 / 111,668,836 B（−2.4%） |
| 有损解码（4 图） | 293.5 ms | 360.6 ms | 1.23× | — |
| 无损解码（4 图） | 449.3 ms | 549.6 ms | 1.22× | — |
| 有损编码 q75（1281×721 小图） | 17.3 ms | 23.9 ms | 1.39× | 10,242 / 8,946 B（+14.5%） |
| 无损编码 Method 1（1281×721 小图） | 33.5 ms | 11.6 ms | 0.35× | 56,750 / 309,270 B（−81.7%） |

4 图行的耗时是每张图的均值，输出体积是四张图合计；1281×721 行为单张小图。
括号内为 Go 相对 Pillow 的变化（解码行无输出体积）。

### 跨机器单核加速比（Pillow ÷ Go，>1 为 Go 更快）

| 测试项 | Ryzen 9 5950X<br>（Zen3 / AVX2） | Xeon E5-2682 v4<br>（Broadwell / AVX2） | Xeon Gold 6230<br>（AVX-512） | Ryzen 7 7840HS<br>（Zen4 / Windows） |
|---|---:|---:|---:|---:|
| 有损编码 q75（4 图） | 1.16 | 1.17 | 1.11 | 2.73 |
| 有损编码 q50（aerowaves） | 1.05 | 1.08 | 1.02 | 2.50 |
| 有损编码 q90（aerowaves） | 1.56 | 1.56 | 1.51 | 4.02 |
| 有损编码 q75（1281×721） | 1.39 | 2.63 | 1.43 | 3.14 |
| 无损编码 Method 1（4 图） | 1.35 | 1.52 | 1.42 | 1.68 |
| 无损编码 Method 1（1281×721） | 0.35 | 1.15 | 0.46 | 0.79 |
| 有损解码（4 图） | 1.23 | 1.22 | 1.10 | 1.91 |
| 无损解码（4 图） | 1.22 | 1.34 | 1.22 | 1.71 |

### 多核

两种多核口径，样本均为 `aerowaves` 5568×5568，Go 对 Pillow：

1. **单进程吃满全部核**：Go 不设 `GOMAXPROCS`（使用全部逻辑 CPU）；Pillow 为单进程
   （libwebp 在 Pillow 内按单线程运行）。
2. **8 个独立的单核任务**：8 个进程各绑 8 个不同物理核，Go 进程设 `GOMAXPROCS=1`；
   墙钟从八个进程全部启动到最后退出，另记录每任务耗时。

| 主机 | 测试 | Go 单核 | Go 多线程 | Pillow 单进程 | Go 多核加速 | 加速比（Pillow ÷ Go） |
|---|---|---:|---:|---:|---:|---:|
| Ryzen 9 5950X | 有损 q75 | 1549.9 ms | 1553.8 ms | 1704.1 ms | 1.00× | 1.10× |
| Xeon E5-2682 v4 | 有损 q75 | 3971.5 ms | 3984.8 ms | 4202.2 ms | 1.00× | 1.05× |
| Xeon Gold 6230 | 有损 q75 | 3473.0 ms | 3482.0 ms | 3568.4 ms | 1.00× | 1.02× |
| Ryzen 7 7840HS¹ | 有损 q75 | 1654.0 ms | 1597.0 ms | 4160.7 ms | 1.04× | 2.61× |
| Ryzen 9 5950X | 无损 Method 1 | 2235.8 ms | 1200.8 ms | 2409.7 ms | 1.86× | 2.01× |
| Xeon E5-2682 v4 | 无损 Method 1 | 5325.0 ms | 2754.0 ms | 5918.6 ms | 1.93× | 2.15× |
| Xeon Gold 6230 | 无损 Method 1 | 4521.8 ms | 2514.2 ms | 5118.5 ms | 1.80× | 2.04× |
| Ryzen 7 7840HS¹ | 无损 Method 1 | 2335.0 ms | 1374.2 ms | 3225.7 ms | 1.70× | 2.35× |

| 主机 | 测试（8 任务） | Go 墙钟 | Pillow 墙钟 | 加速比（Pillow ÷ Go） | Go 并行效率 |
|---|---|---:|---:|---:|---:|
| Ryzen 9 5950X | 8 × 有损 q75 | 1819.0 ms | 1856.2 ms | 1.02× | 0.92 |
| Xeon E5-2682 v4 | 8 × 有损 q75 | 4142.4 ms | 4151.6 ms | 1.00× | 1.00 |
| Xeon Gold 6230 | 8 × 有损 q75 | 3696.7 ms | 3712.2 ms | 1.00× | 1.00 |
| Ryzen 7 7840HS¹ | 8 × 有损 q75 | 2014.8 ms | 5871.2 ms | 2.91× | 0.86 |
| Ryzen 9 5950X | 8 × 无损 Method 1 | 4029.7 ms | 4275.2 ms | 1.06× | 0.61 |
| Xeon E5-2682 v4 | 8 × 无损 Method 1 | 6234.7 ms | 9215.3 ms | 1.48× | 0.93 |
| Xeon Gold 6230 | 8 × 无损 Method 1 | 6300.2 ms | 8905.2 ms | 1.41× | 0.77 |
| Ryzen 7 7840HS¹ | 8 × 无损 Method 1 | 4597.7 ms | 10741.1 ms | 2.34× | 0.56 |

¹ 7840HS 的多核数据来自更早的同代码版本采集（`asm` 重测在该机只跑了单核套件），
x86 代码路径相同。Ryzen 9 3950X 测试时处于高负载（loadavg 26–39），数据见基准报告。
Go 有损编码在单进程内基本吃不到多线程收益（内部循环基本串行），无损编码可以
（两个变换候选与残差分段并行）；8 个单核进程对有损编码接近线性扩展。并行效率 =
单核同图均值 ÷ 并行每任务均值。

### 码流体积与质量

| 场景 | Go 字节 | Pillow 字节 | Go 相对 Pillow |
|---|---:|---:|---:|
| 有损 q75，`advis` | 1,936,466 | 1,828,720 | +5.9% |
| 有损 q75，`aerowaves` | 3,105,992 | 3,052,208 | +1.8% |
| 有损 q75，`nightvis` | 1,057,762 | 975,360 | +8.4% |
| 有损 q75，`thunderstorm` | 1,163,054 | 1,086,712 | +7.0% |
| 有损 q75，4 图合计 | 7,263,274 | 6,943,000 | +4.6% |
| 有损 q50，`aerowaves` | 2,102,176 | 2,093,478 | +0.4% |
| 有损 q90，`aerowaves` | 6,738,958 | 6,871,180 | −1.9% |
| 无损 Method 1，4 图合计 | 108,996,866 | 111,668,836 | −2.4% |
| 有损 q75，1281×721 | 10,242 | 8,946 | +14.5% |
| 无损 Method 1，1281×721 | 56,750 | 309,270 | −81.7% |

- 质量：`aerowaves` q75 的 Go PSNR 为 33.404 dB，libwebp 为 33.33 dB（比 Go 上一版
  基线低 0.08 dB）；q90 为 36.13 dB。无损码流与上一版逐字节相同。
- q75 输出单图比 libwebp 大 1.8–8.4%，四图合计 +4.6%；q90 小 1.9%。
- 1281×721 无损行是 Go 在多数主机上慢于 Pillow 的唯一场景：Go Method 1 串行跑
  predictor 开/关两份候选并做多次颜色缓存估计（`GOMAXPROCS=1` 时），而 Pillow 的
  `lossless=True, method=0` 是 libwebp 最快、压缩最弱的档位，该小图输出大 5.4 倍。
  `GOMAXPROCS=16` 或改用 Method 0 后小图重新快于 Pillow；实测取舍见基准报告。

### 优化前与优化后（Ryzen 9 5950X，单核）

| 测试项 | 优化前（对 Pillow） | 优化后（对 Pillow） | Go 耗时 前 → 后 |
|---|---:|---:|---:|
| 有损编码 q75（4 图） | 0.73× | 1.16× | 1942.9 → 1233.9 ms |
| 有损编码 q50（aerowaves） | 0.67× | 1.05× | 2207.0 → 1410.1 ms |
| 有损编码 q90（aerowaves） | 失败（首分区超过 19 位上限） | 1.56× | — → 3929.4 ms |
| 无损编码 Method 1（4 图） | 1.33× | 1.35× | 3667.3 → 3622.1 ms |
| 有损解码（4 图） | 0.82× | 1.23× | 450.1 → 293.5 ms |
| 无损解码（4 图） | 0.69× | 1.22× | 808.3 → 449.3 ms |

### 说明

- 跨机只比较同机加速比。Windows 上 Pillow 有损基线比 Linux 慢，7840HS 的有损
  加速比（2.5–4.0×）因此偏高；Go 自身耗时与 Ryzen 9 5950X 接近。
- E5-2682 v4 与 Gold 6230 为共享主机、有背景负载；5% 以内的差异视作噪声。
- ARM64 手机对 libwebp 1.6.0 C API 的对照（非 Pillow、样本不同）见
  [`docs/arm-asm-vs-libwebp.md`](docs/arm-asm-vs-libwebp.md)。
- 正确性回归与 QEMU 实跑（arm64 NEON、riscv64 RVV）见
  [`docs/test-report.md`](docs/test-report.md)；完整基准报告见
  [`docs/benchmark-report.md`](docs/benchmark-report.md)。
- 仓库内微基准：`go test -run XXX -bench .`。

## SIMD 内核

VP8 解码的收尾是两个逐像素循环：9:3:3:1 "fancy" 色度上采样和 BT.601
YUV→RGBA 转换。在本系列的机器上，这两段约占 400×300 一帧解码时间的三分之一，
因此现在各自派发到按架构实现的内核，原来的循环保留在树里作为参考实现与回退。

- 接缝：`decodeBand` 整行交给 `yuvRowToNRGBA`；`upsampleChromaRow` 保持签名，
  内部只把中间样本交给内核，两端可能触发水平钳位的像素仍走标量
- amd64：AVX2，用 CPUID + XGETBV 在启动时探测，而不依赖 `GOAMD64`，因此一份
  二进制仍可在任意 x86-64 机器上运行（`yuvrgb_amd64.s`、`chroma_amd64.s`）
- wasm：SIMD128，直接写 WebAssembly 栈式指令配 v128 局部变量
  （`yuvrgb_wasm.s`、`chroma_wasm.s`）；没有运行时探测，由宿主决定是否支持
- arm64：NEON 是 ARMv8-A 基线，无需运行期探测。色度上采样（`chroma_arm64.s`）、
  YUV→RGBA（`yuvrgb_arm64.s`）、VP8 的 4x4 正/逆变换、SAD/SSE/残差、16x16 SAD
  与环路滤波（`internal/vp8/{block,fdct,idct,filter}_arm64.s`）、十六系数量化
  （`internal/vp8/quant_arm64.s`）、VP8L 解码变换（减绿逆变换、颜色逆变换、
  ARGB→NRGBA 重排以及不依赖左邻的预测器行；
  `internal/vp8l/{addgreen,argb_nrgba,color,predictor_row}_arm64.s`）、编码端
  VP8L 预测代价/残差内核（`internal/vp8l/predictor_arm64.s`）以及 VP8L 哈希桶
  预取（`internal/vp8l/prefetch_arm64.s`）都有 NEON 实现
- riscv64：RVV 1.0，用 `riscv_hwprobe` 探测 V 扩展，没有 V 扩展时回退到标量循环。
  行内核（`yuvrgb_riscv64.s`、`chroma_riscv64.s`）、VP8 的 4x4 正/逆变换、SAD/SSE/
  残差、16x16 SAD、量化与环路滤波（`internal/vp8/{block,fdct,idct,quant,filter}_riscv64.s`）、
  VP8L 解码变换（`internal/vp8l/{addgreen,argb_nrgba,color,predictor_row}_riscv64.s`）
  以及编码端 VP8L 预测代价/残差内核（`internal/vp8l/predictor_riscv64.s`）都有 RVV 版本
- `GOEXPERIMENT=simd` 构建走 `simd/archsimd` 内核（`internal/vp8l/transform_simd.go`）：
  VP8L 解码的减绿逆变换与颜色逆变换按运行期 CPU 特性在 512/256 位之间派发；默认构建
  走 `transform_nosimd.go`，减绿逆变换在 amd64 上仍由 `addgreen_amd64.s` 的 AVX2 内核
  完成，颜色逆变换走标量
- 其它平台以及任何 `-tags purego` 构建继续使用标量循环（或标量参考实现）

| 内核（1920 像素一行） | 标量 | AVX2 (amd64) | SIMD128 (wasm) |
|---|---|---|---|
| `upsampleChromaRow` | 3.1 µs | 0.23 µs（13.6×） | 0.52 µs（18×） |
| `yuvRowToNRGBA` | 8.9 µs | 0.68 µs（13×） | 1.53 µs（14×） |

端到端：`photo_real.webp`（400×300）在 amd64 上从 1.11 ms 降到 0.88 ms
（1.26×）；同一文件在 Node 22 下从 6.75 ms 降到 2.38 ms（2.8×）。同一套
CPUID 派发也覆盖编码端的热点内核：VP8 的 4x4 正/逆变换、4x4 SAD、误差平方和
与残差（`fdct_amd64.s`、`idct_amd64.s`、`block_amd64.s`），以及 VP8L 编码器
的 16x16 内部块预测代价搜索与残差填充（`internal/vp8l/predictor_amd64.s`、
`predictor_avx512_amd64.s`），以及有损编码的十六系数量化内核
（`internal/vp8/quant_amd64.s`，一次量化并返回非零位图）；LZ77 里对哈希桶头
做了软件预取并把像素标签打包进哈希链节点。VP8L 预测内核
还有 AVX-512 档（探测 `AVX512F + AVX512BW + AVX512DQ`，一行 16 像素正好一个 64 字节
ZMM），优先于 AVX2 选用；4x4 内核块宽只有 16 字节，维持 AVX2。编码入口的
NRGBA→YCbCr 4:2:0 转换也有 AVX2 版本（`ycbcr_amd64.s`，每次两行 8 像素，结果与
`rgbToYCbCrLimited` 定点公式逐字节一致），其余平台回退标量。有损编码还有三个 AVX2
内核：环路滤波的普通滤波（`internal/vp8/filter_amd64.s`，2/4/6 像素边带按水平、
垂直两个走向各一个内核）、残差+正变换+量化的融合内核
（`internal/vp8/fused_amd64.s`，搜索里一个 4x4 块一次调用完成，其它平台回退三步路径）
与色度模式预筛用的 8x8 绝对差之和（`internal/vp8/enc_sad8_amd64.s`）。VP8L 解码侧
也有三个：减绿逆变换（`internal/vp8l/addgreen_amd64.s`）、ARGB→NRGBA 重排
（`internal/vp8l/argb_nrgba_amd64.s`）与预测器模式 11（Select）的整段重建
（`internal/vp8l/predict_mode11_amd64.s`）。每个内核都保留
标量参考实现并逐位比对，有损内核另有整段码流逐字节一致的测试。

输出没有变化：解码基准文件仍逐像素比对，`TestYUVRowMatchesScalar` /
`TestChromaRowMatchesScalar` 用行宽 1..257 与色度宽度 1..48 把每个内核与它的
标量参考实现逐位比对。`go test -bench 'YUVRow|ChromaRow'` 可复现内核数字，
`-tags purego` 可在任意机器上复现标量路径。

## 已知限制

- `EncodeOptions.Lossless` 被接受但忽略：`Encode` 只写 VP8L 无损，有损走 `EncodeLossy`。
  该字段不能直接生效，因为它的零值是 `false`——一旦按它分叉，所有没显式设置的调用方
  都会静默变成有损。
- **有损编码仅帧内**：VP8 编码器按率失真选模式——每个候选模式都要走一遍预测、
  正变换与量化，再按「重建失真 + 系数 token 的比特数」打分取最优。亮度用整块
  16×16 或十六个 4×4 模式（取更便宜的一条），色度用 8×8 模式。环路滤波与目标体积
  码率控制都已实现；码率控制只调全局量化，另可用 `LossyOptions.Segment` 打开
  逐段量化（见「演进方向」）。质量→量化曲线本身已经对齐 libwebp，同一个 `Quality`
  选出的量化步长与对应的 `cwebp -q` 基本一致。
- 有损编码跑两遍：第一遍收集 token 统计，第二遍用据此调整的概率表编码，耗时约为
  单遍的 1.8 倍。模式搜索只在第一遍做，第二遍直接沿用第一遍选好的模式。打开
  `Segment` 后编码器要竞赛三个方案（不分段、常规步长、双倍步长），耗时再乘约三倍。
- 率失真搜索是编码变慢的主因：每个宏块要评估 16×16 与 4×4 亮度候选及色度候选，
  每个候选都要走一遍预测、正变换、量化与重建再按代价打分；候选会先按 SAD 预筛与
  剪枝，但搜索仍是最大开销。
- 无损编码会试写多种写法并取最短：Method 1 起把预测器开/关各编一遍（预测器在残差
  重复率高的图上收益明显，在另一些图上却会破坏 LZ77 依赖的精确重复）；Method 2 再
  让颜色变换参与赛跑、尝试 meta-Huffman，并按比特成本重选 LZ77 匹配，耗时是
  Method 1 的数倍。现有测试只断言解码像素，不断言字节数。各写法在 goroutine 里
  并行编码，单个写法内部的预测器模式搜索与颜色缓存候选估算也会分到多核上，
  所以一次 `Encode` 会用到多个核（每个阶段最多 8 个 worker）。
- meta-Huffman 用两组 16×16 块，按符号直方图做两簇聚类。区域符号分布不同时有效；
  但在 Method 2 的预测器之后通常还是单组更短，这种情况下码流与以前一致。
- `ALPH` 的 `preprocessing=1`（level reduction）按原值输出，未做参考实现的抖动还原；
  cwebp 默认不产生该模式。编码端写 `preprocessing=0`，且不量化 alpha。
- 无损解码的 Huffman 默认走查表路径（8 位根表 + 7 位二级表），位窗口不足、表项非法
  或码流截断时回退逐位解码 `decodeSlow`，两条路径的符号、错误与消耗比特数一致
  （`m18_huffman_table_test.go`）。
- `DeleteRawChunk` 只返回删掉了几个 chunk，不说明为什么没删：返回 0 表示该类型
  根本不存在，或者删除会让文件变成非法流而未被接受（函数签名返回 int，无法返回 error）。
- **WebP 不含 VP9**：WebP 的两种编码是 VP8（有损，`VP8` chunk）与 VP8L（无损，`VP8L` chunk）。
  VP9 是另一种编码，只用在 WebM/Matroska 容器里，与本库无关。

## 演进方向

有损编码器按设计只做帧内，而码流本身是合规的：VP8 与 VP8L 编码器写出的码流，
用独立解码器（`golang.org/x/image`，libwebp 的 Go 移植版）能解出逐样本一致的结果。
与 `cwebp` 之间的剩余差距按下表排列，按「改动量 ÷ 收益」排序：

质量→量化曲线已经对齐 libwebp（分段线性再开立方根），所以同一个 `Quality`
大致对应 `cwebp -q` 相同的量化步长。在一张 320×240 的平滑测试图上，同一个质量
设置现在比原来的线性映射多约 1.5–3.7 dB PSNR；两条曲线在质量 100 处重合。

`LossyOptions.Segment` 在此之上打开逐段量化：按宏块活动度把帧分成四段，平坦侧
比基础量化粗一档或两档，繁忙区域保持基础步长。编码器会把「不分段」「常规步长」
「双倍步长」三个方案各编码一遍、只留最小的那个，因此这个选项只能把体积改小、
不可能改大。收益随内容而变——平坦区域在本编码器里直接 skip，粗量化无利可图，
收益主要出现在低幅值纹理上（噪声 fixture 上约 5%，纯渐变则没有）。

| # | 项目 | 现状 | 计划 |
|---|---|---|---|
| 1 | **token 概率更新的成本模型** | `adaptTokenProb` 用统一的 12 bit 收益阈值，没查 `tokenUpdateProb`。表里约 40% 的条目更新概率是 255，RFC 6386 §13.5 规定这类条目「从不更新」；给它们写更新标志实际要 ~16 bit，而模型按 ~9 bit 算，可能反而把码流写大 | 按条目实际信号成本定价，对齐 libwebp 的 `enc/frame_enc.c` |
| ~~2~~ | ~~**首分区长度溢出**~~ | **已完成。** 首分区超过 19 位上限（`1<<19-1`）时编码器按递增的模式位惩罚重试，仍放不下走全 DC 兜底，只有连全 DC 都容不下才返回 `ErrTooLarge`；见 `docs/optimization-log.md` 阶段 13 | — |
| ~~3~~ | ~~**`LossyOptions.Sharpness`**~~ | **已完成。** 字段已暴露，含义与 `cwebp -sharpness` 一致（0 最锐、7 最钝），校验 0..7，静态与动图有损编码共用 | — |
| ~~4~~ | ~~**动图编码忽略 `AlphaFilter`**~~ | **已完成。** 动图有损帧使用 `LossyOpt` 的全部字段：alpha 滤波/压缩、滤波等级、simple filter、sharpness、分段与目标体积 | — |
| ~~5~~ | ~~**动图 `Duration` 溢出**~~ | **已完成。** `EncodeAnimationBytes` 写 `ANMF` 前拒绝 0..`1<<24-1` 之外的时长，边界值可往返 | — |
| ~~6~~ | ~~**VP8L 颜色索引的 alpha**~~ | **已完成。** 打包的索引图按规范写 alpha 255，与 libwebp 一致 | — |
| ~~7~~ | ~~**VP8L 重复变换**~~ | **已完成。** 解码端把重复的变换类型判为损坏码流 | — |
| ~~8~~ | ~~**VP8L 二维邻域距离码**~~ | **已完成。** 编码端把距离映射到 120 项邻域码（由解码端查找表反推），1 像素距离只花 1 bit 邻域码而不是 ~10 bit 线性码；LZ77 成本模型也按邻域码计价 | — |
| 9 | **更多码组与更好的聚类** | meta 前缀码目前只分两组，libwebp 会聚成更多组，也更擅长「照片 + 文字」这类混合内容 | 聚成更多组 |
| 10 | **动图帧间差分** | 每帧都是全量编码：没有帧矩形裁剪，也没有帧间差分 | 加差分与最小化，对齐 libwebp 的 `WebPAnimEncoder` |
| 11 | **多 token 分区** | 目前只有一个残差分区，影响解码并行度而不影响体积 | 写出多个分区 |
| ~~12~~ | ~~**arm64 NEON 内核**~~ | **已完成。** 解码行内核（YUV→RGBA、色度上采样）、VP8 的 4x4 正/逆变换、SAD/SSE/残差、16x16 SAD、十六系数量化、VP8L 预测代价/残差内核与哈希桶预取都有 NEON 版（`*_arm64.s`，无运行期探测） | — |
| ~~13~~ | ~~**riscv64 RVV 内核**~~ | **已完成。** 解码行内核（YUV→RGBA、色度上采样）、VP8 的 4x4 正/逆变换、SAD/SSE/残差、16x16 SAD、量化与 VP8L 预测代价/残差内核都有 RVV 1.0 版（`*_riscv64.s`，`riscv_hwprobe` 探测 V 扩展，无扩展回退标量） | — |

目前仍只有 amd64 版的内核：有损编码的环路滤波、融合内核、8x8 SAD，根包的
`ycbcr_amd64.s`，以及 VP8L 的减绿逆变换、ARGB→NRGBA 重排与预测器模式 11。

另有几项 libwebp 私有能力不在 WebP 码流里，规范并没有要求：`-near_lossless` 源端
预滤波、`-alpha_q` 有损 alpha、`-sns` 空间噪声整形、`-pass` 多遍优化、
`-partition_limit`、`-mt` 多线程。解码侧本库可以从任意 `io.Reader` 流式解析
容器（`DecodeWebp`），也可以解到调用方提供的缓冲里（`DecodeInto`），但还没有
libwebp `WebPIDecoder` 那样「边追加边解码」的增量接口，也没有缩小解码与
区域解码。

## 安全 / 像素预算

为防止「解压炸弹」（`testdata` 里一个几十字节、却声明 16383×16383 的恶意头），
所有解码路径在**读取宽高之后、分配像素缓冲之前**按像素预算预检：

- `DecodeOptions.MaxPixels`（默认 `1<<27` ≈ 1.34 亿像素，约 512 MB ARGB）会透传到
  `vp8.DecodeLimit` / `vp8l.DecodeARGBLimit`；超过预算返回 `ErrTooLarge` / `ErrImageTooLarge`。
- chunk 载荷按实际到达的字节流式读入，不再按声明长度预分配：几十字节、只含一个声明
  1 GB 的 chunk 头的文件会直接失败，不会有那次分配；声明长度大于实际数据时按截断报错，
  而不是当成流正常结束。
- `ParseOptions.MaxChunkSize`（默认 `1<<30`）可进一步收紧单个 chunk 的载荷上限，
  解析不可信输入时用；`ANMF` 内的嵌套子 chunk 同样受它约束。
- RIFF File Size 之后的数据一律忽略（规范允许）；`verifySize` 仍会拒绝大小字段与
  实际长度不符的流。
- `Frames` 在分配画布之前按像素预算检查 VP8X 声明的画布，并用
  `FrameOptions.MaxTotalPixels` 约束「画布 × 帧数」的像素总量：16383×16383 的画布
  配一帧 1×1，会在分配之前被拒绝。
- `Frames`/`FrameAt` 还把每帧解码器上限收紧到调用方预算、画布像素数与 ANMF 帧头
  声明像素数的最小值，并在分配之前核对 VP8/VP8L 头宽高与 ANMF 帧头是否一致：
  16×16 的画布无法诱导解码器分配 11584×11584 的帧平面。
- 已用 `TestToImageWithDefaultBudget` 单测 + 单 worker fuzz 验证：最大声明头被零分配拒绝，
  不会触发 OOM。

调用方可按需收紧预算，例如只信任小图：

```go
img, err := w.ToImageWith(simple_webp.DecodeOptions{MaxPixels: 4096 * 4096})
```

---

## 测试

```bash
go test ./...                 # 单元测试 + fixture 逐像素对照
go test -tags purego ./...    # 只跑标量路径（模拟无 SIMD 的机器）
go test -run XXX -bench .     # benchmark
go test -fuzz FuzzParseWebp   # fuzz（目标：不 panic、不 OOM）
```

`internal/vp8` 的平面级测试与 `bench_test.go` 用 `golang.org/x/image` 作为对照 oracle，
它只是测试依赖，不进入运行时。

---

## 参考

- [WebP Container Specification](https://developers.google.com/speed/webp/docs/riff_container)
- [WebP Lossless Bitstream Specification](https://developers.google.com/speed/webp/docs/webp_lossless_bitstream_specification)
- [RFC 6386 - VP8 Data Format and Decoding Guide](https://www.rfc-editor.org/rfc/rfc6386)
- 常量表（系数概率、预测模式概率、反量化表）来自 RFC 6386 / WebP 规范；
  实现与 libwebp 的行为对齐（fancy upsampling、BT.601 定点系数、边界像素约定）。
- [`docs/optimization-log.md`](docs/optimization-log.md)：编解码优化记录（阶段 0–13 的
  机制、取舍与实测数据，含当前性能数字）
- [`docs/lossy-optimization-guide.md`](docs/lossy-optimization-guide.md)：有损编码优化
  指南（有损编码维护说明）
- [`docs/test-report.md`](docs/test-report.md)：`asm` 分支测试报告（静态检查、本机三套
  构建、跨架构构建与 QEMU 实跑、解码内核覆盖矩阵）
- [`docs/benchmark-report.md`](docs/benchmark-report.md)：基准测试报告（五台主机单核、
  多线程单进程与 8 核并行吞吐和 Pillow 12.2.0 / libwebp 1.6.0 的对照，含 q50/q75/q90
  有损、无损与解码，以及 ARM64 手机对比）

---

## 鸣谢

感谢 **[腾讯 WorkBuddy](https://cloud.tencent.com/product/workbuddy)**
提供的免费额度的 **Step 5 Preview** 模型支持本项目完成。

Go gopher 由 [Renee French](https://reneefrench.blogspot.com/) 设计，采用
[CC BY 3.0](https://creativecommons.org/licenses/by/3.0/) 许可；
[`docs/logo.svg`](docs/logo.svg) 的 logo 是基于该形象的演绎作品。
