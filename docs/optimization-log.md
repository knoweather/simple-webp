# simple-webp 编码/解码优化记录

按修改轮次记录本次工作的目的、方向、具体改动与实测结果。只写机制与取舍，不贴大段代码；涉及的关键函数名、常量与测试名可对照源码查阅。

- 日期：2026-12-29 ~ 2026-12-30
- 分支：`main` 为当前开发线；`experiment` 为 `GOEXPERIMENT=simd` 实验线，`asm` 为早期解码行内核分支（均已并入 main 历史）
- 测试样本：夜间卫星 4 张 5568×5568 RGB 产品图（advis / aerowaves / nightvis / thunderstorm）
- 基准机器：Xeon E5-2682 v4（Broadwell，仅 AVX2，64 核，单核实测 `GOMAXPROCS=1`）；开发机（Ryzen 7 7840HS，支持 AVX-512，有背景负载时波动较大）
- 对照：Pillow 12.2.0 / libwebp 1.6.0（`lossless=True, method=0`；有损 `quality=75, method=4`），单次编码均为单线程

## 总览

| 阶段 | 方向 | 关键结果（单核） |
|---|---|---|
| 0 | 差距分析（x2.md） | 找出 5 类原因，发现「Huffman 深度回退平衡码」是最大单项 |
| 1 | 无损编码核心算法（Method 1/2） | 4 图 159.48 MB → 109.00 MB（−31.7%） |
| 2 | 纯 Go 编码提速（并行/写出路径） | E5-2682 v4 墙钟 13.85 s → 11.63 s（多核）；体积 108.95 MB |
| 3 | 并行 LZ77 实验 | 正确但无收益，完整回退 |
| 4 | 无损解码提速（查表 Huffman/位读取/变换 SIMD） | 单核解码 3.21 s → 2.20 s（原慢 35%，反超 5.6%） |
| 5 | 有损编码 Go 微优化（预测/IDCT 地址提升等） | 16.4 s → 15.7 s |
| 6 | 无损编码纯 Go 再优化（预测代价融合/缓存单遍/LZ77 插入） | 4 图 ~31 s → ~28 s；有损 15.7 s |
| 7 | 手写 amd64 汇编 + 位流/token 打包 | E5-2682 v4 无损 aerowaves −8%（预取）；有损 36.5–37.7 s → 29.2 s |
| 8 | VP8L 预测代价/残差 AVX2 内核 | E5-2682 v4 aerowaves 8.6–9.1 s → 7.5–7.6 s；4 图 ~40 s |
| 9 | AVX-512 档（VP8L 预测内核）+ ARM/RISC-V 后续 | 7840HS aerowaves 再快 4–8%；输出逐字节一致 |
| 10 | 热点函数（无损 LZ77/缓存估算/位写出、有损量化/预处理/预测/成本估算） | 7840HS aerowaves 单核：无损 M1 4.06→2.33 s（1.74×），M2 21.9→15.1 s（1.45×），有损 3.78→2.89 s（1.31×）；输出逐字节一致 |
| 11 | 有损热点再优化（代价表预计算、行指针、掩码合并、AVX2 YCbCr） | 7840HS 4 图 ly75 9.23→8.13 s（1.135×）；码流逐字节一致 |
| 12 | 残差+正变换+量化融合 AVX2 内核 | 7840HS 4 图 ly75 8.06→7.74 s（1.041×，aerowaves 1.056×）；码流逐字节一致 |
| 13 | 首分区溢出修复（重试+全 DC 兜底+分段段号修复）+ 有损编码重做（候选剪枝/P2 缓存/查表/AVX2 SAD8/rdScale 配平） | 7840HS aerowaves q75 2569→1701 ms（1.53×），4 图 ly75 8236→5329 ms（1.545×）；体积 +0.96%、PSNR −0.1~−0.3 dB；q80–100 不再报 ErrTooLarge |

最终单核实测（E5-2682 v4，4 图）：无损 **38.4–40.7 s / 108,996,866 B**（与优化前同尺寸）；有损 q=75 **29.2 s / 7,193,888 B**（逐字节不变）。

---

## 阶段 0：差距分析（只读，不改代码）

对照 x2.md 中 libwebp 与 simple-webp 的 4 图体积/耗时，拆出无损差距的来源（按影响排序）：

1. `buildLengths` 在最优 Huffman 树深超过 15 位时回退到 `balancedLengths`（近似等长码），大字母表下三棵树分别多花 16.6%/10.5%/12.8% 比特，约 9% 码流被浪费——**最大单项**，x2.md 原先排第一的「邻域距离码」实测只值 0.6%。
2. 编码端缺二维邻域距离码（1 像素距离 ~10 bit vs 1 bit）。
3. LZ77 贪心搜索简化（单遍、三像素哈希、链深 48、碰撞只留最长）。
4. 预测器仅 Method 2 且按 SAD 选块、固定 16×16；meta-Huffman 仅 2 组；颜色变换整图共用一组系数；颜色缓存固定 8 bit。
5. `Method` 语义是功能子集而非 effort 档，文档与代码 3 处不一致。

## 阶段 1：无损编码核心算法（12-29）

**目的**：在「默认 Method=1」下把体积拉到 libwebp 水平以内。
**方向**：补齐 libwebp 的编码能力 + 用精确比特估算替代启发式。

改动（`internal/vp8l/encode.go` 为主）：

- **package-merge 限长 Huffman**：新增 `packageMergeLengths`，`buildLengths` 树深超限时不再退回平衡码，而是求最优限长码。
- **编码端二维邻域距离码**：由解码端 `planeCodeToXY` 反推 `planeXYCode` 与 `planeDistanceCode`，`distanceCodeForWidth` 按宽度选择邻域码或线性码；成本模型也按邻域码计价。
- **精确估算与颜色缓存选择**：新增 `estimateSection`，按真实写出规则统计五组频次、建树并累加比特数（含缓存头与绿字母表变长）；`chooseCacheBits` 在 `{0, 4, 6, 8, 10, 11}` 中选估算最小者，取代命中率阈值；之后精简为 `{0, 8, 6, 10, 11}`。
- **候选写法赛跑**：Method 1 起预测器开/关各编码一次取更短者（预测器在残差重复率高的图上有效，但会破坏 LZ77 依赖的精确重复）；Method 2 再加颜色变换开/关、meta-Huffman、LZ77 比特成本模型（`lzCosts` / `estimateLZCosts` / `lz77WithCosts`）。
- **LZ77 参数**：哈希表位数 16→20，链深 48→96。

