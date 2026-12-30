# 有损编码优化指南

本文面向后续维护者，说明有损编码路径上每一处改动为什么这样做、哪些保持码流
逐字节不变、哪些允许改变码流、哪里容易踩坑，以及怎么验证。第 1–7 节是不改变
码流的优化，第 8 节是首分区修复与允许改码流的编码器重做。
读代码时可以把本文当索引，对照具体函数看。

---

## 1. 先建立心智模型：一次有损编码发生了什么

入口 `EncodeLossyBytes`（`encode_lossy.go`）只有两件重活：

1. `imageToYCbCr420`：NRGBA → 4:2:0 的 Y/Cb/Cr；
2. `vp8.EncodeWithOptions`：VP8 帧编码。

VP8 编码器（`internal/vp8/encode.go` 的 `run`）走两遍：

```
pass 1（collect，e.collect=true，e.tok.dry=true）
  encodeAll → encodeMB（每个宏块）：
    ├─ chooseChromaMode   四种 8x8 色度模式，各做完整 RD 评估
    ├─ chooseLumaMode
    │    ├─ evalLuma16    四种 16x16 模式里按 SAD 取前 2 个做完整 RD
    │    └─ evalLuma4     十六个 4x4 块，每块按 SAD 取 1~4 个候选做完整 RD
    ├─ buildMacroblock    第一遍默认跳过（reuseSearchLevels=true，模式搜索
    │                     已经把赢家的系数与重建留在编码器里）
    └─ writeTokens        writeBlock4 遍历 token 树，此时只累计 counts，不写比特
  adaptTokenProb：根据 counts 把默认概率表调成本帧概率表

pass 2（replay，复用 pass 1 的 decisions）
  encodeAll → encodeMB：
    ├─ 直接使用 decisions（不再搜索模式）
    ├─ buildMacroblock  重新做预测/变换/量化/重建（replay 没有搜索留下的状态）
    └─ writeTokens       用本帧概率表真正写出比特流
```

关键事实：

- **模式搜索占大头（约六成）**。每个 4x4 块会进入
  `evalLuma4Block`：预筛若干预测的 SAD → 排序 → 1~4 个候选逐个执行
  「预测 → 残差 → FDCT → 量化 → 反量化+重建 → SSE 失真 → 码长估算」。
  码长估算（`estimateBlock4`）对每个候选都要遍历一遍 token 树。
- **pass 2 还有一条写码流 + 重建的路径**，其中 `boolEncoder.putBit`
  是逐比特的状态机，`buildMacroblock` 再做一遍变换与重建。
- 任何“加速”只要改变了浮点累加顺序、候选顺序（含平局规则）、提前退出条件，
  就可能改变 RD 决策，进而改变码流。所以本轮全部优化的验收标准是
  **输出逐字节不变**。

性能分析时用 `pprof` 看函数级和行级热点，再做改动前后交替 A/B；不要凭
直觉改“看起来热”的地方。

---

## 2. 等价性契约：哪些东西不能随便动

1. **浮点累加顺序**。RD 代价是 `float64(dist) + lambda*rate`，`rate` 是
   逐 token 累加出来的 `float64`。把多个 `costBit` 合并成预计算值时，必须
   保证每个加数、相加顺序与原实现相同；否则可能在训练样本上完全一致，在
   边缘块上因为 1 ULP 的差异改变模式选择。
2. **候选顺序与平局规则**。`evalLuma4Block` 里 `cost < bestCost` 是严格小于，
   同样代价时先评估的候选胜出；`topLuma4Modes` 是选择排序，它的平局顺序
   不是稳定排序（见 3.3）。
3. **提前返回条件**。例如 `estimateBlock4` 里 `last == n` 直接返回；
   `predictor` 里模式 0/1 任一为零返回零；量化/反量化的 `int16` 截断、
   非零掩码、`lastNZ` 的语义。
4. **历史行为也算契约**。例如 `loadAndMaskChroma` 的掩码清除语义（见 3.5）
   看起来像笔误，但改它会改变色度候选的判定与重建结果。没有决定整体重新
   基准前，保持原样并在注释里写明。
5. **跨架构与标量回退**。任何新内核都要有标量参考实现和一个 `purego`/
   其它架构的编译路径，并且代码要能在 `GOOS=linux GOARCH=arm64|riscv64`
   下构建通过。

验证手段：

- 内核级单元测试：新内核 vs 标量逐值/逐像素/逐字节一致；
- 端到端：4 张 5568² 夜间卫星 图 × q75 的 SHA-256 与体积逐一对齐；
- `go test ./...`、`go test -tags purego ./...`、`go vet ./...`、跨架构构建。

---

## 3. 逐项优化讲解

