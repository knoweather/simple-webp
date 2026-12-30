# simple-webp 审查问题清单

审查日期：2026-12-24
基线：工作树（`main` 1202dcb + 未提交的 T1 动画按帧随机解码改动，12 个修改文件 + 2 个新测试文件）。CT133（go1.27.1）：
`CGO_ENABLED=0 go build ./...`、`go vet ./...`、`go test -count=1 ./...` 通过（4 包 ok，165 条 PASS），`go test -race -count=1 ./...` 通过。

状态：`OPEN` / `FIXED` / `WONTFIX`。2026-12-24 复核：以下 7 项均已 `FIXED`，
修复与 T1 按帧访问改动一并提交到 `main`。

---

## [WEBP-1] 动画单帧位流尺寸不受画布/帧头约束，可绕过内存预算 — FIXED（中｜已验证）

- 位置：`animation.go:106-129`（`frameLimits` 只按 `canvas×frames` 计预算）、`animation.go:219-243`（每帧解码仍给默认 `1<<27`）、`internal/vp8/vp8.go:203,427-429`（按位流宽高直接分配 y/cb/cr 平面）
- 复现：104 字节动画（16×16 画布、16×16 帧），把 VP8 载荷宽高字段改成 11584×11584；`FrameAt(0)` 报 `invalid bitstream`，但 `totalAllocDelta=194 MB`。若位流有效，快路径还会先解整幅再因尺寸不符回退 `compositeFrameAt` 重解第 0..i 帧，重复分配/解码。
- 期望：单帧解码上限与画布/帧头声明尺寸取 min 并计入总预算；位流声明尺寸与帧头不符时在分配前拒绝。
- 修复：`frameLimits` 先校验动画标志并只返回调用方预算与画布像素的较小值；每个帧解码器再通过 `decodeAnimationFrame` 在分配前比对 VP8/VP8L 头与 ANMF 头宽高（必须相等），并把上限收紧到“调用方预算、画布、帧头声明像素”的最小值。快路径不再先解整幅再回退重解。
- 回归：`TestAnimationFrameRejectsBitstreamDimensionsBeforeDecode`（16×16 画布篡改为 11584×11584 头，拒绝且总分配 <16 MB）、`TestAnimationFrameBudgetIncludesCanvas`。

## [WEBP-2] `AddFrame` 接受 ALPH+VP8L 并写出非法流 — FIXED（中｜已验证）

- 位置：`edit.go:103-133`、`chunk.go:554-610`、`writer.go:294`
- 现象：`AddFrame` 不拒绝 ALPH + VP8L 组合，`MarshalBytes` 成功（258 B），本库 Strict 重解析报 `frame 0 carries both ALPH and VP8L`，与 README「WriteTo returns an error for … an ALPH next to a VP8L」不符。`writer.go:294` 只查顶层 `w.ALPH`+`w.VP8L`。
- 期望：`AddFrame` 与帧序列化路径校验同一规则；补往返测试。
- 修复：新增 `validateFramePayload`，要求每帧恰有一个 VP8/VP8L 且 VP8L 不得带 ALPH；`AddFrame`、`ANMF.data()`（`MarshalBytes`/`WriteTo` 实际经历的路径）与 `AddRawChunk(ANMFChunk, ...)` 共用该规则。拒绝时不改变帧列表或原序列化结果。
- 回归：`TestAddFrameAndWriterRejectALPHWithVP8L`。

## [WEBP-3] WASM 入参类型未校验，非字节参数会终止实例 — FIXED（低｜Node 实跑）

- 位置：`wasm/wasm.go:214-224`（`bytesFromJS` 对其他类型直接 `Length()`/`CopyBytesToGo`）；新增 `webpFrameIndex`/`webpDecodeFrame`（`wasm/wasm.go:119-179`）同样继承（`decodeFrameFunc` 只校验 index）
- 现象：传 string/number/null 会在 `js.FuncOf` 回调内抛 JS TypeError/panic，终止整个 WASM 实例而非返回 `{error}`，与 README 文档不符。
- 期望：先做 `instanceof Uint8Array` 检查并返回 `{error}`。
- 修复：`bytesFromJS` 先检查 `js.Value.Type() == TypeObject`，再用 `instanceof Uint8Array`/`ArrayBuffer` 选择视图；其他类型返回错误对象，五个入口共用。
- 回归：用 Go 1.27.1 构建 `GOOS=js GOARCH=wasm`，在 Node 22 中实例化；对 string/number/null/undefined/普通对象/Uint16Array/boolean 共调用 35 次五次入口，均返回 `{error}`，之后合法 `webpDecode`/`ArrayBuffer` 调用仍成功，实例未终止。