结果：4 图 159.48 MB → 109.00 MB（−31.7%），小于 libwebp 的 111.67 MB（−2.4%）；单核耗时变长（候选赛跑多遍编码）。

验证：新增 `m17_optimize_test.go`（邻域码往返/码值、package-merge 对暴力枚举最优性、Kraft 等式、深度上限）；4 图逐像素自检 + `golang.org/x/image/webp` 外部解码一致。

## 阶段 2：纯 Go 编码提速（并行与写出路径）

**目的**：抵消阶段 1 的耗时增长，墙钟压回旧版以下。
**方向**：去掉分配与二次遍历；互不依赖的工作并行。

- `writeCode` 用 `bits.Reverse32` 一次写出；`bitWriter.writeBits` 用局部 `buf` 批量写回。
- LZ77 内层比较改等长切片消边界检查；`lzHashBits` 按像素数自适应（12–22 位）；链深 128。
- 预测器内部块直读四邻居（省 `predictorAt` 分支）+ 代价为 0 提前结束。
- 熵编码改流式 `writeEventStream`，复用估算树，去掉每编码约 520 MB 的事件切片分配。
- `chooseCacheBits` 候选估算并行（<64K 像素仍串行）。
- `EncodeARGB` 候选写法并行：Method 1 两种、Method 2 四种；长度相同按固定顺序取先者保证输出确定。
- 预测器模式搜索/残差填充按行并行、缓存候选并行（每阶段 ≤8 worker）。

结果：E5-2682 v4 `-j 4` 墙钟 13.85 s → 11.63 s（比旧版快 16%），体积 108.95 MB；Method 2 94 s → 28.9 s。

## 阶段 3：并行 LZ77 实验（已回退）

**思路**：顺序 LZ77 每个位置入表一次且顺序递增，位置 i 的候选链只取决于像素，理论上可并行预计算每位置最优匹配。

- 第一版：全位置预计算。长匹配（如平滑区 run）在每个被覆盖位置重复比较到 4096 像素 → advis 单图 174 s（串行 4 s），灾难性变慢。
- 第二版：比较上限 48 + 哨兵值，顺序走查落到该位置时精确重算；token 序列与串行逐字节一致，但 E5-2682 v4 仍 11.69 s vs 11.63 s（额外工作量与内存带宽抵消并行）。
- 结论：不划算，完整回退；保留单线程 LZ77，只把匹配逻辑抽成 `findMatch`。

## 阶段 4：无损解码提速

**目的**：单核对比中无损解码慢 libwebp 35%，补差距。
**方向**：热点在 Huffman 逐位解码、位读取逐字节补位、VP8L 逆变换标量。

- **VP8L 变换 SIMD（来自 `experiment` 分支移植）**：`transform_simd.go` / `transform_nosimd.go` / `transform_simd_test.go`，减绿逆变换与颜色逆变换 256/512 位 `archsimd` 内核（`//go:build goexperiment.simd && amd64`），默认构建走 `transform_nosimd.go` 标量。
- **Huffman 查表解码**（`huffman.go`）：8 位根表（256 项）+ 7 位二级表（128 项/前缀）；位窗口不足、表项非法、截断时回退原逐位 `decodeSlow`，错误与消耗比特数完全一致。
- **位读取整块补位**（`bits.go`）：`fill()` 一次补 32 位（小端 4 字节装载）。
- 验证：新增 `m18_huffman_table_test.go`（随机规范码、随机流、所有截断位置快慢路径符号/错误/bitPos 一致；含 15 位长码的二级表路径）。

结果（7840HS 单核 5 轮均值）：无损解码 3.21 s → 2.20 s；Pillow 同批文件 2.24 s → 由慢 35% 变为快 5.6%。

## 阶段 5：有损编码 Go 微优化

**目的**：有损单核比 libwebp 慢 22%。
**方向**：预测/重建循环里重复的 `p.at()` 乘法与数组字面量提升到循环外。

- `pred.go`：`predict4` 的 TM/VE/HE、`predict8`/`predict16` 的 TM/VE/HE、`fillBlock`/`fillBlock4`/`set4` 改为行基址 + 步进。
- `idct.go`：`addIDCT4Plane`、`addIDCT4DCPlane` 提升行基址。
- 中间 `predHE` 误写成一行四值被 `TestEncode4x4IndependentDecoder` 与 `TestEncodeRealContent` 抓到并修正。

结果：有损单核 16.4 s → 15.7 s，码流大小 7,193,888 B 逐字节不变。

## 阶段 6：无损编码纯 Go 再优化

- `predictorCostsInterior`：7 个候选模式 {0,1,2,7,11,12,13} 的代价一次遍历算完，先算 0/1，任一为 0 提前返回（与逐模式平局规则一致）；`residualCost` 直接算逐通道模 256 差字节和，省掉打包再拆。
- `chooseCacheBits` 单遍多候选：token 只读一遍、拷贝像素只哈希一次分发给各候选缓存；候选精简为 `{0, 8, 6, 10, 11}`。
- LZ77 拷贝段哈希插入改滑动窗口：三个哈希像素沿位置复用，每位置只读一个新像素。
- 链深 128 → 96：省约 12% 编码时间，体积 +47 KB（+0.04%）。
- 试过 `quantize` 用定点倒数替代除法：微基准无收益、端到端略慢，回退（阶段 7 以「每块算一次 magic」的方式重新引入）。
- 测试：`m19_encode_speed_test.go`（融合预测代价 vs 逐模式逐值一致；单遍 chooseCacheBits vs 逐候选 estimateSection 选出的 cache_bits 与比特数一致）。

结果：4 图无损 ~31 s → ~28 s（体积 +47 KB）；有损不变。

## 阶段 7：手写 amd64 汇编 + 位流/token 打包

**目的**：纯 Go 优化后热点仍在 LZ77 与逐符号写出/逐块标量循环；按仓库既有模式（CPUID+XGETBV 探测、标量参考、逐位测试）引入手写 Plan 9 汇编。