### 3.1 `estimateBlock4`：预计算 `tokenCostTable`

**问题**：`writeBlock4` 的估算版本 `estimateBlock4` 在模式搜索里对每个候选
块执行一次。原实现每个 token 都调用 `costBit(defaultTokenProb[...], bit)`：
取一个概率字节 → 按比特位选高半区 → 查 `bitCostFlat` → 加到 `bits`。

**方案**（`internal/vp8/boolenc.go`、`encode.go: estimateBlock4`）：

- 初始化时把 `defaultTokenProb[plane][band][ctx][node]` 的零/一代价预计算成
  `tokenCostTable[plane][band][ctx][bit][node]`（`float64`，约 17 KB，常驻
  L1 够用）。取值来自 `bitCostFlat`，与原 `costBit` 返回的位完全一致。
- 估算循环按 `(plane, band, ctx)` 取一次行指针 `p *[2][nProb]float64`，
  之后节点代价直接写 `p[1][2]` 这样的常量下标读取；动态比特的少数位置用
  `tokenBitCost(p, node, one)` 或 `costBit(fixedProb, bit)`，值与原实现相同，
  相加顺序也逐个保持原样。
- 节点编号对应 VP8 token 树：0 为 EOB/继续，1 为是否非零，2 起为幅值树节点。

**为什么正确**：表项是同一个 `bitCostFlat` 元素，不存在重新计算；循环里的
`bits += ...` 顺序与原实现一一对应，所以最终 `bits` 的浮点值逐位相同。

**维护注意**：`tokenCostTable` 的节点布局是 `[bit][node]`，不是
`[node][bit]`。原因是节点下标在循环里几乎都是编译期常量，写 `p[1][2]`
编译器可以直接折叠偏移，不再做边界检查；动态比特只有幅值分类那几个位置，
用 `tokenBitCost` 处理即可。

### 3.2 `predModeCostTable`：展开 4x4 模式二叉树

**问题**：每个候选块还要估算“写出该 4x4 预测模式”的码长：
`estimatePredMode` 调 `writePredMode(&e.cost, &predProb[above][left], mode)`
逐层走二叉树。它的概率只依赖相邻块的模式 `(above, left)` 和当前 `mode`，
完全是静态数据。

**方案**（`boolenc.go: init` 第二个 `init`，`encode_rd.go: evalLuma4`）：

- 建 `predModeCostTable[above][left][mode]`：10×10×10 的 `float64`。
- 初始化时直接创建一个 `costMode=true` 的 `boolEncoder`，对每组
  `(above, left, mode)` 调**同一个 `writePredMode`**，把 `costBits` 存进表。
- 运行期 `evalLuma4` 计算 `modeCost := &predModeCostTable[above[i]][left]`，
  在 `evalLuma4Block` 里 `rate = estimateLuma4Tokens + modeCost[mode]`。

**为什么正确**：表里的值是用运行期原来的同一段代码、同一串加法顺序算出来
的，只是提前算好；浮点结果位级一致。不要图省事自己用公式展开——那会改变
浮点求和顺序（例如把几项先相加再乘系数），边缘情况下 RD 结果可能翻。

### 3.3 `topLuma4Modes` / `top2Luma4Modes`：去掉间接索引，但保留选择排序语义

**问题**：这两个函数在原 profile 里合计约 160 ms。原写法
`if sad[idx[j]] < sad[idx[min]]` 在每次比较里：读 `idx` 数组 → 用值做下标再读
`sad`；编译器无法证明 `idx` 的元素落在 `[0,10)`，还插了多处 `panicBounds`
边界检查。每块最多做 32 次比较，开销很可观。

**方案**（`encode_rd.go`）：

- `vals := *sad` 拷贝到局部数组，`idx` 用常量字面量初始化；内层只比较
  `vals[j] < minVal`，下标只在交换时搬动。
- `top2Luma4Modes` 只做两件事：第一轮找最小下标 `best`；照选择排序把
  `vals[0]` 与 `vals[best]` 换位后，在位置 `1..9` 找最小位置 `secondPos`，
  再把位置映射回原下标（`secondPos == best` 时映射为 0）。

**为什么不能改成“更好的排序”**：候选顺序决定 RD 平局归属。选择排序的平局
顺序**不是稳定排序**：

```
sad = {5, 5, 3, ...}
选择排序前两项:  [2, 1]     // 第一轮把 3 换到 0 后，原下标 0 落到位置 2
稳定排序前两项:  [2, 0]
```

两者 `sad[second]` 相同，所以剪枝判断和最终码流目前在多数情况下不受影响，
但契约是“逐项一致”，`top2Luma4Modes` 必须复现选择排序第一轮换位后的位置
顺序。修改排序算法前先确认输出 SHA 不变，最好重做 4 图回归。

