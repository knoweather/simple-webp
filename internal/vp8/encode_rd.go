package vp8

import "math"

// 率失真决策：每个候选模式都要走一遍预测、正变换与量化，再用
// 「重建失真 + 权衡系数 × 码长」比较。失真用平方像素误差度量，码长用比特度量，
// 权衡系数与量化步长的平方成正比——步长减半时失真降到四分之一，一个比特也就
// 值得更多的失真。
//
// The rate distortion decisions run every candidate mode through prediction,
// the forward transform and quantization, and compare the candidates on
// "reconstruction distortion plus lambda times the length of the code". The
// distortion is measured in squared pixel errors and the length in bits, with
// lambda growing with the square of the quantization step: halving the step
// quarters the distortion and makes a bit worth more distortion.

// rdScaleDefault 是率失真权衡系数的默认值：一个比特值多少平方像素误差。
// 系数与量化步长的平方成正比，因为步长减半时失真降到四分之一。
//
// rdScaleDefault is the default rate distortion trade-off factor: how much
// squared pixel error a bit is worth. The factor grows with the square of the
// quantization step, because halving the step quarters the distortion.
//
// 取 0.115 是为了配合候选剪枝压住体积：航拍图 q75 体积 3,105,992 B、PSNR
// 33.40 dB；其他三张图 PSNR 降 0.1~0.3 dB、体积 +1.1~1.7%。
//
// The value 0.115 trades accuracy back for size under candidate pruning: the
// aerial fixture at q75 comes out at 3,105,992 bytes and 33.40 dB, while the
// other three images lose 0.1 to 0.3 dB and grow 1.1 to 1.7%.
const rdScaleDefault = 0.115

// y16Modes 是 16x16 亮度与 8x8 色度可用的四种模式。
//
// y16Modes are the four modes available to a 16x16 luma and an 8x8 chroma
// block.
var y16Modes = [4]uint8{predDC, predVE, predHE, predTM}

// y4Modes 是 4x4 亮度可用的十种模式。
//
// y4Modes are the ten modes available to a 4x4 luma block.
var y4Modes = [10]uint8{predDC, predTM, predVE, predHE, predRD, predVR, predLD, predVL, predHD, predHU}

// rdLambda 返回率失真权衡系数。量化步长取当前宏块所在段的 AC 因子，
// 分段量化时各段的权衡随之不同；未分段时 d.segment 恒为 0，行为不变。
//
// rdLambda returns the rate distortion trade-off factor. The quantizer step is
// the AC factor of the current macroblock's segment, so with segmentation
// every segment trades at its own rate; without segmentation d.segment is
// always 0 and the behaviour is unchanged.
func (e *encoder) rdLambda() float64 {
	q := float64(e.d.q[e.d.segment].y1[1])
	return e.rdScale * q * q
}

// chooseLumaMode 在整块 16x16 与十六个 4x4 两条路里选代价更低的一条。返回
// 是否走 16x16 以及选中的 16x16 模式；走 4x4 时每个块选中的模式存进
// e.predY4。
//
// chooseLumaMode picks the cheaper of one 16x16 mode and sixteen 4x4 modes. It
// reports whether the 16x16 path won and which mode it picked; with 4x4 modes
// the mode chosen for every block lands in e.predY4.
func (e *encoder) chooseLumaMode(mbx, mby, bx, by int) (bool, uint8) {
	d := &e.d
	lambda := e.rdLambda()

	savedLeft, savedUp := d.leftMB, d.upMB[mbx]
	cost16, mode16 := e.evalLuma16(mbx, mby, bx, by, lambda)
	d.leftMB, d.upMB[mbx] = savedLeft, savedUp
	// 全零 Y16 快速路径：16x16 模式量化后系数全零（skip 宏块），说明这一块
	// 预测已经足够准，直接把 Y16 模式定下来，跳过整块 4x4 搜索。q75 约四分之一
	// 的宏块是这种 skip 宏块，它们全部落在 Y16；原先还要把十六个 4x4 块的完整
	// 率失真搜索跑一遍才发现赢不了，占了模式搜索时间的可观一块。
	//
	// All-zero Y16 fast path: when the 16x16 mode quantises to all zeros (a
	// skipped macroblock) the prediction is accurate enough, so the Y16 mode
	// is settled right away and the whole sixteen-block 4x4 search is skipped.
	// At q75 about a quarter of the macroblocks are such skips and they all end
	// up in Y16; the old path still ran the full rate-distortion search over
	// sixteen 4x4 blocks only to lose.
	if e.y16LevelsZero() {
		copy(e.levels[:256], e.candLevels[:256])
		copy(e.levels[384:], e.candLevels[384:])
		e.lastNZ = e.candLastNZ
		copyBlockToPlane(d.y, bx, by, 16, e.searchY16[:])
		return true, mode16
	}

	cost4, modeBits4 := e.evalLuma4(mbx, mby, bx, by, lambda)
	d.leftMB, d.upMB[mbx] = savedLeft, savedUp
	// 模式位惩罚只进亮度模式选择：16x16 模式位按模式码长计，4x4 按十六块
	// 模式位之和计；惩罚为 0 时与旧行为逐位一致。
	// The mode-bit penalty applies to luma mode selection only: the 16x16 mode
	// bits are its code length and the 4x4 mode bits the sum over the sixteen
	// blocks; a zero penalty keeps the old behaviour bit for bit.
	if e.modeBitPenalty != 0 {
		cost16 += e.modeBitPenalty * e.estimateY16Mode(mode16)
		cost4 += e.modeBitPenalty * modeBits4
	}

	if cost16 <= cost4 {
		copy(e.levels[:256], e.candLevels[:256])
		copy(e.levels[384:], e.candLevels[384:])
		e.lastNZ = e.candLastNZ
		// evalLuma4 已经把亮度平面改成 4x4 的重建；16x16 赢时要把先前
		// 存下的赢家重建放回去，否则后续宏块会从错误的像素预测。
		// evalLuma4 left the luma plane holding its own reconstruction; when
		// 16x16 wins we have to put the saved winner back before the next
		// macroblock predicts from it.
		copyBlockToPlane(d.y, bx, by, 16, e.searchY16[:])
		return true, mode16
	}
	e.y4Blocks++
	return false, 0
}

