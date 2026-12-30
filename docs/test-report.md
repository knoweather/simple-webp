# asm 分支测试报告

- 日期：2026-12-30
- 测试基线：`asm` @ `ed7be6c`（`[TEST][DOC] record the ARM benchmark device; add RVV dirty-vector tests`）
- 文档：本报告与 README 链接随后以 `[DOC]` 提交加入 `asm` 分支，不改变测试对象
- Go 版本：`go1.27.5`
- 结论：全部检查与测试通过，0 失败。
- 复跑更新：2026-12-31 在 `asm` @ `8463b26` 上复跑 `go test -count=1 ./...`，4/4 包通过；ARM64 单核基准见 6.2 节。

## 摘要

本轮对 `asm` 分支做了完整回归，覆盖四个方面：

1. 静态检查：`gofmt`（全部 186 个 `.go` 文件）、`go vet ./...`。
2. 本机三套构建：默认 amd64（AVX2/AVX-512 按 CPU 派发）、`-tags purego`（纯标量路径）、`GOEXPERIMENT=simd`。三套分别有 222、196、224 项顶层测试通过，0 失败。
3. 交叉构建与 vet：`linux/arm64`、`linux/riscv64` 的默认与 `purego` 构建，`js/wasm` 的构建与 vet。
4. 跨架构实跑：QEMU 7.2.22 用户态下，arm64 NEON 与 riscv64 RVV 两份测试二进制（根包、`internal/vp8`、`internal/vp8l`）全部通过，分别为 202 / 206 项顶层测试通过，0 失败。

跳过项均为需要外部环境变量或外部样本的可选测试，不是失败；具体清单见第 4、5 节。

完整回归未重测 x86 性能；ARM64 手机基准已在 2026-12-31 刷新到 `8463b26`（见 6.2 节），x86 数据仍引用此前结果（见 6.1 节）。

## 1. 测试对象

最近提交（新 → 旧）：

| 提交 | 内容 |
|---|---|
| `ed7be6c` | 补录 ARM 基准设备说明；新增 RVV 脏向量测试（quantize16、IDCT4x4、预测残差） |
| `8a28f98` | arm64 NEON / riscv64 RVV 解码内核（环路滤波、VP8L 减绿/颜色/ARGB 重排/不依赖左邻的预测器行） |
| `0e6d3b0` | ARM64 单核基准报告 `docs/arm-asm-vs-libwebp.md` |
| `2c20702` | 四主机单核基准重测，写入 README 中英基准表 |
| `2185b34` | 文档、CI 门禁与基准表更新 |
| `7e75683` | arm64 NEON / riscv64 RVV 编码与基础内核 |

`asm` 相对 `main` 的改动包括：amd64 AVX2/AVX-512 编解码内核与有损编码优化、arm64/riscv64 的 NEON/RVV 内核、正确性修复（q80+ 首分区溢出重试、分段段号映射、Huffman 查表预算、WASM 尺寸校验等）。机制与取舍见 `docs/optimization-log.md` 与 `docs/lossy-optimization-guide.md`。

## 2. 测试环境

| 项目 | 本机 | 跨架构运行主机 |
|---|---|---|
| 系统 | Windows amd64 | Linux amd64 宿主，QEMU 7.2.22 用户态 |
| CPU | Ryzen 7 7840HS（Zen4，AVX2/AVX-512） | 模拟 ARMv8-A（NEON）；模拟 RV64 + V 扩展（`-cpu rv64,v=true,vext_spec=v1.0`） |
| Go | `go1.27.5 windows/amd64` | `go1.27.5` 交叉编译 `linux/arm64`、`linux/riscv64` |

## 3. 静态检查与构建