### 3.4 `writeBlock4` / `tokenRow`：每个 token 不再做四维下标

**问题**：`writeBlock4` 写出 token 树，原 `putToken(plane, band, ctx, node, bit)`
每调用一次就做 `e.d.tokenProb[plane][band][ctx]` 与
`e.counts[plane][band][ctx]` 的四维下标（各带边界检查），还要判断
`e.estimating` / `e.collect` / `e.tok.putBit`。

**方案**（`encode.go`）：

- `writeBlock4` 入口已经用 `if e.estimating` 分流到 `estimateBlock4`，所以
  走到下面时 `estimating` 一定为假，不必再在 `putToken` 里判断。
- 定义局部结构 `tokenRow`，保存当前 `(plane, band, ctx)` 的两行指针：
  `prob *[nProb]uint8` 与 `count *[nProb][2]uint32`。`tokenRowAt` 在
  `(band, ctx)` 变化时调用一次（每系数一次，而不是每 token 一次）。
- `putToken(row tokenRow, node int, bit bool)` 只做两件事：需要统计时
  `row.count[node][b]++`；需要写比特时 `e.tok.putBit(row.prob[node], bit)`。
  `row.prob[node]` 的 `node` 来自编译期常量，不再有边界检查。
- 固定概率的比特（159/165/145、符号位 `uniformProb`、额外位 `cat3456`）
  直接调 `e.tok.putBit`。

**维护注意**：

- `e.tok.dry` 在第一遍为真（只统计不产字节）；`putToken` 直接返回，不再
  进入 `putBit`，与原实现（`putBit` 开头判断 `dry` 返回）等价。
- `writeBlock4` 与 `estimateBlock4` 的 token 树代码是刻意重复的：前者带着
  计数/输出状态机，后者只做纯 `float64` 累加，合并会让估算热路径每次都
  判断一堆标志。重复的只有幅值分类，已经抽成 `tokenCategory` 共用。

### 3.5 `loadAndMaskLuma4/Luma16/Chroma`：反量化与掩码合并成一次遍历

**问题**：每个候选块原来依次调用 `loadCoeffs*`（写 `d.coeff`）与 `setMasks*`
（再扫一遍 `d.coeff` 算 DC/AC 非零掩码）。系数只有 16 个，但两遍遍历 +
函数调用在每候选每块上执行几百万次。

**方案**（`encode.go`）：一个函数里一边写反量化系数一边累计 `dc`/`ac` 标志，
遍历结束时一起更新 `d.nzDCMask` / `d.nzACMask`。

- Luma4：`dc` 用 DC 量化因子，其余 15 个用 AC 因子；`ac |= b2u32(v != 0)`。
- Luma16：Y2 先按 `y2[0]/y2[1]` 反量化再走 `inverseWHT` 把 DC 分散到 16 个块；
  再把每块的 AC 系数反量化并统计。顺序与原实现一致：**先 `inverseWHT`，再
  检查 `block[0] != 0`**。
- Chroma：八个块基址 256..368 连续，`for base := 256; base < 384; base += 16`
  即可；掩码位 = `base>>4`（16..23）。

**历史遗留注意（重要）**：色度掩码的更新是

```go
d.nzDCMask = (d.nzDCMask &^ 0x0f0000) | dcMask
d.nzACMask = (d.nzACMask &^ 0x0f0000) | acMask
```

色度 8 个块占掩码位 16..23（Cb 的 16..19，Cr 的 20..23），但 `&^ 0x0f0000`
只清了 Cb 的 4 位，Cr 的 4 位实际是按 OR 累积的。这是原实现就有的行为，
看起来像笔误，但修正它会改变色度候选的重建判定与码流。本次为保持码流
逐字节不变原样保留并加了注释；如果以后要修，请单独一轮，重新做全部图集
的基准与体积/质量对比。

### 3.6 `putBit` / `putBitSlow`：冷热路径分离

**问题**：`boolEncoder.putBit` 同时包含：costMode/dry 判断、区间更新、
以及每约 8 比特才发生一次的“定稿一个字节 + 进位回传”。函数体较长，不能
内联，热路径每次调用都带着冷路径的代码与栈帧。

**方案**（`boolenc.go`）：

- 热路径 `putBit` 只保留：算 `split`、更新 `low/rng`、查 `normShiftTable`、
  更新 `count`；`count >= 0` 时调用 `putBitSlow` 并返回。
- `putBitSlow` 负责原实现里 `count >= 0` 分支的全部动作：算 `offset`、
  检查进位并 `carry()`、`append` 一个字节、`low` 移位掩码、最后
  `e.low = low << uint(count)`（注意用的是旧的 `count`，即原实现里
  `shift = count; count -= 8` 之后的移位次数）。