// y16LevelsZero 报告 evalLuma16 留在 candLevels 里的赢家是否系数全零（没有
// 残差，编码成 skip 宏块）。Y16 的系数是十六个亮度块的 AC（0..255，DC 槽恒
// 零）加 Y2 的十六个（384..399）；色度那一段不属于 Y16，不参与判断。
//
// y16LevelsZero reports whether the winner evalLuma16 left in candLevels has
// all-zero coefficients (no residual, coded as a skipped macroblock). The Y16
// coefficients are the AC slots of the sixteen luma blocks (0..255, the DC slot
// is always zero) plus the sixteen Y2 slots (384..399); the chroma span is not
// part of Y16 and is not checked.
func (e *encoder) y16LevelsZero() bool {
	for _, v := range e.candLevels[:256] {
		if v != 0 {
			return false
		}
	}
	for _, v := range e.candLevels[384:400] {
		if v != 0 {
			return false
		}
	}
	return true
}

// sadBlock16 是 16x16 绝对差之和的入口。支持 AVX2 的 amd64 机器在包初始化
// 时把它换成汇编内核，其余平台走标量版本；两者结果相同。函数体有 256 次循环，
// 本来就不会被内联，所以走函数指针不损失什么。
//
// sadBlock16 is the entry point for the sum of absolute differences over a
// 16x16 block. On amd64 machines with AVX2 the package initialisation swaps in
// the assembly kernel and other platforms use the scalar version; both agree.
// The body loops 256 times and would never be inlined anyway, so the indirect
// call costs nothing.
var sadBlock16 = sadBlock16Scalar

// sadBlock16Scalar 返回 16x16 块上预测像素与原始像素的绝对差之和，用作 16x16
// 模式的预筛代价。与 sadBlock4 同一套逻辑，只是块更大；分开写是为了让两处
// 的内层循环边界都能被编译器折叠成常量。
//
// sadBlock16Scalar returns the sum of absolute differences between the
// prediction and the source over a 16x16 block, the pre-filter cost for 16x16
// modes. It is the same logic as sadBlock4 on a bigger block; the two are kept
// apart so the compiler can fold both inner loop bounds into constants.
func sadBlock16Scalar(pred, src *plane, x, y int) int {
	s := 0
	pi := pred.at(x, y)
	si := src.at(x, y)
	for j := 0; j < 16; j++ {
		for i := 0; i < 16; i++ {
			d := int(pred.pix[pi+i]) - int(src.pix[si+i])
			if d < 0 {
				d = -d
			}
			s += d
		}
		pi += pred.stride
		si += src.stride
	}
	return s
}

// y16Candidates 是 16x16 亮度模式进入完整率失真评估的候选数。四种模式里先用
// 绝对差排序，只有最便宜的那一个走完变换、量化、重建与码率估计。
//
// 实测候选从 2 降到 1 省下约百分之九的编码时间，代价是同质量下体积涨千分之
// 二：16x16 块按绝对差排第一的模式几乎总是率失真的赢家，偶尔被跳过的第二
// 名只在码率上小胜。
//
// y16Candidates is how many 16x16 luma modes reach the full rate-distortion
// evaluation. The four modes are ranked by absolute difference and only the
// cheapest one is transformed, quantised, reconstructed and rate estimated.
//
// Measured, going from two candidates to one saves about nine percent of the
// encode time for two tenths of a percent in size at the same quality: the
// mode that ranks first by absolute difference is almost always the
// rate-distortion winner, and a skipped runner-up only occasionally wins on
// rate.
const y16Candidates = 1