**无损编码（`internal/vp8l/encode.go` 等）**

- `huffmanCode` 新增 `enc []uint64`（码长<<32 | 位反转码字），`writeSymbol` 改传指针；`writeEventStream` 把五棵码表提到局部切片并用闭包写出：写出阶段 1.38 s → 0.54 s。
- `token` 24 B 打包成 8 B：`a` 为字面量像素，`b` = `(dist-1)<<12 | (length-2)`（长度 4096、距离 1048456 恰好放下），访问器 `length()/dist()/literal()`；LZ77 微基准 1.30 s → 1.12 s。
- `findMatch`：`costs==nil` 时先查 `cand[bestLen]` 剪枝（链按距离递增，等长取近者，结果严格等价）+ 首像素预判 + 四路展开。
- `bitWriter` 攒满 32 位一次 `AppendUint32`（调用方 n ≤ 18），`finish` 按字节补齐；`bitWriter` 写出量降到 1/4 次 append。
- 哈希表位数试过 22→20：head 表 16 MB→4 MB，但冲突链变长，findMatch 0.9 s→2.1 s，整体更慢，已改回 22 位。
- 新增 `prefetch_amd64.s`（PREFETCHT0，SSE 基线指令无需探测）：LZ77 每轮预取 i+1 的哈希桶头，拷贝分支预取 `i+bestLen`；E5-2682 v4 aerowaves 9.7–10.0 s → 8.9–9.0 s。试过 PREFETCHT1 与提前 2 个位置，均更差，已弃。
- 试过 `chooseCacheBits` 定长数组指针版：先后因绿字母表未按 cacheBits 裁剪、dist 频次表长度 64 未裁到 40 导致解码失败；该版无速度收益，已回退（保留结构体版）。

**有损编码（`internal/vp8/`）**

- `quantizer` 结构体：每块算一次 `bias = q*40/100` 与定点倒数 `magic = floor(2^44/q)+1`（移位 44 覆盖 Y2 系数上限 16320），`level` 无分支（符号掩码取绝对值/还原符号）；新增 `m20_quant_test.go` 全值域比对。
- 新增 `idct_amd64.s`（`addIDCT4PlaneAsm`）：XMM 内两次 4×4 转置，`packssdw`+`packuswb` 两级饱和打包等价 `clip8`；`idct.go` 拆 `addIDCT4PlaneScalar` 与 `idct4x4Kernel` 派发变量。
- 新增 `block_amd64.s`：`sad4AVX2`、`sse4/8/16AVX2`、`residual4AVX2`；`sadBlock4`/`ssePlane` 用内核变量派发；`residual` 走按构建的 `residualBlock`（amd64 版看 `useAVX2 && !forceScalar`，避免函数变量导致栈数组逃逸）。
- `TestAVX2KernelsMatchScalarBitstream` 扩展为同时切回正变换、逆变换、4×4/16×16 SAD、SSE、残差内核，确认有损码流逐字节一致。

结果：无损侧靠哈希桶头预取把 E5-2682 v4 aerowaves 从 9.7–10.0 s 压到 8.9–9.0 s（4 图整体随后由阶段 8 再降）；有损 36.5–37.7 s → 29.2 s（−21%）。体积不变（108,996,866 B / 7,193,888 B）。

## 阶段 8：VP8L 预测器 AVX2 内核

- 新增 `internal/vp8l/predictor_amd64.s`：
  - `predictorCostsBlockAVX2`：16×16 内部块 7 模式代价一次算出。`VPSUBB`+`VPSADBW` 累加字节和；模式 11 用 16 位 `|t-tl|` 求和 + `VPCMPGTD` 选 left/top（修掉字节 `VPABSB` 对 ±255 差溢出的问题）；模式 12/13 用 16 位运算 + `VPACKUSWB` 等价 `clip8`；模式 0/1 任一为零提前返回与标量一致。
  - `predictorResidualBlockAVX2`：内部块按模式整块写残差；`encode.go` 残差填充改为按块处理，边缘块保持标量。
  - 开关 `forceScalarPredictor` 供测试；`predictor_amd64_test.go` 覆盖代价逐值、残差 7 模式逐像素、整段码流逐字节一致。
- 结果：E5-2682 v4 aerowaves 单核 8.6–9.1 s → 7.5–7.6 s（−13~16%）；4 图 ~40 s，体积 108,996,866 B 不变。

## 阶段 9：AVX-512 档 + ARM/RISC-V 后续

- 新增 `internal/vp8l/predictor_avx512_amd64.s`：
  - `predictorCostsBlockAVX512` / `predictorResidualBlockAVX512`：一行 16 像素正好 64 字节 = 一个 ZMM；模式 0/1/2/7 整行字节运算；11/12/13 按 32 字节两半宽化成 32 个半字（`VPMOVZXBW mem→Z`），`VPACKUSWB + VPERMD` 拼回连续 32 字节再 `VINSERTI64X4` 合成整行；模式 11 用 `VPCMPGTD→K1`、`VPMOVM2D`、`VPANDD/VPANDND/VPORD` 掩码混合。
  - 探测 `cpuHasAVX512VP8L`：CPUID leaf7 AVX512F + AVX512BW + AVX512DQ（模式 11 的 `VPMOVM2D` 需要 DQ），且 XCR0 `& 0xe6 == 0xe6`；派发 **AVX-512 → AVX2 → 标量**；测试钩子 `forceAVX2Only`。
  - Go 汇编 EVEX 适配：`VPAND Z` 写 `VPANDD`、`VMOVDQU` 写 `VMOVDQU32/8`；`VPMOVWB`/`VPBLENDMD`/`VPHADDD`/`VEXTRACTI128` 不可用，分别用 `VPACKUSWB+VPERMD`、`VPMOVM2D+位运算`、`VPSHUFD+VPADDD`、`VEXTRACTI32X4` 替代；2 操作数 `VMOVD/VMOVQ` 对 `X8+` 有编码坑，统一用 `X0–X7`。
  - `predictor_avx512_amd64_test.go`：标量/AVX2/AVX-512 三档代价逐值、残差逐像素、码流逐字节一致。