- 热路径 `count < 0` 时直接 `e.low = low << uint(shift)`。

**为什么正确**：两条路径合并起来与原来的单函数逐语句等价，写出字节的时机
和内容不变。`putBitSlow` 使用 `count` 的原始值做最后一次左移，等价性就靠
这一点，重构时不要“顺手”改成 `count-8`。

### 3.7 `estimateLuma4Tokens` 与 `blockIsNonZero`

- `estimateLuma4Tokens` 原来设置 `e.estimating = true`、调 `writeBlock4`、
  清标志；而 `writeBlock4` 在估算模式下第一行就转到 `estimateBlock4`。
  现在直接调 `e.estimateBlock4(planeY1SansY2, ctx, false, 16*n)`，少一次
  标志切换与入口判断，行为等价。
- `blockIsNonZero` 原来循环扫 16 个系数判断是否有非零；量化时 `quantBlock`
  已经用非零位图算好 `lastNZ[n]`（最后一个非零位置+1，全零为 0），所以
  `lastNZ[n] != 0` 与“存在非零系数”完全等价，改成一行 `btou(...)`。

### 3.8 `imageToYCbCr420` 的 AVX2 内核（`ycbcr_amd64.s`）

**问题**：编码开始前要把整幅 NRGBA 转成 4:2:0 YCbCr，原实现逐像素做定点
乘法与 2x2 平均，4 张 5568² 图合计约一百多毫秒。

**标量公式**（`rgbToYCbCrLimited`）：

```
Y  = 16  + (16829*R + 33039*G +  6416*B + 32768) >> 16
Cb = 128 + (-9714*R - 19071*G + 28784*B + 32768) >> 16
Cr = 128 + (28784*R - 24103*G -  4681*B + 32768) >> 16
```

**内核设计**（每次处理相邻两行各 8 像素）：

1. 一行 8 个 NRGBA 像素正好 32 字节，`VMOVDQU` 进一个 YMM。小端 dword
   布局是 `A<<24 | B<<16 | G<<8 | R`，所以：
   - R = dword & 255
   - G = (dword >> 8) & 255
   - B = (dword >> 16) & 255
   得到三个 8 通道的 int32 向量。
2. 用 `VPMULLD` 做 32×32 有符号乘加。系数达到 33039，超过 int16，不能
   用 `VPMADDWD` 的 16 位路径；32 位乘法结果在 int32 内不会溢出（最大
   约 1.4e7）。
3. **偏置合并**：`16 + (x+32768)>>16` 等于 `(x + 32768 + 16<<16) >> 16`
   （对算术右移与整数加法成立：加 2^16 的整数倍可以移到移位里面）。
   Cb/Cr 同样把 +128 合进偏置，因此每个分量只需一次 `VPADDD` 偏置。
4. **不做 clamp 的依据**：输出是 R/G/B 的线性函数，极值只会出现在立方体
   角点（每通道 0 或 255）。检查 8 个角点可得 Y∈[16,235]、Cb/Cr∈[16,240]，
   全部在 [0,255] 内，所以标量里的 `clampByte` 对所有输入都不起作用；
   SIMD 省掉 clamp 仍逐位等价。
5. **2x2 色度平均**：先分别算出两行的 Cb、Cr（各 8 个 int32），
   `VPHADDD` 把相邻两列相加（每 128 位 lane 内成对相加并复制），
   再把两行的结果相加 → `+2` → `VPSRAD $2`，与标量 `(SumCb+2)>>2` 相同。
6. **打包回字节**：`VPSHUFB` 用掩码把每个 128 位 lane 里 4 个 dword 的
   低字节挤到 4 个连续字节位置；`VMOVD` 取低 lane 的 4 字节、`VEXTRACTI128`
   取高 lane 的 4 字节，写两个 `MOVL`。色度类似，只是每 lane 取两个字节再
   用 `SHLL $16; ORL` 拼成一个 dword。
7. **边界处理**：内核只处理“成对行 + 8 的整数倍列”。`ycbcr420TryAVX2`
   （`ycbcr_amd64.go`）负责循环并调用内核；宽度余数（`w & 7`）与奇数底行
   交给 `ycbcr420ScalarRowPair`（`encode_lossy.go`），与原来的标量逐块
   逻辑共用同一份代码。`ycbcr_other.go` 与 `-tags purego` 直接返回 false，
   整幅走标量。

**寄存器与常量约定**（asm 顶部有注释）：

- `Y8..Y15` 固定放八个乘法系数（其中 28784 同时是 Cb 的 B 系数与 Cr 的
  R 系数）；偏置、2、255 和两个 shuffle 掩码按需广播/加载到空闲的 `Y0..Y7`；