// evalLuma16 评估四种 16x16 亮度模式，返回代价最小的那个的代价与模式；最优
// 模式的系数留在 e.candLevels 里。
//
// 四种模式先按预测的绝对差排序，只把前 y16Candidates 个送进完整评估。
//
// evalLuma16 evaluates the four 16x16 luma modes and returns the cost and the
// mode of the cheapest one; the coefficients of that mode land in e.candLevels.
//
// The four modes are first ranked by the absolute error of their prediction and
// only the best y16Candidates reach the full evaluation.
func (e *encoder) evalLuma16(mbx, mby, bx, by int, lambda float64) (float64, uint8) {
	d := &e.d
	savedLeft, savedUp := d.leftMB, d.upMB[mbx]

	// 预筛：predict16 只读块外邻居，连续调用互不影响。
	// Pre-filter: predict16 only reads outside the block, so the predictions
	// can be run back to back.
	var sad [4]int
	for k, mode := range y16Modes {
		d.leftMB, d.upMB[mbx] = savedLeft, savedUp
		d.predict16(checkTopLeftPred(mbx, mby, mode), bx, by)
		sad[k] = sadBlock16(d.y, e.srcY, bx, by)
	}

	// 选出绝对差最小的 y16Candidates 个模式，按代价升序排列；平局时下标小
	// 的在前（与原先「先小后大、严格小于才换」的选择一致）。
	// Pick the y16Candidates cheapest modes in ascending cost order; ties keep
	// the smaller index, matching the old strict-less-than selection.
	var cand [y16Candidates]int
	var used [4]bool
	for c := range cand {
		best := -1
		for k := range sad {
			if used[k] {
				continue
			}
			if best < 0 || sad[k] < sad[best] {
				best = k
			}
		}
		cand[c] = best
		used[best] = true
	}

	bestCost := math.Inf(1)
	bestMode := uint8(predDC)
	for c := 0; c < y16Candidates; c++ {
		mode := y16Modes[cand[c]]
		d.leftMB, d.upMB[mbx] = savedLeft, savedUp
		d.predict16(checkTopLeftPred(mbx, mby, mode), bx, by)
		e.transformLuma16(bx, by)
		e.loadAndMaskLuma16()
		e.reconstructLuma16(mbx, mby)
		dist := ssePlane(d.y, e.srcY, bx, by, 16)
		rate := e.estimateLuma16Tokens(mbx) + e.estimateY16Mode(mode)
		cost := float64(dist) + lambda*rate
		if cost < bestCost {
			bestCost, bestMode = cost, mode
			copy(e.candLevels[:256], e.levels[:256])
			copy(e.candLevels[384:], e.levels[384:])
			e.candLastNZ = e.lastNZ
			copyBlockFromPlane(e.searchY16[:], d.y, bx, by, 16)
		}
	}
	d.leftMB, d.upMB[mbx] = savedLeft, savedUp
	return bestCost, bestMode
}

// evalLuma4 评估十六个 4x4 亮度块：每个块独立地在十种模式里选代价最小的
// 一个。选中模式的重建留在平面里，下一个块因此能从解码端会看到的像素预测。
//
// evalLuma4 evaluates the sixteen 4x4 luma blocks: every block picks the
// cheapest of the ten modes on its own. The reconstruction of the chosen mode
// stays in the plane, so the next block predicts from the pixels the decoder
// will see.
func (e *encoder) evalLuma4(mbx, mby, bx, by int, lambda float64) (float64, float64) {
	d := &e.d
	// 4x4 模式下没有 Y2 块，那一段系数必须清零，否则 skip 判断会看错。
	// The 4x4 path has no Y2 block, so those coefficients have to be cleared or
	// the skip test would look at stale values.
	for i := 384; i < 400; i++ {
		e.levels[i] = 0
	}
	e.lastNZ[24] = 0

	// 模式上下文取自上方与左侧邻块，与解码器跟踪的一样。
	// The mode context comes from the above and left neighbour, exactly as the
	// decoder tracks it.
	var above [4]uint8
	copy(above[:], d.upMB[mbx].pred[:])
	// 非零标记的上下文同样取自上方与左侧。
	// The non-zero flags come from the above and left neighbours as well.
	lnz := unpackMask[d.leftMB.nzMask&0x0f]
	unz := unpackMask[d.upMB[mbx].nzMask&0x0f]

	total := 0.0
	modeBits := 0.0
	for j := 0; j < 4; j++ {
		left := d.leftMB.pred[j]
		for i := 0; i < 4; i++ {
			n := 4*j + i
			x, y := bx+i*4, by+j*4
			modeCost := &predModeCostTable[above[i]][left]
			ctx := int(lnz[j] + unz[i])
			cost, mode, nz := e.evalLuma4Block(n, x, y, ctx, modeCost, lambda)
			total += cost
			modeBits += modeCost[mode]
			e.predY4[j][i] = mode
			above[i] = mode
			left = mode
			lnz[j] = nz
			unz[i] = nz
		}
	}
	return total, modeBits
}

// luma4Candidates 是 4x4 亮度块进入完整率失真评估的候选模式数。十种模式
// 先用预测残差的绝对值和排序，只有最便宜的这么多个会走完变换、量化、重建
// 与码率估计。取 3：航拍图 q75 相比 4 候选省约百分之七的时间，体积多涨约
// 千分之四，靠 rdScale 换回后四图合计体积只比 4 候选大 0.96%。
//
// luma4Candidates is how many 4x4 luma modes reach the full rate-distortion
// evaluation. The ten modes are first ranked by the absolute error of their
// prediction and only the cheapest few are transformed, quantised,
// reconstructed and rate estimated. Three candidates save another seven
// percent of the encode time on the aerial fixture at q75 for about four
// thousandths of size, traded back with a higher rdScale; across the four
// images the total size ends up 0.96% larger.
const luma4Candidates = 3