| 检查 | 命令 | 结果 |
|---|---|---|
| 代码格式 | 全部 186 个 `.go` 文件转 LF 后 `gofmt -l` | 0 个文件有差异 |
| 静态分析 | `go vet ./...` | 无告警 |
| arm64 交叉构建 | `GOOS=linux GOARCH=arm64 go build ./...`、`go vet ./...`、`go build -tags purego ./...` | 通过 |
| riscv64 交叉构建 | 同上，`GOARCH=riscv64` | 通过 |
| wasm 构建 | `GOOS=js GOARCH=wasm go build ./wasm/...`、`go vet ./wasm/...` | 通过 |

说明：Windows 上工作区检出为 CRLF，直接对磁盘文件运行 `gofmt -l` 会把整文件报成差异；上表按仓库内的 LF 内容检查。CI 在 Linux 上执行同样的 `gofmt` 门禁。`js/wasm` 只做构建与 vet，单元测试需要使用 `wasm_exec.js` 注入的 JS 运行环境，本轮未执行。

## 4. 本机功能测试（amd64）

单元格为 PASS 数 / SKIP 数；时间为单包 `go test -v` 的实测墙钟时间（不同轮次会有百毫秒级波动）。

| 构建 | 根包 | `internal/vp8` | `internal/vp8l` | `wasm` | 合计 |
|---|---|---|---|---|---|
| 默认 | 109 / 2，1.64 s | 61 / 1，2.12 s | 41 / 1，1.35 s | 11 / 0，0.49 s | 222 PASS，4 SKIP，0 FAIL |
| `-tags purego` | 108 / 2，2.36 s | 47 / 1，2.41 s | 30 / 1，0.75 s | 11 / 0，0.50 s | 196 PASS，4 SKIP，0 FAIL |
| `GOEXPERIMENT=simd` | 109 / 2，1.70 s | 61 / 1，2.63 s | 43 / 1，0.74 s | 11 / 0，0.47 s | 224 PASS，4 SKIP，0 FAIL |

命令行：

```bash
go test -count=1 ./...
go test -tags purego -count=1 ./...
GOEXPERIMENT=simd go test -count=1 ./...
```

跳过项（默认构建与 purego 相同）：

| 测试 | 跳过原因 |
|---|---|
| `TestEncodeOutputDir` | 未设置 `WEBP_ENCODE_DIR` |
| `TestRealFileRoundTrip` | 未设置 `WEBP_TEST_FILE` |
| `TestPlanesAgainstReference` | 未设置 `VP8_TEST_FILE` |
| `TestDecodeFile` | 未设置 `VP8L_TEST_FILE` |

`purego` 下 `internal/vp8` 少 14 项、`internal/vp8l` 少 11 项 PASS，是依赖架构专用内核的对照测试在纯标量构建中不参与或自行跳过（如 AVX-512 与汇编内核对照），其余用例与默认构建一致。

主要覆盖：

- **逐字节 / 逐像素基线**：`TestEncodeLossyGoldenBytes`（有损小图逐字节基准）、`TestDecodeIntoGoldenVectors`（金标准解码向量）、根包 `testdata` 夹具与动画帧、`image.Image` 接口。
- **内核与标量对照**：amd64 AVX2/AVX-512 内核各测试（`TestFilter246*`、`TestAddGreenSIMDMatchesScalar`、`TestARGBToNRGBASIMDMatchesScalar`、`TestInverseColorSIMDMatchesScalar`、`TestPredictorRowSIMDMatchesScalar` 等）；riscv64 RVV 内核与标量对照（`Test*RVVMatchesScalar` 等）以及本轮新增的脏向量测试 `TestQuantize16RVVDirtyVectorState`、`TestIDCT4x4RVVDirtyVectorState`、`TestPredictorResidualRVVDirtyVectorState`（先污染向量寄存器再与标量结果比对）。
- **边界与回归**：q80+ 首分区溢出重试（`m13_firstpartition` 相关）、分段段号映射（`m13_segment_mapping`）、有损质量阈值（`encode_quality_test`）、Huffman 查表预算耗尽、WASM 尺寸校验、布尔解码器与滤波测试。

## 5. QEMU 跨架构测试