- `SI`/`R12` 两行源指针，`DI`/`R9` 两行 Y 目标，`R10`/`R11` Cb/Cr 目标，
  `CX` 为 8 像素组数；循环末尾 `VZEROUPPER`。

**维护注意**：改系数或偏置必须继续满足“合进偏置”和“无需 clamp”的条件；
如果不是在这个定点公式上等价，先补 `ycbcr_amd64_test.go` 的边界用例
（非 8 倍数宽、奇数宽高，以及纯色块/极端色）。

---

## 4. 清理与结构

本轮在功能改动之后做了代码整理，目标是让维护者能顺着名字读懂：

- 删除被合并后的旧函数（`loadCoeffsLuma4/Luma16/Chroma`、
  `setMasksLuma4/Luma16/Chroma`、`estimatePredMode`、`sink`）；
- `putToken` 参数从 5 个地址分量收成一个 `tokenRow`，调用处变成
  `e.putToken(row, 2, true)`；
- 幅值分类抽成 `tokenCategory`，`writeBlock4` 与 `estimateBlock4` 共用；
  `costBit` / `tokenBitCost` 各自的用途写在注释里；
- 两张预计算表的变量声明移到构建它们的 `init` 之前，并把预计算拆成第二个
  `init`（Go 按文件顺序执行同包 `init`，第二个读第一个生成的 `bitCostFlat`）；
- 注释统一解释“为什么”（布局、浮点顺序、平局语义、历史行为），删掉纯过程
  叙述。

新增/修改文件与职责：

| 文件 | 作用 |
|---|---|
| `encode_lossy.go` | `ycbcr420ScalarRowPair` 标量块处理、`imageToYCbCr420` 调度 |
| `ycbcr_amd64.go` / `.s` / `_test.go` | AVX2 YCbCr 内核、行循环、与标量逐字节对照测试 |
| `ycbcr_other.go` | 非 amd64 或 `purego` 的回退入口 |
| `internal/vp8/boolenc.go` | `putBit`/`putBitSlow`、`tokenCostTable`、`predModeCostTable` 初始化 |
| `internal/vp8/encode.go` | `tokenCategory`、`tokenRow`、`putToken`、`writeBlock4`、`estimateBlock4`、`loadAndMask*` |
| `internal/vp8/encode_rd.go` | `topLuma4Modes`/`top2Luma4Modes`、`evalLuma4Block` 用 `modeCost` 查表、`estimateLuma4Tokens` |

---

## 5. 实测结果与怎么读

### 5.1 同二进制 A/B（Ryzen 7 7840HS）

环境：Ryzen 7 7840HS，`GOMAXPROCS=1`，4 张 夜间卫星 5568×5568，ly75，
改动前/后二进制交替 2 轮取中位数：

| 图像 | 改动前 | 改动后 | 倍数 |
|---|---|---|---|
| advis | 2364.8 ms | 2087.0 ms | 1.133× |
| aerowaves | 2912.5 ms | 2616.7 ms | 1.113× |
| nightvis | 1952.5 ms | 1696.1 ms | 1.151× |
| thunderstorm | 1998.9 ms | 1734.1 ms | 1.153× |
| 合计 | 9228.6 ms | 8133.9 ms | **1.135×** |

4 张图的输出大小（1916166 / 3091708 / 1042016 / 1143998 B）与 SHA-256
全部与改动前一致。

### 5.2 与 Pillow 同核对比（Xeon E5-2682 v4）

环境：Xeon E5-2682 v4（仅 AVX2），core 8 绑核，Go `GOMAXPROCS=1`，
Pillow 12.2.0 / libwebp 1.6.0，`quality=75, method=4`：

| 项目 | Go 当前 | Pillow | 对比 |
|---|---|---|---|
| 有损 q75 4 图合计 | 20.82 s | 14.13 s | Pillow/Go = 0.68（上一轮 0.49） |
| 合并体积 | 7,193,888 B | 6,943,000 B | Go 大 3.6% |
| 无损 M1 4 图合计 | 33.23 s | 47.85 s | Go 快 1.44× |

**测量教训**：较早一次在 Windows 上测 Pillow 时绑死了 Pillow 的 CPU 0 而
Go 未绑核，Go 调度到了别的空闲核，得出“有损快 2×”的错误结论；在 Xeon E5-2682 v4 上
两边同核后才有可比性。以后所有对比都在同机、同核、交替计时下做。

### 5.3 剩余热点（Ryzen 7 7840HS 单核 profile）