// luma4DecisiveNum/Den 与 luma4FlatSAD 共同构成「第一名已经赢定」的判据：
// 第二名的绝对差达到第一名的这么多倍，且第一名的绝对差本身已经很小（平均
// 每像素不超过两档）时，其余模式不可能再追回来，只评估第一名即可。
//
// 只看相对差距是不够的：随机噪声上各模式的绝对差差距同样很大，但那是误差
// 都很大的前提下的大差距，此时率失真的最优模式与绝对差的最小模式并不同一，
// 剪到单候选会让体积明显变大。加上绝对阈值后，只有「预测本来就准」的平坦块
// 与锐边块走单候选，纹理块仍然跑完整个候选表。
//
// luma4DecisiveNum/Den and luma4PruneSAD together form the "the winner is
// already decided" test: the runner-up's error is this many times the best
// one's and the best one's error is already small (two levels per pixel on
// average), so the remaining modes cannot catch up and only the best is
// evaluated.
//
// The relative gap alone is not enough: random noise also shows a wide gap
// between modes, but only because every mode errs badly there, and the
// rate-distortion optimum is not the minimum-error mode. Pruning to a single
// candidate visibly grows the output on such content. The absolute threshold
// keeps the single candidate for flat and hard-edged blocks, where the
// prediction is accurate to begin with, and lets textured blocks run the whole
// list.
//
// 两个门槛分开取值：luma4PruneSAD 取 32（单候选剪枝的绝对门槛，实测提到
// 48/64 会让平滑图的体积涨 1~3%，换来的时间不值），luma4FlatSAD 取 64（只
// 决定要不要算六个方向模式的预筛，不提剪枝）。航拍图 q75 与 3 候选、色度
// 2 候选一起合计省约四分之一时间，体积 +0.46%、PSNR −0.08 dB。
//
// The two gates have separate values: luma4PruneSAD is 32 (the absolute gate
// of the single-candidate prune; measured, raising it to 48 or 64 grows the
// output of smooth images by one to three percent, not worth the time), while
// luma4FlatSAD is 64 (it only decides whether the six directional modes are
// pre-filtered, it does not prune). Together with three candidates and two
// chroma candidates this saves about a quarter of the time on the aerial
// fixture at q75 for 0.46% in size and 0.08 dB of PSNR.
const (
	luma4DecisiveNum = 13
	luma4DecisiveDen = 10
	// luma4FlatSAD 是跳过六个方向模式预筛的门槛（四个主模式的最小绝对差
	// 不超过它就只留主模式），luma4PruneSAD 是允许「只评估第一名」的门槛。
	// 两个门槛分开调：提高预筛门槛只省预测与绝对差求和，提高剪枝门槛还可能
	// 省掉完整候选评估；在平滑内容上后者对体积更敏感。
	// luma4FlatSAD gates the directional pre-filter (when the best primary SAD
	// stays under it the six directional modes are not computed) and
	// luma4PruneSAD gates the single-candidate prune. They are tuned separately:
	// raising the pre-filter gate only saves predictions and SAD sums, while
	// raising the prune gate can also drop full candidate evaluations; the
	// latter is more sensitive to output size on smooth content.
	luma4FlatSAD  = 64
	luma4PruneSAD = 32
)

// sadUnavailable 标记「这个模式没有参加预筛」。它必须同时满足两点：远大于
// 任何真实的绝对差之和（4x4 块最多 16 × 255 = 4080），并且乘以
// luma4DecisiveNum 之后仍在 int32 范围内——32 位平台上 int 就是 32 位，
// 用 math.MaxInt32 做哨兵会在 `sad[1] * 13` 处溢出，让判据得出错误结论。
//
// sadUnavailable marks "this mode did not take part in the pre-filter". It has
// to be far above any real sum of absolute differences (a 4x4 block tops out at
// 16 * 255 = 4080) and still fit in int32 after multiplying by
// luma4DecisiveNum: on 32 bit platforms int is 32 bits wide, and using
// math.MaxInt32 as the sentinel overflows at `sad[1] * 13` and makes the test
// draw the wrong conclusion.
const sadUnavailable = 1 << 20

// sadBlock4 返回 4x4 块上预测像素与原始像素的绝对差之和，用作模式预筛的
// 快速代价。它不做平方，也不看码率，只用来排序。
//
// sadBlock4 returns the sum of absolute differences between the prediction and
// the source over a 4x4 block, the cheap cost used to rank modes. It squares
// nothing and ignores the rate; it only orders candidates.
func sadBlock4(pred, src *plane, x, y int) int {
	return sadBlock4Kernel(pred, src, x, y)
}

// sadBlock4Kernel 是 4x4 绝对差之和的入口：支持 AVX2 的 amd64 机器在包初始化
// 时换成汇编实现。
//
// sadBlock4Kernel is the entry point of the 4x4 sum of absolute differences:
// machines that support AVX2 swap in the assembly kernel at package init.
var sadBlock4Kernel = sadBlock4Scalar

// sadBlock4Scalar 是 4x4 绝对差之和的标量参考实现。
//
// sadBlock4Scalar is the scalar reference implementation of the 4x4 sum of
// absolute differences.
func sadBlock4Scalar(pred, src *plane, x, y int) int {
	s := 0
	pi := pred.at(x, y)
	si := src.at(x, y)
	for j := 0; j < 4; j++ {
		for i := 0; i < 4; i++ {
			d := int(pred.pix[pi+i]) - int(src.pix[si+i])
			if d < 0 {
				d = -d
			}
			s += d
		}
		pi += pred.stride
		si += src.stride
	}
	return s
}