## [WEBP-4] `frameOffsets` map 只增不减，删帧不回收 — FIXED（低｜代码验证）

- 位置：`edit.go:141-155`（`RemoveFrame` 不清理 `w.frameOffsets`）、`webp.go:334-337`
- 现象：被删帧及 subs/位流长期被 map 引用不可回收。
- 修复：`RemoveFrame` 删除被删帧的 `frameOffsets` 条目；`DeleteRawChunk(ANMFChunk)` 清空整个 map；解析后追加的帧从不加入 map。
- 回归：`TestRemoveFrameReleasesFrameOffsets`。

## [WEBP-5] 锁使用不一致，并发编辑+取帧存在数据竞争 — FIXED（低｜代码验证）

- 位置：`animation.go:153-180,194-229,277-319` 读 `w.ANMFs`/`w.frameOffsets` 不取 `RLock`；`edit.go:123-131,145-151` 持写锁修改；`image.go:120-126` 仅用 `Once`
- 说明：`-race` 全绿只说明现有测试未并发编辑。
- 期望：读路径统一 `RLock` 或文档明确不支持并发编辑。
- 修复：`FramesWith`/`FrameAt`/`FrameIndex`/`AnimationInfo`、`ToImageWith`/`DecodeInto`、`Image`/`At`/`Bounds` 持读锁；内部 `*Locked` 路径不递归取锁。`AddFrame`/`RemoveFrame`/`SetImage` 的修改与缓存 `Once` 重置持写锁，`SetImage` 还在写锁内二次确认动画状态。README 与 `Webp` 注释说明并发范围，导出字段直接修改仍需调用方同步。
- 回归：`TestConcurrentAnimationEditsAndReads`（AddFrame/RemoveFrame/InvalidateCache 与按帧读写、Image/At 并发），`go test -race -count=1 ./...` 全绿。

## [WEBP-6] 弱解析与 wasm 对动画判定不一致 — FIXED（低｜代码验证）

- 位置：`animation.go:194,277`（仅看 `len(w.ANMFs)` 当动画）vs `wasm/api.go:162`（按 `HasAnimation` 判静态图）
- 现象：「有 ANMF 但 VP8X 无动画位」的文件两入口结论不同。
- 修复：统一以 VP8X 动画位（`HasAnimation`）为判据，Go 的 `FramesWith`/`FrameAt`/`FrameIndex`/`AnimationInfo` 与 WASM 的 `Decode`/`DecodeFrames`/`DecodeFrame`/`FrameIndex` 均一致；`Info.FrameCount` 对非动画返回 0。宽松解析仍保留 ANMF 结构供检查。
- 回归：`TestAnimationFlagIsAuthoritativeForFrameEntryPoints`、`TestFlaglessAnimationConsistent`。

## [WEBP-7] 文档与提交状态 — FIXED（低）

- T1 改动（含 536 行新测试）尚未提交到 `main`，实跑对象是工作树。
- `DESIGN.md` 仍是 2026-10-17 v1 稿（module 路径 `github.com/XC-Zero/simple-webp`、go 1.23 与 `go.mod` 不符）。
- 已知缺口（README 已列）：`EncodeOptions.Lossless` 被忽略；有损编码仅帧内、单残差分区；VP8L 距离码线性；meta-Huffman 仅 2 组；动画无帧差分/裁剪；无增量解码/缩放裁剪。
- 修复：T1 改动与本次审查修复已提交到 `main`；`DESIGN.md` 已重写为当前实现说明（`github.com/knoweather/simple-webp`、Go 1.27.1、实际目录/API/预算/并发/WASM），仍按仓库 `.gitignore` 作为本地内部草稿不随仓库发布。README 中“尺寸不符回退合成”的旧描述已改为分配前拒绝，并同步并发与 WASM 入参说明；上述已知缺口仍保留并如实记录。