- `estimateBlock4` ~10.6%、`quantize16AVX2` ~9.5%；
- 写码流路径 `writeBlock4` + `putToken` + `putBit` 合计 ~19%；
- `addIDCT4PlaneAsm` ~5.3%、`predict4` ~6%、`evalLuma4Block` 自身 ~3.4%；
- `loadAndMaskLuma4`、`sadBlock4AVX2`、`fdct4x4AVX2` 等在 2~3% 级别。

residual → fdct → quantize 三步已合成 `internal/vp8/fused_amd64.s` 的
`residualFdctQuantize4AVX2`（寄存器内传递系数、只留一次 ABI0 调用），7840HS 4 图
ly75 合计再快 1.041×（aerowaves 1.056×），码流不变；上面这组占比是融合前的
profile，融合后这三段各自的独立占比相应下降，写码流与估算仍是主要热点。

---

## 6. 后续还能做什么（按风险/收益）

**不改变码流**：

- 细化预测/变换/重建内核（例如 `predict4` 的十种模式 SIMD、把
  `ssePlane` 融进 IDCT 输出、`quantize16AVX2` 的位图压缩指令精简）；
- 继续削 Go 层开销（`evalLuma4Block` 的预筛/复制、`plane.at` 的重复计算）。
- 注意 ABI0 包装：Go 只允许 `runtime` 包用 `ABIInternal` 汇编，普通包的
  kernel 调用必然经过 ABI0 wrapper（栈传参 + 回读），这一层无法直接去掉；
  不要尝试在普通包里写 `<ABIInternal>`（编译器会拒绝）。

**会改变码流（需重新定义质量/体积基准）**：

- 减少 RD 候选数或更激进的提前终止：明显加速，但文件变大或质量下降；
  当前 q75 体积已经比 libwebp 大 3.6%，这条路要权衡；
- 追平 libwebp 约 1.47× 的耗时差距主要在搜索组织与整条链路的更彻底 SIMD
  化，单靠微优化到不了；
- 多线程：VP8 4x4 预测有左/上依赖，简单按宏块并行不可行，需按行波前或
  重排数据，工程量远大于本轮；libwebp 这一项本身也是单线程。

**如果以后要修 3.5 的色度掩码遗留行为**：单独提交，跑全量图集记录体积、
PSNR 与 SHA，更新本指南和历史基准，不要在一次性能提交里顺手改。

---

## 7. 快速上手命令

```bash
# 全量测试（amd64）
go test -count=1 ./...
go test -tags purego -count=1 ./...
go vet ./...
GOOS=linux GOARCH=arm64 go build ./...
GOOS=linux GOARCH=riscv64 go build ./...
GOOS=js GOARCH=wasm go build ./...

# 单核 profile（GOMAXPROCS=1）
GOMAXPROCS=1 go test -run '^$' -bench '<Benchmark>' -cpuprofile=cpu.out .
go tool pprof -top -nodecount=25 <binary> cpu.out
go tool pprof -list '<函数名>' <binary> cpu.out
```

性能数字必须来自交替 A/B（同一机器、同一绑核、同参数、同输入），并同时
核对输出 SHA-256；只报“比之前快”而没有哈希相等不算通过。

---

## 8. 首分区修复与有损编码重做

与前面“码流逐字节不变”的优化不同，这里 8.2 节的改动**允许改变码流**（质量/体积
红线见下），8.1 节的首分区修复与分段段号修复保持 `pen=0` 码流与旧实现一致（分段
码流除外——修的是写反的段号）。

### 8.1 首分区溢出修复（`encode.go`、`encode_rd.go`、`encode_segment.go`）

- **为什么要修**：VP8 帧标签只给首分区长度 19 位（最大 524287）。本编码器的首
  分区约 91% 是 4×4 亮度模式位，5568² 图 q≥80 就超过上限，旧代码直接报
  `ErrTooLarge`（三台机器上 q90 都 panic）。
- **重试机制**：`encodePlan` 先以 `modeBitPenalty=0` 跑 `encodeAttempt`；遇到
  `errors.Cause(err) == ErrTooLarge` 时按 `penaltySchedule`（4,8,16,…,512）逐级
  加大亮度模式位惩罚重试，每次新建 encoder（`encodeAttempt`），状态不串。仍超限
  走 `encodeAllDCFallback`：全 Y16 DC + chroma DC、关闭 skip 标志
  （`d.useSkipProb=false`）、不分段、强制 `buildMacroblock`。再不行返回包装过的
  `ErrTooLarge`，不 panic。`EncodeWithOptions`（含 Segment 三种方案竞赛）、
  `EncodeToTarget`、动画帧共用这一条路径。