// luma4CandidatesFor 返回 sad 里代价最低的候选模式与参与完整评估的候选数。
// 它按选择排序逐轮把最小值换到前面；平局时严格小于才换位，所以排出的下标
// 顺序与原先的 topLuma4Modes 逐项一致。第一轮结束后先看自适应的剪枝条件：
// 预测本来就准、且第一名明显领先时只评估第一名，不再继续排序。
//
// luma4CandidatesFor returns the cheapest candidate modes of sad and how many
// of them reach the full evaluation. It runs selection sort pass by pass,
// swapping the minimum forward; the comparison is strict so ties come out in
// the same index order as the old topLuma4Modes. After the first pass the
// adaptive pruning test runs: when the prediction is accurate and the best
// mode clearly leads, only that mode is evaluated and the sort stops.
func luma4CandidatesFor(sad *[10]int) ([luma4Candidates]int, int) {
	// 代价与下标分存两个局部数组：内层只比数值，下标只在换位时搬动；若每次
	// 比较都写 sad[idx[j]]，内层会多出一次间接访存和一次边界检查。
	// Values and indices live in two local arrays so the inner loop compares
	// values only and indices move only on swaps; indexing sad through idx on
	// every comparison would add an indirect load and a bounds check.
	vals := *sad
	idx := [10]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	for i := 0; i < luma4Candidates; i++ {
		// 先无分支地求出剩余区间的最小值，再取最左的持有者：严格小于才换位，
		// 平局归先出现的位置。拆分两趟比在每个位置分支改最小值少猜错分支。
		// First the minimum of the remaining span, branchlessly, then its
		// leftmost holder: only a strict smaller value moves, so ties keep the
		// earlier position. Splitting the scan avoids a mispredicted branch per
		// new minimum.
		m := vals[i]
		for j := i + 1; j < 10; j++ {
			m = min(m, vals[j])
		}
		p := i
		for ; vals[p] != m; p++ {
		}
		vals[i], vals[p] = vals[p], vals[i]
		idx[i], idx[p] = idx[p], idx[i]
		if i == 1 && vals[0] <= luma4PruneSAD && vals[1]*luma4DecisiveNum >= vals[0]*luma4DecisiveDen {
			return [luma4Candidates]int{idx[0]}, 1
		}
	}
	return [luma4Candidates]int(idx[:luma4Candidates]), luma4Candidates
}

// evalLuma4Block 为第 n 个 4x4 亮度块选代价最小的模式，返回代价、模式与该块
// 是否有非零系数。选中模式的系数与重建像素都留在原地。
//
// 十种模式全跑一遍完整评估是本编码器最贵的一步（约占编码总时间的七成），
// 而其中大多数模式的预测残差一开始就明显更大。这里先用绝对差之和排序，
// 只把前 luma4Candidates 个送进完整评估。
//
// evalLuma4Block picks the cheapest mode for the n-th 4x4 luma block and
// returns its cost, its mode and whether the block carries non-zero
// coefficients. The levels and the reconstructed pixels of the chosen mode stay
// in place.
//
// Evaluating all ten modes in full is the most expensive step of the encoder
// (about seventy percent of the encode time), while most of them already lose
// on the prediction residual alone. The modes are ranked by their sum of
// absolute differences and only the best luma4Candidates reach the full
// evaluation.
func (e *encoder) evalLuma4Block(n, x, y, ctx int, modeCost *[10]float64, lambda float64) (float64, uint8, uint8) {
	d := &e.d
	// 每个预测器都写满块内十六个像素，所以候选之间不需要清零：predict4 的
	// 输出本来就覆盖上一轮留下的重建像素，addResidual4 与 ssePlane 读到的
	// 一定是本次预测的值。
	//
	// Every predictor writes all sixteen pixels of the block, so candidates need
	// no clearing: predict4's output already overwrites whatever reconstruction
	// the previous candidate left behind, and addResidual4 and ssePlane always
	// read this candidate's prediction.

	// 预筛：predict4 只读块外邻居，连续调用互不影响，因此可以直接在同一块
	// 上把十种预测都算一遍。
	//
	// 分成两级：先只算四个主模式（DC/TM/VE/HE）。平坦块与锐边块的最优模式
	// 几乎总在其中，且预测本身就准，算完这四个就能定下来；只有主模式都不准
	// （纹理块）才继续算六个方向模式。这样纹理块保留完整的候选表，而占多数
	// 的平坦块省掉六次预测与六次绝对差求和。
	//
	// Pre-filter: predict4 only reads outside the block, so the ten
	// predictions can be run back to back on the same block.
	//
	// It runs in two levels: the four primary modes first (DC/TM/VE/HE). Flat
	// and hard-edged blocks almost always win with one of them and their
	// prediction is already accurate, so those four settle it; only blocks
	// where even the primary modes miss (textured ones) go on to the six
	// directional modes. Textured blocks keep the full candidate list while the
	// majority of flat blocks save six predictions and six error sums.
	var sad [10]int
	bestSad := math.MaxInt32
	for k := 0; k < 4; k++ {
		d.predict4(y4Modes[k], x, y)
		sad[k] = sadBlock4(d.y, e.srcY, x, y)
		if sad[k] < bestSad {
			bestSad = sad[k]
		}
	}
	if bestSad <= luma4FlatSAD {
		for k := 4; k < len(sad); k++ {
			sad[k] = sadUnavailable
		}
	} else {
		for k := 4; k < len(sad); k++ {
			d.predict4(y4Modes[k], x, y)
			sad[k] = sadBlock4(d.y, e.srcY, x, y)
		}
	}
	// 自适应剪枝：预测本来就准、且第一名明显领先时，其余模式追不回来，只
	// 评估第一名；否则把候选表跑完。
	// Adaptive pruning: when the prediction is accurate to begin with and the
	// best mode clearly leads, the others cannot catch up and only the best is
	// evaluated; otherwise the whole candidate list runs.
	cand, nCand := luma4CandidatesFor(&sad)

	var bestLevels [16]int32
	var bestPix [16]byte
	bestLastNZ := uint8(0)
	bestCost := math.Inf(1)
	bestMode := uint8(predDC)
	bestNZ := uint8(0)
	for c := 0; c < nCand; c++ {
		mode := y4Modes[cand[c]]
		d.predict4(mode, x, y)
		e.transformLuma4(n, x, y)
		e.loadAndMaskLuma4(n)
		d.addResidual4(x, y, n)
		dist := ssePlane(d.y, e.srcY, x, y, 4)
		rate := e.estimateLuma4Tokens(n, ctx) + modeCost[mode]
		cost := float64(dist) + lambda*rate + e.modeBitPenalty*modeCost[mode]
		if cost < bestCost {
			bestCost, bestMode = cost, mode
			bestNZ = e.blockIsNonZero(n)
			bestLastNZ = e.lastNZ[n]
			copy(bestLevels[:], e.levels[16*n:16*n+16])
			for j := 0; j < 4; j++ {
				idx := d.y.at(x, y+j)
				copy(bestPix[j*4:j*4+4], d.y.pix[idx:idx+4])
			}
		}
	}
	copy(e.levels[16*n:16*n+16], bestLevels[:])
	e.lastNZ[n] = bestLastNZ
	for j := 0; j < 4; j++ {
		idx := d.y.at(x, y+j)
		copy(d.y.pix[idx:idx+4], bestPix[j*4:j*4+4])
	}
	return bestCost, bestMode, bestNZ
}