测试二进制交叉编译后上传到 QEMU 主机运行；根包测试需要 `testdata` 位于运行目录或按相对路径可见。

| 架构 | 根包 | `internal/vp8` | `internal/vp8l` | 合计 |
|---|---|---|---|---|
| arm64（NEON） | 108 PASS / 2 SKIP | 56 PASS / 1 SKIP | 38 PASS / 1 SKIP | 202 PASS，4 SKIP，0 FAIL |
| riscv64（RVV） | 108 PASS / 2 SKIP | 59 PASS / 1 SKIP | 39 PASS / 1 SKIP | 206 PASS，4 SKIP，0 FAIL |

命令示例：

```bash
GOOS=linux GOARCH=arm64 go test -c -o vp8_arm64.test ./internal/vp8
qemu-aarch64-static ./vp8_arm64.test -test.timeout 300s

GOOS=linux GOARCH=riscv64 go test -c -o vp8_riscv64.test ./internal/vp8
SWB_FORCE_RVV=1 qemu-riscv64-static -cpu rv64,v=true,vext_spec=v1.0 \
    ./vp8_riscv64.test -test.timeout 300s
```

说明：

- 跳过项与第 4 节相同（`TestEncodeOutputDir`、`TestRealFileRoundTrip`、`TestPlanesAgainstReference`、`TestDecodeFile`），均为需要外部样本或环境变量的可选测试。`internal/vp8` 的 `TestEncodeRealContent` 在补齐 `testdata` 相对路径后已实际通过，计入上表。
- QEMU 7.2.22 下用 `SWB_FORCE_RVV=1` 强制启用 RVV 路径；该变量只是测试钩子，生产路径由 `riscv_hwprobe` 探测 V 扩展，缺失时回退标量。NEON 是 ARMv8-A 基线，无需探测。
- 本轮新增解码内核在 QEMU 上的对照测试全部通过：`TestFilter246SIMDMatchesScalar`、`TestAddGreenSIMDMatchesScalar`、`TestARGBToNRGBASIMDMatchesScalar`、`TestInverseColorSIMDMatchesScalar`、`TestPredictorRowSIMDMatchesScalar`；riscv64 的三个脏向量测试经 `-test.v` 确认实际执行并通过，不是 SKIP。
- 根包的金标准解码向量与 `testdata` 夹具在 arm64、riscv64 上均通过。

## 6. 性能基准（引用）

本轮提交主体是 arm64/riscv64 解码内核、文档与测试；x86 编解码路径没有功能性改动（`8a28f98` 对共享代码只做了颜色变换尾部的拆分与内核派发钩子），第 6.1 节的数据仍然有效。本轮没有重新跑性能基准。

### 6.1 x86 四主机单核 P/G（README Benchmark，基线 `2c20702`）

同机、同一物理核，Go 与 Pillow 12.2.0 / libwebp 1.6.0 交替 3 轮取均值；`P/G = Pillow 均值 ÷ Go 均值`，>1 为 Go 更快。

| 单核 P/G | Ryzen 9 5950X（Zen3, AVX2） | Xeon E5-2682 v4（Broadwell, AVX2） | Xeon Gold 6230（AVX-512） | Ryzen 7 7840HS（Zen4, Windows） |
|---|---|---|---|---|
| 有损编码 q75 | 1.16 | 1.17 | 1.11 | 2.73 |
| 有损编码 q50（aerowaves） | 1.05 | 1.08 | 1.02 | 2.50 |
| 有损编码 q90（aerowaves） | 1.56 | 1.56 | 1.51 | 4.02 |
| 无损编码 Method 1 | 1.35 | 1.52 | 1.42 | 1.68 |
| 有损解码 | 1.23 | 1.22 | 1.10 | 1.91 |
| 无损解码 | 1.22 | 1.34 | 1.22 | 1.71 |