- **惩罚怎么生效**：`evalLuma4Block` 的代价是
  `dist + λ·(token+mode) + pen·mode`，`chooseLumaMode` 在外层再给 Y16 与 4×4
  的模式位各加一次 `pen·modebits`（于是 4×4 总权重是 λ+2·pen，模式位压得更快）。
  `pen=0` 时所有加数与原代码逐位相同，合法输入输出不变；若要继续保证这一点，
  不要在 `pen=0` 路径里合并浮点项或改候选顺序。
- **`maxHdr` / `allDCFirstPartitionBound`**：`encoder.maxHdr` 默认
  `maxFirstPartition`，测试用 `frameSettings.maxHdr` 调小来触发重试与兜底。
  `allDCFirstPartitionBound(mbw, mbh)` 给出全 DC 兜底首分区的上界（每宏块固定
  4 个判决的编码代价 + 控制头各字段的最坏代价 + token 概率更新每项至多
  1+8 bit + 24 位窗口/32 位冲刷/余量）。16383² 上界 450,579 B < 524,287 B；
  改动模式位或头部字段后必须重新核对这个算术上界与测试
  `TestAllDCFirstPartitionBound`。
- **分段段号写反的旧 bug（重要）**：解码端是「段 = 第三个位 + 2」，所以段 3 要
  写 `true`、段 2 写 `false`。旧 `writeSegmentID` 写成了 `seg == 2`，解码端把
  2/3 两段对调：编码端用 +d 量化、解码端用 +2d 反量化，重建从第一个宏块分叉并
  顺预测累积（5568² 分段 q90 修复前 PSNR 只有 18.68 dB，修复后 36.13 dB，码流
  大小几乎不变所以体积测试发现不了）。回归测试：
  `TestSegmentReconstructionMatchesDecode`（编码器重建 == 解码结果）与
  `TestSegmentQualityCloseToUnsegmented`（分段 PSNR 与不分段差 ≤1 dB）。
  以后改段号树，先跑这两个测试。

### 8.2 新的两遍流程（`run` / `encodeMB` / `encodeAll`）

```
pass 1（collect，tok.dry=true）
  encodeMB（搜索模式）：
    ├─ chooseChromaMode  4 种 8×8 模式先按预测 SAD 排序，只评估前 chromaCandidates(2) 个
    ├─ chooseLumaMode
    │    ├─ evalLuma16   4 种 16×16 模式按 SAD 排序，只评估第 1 个（y16Candidates=1）
    │    ├─ 全零快速路径：赢家系数全零（skip 宏块）→ 直接定 Y16，跳过 4×4 搜索
    │    └─ evalLuma4    16 个 4×4 块：主模式 SAD 预筛（≤ luma4FlatSAD=64 不算方向模式）
    │                   → 选择排序取前 luma4Candidates(3) → 单候选剪枝（luma4PruneSAD=32）
    ├─ 第一遍不做 buildMacroblock（reuseSearchLevels）
    ├─ writeBlock4Collect 只统计 counts（putToken 已删，直接 row.count[node][b]++）
    └─ storePass1MB 把 levels（int16+偏置 2048）、lastNZ、skip 存进缓存
  adaptTokenProb

pass 2（replay，decisions 复用）
  encodeMB：
    ├─ replay && storePass1：restorePass1MB 恢复系数/lastNZ/skip，不做预测/重建/变换
    │   （否则 storePass1=false 的大图回到 buildMacroblock 旧路径）
    ├─ writeHeader / 模式位 / writeTokens
    └─ writeBlock4Emit 直接 e.tok.putBit（不经 putToken）
  像素平面：storePass1 时保留 pass 1 的平面（run 里只 resetMBState，不
  resetReconstruction），因此 run 之后 e.d.y/cb/cr 仍与解码结果逐像素一致。
```

**维护注意**：

- `pass1StoreMaxMB = 131072`（5568² 是 121104 个宏块）：门槛内每宏块 825 字节
  缓存（5568² 约 97 MB），超门槛自动回退旧路径；改门槛前先确认内存与
  `TestEncodeReconstructionMatchesDecode`。
- `storePass1MB/restorePass1MB` 用 int16 存 `level + levelStoreBias`（bias =
  maxCoeffLevel=2048），因为 +2048 直接存 int16 会溢出。改 `maxCoeffLevel`
  大于 32767 会溢出，改量化上限需同步。
- 第二遍缓存路径不清像素平面；若以后在 pass 2 里加任何写 `d.y/cb/cr` 的逻辑，
  要么每行前重置，要么重新评估 `TestEncodeReconstructionMatchesDecode`。
- `skip` 在 pass 1 就随缓存记下（`pass1Skip`），第二遍不再扫 400 个系数；
  `forceDC` 下 skip 强制为 false 也在缓存之前处理。