// blockIsNonZero 报告第 n 个 4x4 块是否有非零系数。
//
// blockIsNonZero reports whether the n-th 4x4 block carries non-zero
// coefficients.
func (e *encoder) blockIsNonZero(n int) uint8 {
	// lastNZ 是最后一个非零系数扫描位置加一，为零当且仅当整块系数全零。
	// lastNZ is one past the scan position of the last non-zero coefficient,
	// so it is zero exactly when the whole block is zero.
	return btou(e.lastNZ[n] != 0)
}

// chromaCandidates 是 8x8 色度模式进入完整率失真评估的候选数：四种模式先按
// 预测的绝对差排序，只把最便宜的两个送进变换、量化、重建与码率估计。色度
// 的模式决策对质量远不如亮度敏感（色度本身量化更粗、人眼更不敏感），砍掉
// 一半候选实测省百分之三左右时间，体积与 PSNR 变化都在噪声量级。
//
// chromaCandidates is how many 8x8 chroma modes reach the full rate-distortion
// evaluation: the four modes are ranked by the absolute error of their
// prediction and only the two cheapest are transformed, quantised,
// reconstructed and rate estimated. Chroma mode decisions matter far less to
// quality than luma ones (chroma is quantised coarser and the eye is less
// sensitive to it), so halving the candidates measured about three percent
// less time, at most 0.2% in size and unchanged PSNR.
const chromaCandidates = 2

// sadPlane8Kernel 是 8x8 绝对差之和的入口：支持 AVX2 且未强制标量的 amd64
// 机器在包初始化时换成汇编内核 enc_sad8_amd64.s，其余平台走标量版本，两者
// 逐位一致。
//
// sadPlane8Kernel is the entry point of the 8x8 sum of absolute differences:
// amd64 machines with AVX2 (scalar mode not forced) swap in the assembly kernel
// from enc_sad8_amd64.s at package init, other platforms use the scalar
// version; both agree bit for bit.
var sadPlane8Kernel = sadPlane8Scalar

// sadPlane8Scalar 返回 8x8 块内两个平面的绝对差之和，供色度模式预筛排序。
//
// sadPlane8Scalar returns the sum of absolute differences between two planes
// over an 8x8 block, used to rank chroma modes in the pre-filter.
func sadPlane8Scalar(a, b *plane, x, y int) int {
	s := 0
	ai := a.at(x, y)
	bi := b.at(x, y)
	for j := 0; j < 8; j++ {
		for i := 0; i < 8; i++ {
			d := int(a.pix[ai+i]) - int(b.pix[bi+i])
			if d < 0 {
				d = -d
			}
			s += d
		}
		ai += a.stride
		bi += b.stride
	}
	return s
}