- Ryzen 7 7840HS aerowaves：AVX2 4.13–4.25 s → AVX-512 3.90–3.98 s（Zen 4 为双发射 256 位，约 4–8%）；码流 39,344,596 B（VP8L 载荷）不变。
- README 中英文更新：SIMD 段补充编码端内核与 AVX-512 档说明；roadmap 新增第 12 项 TODO（arm64 NEON 内核移植）与第 13 项 TODO（riscv64 RVV 内核，需工具链支持或手工编码指令）。

## 阶段 10：热点函数优化（12-30，接上一轮剩余热点）

**目的**：按阶段 9 末尾列出的剩余热点逐项消减；输出必须与优化前逐字节一致。
**测量环境**：Ryzen 7 7840HS（支持 AVX-512），Windows，`GOMAXPROCS=1`，样本 aerowaves 5568×5568；基线与改动版交替 5 轮取中位数。

**无损编码（`internal/vp8l/encode.go`）**

- 哈希桶头预取提前量 1 → 16：`lz77Search` 里 `head[h]` 的随机访问延迟基本被掩盖（阶段 7 在 E5-2682 v4 上试过提前 2 变慢，7840HS 上不同；实测 1→2 1.12×、2→16 累计约 1.25×）。
- 哈希链节点打包像素标签：`head`/`prev` 的 int32 存 `(像素混洗高位 << logN) | 位置`（标签只占第 31 位以下，保持非负，`-1` 仍是链尾）；沿链先比标签再决定是否读像素数组，链上随机读减少到原来的约 1/64~1/16；标签相同的候选仍走完整比较，结果逐字节不变。
- `chooseCacheBits`：拷贝 token 对各候选贡献相同、字面量只在命中时换计数，改为共享频次底账 + 命中计数，收尾再合成；四个缓存候选（8/6/10/11）展开、移位常量化，绿色字母表按候选长度裁剪（保证码长表尾部的游程与旧实现一致）。7840HS 0.83 → 0.25 s。
- `writeEventStream`：位写入状态放局部；字面量四个通道码两两合成（各 ≤30 位）一次写入，拷贝的长度/距离前缀与附加位合并写入；单符号表与越界保护集中在 `codeFor`。0.62 → 0.30 s。

**有损编码（`internal/vp8/`、`encode_lossy.go`）**

- 量化器预计算：`encoder.qz[4]` 在 `run` 开头由 `d.q` 构造一次，去掉每个 4×4 块的两次 64 位除法（`newQuantizer` 的 `2^44/q`）。
- 新增 `quant_amd64.s` 的 `quantize16AVX2`：十六个系数一次量化，并返回 16 位非零位图；64×32 定点乘法拆成两次 `VPMULUDQ`（magic 高/低 32 位），偶数通道直接用、奇数通道右移后计算再拼回；`quantize16Scalar` 为标量参考，`quant_other.go` 给其它架构回退，`quant_amd64_test.go` 覆盖多个量化因子与值域并比对位图。
- `lastNZ`：位图拆低/高八位查 256 项表（`zzLastLo/Hi`），替代逐系数分支扫描（`quantBlock`、`transformLuma16`）。
- `evalLuma4Block`：先 `top2Luma4Modes` 取前两名判断剪枝，只有需要四个候选时才排完整 `topLuma4Modes`。
- `costBit` 改为扁平表 `bitCostFlat[bit*256+prob]` 无分支取值（原先后者为按 bit 分支并分散取表）；`normShift` 改查表。
- `predict4`：一次计算块基址与顶/左邻居，删掉每像素 `plane.at`；`predTM/HE/VE` 复用行基址，`clip255` 用 `min/max` 无分支；`set4At`、`fillBlock4At` 替代重复的 `set4/fillBlock4`。
- `imageToYCbCr420`：按 2×2 块直接转换与平均（内点常量 4 路径），取消三块 15M 元素的累加数组与第二遍遍历。

**结果（7840HS 单核，aerowaves 5568²，交替 5 轮中位数；M2 为 3 轮）**

| 场景 | 优化前 | 优化后 | 倍数 |
|---|---|---|---|
| 无损 Method 1 | 4056 ms | 2331 ms | 1.74× |
| 无损 Method 2 | 21914 ms | 15134 ms | 1.45× |
| 有损 q=75 | 3776 ms | 2890 ms | 1.31× |

4 图 ×（Method 1 / Method 2 / 有损 q=75）共 12 个输出与优化前 SHA-256 逐一相同；Method 1 合计 108,996,866 B、有损 7,193,888 B 不变。

**验证**：`go test ./...`、`go test -tags purego ./...`、`GOEXPERIMENT=simd go test ./...`、`go vet ./...` 全部通过；`GOOS=linux GOARCH=arm64`、`riscv64`（含 `-tags purego`）交叉构建通过。

## 阶段 11：有损编码再优化（12-30，码流逐字节不变）

**目的**：针对阶段 10 后有损编码的热点再做一轮，保持输出与优化前逐字节一致。
**测量环境**：Ryzen 7 7840HS，`GOMAXPROCS=1`，aerowaves 5568²；基线为阶段 10 的二进制，交替 2 轮取中位数。

**改动**

