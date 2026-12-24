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