// chooseChromaMode 在四种 8x8 色度模式里选代价最小的一个。先用预测的绝对
// 差给四种模式排序，只把前 chromaCandidates 个送进完整的率失真评估。
//
// chooseChromaMode picks the cheapest of the four 8x8 chroma modes. The four
// modes are first ranked by the absolute error of their prediction and only the
// best chromaCandidates reach the full rate-distortion evaluation.
func (e *encoder) chooseChromaMode(mbx, mby, cx, cy int) uint8 {
	d := &e.d
	lambda := e.rdLambda()
	savedLeft, savedUp := d.leftMB, d.upMB[mbx]

	// 预筛：predict8 只读块外邻居，四种预测可以先连续算完再排序。
	// Pre-filter: predict8 only reads outside the block, so the four
	// predictions can be run back to back before ranking.
	var sad [4]int
	for k, mode := range y16Modes {
		cm := checkTopLeftPred(mbx, mby, mode)
		d.predict8(d.cb, cm, cx, cy)
		d.predict8(d.cr, cm, cx, cy)
		sad[k] = sadPlane8Kernel(d.cb, e.srcCb, cx, cy) + sadPlane8Kernel(d.cr, e.srcCr, cx, cy)
	}
	var cand [chromaCandidates]int
	var used [4]bool
	for c := range cand {
		best := -1
		for k := range sad {
			if used[k] {
				continue
			}
			if best < 0 || sad[k] < sad[best] {
				best = k
			}
		}
		cand[c] = best
		used[best] = true
	}

	bestCost := math.Inf(1)
	bestMode := uint8(predDC)
	for c := 0; c < chromaCandidates; c++ {
		mode := y16Modes[cand[c]]
		d.leftMB, d.upMB[mbx] = savedLeft, savedUp
		cm := checkTopLeftPred(mbx, mby, mode)
		d.predict8(d.cb, cm, cx, cy)
		d.predict8(d.cr, cm, cx, cy)
		e.transformChroma(cx, cy)
		e.loadAndMaskChroma()
		e.reconstructChroma(mbx, mby)
		dist := ssePlane(d.cb, e.srcCb, cx, cy, 8) + ssePlane(d.cr, e.srcCr, cx, cy, 8)
		rate := e.estimateChromaTokens(mbx) + e.estimateChromaMode(mode)
		cost := float64(dist) + lambda*rate
		if cost < bestCost {
			bestCost, bestMode = cost, mode
			copy(e.candLevels[256:384], e.levels[256:384])
			copy(e.candLastNZ[16:24], e.lastNZ[16:24])
			copyBlockFromPlane(e.searchCb[:], d.cb, cx, cy, 8)
			copyBlockFromPlane(e.searchCr[:], d.cr, cx, cy, 8)
		}
	}
	d.leftMB, d.upMB[mbx] = savedLeft, savedUp
	copy(e.levels[256:384], e.candLevels[256:384])
	copy(e.lastNZ[16:24], e.candLastNZ[16:24])
	copyBlockToPlane(d.cb, cx, cy, 8, e.searchCb[:])
	copyBlockToPlane(d.cr, cx, cy, 8, e.searchCr[:])
	return bestMode
}

// reconstructLuma16 在预测之上叠加亮度残差。
//
// reconstructLuma16 adds the luma residual on top of the prediction.
func (e *encoder) reconstructLuma16(mbx, mby int) {
	d := &e.d
	bx, by := mbx*16, mby*16
	for j := 0; j < 4; j++ {
		for i := 0; i < 4; i++ {
			d.addResidual4(bx+i*4, by+j*4, 4*j+i)
		}
	}
}

// reconstructChroma 在预测之上叠加色度残差。
//
// reconstructChroma adds the chroma residual on top of the prediction.
func (e *encoder) reconstructChroma(mbx, mby int) {
	d := &e.d
	cx, cy := mbx*8, mby*8
	if d.nzACMask&0x0f0000 != 0 {
		d.addIDCT8Plane(d.cb, cx, cy, 256)
	} else if d.nzDCMask&0x0f0000 != 0 {
		d.addIDCT8DCPlane(d.cb, cx, cy, 256)
	}
	if d.nzACMask&0xf00000 != 0 {
		d.addIDCT8Plane(d.cr, cx, cy, 320)
	} else if d.nzDCMask&0xf00000 != 0 {
		d.addIDCT8DCPlane(d.cr, cx, cy, 320)
	}
}

// estimateLuma16Tokens 返回写出 16x16 模式的亮度系数所需的比特数。
//
// estimateLuma16Tokens returns the number of bits the luma coefficients of a
// 16x16 mode take.
func (e *encoder) estimateLuma16Tokens(mbx int) float64 {
	d := &e.d
	saved := d.usePredY16
	d.usePredY16 = true
	e.estimating = true
	e.cost.costBits = 0
	e.writeTokensLuma(mbx)
	e.estimating = false
	d.usePredY16 = saved
	bits := e.cost.costBits
	e.cost.costBits = 0
	return bits
}

// estimateLuma4Tokens 返回写出一个 4x4 亮度块的系数所需的比特数。
//
// estimateLuma4Tokens returns the number of bits the coefficients of one 4x4
// luma block take.
func (e *encoder) estimateLuma4Tokens(n, ctx int) float64 {
	e.cost.costBits = 0
	e.estimateBlock4(planeY1SansY2, ctx, false, 16*n)
	bits := e.cost.costBits
	e.cost.costBits = 0
	return bits
}

// estimateChromaTokens 返回写出色度系数所需的比特数。
//
// estimateChromaTokens returns the number of bits the chroma coefficients take.
func (e *encoder) estimateChromaTokens(mbx int) float64 {
	e.estimating = true
	e.cost.costBits = 0
	e.writeTokensChroma(mbx)
	e.estimating = false
	bits := e.cost.costBits
	e.cost.costBits = 0
	return bits
}

// estimateY16Mode 返回写出 16x16 亮度模式所需的比特数。
//
// estimateY16Mode returns the number of bits a 16x16 luma mode takes.
func (e *encoder) estimateY16Mode(mode uint8) float64 {
	e.cost.costBits = 0
	writeY16Mode(&e.cost, mode)
	return e.cost.costBits
}

