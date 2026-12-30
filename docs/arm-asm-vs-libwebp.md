# ARM64 单核基准：`asm` 分支 vs libwebp 1.6.0

- 测量日期：2026-12-31
- 分支 / 提交：`asm` @ `8463b26`（`[DOC] add the asm-branch benchmark report`；包含 `8a28f98` 的 ARM64 NEON 解码内核）
- 设备：Xiaomi 2608BPX34C（`lhasa`，小米玄戒O3 / XRING O3，10 核全大核 6 超大核 + 4 大核，标称最高 4.35 GHz），Android 17（SDK 37）
- 运行环境：**无 root 的 Termux**（未改 CPU governor、未锁频、未 root 提权）
- Go：`go1.27.5 android/arm64`
- 对照实现：libwebp 1.6.0，直接调用 C API（`WebPEncode` / `WebPDecodeRGBA`，不经过 Pillow）
- 单核配置：`taskset -c 4`，Go `GOMAXPROCS=1`，libwebp `thread_level=0`；实测 `Cpus_allowed_list: 4`，测试时 CPU4 `scaling_max_freq` 约 2.294 GHz

## 摘要

- 有损编码：q75 下 Go 比 libwebp 快 1.17–1.91×；q90 基本持平。相同标称 quality 下 Go 输出小 6.8–20.8%，PSNR 略低（0.02–2.17 dB）。
- 无损编码：按仓库 docs 的 libwebp `method=0` 基线，Go Method 1 快 1.38×、体积小 55%。libwebp 的 `method` 对压缩率影响很大，不能把这个体积差当成两种编码器的普遍差距（见“补充”）。
- 解码：本组数据中 libwebp 全部更快，Go 慢约 1.1–2.7×。相比上一版，`8a28f98` 的 ARM64 NEON 解码内核缩小了相对差距，但 Go 仍未反超。

## 测试

在 `asm` 分支上执行：

```text
$ go test -count=1 ./...
ok  github.com/knoweather/simple-webp               1.030s
ok  github.com/knoweather/simple-webp/internal/vp8  2.610s
ok  github.com/knoweather/simple-webp/internal/vp8l 0.363s
ok  github.com/knoweather/simple-webp/wasm          0.021s
```

4/4 个包通过。单元测试按默认并行度运行；下面的对比基准是单核测试。

## 测量口径

- Go 与 libwebp 交替执行 3 轮，表中为 3 轮均值。
- 每次计时先预热 2 次；不计入进程启动和文件读取时间。解码两端都包含 WebP 容器解析。
- 计时循环次数：2048² 编码 1–4 次、2048² 解码 4 次；夹具编码 50–100 次、解码 200–300 次。
- 编码设置：
  - Go 有损：`LossyOptions{Quality: 75 | 90}`；Go 无损：`EncodeOptions{Method: 1}`。
  - libwebp 有损：`quality=75 | 90, method=4`；libwebp 无损：`lossless=1, quality=75, method=0`（仓库 docs 中的基线）。
- 指标：`libwebp/Go > 1` 表示 Go 更快；`体积差 = Go/libwebp - 1`，负值表示 Go 更小；PSNR 在 RGB 通道上计算（峰值 255），分别用各自编码产物的解码结果与原图比较。输出大小单位为字节。
- 输入图像：2048×2048 合成 radar（与 `bench_test.go` 使用同一生成器，smooth / texture 两种内容）；仓库夹具 `photo` 320×240、`photo_real` 400×300。
- 注意：README 中用于 5568×5568 夜间卫星图对比的 4 张图不在仓库内，本报告不是那张表的复现。

## 编码：2048×2048 合成 radar

| 场景 | Go ms（MP/s） | libwebp ms（MP/s） | libwebp/Go | Go 输出 | libwebp 输出 | 体积差 | PSNR Go / libwebp |
|---|---:|---:|---:|---:|---:|---:|---:|
| 有损 q75 smooth | 150.1（27.97） | 286.9（14.65） | 1.91× | 18,722 B | 22,258 B | −15.9% | 45.16 / 47.33 dB |
| 有损 q75 texture | 479.8（8.74） | 563.2（7.47） | 1.17× | 594,296 B | 749,974 B | −20.8% | 25.52 / 25.54 dB |
| 有损 q90 texture | 683.4（6.16） | 691.1（6.09） | 1.01× | 1,561,298 B | 1,675,326 B | −6.8% | 26.15 / 26.18 dB |
| 无损 Method 1 texture（libwebp m=0） | 949.5（4.42） | 1,310.0（3.20） | 1.38× | 4,295,518 B | 9,547,238 B | −55.0% | 无损✓ / 无损✓ |

PSNR 差 `Go - libwebp`：q75 smooth −2.17 dB，q75 texture −0.02 dB，q90 texture −0.02 dB。

## 编码：仓库夹具（补充）