---

# 第二轮审查：汇编加速改动（2026-12-30）

基线：工作树未提交改动（95 项，含 arm64/riscv64 编码内核、VP8L 预测代价内核、AVX-512 路径）。
验证环境：Windows + Go 1.27.5，`go build ./...`、`go vet ./...`、`go test -count=1 ./...`、
`go test -tags purego ./...`、`GOEXPERIMENT=simd go test ./...`、`GOOS=linux GOARCH=arm64|riscv64 go build`、
`GOOS=js GOARCH=wasm go build` 全部通过。下表 4 项均不在这批测试的覆盖范围内；arm64/riscv64 未在真实硬件跑过，
结论来自逐指令核对规格语义。

2026-12-30 复核：以下 4 项均已 `FIXED`。验证：`go test -count=1 ./...`、`go test -tags purego -count=1 ./...`、
`go vet ./...`、`GOOS=linux GOARCH=arm64|riscv64 go build`（含 `-tags purego`）通过；arm64/riscv64 的
predictor 内核与新增条纹单测在 QEMU 7.2.22 用户态下实跑 PASS。

## [WEBP-8] AVX-512 探测漏检 AVX512DQ，`VPMOVM2D` 可触发 #UD — FIXED（高）

- 位置：`internal/vp8l/predictor_avx512_amd64.s:588-620`（`cpuHasAVX512VP8L`，掩码在 611-614），`predictor_avx512_amd64.s:216,494`（mode 11 路径）
- 现象：探测掩码为 `0x40010000`，即 CPUID leaf7 EBX 的 bit16（AVX512F）+ bit30（AVX512BW）；
  内核实际只用到这两类指令，唯一例外是两处 `VPMOVM2D K1, Z11`，该指令要求 **AVX512DQ**（bit17）。
  本机 Ryzen 7840HS 恰好具备 DQ，因此本地测试无法暴露。
- 影响：在只有 F+BW 的合法 CPUID 组合上，`useAVX512` 为真，任意 16×16 内部预测块的 mode 11 代价计算会执行非法指令。
- 修复：`predictor_avx512_amd64.s` 的探测掩码改为 `0x40030000`（F + BW + DQ）；`predictor_amd64.go` 注释、两份 README 与 `docs/optimization-log.md` 的 AVX-512 前提同步为 F+BW+DQ。缺少 DQ 的 CPU 现在回退 AVX2 路径。

## [WEBP-9] 四个架构预测代价内核的提前返回条件与标量不一致 — FIXED（中）

- 位置：`internal/vp8l/predictor_amd64.s:91`、`predictor_avx512_amd64.s:91`、`predictor_arm64.s:262`、`predictor_riscv64.s:294`
- 现象：标量 `predictorCostsInterior`（`internal/vp8l/encode.go:522`）判的是 `c0 == 0 || c1 == 0`；
  四个内核先 `OR(c0, c1)` 再判零，等价于 `c0 == 0 && c1 == 0`。三处 asm 注释写的是“任一为零”，实现与注释也不符。
- 影响：行基线/列基线恰有一侧恒同色的块（条纹块），内核返回的 7 项代价数组与标量逐值不等，
  违背等价性契约；当前调用方选出的 mode 不变（0 代价不会被更小代价打败），码流不受影响，但会白算 5 个模式。
- 修复：四个内核改为分别判断：`c0 == 0` 或 `c1 == 0` 任一成立即跳零填充（amd64/AVX-512 用两次 `TESTQ+JZ/JNZ`，arm64 用 `CBZ/CBNZ`，riscv64 用 `BEQZ/BNEZ`），注释与标量一致。
- 回归：四个架构测试各加 `TestPredictorCostsStripeEarlyReturn*`，覆盖“每行同值非黑（c1=0、c0≠0）”与“块内全黑、左邻列非黑（c0=0、c1≠0）”，断言内核与标量 7 项逐值一致，并确认两种图案确实落在只有一侧为零的分支。