// estimateChromaMode 返回写出 8x8 色度模式所需的比特数。
//
// estimateChromaMode returns the number of bits an 8x8 chroma mode takes.
func (e *encoder) estimateChromaMode(mode uint8) float64 {
	e.cost.costBits = 0
	writeChromaMode(&e.cost, mode)
	return e.cost.costBits
}

// writeY4Modes 写出十六个 4x4 亮度模式：上下文取自上方与左侧邻块的模式，
// 与解码器跟踪的一样。
//
// writeY4Modes emits the sixteen 4x4 luma modes: the context comes from the
// modes of the above and left neighbours, exactly as the decoder tracks it.
func (e *encoder) writeY4Modes(mbx int) {
	d := &e.d
	var above [4]uint8
	copy(above[:], d.upMB[mbx].pred[:])
	for j := 0; j < 4; j++ {
		left := d.leftMB.pred[j]
		for i := 0; i < 4; i++ {
			mode := d.predY4[j][i]
			writePredMode(&e.hdr, &predProb[above[i]][left], mode)
			above[i] = mode
			left = mode
			d.upMB[mbx].pred[i] = mode
		}
		d.leftMB.pred[j] = left
	}
}

// writeY16Mode 写出 16x16 亮度模式（规范 11.2 节的二叉树）。
//
// writeY16Mode emits the 16x16 luma mode through the binary tree of section
// 11.2.
func writeY16Mode(sink *boolEncoder, mode uint8) {
	switch mode {
	case predDC:
		sink.putBit(156, false)
		sink.putBit(163, false)
	case predVE:
		sink.putBit(156, false)
		sink.putBit(163, true)
	case predHE:
		sink.putBit(156, true)
		sink.putBit(128, false)
	default:
		sink.putBit(156, true)
		sink.putBit(128, true)
	}
}

// writeChromaMode 写出 8x8 色度模式（规范 11.4 节的二叉树）。
//
// writeChromaMode emits the 8x8 chroma mode through the binary tree of section
// 11.4.
func writeChromaMode(sink *boolEncoder, mode uint8) {
	switch mode {
	case predDC:
		sink.putBit(142, false)
	case predVE:
		sink.putBit(142, true)
		sink.putBit(114, false)
	case predHE:
		sink.putBit(142, true)
		sink.putBit(114, true)
		sink.putBit(183, false)
	default:
		sink.putBit(142, true)
		sink.putBit(114, true)
		sink.putBit(183, true)
	}
}

// writePredMode 写出一个 4x4 亮度模式（规范 11.5 节的二叉树）：概率按上方与
// 左侧邻块的模式索引。
//
// writePredMode emits one 4x4 luma mode through the binary tree of section
// 11.5; the probabilities are indexed by the modes of the above and left
// neighbours.
func writePredMode(sink *boolEncoder, prob *[9]uint8, mode uint8) {
	switch mode {
	case predDC:
		sink.putBit(prob[0], false)
	case predTM:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], false)
	case predVE:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], false)
	case predHE:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], true)
		sink.putBit(prob[3], false)
		sink.putBit(prob[4], false)
	case predRD:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], true)
		sink.putBit(prob[3], false)
		sink.putBit(prob[4], true)
		sink.putBit(prob[5], false)
	case predVR:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], true)
		sink.putBit(prob[3], false)
		sink.putBit(prob[4], true)
		sink.putBit(prob[5], true)
	case predLD:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], true)
		sink.putBit(prob[3], true)
		sink.putBit(prob[6], false)
	case predVL:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], true)
		sink.putBit(prob[3], true)
		sink.putBit(prob[6], true)
		sink.putBit(prob[7], false)
	case predHD:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], true)
		sink.putBit(prob[3], true)
		sink.putBit(prob[6], true)
		sink.putBit(prob[7], true)
		sink.putBit(prob[8], false)
	default:
		sink.putBit(prob[0], true)
		sink.putBit(prob[1], true)
		sink.putBit(prob[2], true)
		sink.putBit(prob[3], true)
		sink.putBit(prob[6], true)
		sink.putBit(prob[7], true)
		sink.putBit(prob[8], true)
	}
}

// ssePlane 返回 n x n 块内两个平面的平方误差之和。
//
// ssePlane returns the sum of the squared differences between two planes over
// an n x n block.
func ssePlane(a, b *plane, x, y, n int) int {
	return ssePlaneKernel(a, b, x, y, n)
}

// ssePlaneKernel 是误差平方和的入口：支持 AVX2 的 amd64 机器在包初始化时
// 换成汇编实现。
//
// ssePlaneKernel is the entry point of the sum of squared errors: machines
// that support AVX2 swap in the assembly kernel at package init.
var ssePlaneKernel = ssePlaneScalar

// ssePlaneScalar 是 n x n 块误差平方和的标量参考实现。
//
// ssePlaneScalar is the scalar reference implementation of the n x n sum of
// squared errors.
func ssePlaneScalar(a, b *plane, x, y, n int) int {
	s := 0
	ai := a.at(x, y)
	bi := b.at(x, y)
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			d := int(a.pix[ai+i]) - int(b.pix[bi+i])
			s += d * d
		}
		ai += a.stride
		bi += b.stride
	}
	return s
}