| 场景 | Go ms（MP/s） | libwebp ms（MP/s） | libwebp/Go | Go 输出 | libwebp 输出 | 体积差 | PSNR Go / libwebp |
|---|---:|---:|---:|---:|---:|---:|---:|
| `photo_real` 有损 q75（400×300） | 3.90（30.85） | 7.80（15.42） | 2.00× | 348 B | 464 B | −25.0% | 46.66 / 52.22 dB |
| `photo` 无损 Method 1（320×240） | 13.66（5.63） | 5.88（13.09） | 0.431× | 69,900 B | 76,142 B | −8.2% | 无损✓ / 无损✓ |

`photo_real.webp` 是内容非常简单的夹具（仅 56 种 RGB 颜色），不代表真实照片，不能把这一行的 PSNR 差异当作普通照片上的表现。

## 解码

| 输入 | Go ms（MP/s） | libwebp ms（MP/s） | libwebp/Go |
|---|---:|---:|---:|
| 2048² 有损 q75（749,974 B） | 170.7（24.60） | 73.8（56.92） | 0.433× |
| 2048² 无损（9,547,238 B） | 165.0（25.46） | 141.4（29.76） | 0.857×† |
| `photo_real.webp`（400×300，510 B） | 1.12（107.70） | 0.411（291.88） | 0.369× |
| `photo.webp`（320×240，37,258 B） | 2.00（38.34） | 1.79（42.95） | 0.893× |

† 2048² 无损解码的三轮 `libwebp/Go` 分别为 0.84、0.86、0.87，libwebp 仍然更快。两个大文件由 libwebp 1.6.0 按对应配置生成；类似地，两个小夹具由仓库提供。

与上一版（`2c20702`，CPU4 上限 2.544 GHz）相比，本轮 HEAD 包含 `8a28f98` 的 ARM64 NEON 解码内核；2048² 解码的相对比值 `libwebp/Go` 由 0.405/0.768 变为 0.433/0.857，差距缩小但仍落后。两轮 CPU 频率上限不同，绝对耗时不能直接当作同条件对比。

## Go 侧内存分配（参考）

`MemStats.TotalAlloc / Mallocs`，每次调用的总分配量，不是峰值 RSS，也没有 libwebp 对应统计。

| 场景 | 分配/次 | 分配次数/次 |
|---|---:|---:|
| 2048² 有损 q75 smooth 编码 | 37.1 MB | 60 |
| 2048² 有损 q75 texture 编码 | 41.5 MB | 76 |
| 2048² 有损 q90 texture 编码 | 49.0 MB | 88 |
| 2048² 无损编码 | 267.2 MB | 2,524 |
| 2048² 有损 q75 解码 | 32.1 MB | 301 |
| 2048² 无损解码 | 67.3 MB | 219 |

## 补充：libwebp 无损 method 对结果的影响

同一个 2048² radar texture 上的单次计时（预热后；不是 3 轮均值）：

| libwebp lossless method | ms/op | 输出大小 |
|---:|---:|---:|
| 0（主表基线） | 1,340.1 | 9,547,238 B |
| 2 | 4,000.1 | 4,158,736 B |
| 4 | 5,231.2 | 4,672,084 B |
| 6 | 4,809.6 | 5,304,934 B |

Go Method 1 的结果为 949.5 ms / 4,295,518 B。`method=0` 是 libwebp 最快但压缩率较低的基线；`method=2` 时 libwebp 输出比 Go 小 3.3%，但耗时约为 Go 的 4.2 倍。因此无损编码的“谁更快/谁更小”结论对 libwebp 的 method 设置很敏感。

## 注意与局限

- 对照的是 **libwebp 1.6.0 C API**，不是 README 中使用的 Pillow 12.2.0；运行环境是手机 ARM64，不是 README 表中的 x86 主机。两组数字不能直接比较。
- 4 张 5568×5568 夜间卫星图（advis / aerowaves / nightvis / thunderstorm）不在克隆仓库中，这里使用仓库自带的合成 radar 生成器和夹具。
- 手机 CPU 调频、发热和调度会造成轮间波动；2048² 无损解码的轮间值见脚注。测试在**无 root 的 Termux** 中进行，无法修改 governor、锁频或独占核心，频率完全受系统调度与温控影响；测试时 CPU4 的 `scaling_max_freq` 约 2.294 GHz，低于玄戒O3 标称的 4.35 GHz 峰值，因此这组单核数据不代表超大核的性能上限。结果说明的是这台机器、这个分支和这些输入，不能直接外推到其他 ARM 设备。
- 本轮使用临时的 Go/C 同口径对比 harness（直接调用 libwebp C API），未提交到仓库。
- 复现时注意：本机 `proxy.golang.org` 超时，Go 依赖通过 `GOPROXY=https://goproxy.cn,direct` 下载。