5950X 典型绝对耗时：有损 q75 四图 1233.9 ms 对 1436.6 ms；q90 aerowaves 3929.4 ms / 6,738,958 B 对 6132.2 ms / 6,871,180 B；无损编码 3622.1 ms 对 4904.6 ms；有损解码 293.5 ms 对 360.6 ms；无损解码 449.3 ms 对 549.6 ms。

注：Windows 上 Pillow 的有损基线比 Linux 慢，7840HS 的 P/G 偏高，跨机只比较同机 P/G。E5-2682 v4 与 Gold 6230 为共享主机，测试期间有背景负载。

### 6.2 ARM64 手机单核 vs libwebp（`docs/arm-asm-vs-libwebp.md`，基线 `8463b26`）

Xiaomi 2608BPX34C（玄戒O3，无 root Termux，`taskset -c 4`，CPU4 上限约 2.294 GHz），Go 与 libwebp 1.6.0 C API 交替 3 轮：

- 有损编码 q75：Go 快 1.17–1.91×，输出小 15.9–20.8%，PSNR 低 0.02–2.17 dB。
- 有损编码 q90 texture：基本持平（libwebp/Go 1.01×）；Go 输出小 6.8%。
- 无损编码：取决于 libwebp 的 `method` 设置（`method=0` 下 Go 快 1.38×、体积小 55%；`method=2` 下 libwebp 体积小 3.3% 但约慢 4.2×）。
- 解码：libwebp 仍全面更快，Go 慢约 1.1–2.7×（2048² 有损 0.433×、无损 0.857×）；相比上一版，`8a28f98` 的 NEON 内核缩小了差距。

这份报告已刷新到 `8463b26`，包含 `8a28f98` 新增 NEON 解码内核在手机上的实测收益。

## 7. 解码内核覆盖矩阵

| 解码环节 | amd64 | arm64 | riscv64 |
|---|---|---|---|
| VP8 普通环路滤波 `filter246` | AVX2 | NEON | RVV |
| VP8 4×4 IDCT | AVX2 | NEON | RVV |
| YUV→RGBA、色度上采样 | AVX2 | NEON | RVV |
| VP8L 减绿逆变换 | AVX2 | NEON | RVV |
| VP8L 颜色逆变换 | 默认标量（`GOEXPERIMENT=simd` 走 `archsimd`） | NEON | RVV |
| VP8L ARGB→NRGBA 重排 | AVX2 | NEON | RVV |
| VP8L 逆预测模式 11 | AVX2 | 标量 | 标量 |
| VP8L 逆预测行（模式 0/2/3/4/8/9） | 标量 | NEON | RVV |
| VP8L 逆预测其余模式（1/5/6/7/10/12/13） | 标量 | 标量 | 标量 |
| 熵解码（bool 解码、VP8L 哈夫曼变长码） | 标量 / 查表 | 标量 / 查表 | 标量 / 查表 |

标志为“标量”的项是串行依赖或收益不足而保留的通用循环；arm64/riscv64 上的 NEON/RVV 项为本分支 `8a28f98` 补齐。

## 8. 局限与未覆盖

- QEMU 仅验证正确性，不能代表真实硬件性能。`8a28f98` 新增的 arm64 NEON 解码内核已在手机实测（见 6.2 节）；riscv64 RVV 解码内核仍只有 QEMU 验证，没有实机基准。
- 本机 Windows 环境缺少 cgo 工具链，本轮未运行 `go test -race`；并发正确性依据代码审查与现有并发测试。
- `js/wasm` 只做了构建与 vet，未在浏览器或 Node 下执行测试。
- 4 项需要外部样本或环境变量的可选测试默认跳过（见第 4 节）。
- x86 性能基准测于 `2c20702`，本轮未重测；ARM64 手机报告已在 `8463b26` 上刷新（含 `8a28f98` 解码内核）。

## 9. 结论

静态检查、本机三套构建、跨架构构建与 QEMU 实跑全部通过，0 失败。测试基线 `ed7be6c` 与本报告提交一并推送后，`origin`、`gitea`、`gitlab` 三个远端的 `asm` 分支与本地 HEAD 一致。