- `estimateBlock4`：`tokenCostTable[plane][band][ctx][bit][node]`（init 时由 `defaultTokenProb` 与 `bitCostFlat` 算好），循环里直接取 float64 代价，不再每 token 由概率字节查 `bitCostFlat`；动态比特的若干分支改为直接选表项/常量。
- `predModeCostTable[above][left][mode]`：init 时用 `writePredMode` + costMode sink 展开 10×10×10 的模式码长；`evalLuma4Block` 的 `estimatePredMode` 调用改为一次查表（逐位相同的浮点值）。
- `topLuma4Modes` / `top2Luma4Modes`：代价与下标改存局部数组，内层只比数值，消除原实现里每次比较经 `idx` 再索引 `sad` 的大量边界检查与间接访问；`top2` 直接按第一轮交换后的位置映射回原下标（结果与选择排序前两项逐项一致）。
- `writeBlock4` / `putTokenRow`：行概率指针 `row` 在 (band, ctx) 变化时取一次，节点不再做四维下标；估算路径在函数入口已分流；`e.sink()` 改为直接用 `e.tok`。
- `loadAndMaskLuma4` / `loadAndMaskLuma16` / `loadAndMaskChroma`：把 loadCoeffs* 与 setMasks* 合成一次遍历，反量化的同时按同一批值算非零掩码（保留原掩码位布局与清除语义）。
- `loadCoeffsLuma16` / `loadCoeffsChroma` 中原来 `if z==0` 分支与重复的 `int32(qq)` 转换提升到循环外；`estimateLuma4Tokens` 直接调用 `estimateBlock4`，不再切换 `e.estimating` 与绕道 `writeBlock4`。
- `boolEncoder.putBit`：需要定稿字节的冷路径拆成 `putBitSlow`，热路径只保留区间更新；`blockIsNonZero` 改为 `lastNZ[n] != 0`（与逐系数扫描等价）。
- 新增 `ycbcr_amd64.s` 的 `rgbToYCbCr420StripAVX2`：每次把相邻两行的 8 个 NRGBA 像素展开成 32 位通道，按 `rgbToYCbCrLimited` 的定点系数与偏置计算 Y/Cb/Cr（把 +16/+128 合进 32768 偏置），VPHADDD 做 2×2 平均并打包写出；`ycbcr420TryAVX2` 处理整 8 列与成对行，剩余列与奇数底行走标量；`ycbcr_other.go`/`purego` 回退标量。`ycbcr_amd64_test.go` 覆盖 8 倍数/非 8 倍数/奇数宽高，对照标量逐字节一致。

**结果（7840HS 单核，4 张夜间卫星 5568²，交替 2 轮中位数，有损 q=75）**

| 图像 | 优化前 | 优化后 | 倍数 |
|---|---|---|---|
| advis | 2364.8 ms | 2087.0 ms | 1.133× |
| aerowaves | 2912.5 ms | 2616.7 ms | 1.113× |
| nightvis | 1952.5 ms | 1696.1 ms | 1.151× |
| thunderstorm | 1998.9 ms | 1734.1 ms | 1.153× |
| 合计 | 9228.6 ms | 8133.9 ms | **1.135×** |

4 张图的输出字节数（1916166 / 3091708 / 1042016 / 1143998）与 SHA-256 与优化前逐一相同。

**验证**：`go test -count=1 ./...`、`go test -tags purego -count=1 ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=arm64|riscv64`（含 `-tags purego`）构建通过。

**整理**：删除被合并前的旧函数（`loadCoeffs*`/`setMasks*`/`estimatePredMode`/`sink`），`putToken` 改用 `tokenRow` 行指针结构，幅值分类抽成 `tokenCategory`，两张预计算表移到独立 `init`；详尽设计说明与维护注意见 `docs/lossy-optimization-guide.md`。

## 阶段 12：残差+正变换+量化融合内核（12-30，码流逐字节不变）

**目的**：模式搜索里每个候选 4x4 块都要依次走 residual → fdct → quantize，三步分开时正变换后的十六个系数先写回栈上的临时块、量化再读回，每块还要多两次 ABI0 包装调用。把这条链路合成一个 AVX2 内核。

**改动**

- 新增 `internal/vp8/fused_amd64.s` 的 `residualFdctQuantize4AVX2`：残差（`VPMOVZXBD` + `VPSUBD`）留在四个 XMM 行寄存器里，行寄存器直接做 4x4 正变换，输出拼成两个 YMM 接量化序列；DC 通道在寄存器内用 `dcQ` 单独算一次、覆盖第 0 个结果并修正位图最低位。返回 16 位非零位图，与三步路径的系数、位图逐值一致。
- `fused_amd64.go` / `fused_other.go`：有 AVX2 且不是 `forceScalar` 时走融合内核；其它情况（`purego`、arm64/riscv64 等）返回 `ok=false`，由 `encode.go` 的 `transformBlock4` 回退到原来的三步路径（各自架构的内核或标量参考实现）。`transformLuma4` / `transformChroma` 统一走 `transformBlock4`；Y16 的 Y2 路径不变。
- `fused_amd64_test.go`：随机块、全白/全黑、零残差与多组量化因子下，对照 `residualBlockScalar` + `fdct4x4Scalar` + `quantize16Scalar` + `dcQ.level` 核对 levels 与位图。

**结果（Ryzen 7 7840HS，`GOMAXPROCS=1`，4 图 ly75，基线为阶段 11 的 runner，交替 2 轮中位数）**

| 图像 | 优化前 | 优化后 | 倍数 |
|---|---|---|---|
| advis | 2064.1 ms | 1988.6 ms | 1.038× |
| aerowaves | 2571.2 ms | 2435.2 ms | 1.056× |
| nightvis | 1683.5 ms | 1647.9 ms | 1.022× |
| thunderstorm | 1737.0 ms | 1666.5 ms | 1.042× |
| 合计 | 8055.8 ms | 7738.2 ms | **1.041×** |

4 图 ly75 的 bytes/SHA-256 与阶段 11 完全相同（gold 逐项核对）；ll1 路径未改，SHA 同样一致。

**验证**：`go test -count=1 ./...`、`go test -tags purego -count=1 ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=arm64|riscv64`（含 `-tags purego`）、`GOOS=js GOARCH=wasm` 构建通过。

## 阶段 13：首分区溢出修复 + 有损编码重做（12-30）

**目的**：① 5568² 大图 q≥80 首分区超过帧标签 19 位上限 524287 直接报错（三台机器上 q90 均 panic，Pillow q90 正常），先在不改合法码流的前提下修复；② 解码侧已大幅提速、Go 有损单核相对 Pillow 仍慢 1.37–1.47×，在允许改码流的前提下把有损编码提速到 ≤1750 ms（aerowaves q75）并守住体积/质量红线。

### 13.1 首分区溢出修复（A：pen=0 码流逐字节不变）

**成因**：首分区约 91% 是 4×4 亮度模式位（q90 时 1,363,076 个 4×4 块平均 3.235 bit），5568² 高质的模式位总和超过 512 KB。

**改动**（`internal/vp8/encode.go`、`encode_segment.go`、`encode_rd.go`）：