## [WEBP-10] `quantize16AVX2` 使用 YMM 后缺 `VZEROUPPER` — FIXED（低）

- 位置：`internal/vp8/quant_amd64.s:131`（`RET` 前无 `VZEROUPPER`），使用 `Y0-Y7、Y12-Y15`
- 现象：仓库内其余 AVX 内核（`fdct_amd64.s`、`idct_amd64.s`、`block_amd64.s`、`predictor_amd64.s` 等）均以 `VZEROUPPER` 收尾，只有量化内核漏掉。
- 影响：每个 4×4 块调用一次，返回 Go 代码后若执行 legacy SSE，Intel CPU 上产生 AVX-SSE 过渡惩罚；
  不影响结果正确性。
- 修复：`internal/vp8/quant_amd64.s` 在 `RET` 前补 `VZEROUPPER`；`go test ./internal/vp8 -run TestQuantize16` 通过。

## [WEBP-11] `top2Luma4Modes` 平局下标与注释声明不一致 — FIXED（低）

- 位置：`internal/vp8/encode_rd.go:372-385`，对照 `topLuma4Modes`（同文件 `345-361`）
- 现象：注释声明“与 `topLuma4Modes` 的前两个结果逐项一致”，但 `topLuma4Modes` 是选择排序，
  第一轮交换会改变剩余元素次序。例 `sad = {5,5,3,余≥5}`：`topLuma4Modes` 前两项为 `[2,1]`，`top2Luma4Modes` 返回 `[2,0]`。
- 影响：两项代价同为 5，`evalLuma4Block` 只用 `sad[second]` 判剪枝，码流不受影响；属函数契约/注释偏差，
  后续若按 idx 比较会踩到。
- 修复：按选择排序两轮的真实顺序重写 `top2Luma4Modes`：第一轮取最小下标（严格 `<`），第二轮按交换后的下标顺序扫描（位置 `i` 上除 `i == best` 放原下标 0 外都是原下标 `i`），平局与 `topLuma4Modes` 逐项一致。
- 回归：`TestTop2Luma4ModesMatchesTop`，含 `{5,5,3,9…}` 等指定平局样例与 2 万组随机数组，断言前两项与 `topLuma4Modes` 完全相同。

---

# 第三轮：阶段 13 有损编码修复（2026-12-30）

详见 `docs/optimization-log.md` 阶段 13 与 `docs/lossy-optimization-guide.md` 第 8 节。

## [WEBP-12] 首分区超过 19 位上限，大图 q≥80 编码报错 — FIXED（高）

- 位置：`internal/vp8/encode.go`（帧标签的首分区长度字段）、`encode_segment.go`、`encode_rd.go`
- 现象：5568² 输入在 q≥80 时首分区长度超过帧标签的 19 位上界 524287，编码报错（三台机器上 q90 均失败），而 Pillow 的 q90 正常。
- 修复：超限时按递增的亮度模式位惩罚重试（`penaltySchedule`），仍放不下则走全 DC 兜底 `encodeAllDCFallback`；只有上限连全 DC 都容不下才返回 `ErrTooLarge`，不再报错中止或静默截断。`pen=0` 路径的码流与旧实现逐字节相同。
- 回归：`internal/vp8/m13_firstpartition_test.go`；4 图 × q79/q85/q90/q100 首分区均小于上限、Pillow 均可解码且 PSNR 正常。

## [WEBP-13] 分段段号写反，解码端 2/3 两段对调 — FIXED（高）

- 位置：`internal/vp8/encode_segment.go`（`writeSegmentID`）
- 现象：解码端的段号是「读出的位 + 2」，旧代码对段 3 写 `false`、段 2 写 `true`，解码端把 2/3 两段对调：编码端按 +d 量化、解码端按 +2d 反量化，重建从第一个宏块起分叉并随预测累积误差。5568² aerowaves 分段 q90 修复前 PSNR 仅 18.68 dB，修复后 36.13 dB（码流 6,204,658 → 6,204,670 B）。
- 修复：按解码端的段号映射重写段号位的编码。
- 回归：`TestSegmentReconstructionMatchesDecode`、`TestSegmentQualityCloseToUnsegmented`（旧代码下立即失败）。