- `writeBlock4` 的三个分支（estimating / collect / emit）token 树逐句相同：
  `estimateBlock4`、`writeBlock4Collect`、`writeBlock4Emit`。改 token 树要三处
  一起改；collect 版本里 `e.tok.putBit(...)` 的固定概率位全部省略（tok.dry
  下本来就无输出），只剩 `row.count[node][btou(bit)]++`。
- `estimateBlock4` 的查表（`coeffCostTable` 等预计算表，`encode.go` 的 init：
  boolenc.go 的 init 先算 `tokenCostTable`，文件顺序保证本 init 在其后）：幅值
  1..10 整棵 token 树合并成一次查表（表值按原加法顺序算好，含符号位 1 bit），
  幅值 >10 走原逐项公式。改动 token 概率表或节点布局后需同步这张表；`Test` 无
  逐位 pin，端到端 `TestEncodeLossyGoldenBytes` 会兜底。

### 8.3 参数与取舍（`encode_rd.go`）

| 常量 | 之前 | 现在 | 说明 |
|---|---|---|---|
| `y16Candidates` | 2 | 1 | −9% 时间，+0.23% 体积 |
| `luma4Candidates` | 4 | 3 | −7% 时间，+0.45% 体积 |
| `luma4FlatSAD` | 32 | 64 | 方向模式预筛门槛（只省预测+SAD） |
| `luma4PruneSAD` | （复用 32） | 32 | 单候选剪枝门槛，保持 32；提到 48/64 让平滑图 +2~3% 体积 |
| `chromaCandidates` | 4 | 2 | −2.6% 时间，体积 +0.1~0.2% |
| `rdScaleDefault` | 0.0375 | 0.115 | 把剪枝涨出的体积压回（见质量红线） |

**质量/体积红线**：aerowaves q75 相对旧基准（3,091,708 B / 33.48 dB）
体积 ≤ +0.5%（实测 3,105,992 B，+0.46%）、PSNR ≥ −0.1 dB（实测 33.404，−0.08）；
其他三图 q75 体积 +1.1~1.7%、PSNR −0.1~0.3 dB，四图合计体积 +0.96%。合成图阈值
已按新实测重设（见 `encode_quality_test.go` 注释与优化日志表格）。再动候选数或
`rdScale` 必须重新跑四图 q75 与 guard。

### 8.4 新增内核与小优化

- `internal/vp8/enc_sad8_amd64.s` 的 `sad8AVX2`（8×8 绝对差之和，色度预筛）：
  逐行 `VPMOVZXBW/VPSUBW/VPABSW/VPADDW`（8 行 ≤2040 不溢出），收尾
  `VPCMPEQD+VPSRLW $15` 造全 1 半字、`VPMADDWD` 乘一相加、`VPSHUFD+VPADDD`
  横向求和。`enc_sad8_amd64.go` 在 `useAVX2 && !forceScalar` 时替换
  `sadPlane8Kernel`，其他平台/purego 走 `sadPlane8Scalar`。改内核保持两者逐位
  一致（`enc_sad8_amd64_test.go`）。
- `loadSource`：每行 `copy` 有效像素后用末像素补齐右侧 padding（去掉逐像素
  越界分支）。
- `predict4`：各模式只加载用到的邻居（DC/TM/HE 不进 `x&15==12` 的 d.tr 分支）。
- `evalLuma4Block` / `evalLuma16` / `chooseChromaMode` 的候选排序：平局仍保留
  原严格小于的下标优先顺序（`TestLuma4CandidatesFor` 现在按 `luma4PruneSAD`
  计算参考剪枝，改动时同步测试）。
- **色度掩码遗留行为（3.5 节）仍然保留**，这次没有动它；要修请单独一轮并
  重做全部图集基准。

### 8.5 验证与脚本注意

- 回归：`TestEncodeLossyGoldenBytes`（根包，128×96 q75 逐字节 468 B /
  `4a447620…`，Segment=true 择优后同值）、`m13_firstpartition_test.go`、
  `m13_segment_mapping_test.go`、`enc_sad8_amd64_test.go`、
  `TestEncodeQualityGuard`（新阈值）。
- 大图验证用独立编译的 runner（链接当前仓库代码，不依赖旧基准程序）：
  `enc_ly <raw> <w> <h> <q> [out.webp] [segment=1]` 输出的 `hdr=`
  即帧标签里的首分区长度；q90 等需用 Pillow 解码 + PSNR 验证，并核对 Go `dec`
  输出 RGBA SHA-256 与 Pillow `convert("RGBA")` 的 SHA-256 相同。
- `purego` 与 amd64 码流逐字节一致：分别用 `-tags purego` 编同一 runner，对
  aerowaves q75 比较 sha/bytes（本次 `a72bef00…` / 3,105,992 B 相同）。