- `encoder` 新增 `modeBitPenalty` / `forceDC` / `maxHdr` / `firstPartitionLen`；`run` 用 `e.maxHdr`（默认 `maxFirstPartition = 1<<19-1`）检查首分区长度。
- RD 代价里给亮度模式位加额外权重：`evalLuma4Block` 代价为 `dist + λ·(token+mode) + pen·mode`，`chooseLumaMode` 的 Y16/4×4 选择同样计入 `pen` 乘模式位（4×4 的外层再加一次，实际权重 λ+2·pen，把模式位压得更快）。`pen=0` 时所有分支不改变原浮点累加，码流与旧代码逐字节相同。
- `encodePlan` 先用 `pen=0` 跑一遍（不超限的输入输出不变）；遇 `ErrTooLarge` 按 `penaltySchedule = {4,8,16,32,64,128,256,512}` 逐级重试（每次新建 encoder），仍超限走全 DC 兜底 `encodeAllDCFallback`：全部宏块 Y16 DC 亮度模式 + chroma DC、关 skip 标志（`useSkipProb=false`）、关分段、强制 `buildMacroblock`；再不行返回包装过的 `ErrTooLarge`（不 panic）。`EncodeWithOptions`（含 Segment 竞赛）、`EncodeToTarget`、动画帧共用该路径。
- 新增 `allDCFirstPartitionBound(mbw, mbh)`：全 DC 兜底每宏块固定 4 个判决，首分区只随宏块数增长；16383²（1024×1024 宏块）上界 450,579 B（限值 524,287，余量 73,708 B）。
- **发现并修复分段段号写反的旧 bug**（`encode_segment.go: writeSegmentID`）：解码端是「段 = 读出的位 + 2」，旧代码对段 3 写 `false`、段 2 写 `true`，导致解码端把 2/3 两段对调——编码端按 +d 量化、解码端按 +2d 反量化，重建从第一个宏块就分叉且误差顺预测累积：5568² aerowaves 分段 q90 修复前 PSNR 仅 18.68 dB，修复后 36.13 dB（码流大小 6,204,658 → 6,204,670 B）。新增 `TestSegmentReconstructionMatchesDecode` / `TestSegmentQualityCloseToUnsegmented` 两个回归测试（旧代码下立刻失败）。

**实测（7840HS，aerowaves 5568²；A 完成时、B 之前）**

- 回归：q75 `3,091,708 B / sha 1159051a…`、q79 `3,727,796 B / sha 09b706b4…`、首分区 477,134 / 516,917 与旧一致；ll1 aerowaves `39,344,616 B / sha ad29fe6c…` 一致。
- q80–q100（pen 重试后首分区均 < 524,287，Pillow 12.2.0 全部可解码）：

| q | 首分区 B | 总大小 B | PSNR dB |
|---|---|---|---|
| 75 | 477,134 | 3,091,708 | 33.480 |
| 79 | 516,917 | 3,727,796 | 34.235 |
| 80 | 437,670 | 3,982,004 | 34.478 |
| 85 | 448,423 | 5,012,370 | 35.338 |
| 90 | 450,647 | 6,677,424 | 36.434（libwebp 6.87 MB / 36.49 dB） |
| 95 | 432,998 | 9,420,894 | 37.641 |
| 100 | 275,231 | 13,329,556 | 38.294 |

- 四图 × q79/q85/q90/q100 全部成功（首分区 107,075–516,917 B），Pillow 全部可解码且 PSNR 正常；其中 advis q90 旧代码首分区 544,579 报错，修复后 426,385 B / 40.95 dB。
- Segment=true：aerowaves q90 6,204,670 B / 36.13 dB（修复段号后）；q75 3,013,354 B / 33.31 dB。
- 单测（`m13_firstpartition_test.go`）：pen=0 与 `EncodeWithOptions` 逐字节一致；`maxHdr` 调小触发重试（分段/不分段都覆盖，解码 PSNR 与未受限相差 ≤0.3/0.5 dB、首分区不超限）；只容得下全 DC 时走兜底（逐位读出头部确认无分段/skip 标志、每个宏块 Y16 DC + chroma DC、解码 PSNR≥12 dB、与直接 forceDC 字节一致）；限值 8 B 时 `errors.Is(err, ErrTooLarge)` 且不 panic；全 DC 上界算术与 16²–512² 实测 ≤ 上界。512² 噪声 q90 实测：pen=0 首分区 8,908 B，pen 4→512 依次 8,265 / 7,597 / 6,374 / 5,217 / 3,502 / 2,012 / 1,748 / 1,706 B，forceDC 1,427 B。

### 13.2 有损编码重做（B：允许改码流，目标追平 libwebp）

**改动**（按落地顺序，每项实测后保留；均与旧码流不同，合法、确定性、纯 Go 与 AVX2 逐字节一致）：

- **候选剪枝**（`encode_rd.go`）：`y16Candidates` 2→1（−9%，体积 +0.23%）；`luma4Candidates` 4→3（−7%，+0.45%）；4×4 方向预筛门槛 `luma4FlatSAD` 32→64，同时把单候选剪枝的绝对门槛拆成独立的 `luma4PruneSAD` 保持 32——实测把剪枝门槛也提到 48/64 会让平滑图（nightvis/thunderstorm）体积涨 2–3%，只提预筛门槛更划算；色度模式加 SAD 预筛 `chromaCandidates=2`（−2.6%，体积 +0.1~0.2%）。
- **全零 Y16 快速路径**：Y16 赢家量化后系数全零（skip 宏块）时直接定 Y16，跳过十六个 4×4 块的完整搜索；q75 触发 30,200 / 121,104 个宏块（25%），码流不变，省约 2%。
- **第二遍复用第一遍系数**（`encode.go`）：第一遍把每宏块 `levels`（偏置后 int16）与 `lastNZ`、`skip` 缓存进 `pass1Levels/pass1LastNZ/pass1Skip`（宏块数 ≤ `pass1StoreMaxMB = 131072` 才启用，约 97 MB）；第二遍直接恢复并写 token，不再预测/变换/重建（`replay && storePass1` 分支）；像素平面保留第一遍结果（与解码逐像素一致，`TestEncodeReconstructionMatchesDecode` 继续成立），只清宏块状态；超门槛大图回退原重建路径。约省 7%。
- **`loadSource` 整行 `copy`** + 右侧补齐列填末像素：去掉逐像素越界分支，省约 40 ms。
- **`estimateBlock4` 系数代价查表**（`encode.go`）：把「在 (plane, band, ctx) 下写幅值 1..10 的系数」整棵 token 树代价（含恒为 1 bit 的符号位）与全零/续块/结尾位预计算成 128×16 的表（2 的幂补齐 + 掩码索引便于消边界检查），每个系数一次查表；幅值 >10 走原逐项公式。省约 80 ms（个别块因浮点分组差 1 ULP 改变决策也不影响实测 PSNR/体积）。
- **token 写出路径三分**：`writeBlock4` 先按 `estimating` 走 `estimateBlock4`，第一遍统计走 `writeBlock4Collect`（只计数，直接调 `putBit` 的固定概率位整段省掉），第二遍走 `writeBlock4Emit`（直接 `e.tok.putBit`，不再经 `putToken`）；删除死代码 `putToken`。省约 50–60 ms，码流逐字节不变。
- **`predict4` 按模式懒加载邻居**：每个模式只读自己用到的上/左/右上像素，DC/TM/HE 不再进 `x&15==12` 分支取 `d.tr`；码流逐字节不变。
- **新增 `internal/vp8/enc_sad8_amd64.s` 的 `sad8AVX2`**：色度预筛的 8×8 绝对差之和（逐行 `VPMOVZXBW/VPSUBW/VPABSW/VPADDW` 累加 + 乘一横加），`enc_sad8_amd64.go` 在 `useAVX2 && !forceScalar` 时替换 `sadPlane8Kernel`，其它架构/purego 走标量 `sadPlane8Scalar`，逐位一致；`enc_sad8_amd64_test.go` 覆盖多 stride/起点/极端值。省约 100 ms。
- **`rdScaleDefault` 0.0375→0.115**：把剪枝换来的体积涨回去（见下表）。

**最终 A/B（Ryzen 7 7840HS，`GOMAXPROCS=1`，绑 CPU4，4 图 5568² q75，旧/新二进制交替 3 轮取中位数）**

| 图像 | 旧 ms | 新 ms | 倍数 | 旧 B / sha 前缀 | 新 B (+%) | 旧 PSNR → 新 PSNR |
|---|---|---|---|---|---|---|
| advis | 2094.3 | 1376.9 | 1.521× | 1,916,166 / 5958206d | 1,936,466 (+1.06%) | 37.169 → 36.981 (−0.19) |
| aerowaves | 2605.4 | 1700.7 | 1.532× | 3,091,708 / 1159051a | 3,105,992 (+0.46%) | 33.480 → 33.404 (−0.08) |
| nightvis | 1736.2 | 1128.0 | 1.539× | 1,042,016 / 9871ea66 | 1,057,762 (+1.51%) | 39.830 → 39.541 (−0.29) |
| thunderstorm | 1799.6 | 1123.7 | 1.601× | 1,143,998 / 01c5e495 | 1,163,054 (+1.67%) | 37.679 → 37.562 (−0.12) |
| 合计 | 8235.5 | 5329.4 | **1.545×** | 7,193,888 | 7,263,274 (+0.96%) | — |

- 新码流 sha 前缀：advis `41bb94ee…`、aerowaves `a72bef00…`、nightvis `bdfb1a8b…`、thunderstorm `9fe72a02…`；`-tags purego` 编的 runner 输出与 amd64 逐字节相同（aerowaves q75 sha 一致）。
- 质量红线（aerowaves q75 体积 ≤ 当前 +0.5%、PSNR ≥ 当前 −0.1 dB）：新 3,105,992 B（+0.46%）、33.404 dB（−0.08 dB，实测旧 33.480）。
- Pillow 解码：4 图 q75 与 q90/q85/q90-seg/q100 均正常解码；Go 解码 RGBA SHA-256 与 Pillow 解码逐像素一致（4 图 q75、aero q90 seg、advis q90 全部核对）。
- 高质路径在新编码器下仍正常：aero q85 `5,061,958 B / 35.29 dB`（首分区 512,587）、q90 `6,738,958 B / 36.39 dB`（515,517）、q90 Segment `6,245,652 B / 36.05 dB`（503,525）、q100 `13,426,002 B / 38.29 dB`（510,214）、advis q90 `4,019,526 B / 40.84 dB`（508,492），首分区均 < 524,287。
- **其他三图的变化**：体积 +1.1~1.7%、PSNR −0.1~0.3 dB（rdScale 提到 0.115 换回 aerowaves 体积所致；候选剪枝让平滑/噪声图略吃亏）。aerowaves 硬指标（≤+0.5%、≥−0.1 dB）满足，四图合计体积 +0.96%、PSNR 平均约 −0.17 dB，属重定基准可接受范围，但下次调参需注意不要把 rdScale 再往上推。

**质量 guard 重设**（`encode_quality_test.go`；阈值 = 新实测 ×1.01 上取整、PSNR = 新实测 −0.18 dB 下取整）：

| 用例 | 旧实测（约） | 新实测 | 新阈值（B / dB） |
|---|---|---|---|
| gradient 640×480 q50 | 2975 B / 42.83 dB | 2954 B / 42.76 dB | 2984 / 42.57 |
| gradient 640×480 q75 | 3755 B / 44.46 dB | 3802 B / 44.48 dB | 3841 / 44.29 |
| edges 640×480 q75 | 5957 B / 32.55 dB | 5948 B / 32.38 dB | 6008 / 32.20 |
| noise 640×480 q75 | 154394 B / 15.74 dB | 154698 B / 15.75 dB | 156245 / 15.56 |
| noise 400×300 q50 | 49176 B / 15.57 dB | 49308 B / 15.57 dB | 49802 / 15.39 |
| noise 400×300 q90 | 88870 B / 15.80 dB | 88926 B / 15.80 dB | 89816 / 15.62 |

理由：阶段 13 重定码流基准（y16Candidates 2→1、luma4Candidates 4→3、luma4FlatSAD 64、色度 2 候选、rdScale 0.0375→0.115），旧阈值按旧码流实测，必须按新实测重设；各用例新实测相对旧值体积在 ±1.3% 内、PSNR 在 ±0.17 dB 内。另在根包新增 `TestEncodeLossyGoldenBytes` 锁定小图 q75 逐字节基准（468 B / `4a447620…`，含 Segment=true 择优后同值）。

**逐步实测（aerowaves q75 单次 pinned 运行，供参考；机器噪声 ±30 ms）**：基线 ~2600 → y16 2→1 2371 → +全零快速路径 2328 → +flatSAD 64 2083 → +色度预筛 2020 → +第二遍系数缓存 1930 → +loadSource/跳标缓存 1837 → +estimateBlock4 查表 1755 → +token 写出三分 1711 → +sad8 AVX2 1700 → 保留第一遍平面（免第二遍重置）1619（之后切换到最终 3 候选/rdScale 配置，3 轮 A/B 中位 1701）。

**验证**：`go test -count=1 ./...`、`go test -tags purego -count=1 ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=arm64|riscv64`（含 `-tags purego`）、`GOOS=js GOARCH=wasm` 构建通过；`gofmt` 干净（新增/改动文件）。

### 13.3 跨机对照（v3 终版代码 vs Pillow 12.2.0 / libwebp 1.6.0）

同机同物理核、Go/Pillow 交替 3 轮取均值的单核结果；`P/G = Pillow 均值 ÷ Go 均值`（>1 = Go 更快）：

| 单核 P/G | Ryzen 9 5950X（Zen3, AVX2） | Xeon E5-2682 v4（Broadwell, AVX2） | Xeon Gold 6230（AVX-512） | Ryzen 9 3950X（Zen2, 高负载） | Ryzen 7 7840HS（Zen4, Windows） |
|---|---|---|---|---|---|
| 有损编码 q75（4 图） | 0.731 → **1.131** | 0.697 → **1.101** | 0.679 → **1.107** | 0.692 → **1.052** | 1.778 → **2.81** |
| 有损编码 q50（aerowaves） | 0.667 → **1.029** | 0.651 → **1.062** | 0.631 → **1.024** | 0.626 → 0.931 | 1.624 → **2.69** |
| 有损编码 q90（aerowaves） | 失败 → **1.533** | 失败 → **1.534** | 失败 → **1.500** | 失败 → **1.396** | 失败 → **4.55** |
| 无损编码 Method 1（4 图） | 1.333 → 1.338 | 1.507 → 1.504 | 1.393 → 1.390 | 1.142 → 1.142 | 1.683 → 1.76 |
| 有损解码（4 图） | 0.822 → **1.282** | 0.818 → **1.227** | 0.708 → **1.116** | 0.861 → **1.307** | 1.067 → **1.91** |
| 无损解码（4 图） | 0.694 → **1.261** | 0.749 → **1.349** | 0.655 → **1.230** | 0.711 → **1.324** | 0.821 → **1.69** |

- 有损 q75 四图合计体积 7,193,888 → 7,263,274 B（+0.96%）；对 libwebp 6,943,000 B 约 +4.6%（单图 1.8–8.4%）。aerowaves q75 PSNR 33.480 → 33.404 dB，libwebp 33.33 dB；q90 体积 6,738,958 B 比 libwebp（6,871,180）小 1.9%。
- 5950X / E5-2682 v4 / Gold 6230 / 3950X / 7840HS 各有 v1（旧）与 v3（终版）完整 Suite A/B/C 结果；v3 的每轮原始结果未随仓库发布，只保留本节汇总。3950X 负载 22–39 属高噪声；E5-2682 v4/Gold 6230 是共享机，均有背景负载。
- Windows 上 Pillow 有损基线比 Linux 慢，所以 7840HS 的 P/G 偏高，跨机只比较同机 P/G。

## 验证汇总

- `go test ./...`、`GOEXPERIMENT=simd go test ./...`、`go test -tags purego ./...`（全部标量路径）均通过；`go vet ./...` 无告警。
- `GOOS=linux GOARCH=arm64`、`riscv64` 构建通过。
- 4 张图 × Method 1/2 共 8 个码流用 `golang.org/x/image/webp`（libwebp 移植）解码逐像素一致；Method 1 合计 108,996,866 B，Method 2 合计 108,878,264 B。
- E5-2682 v4（仅 AVX2）交叉运行 `vp8`/`vp8l`/根包测试全通过；AVX-512 用例自动 SKIP，AVX2 路径测试通过。
- 无损解码对比：多轮均值 2.11 s vs Pillow 2.24 s；有损解码 1.89 s vs 1.69 s（仍慢约 12%，热点 `filter246` 等）。
- 临时基准/测试文件均已清理；`README.md`、`README.zh-CN.md` 与相关源码、测试注释已同步更新。

## 当前剩余热点与后续方向

（阶段 12 优化后；阶段 11 的 Ryzen 7 7840HS 单核 profile，aerowaves 有损 q75）

- 有损：写码流路径 `writeBlock4`/`putTokenRow`/`putBit`（~19%）与 `estimateBlock4`（~10.6%）仍是最大头；`addIDCT4PlaneAsm`（~5.3%）、`predict4`（~6%）、`evalLuma4Block` 自身（~3.4%）、`loadAndMaskLuma4`、`sadBlock4AVX2`。阶段 12 把 residual/fdct/quantize 合成一个内核后，三段各自的独立占比下降（整体 ly75 约 4%）。
- 无损：`findMatch`（~37%，哈希链指针追逐的随机内存延迟）、`writeEventStream`（~17%，逐符号位写出）、`chooseCacheBits`（~11%，4 候选缓存模拟）、`lz77Search` 自身（~14%，哈希插入与 token 追加）。
- 平台：arm64 已有 NEON 版 `chroma_arm64.s`、`yuvrgb_arm64.s`、`internal/vp8/{block,fdct,idct,quant}_arm64.s`、`internal/vp8l/{predictor,prefetch}_arm64.s`（无运行期探测）；riscv64 已有 RVV 1.0 版 `yuvrgb_riscv64.s`、`chroma_riscv64.s`、`internal/vp8/{block,fdct,idct,quant}_riscv64.s`、`internal/vp8l/predictor_riscv64.s`（`riscv_hwprobe` 探测 V 扩展，无扩展时回退标量）。仍只有 amd64 版：有损的环路滤波、融合内核与 8x8 SAD，根包的 `ycbcr_amd64.s`，以及 VP8L 的减绿逆变换、ARGB→NRGBA 重排与预测器模式 11（其它架构走标量参考实现）。
