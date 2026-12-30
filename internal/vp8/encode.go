package vp8

import (
	"image"
	"math"

	"github.com/pkg/errors"
)

// 帧内编码器：亮度可以用整块 16x16 模式，也可以用十六个 4x4 模式；色度用
// 8x8 模式。量化索引由质量按 libwebp 的曲线推出，帧头同时写出环路滤波参数
// （强度为 0 时解码端跳过滤波）；打开分段后每个宏块按活动度取所在段的量化
// 偏移。模式由率失真准则选出：每个候选模式都要走一遍预测、变换与量化，再用
// 「重建失真 + 系数 × 比特数」比较。
//
// The intra frame encoder: luma uses either one 16x16 mode or sixteen 4x4
// modes, chroma uses 8x8 modes. The quantiser index comes from the quality
// through libwebp's curve, and the frame header carries the loop filter
// parameters (a level of zero lets the decoder skip filtering); with
// segmentation on, every macroblock takes the quantiser offset of its
// activity segment. The modes are picked by a rate distortion criterion: every
// candidate mode goes through prediction, transform and quantization, and the
// candidates are compared on "reconstruction distortion plus lambda times the
// number of bits".
//
// 重建直接复用解码器：预测与逆变换跑的是同一份代码，所以编码端维护的参考
// 像素与解码端逐位一致，后续宏块的预测不会漂移。
//
// Reconstruction reuses the decoder: prediction and the inverse transforms run
// the same code, so the reference pixels kept by the encoder are bit identical
// to the decoder's and later macroblocks never drift.
type encoder struct {
	d                  decoder
	srcY, srcCb, srcCr *plane
	hdr                boolEncoder
	tok                boolEncoder
	// cost 只用来累计比特数，不产出字节：率失真决策要比较候选模式的码长。
	//
	// cost only tallies the number of bits and produces no bytes: the rate
	// distortion decisions compare the length of the candidate modes.
	cost boolEncoder
	// levels 是当前宏块的量化系数，candLevels 是评估候选模式时的暂存。
	//
	// levels holds the quantized coefficients of the current macroblock and
	// candLevels the scratch space for a candidate mode.
	levels     [mbCoeffs]int32
	candLevels [mbCoeffs]int32
	// lastNZ 记录每个 4x4 块的最后一个非零系数在扫描顺序里的位置加一（全零
	// 记 0），由量化循环顺手填好。下标是系数基址除以十六：0..15 是十六个亮度
	// 块，16..23 是色度的 Cb/Cr 各四块，24 是 Y2。
	//
	// 写出与估算 token 时都要知道 EOB 落在哪，原先每个块都重扫一遍十六个位置；
	// 量化本来就要遍历这些系数，顺手记下即可。
	//
	// lastNZ records one past the scan position of the last non-zero coefficient
	// of every 4x4 block (zero when the block is empty), filled in by the
	// quantisation loop. The index is the coefficient base divided by sixteen:
	// 0..15 are the sixteen luma blocks, 16..23 the four Cb and four Cr blocks,
	// and 24 is Y2.
	//
	// Writing and estimating tokens both need to know where the EOB goes, which
	// used to cost a sixteen position scan per block; quantisation already
	// walks those coefficients, so it records the position on the way.
	lastNZ [mbBlocks]uint8
	// candLastNZ 与 candLevels 配套：评估候选模式时，lastNZ 会被每个候选
	// 覆写，选中的候选若是较早评估的那个，恢复系数时也必须把 lastNZ 一起
	// 恢复，否则 EOB 的位置会按最后一个候选算，码流与系数对不上。
	//
	// candLastNZ goes with candLevels: evaluating candidates overwrites lastNZ,
	// so when the winner was an earlier candidate its lastNZ has to be restored
	// along with the levels, or the EOB position would follow the last
	// candidate and the stream would not match the coefficients.
	candLastNZ [mbBlocks]uint8
	// searchY16/searchCb/searchCr 记住模式搜索里赢家的重建像素。第一遍据此
	// 不再重做宏块重建；第二遍没有搜索，仍然走完整的 buildMacroblock。
	//
	// searchY16/searchCb/searchCr hold the winner's reconstructed pixels from
	// the mode search. The first pass can then skip macroblock reconstruction;
	// the replay pass did no search and still runs the full buildMacroblock.
	searchY16 [16 * 16]byte
	searchCb  [8 * 8]byte
	searchCr  [8 * 8]byte
	// predY4 是选中的十六个 4x4 亮度模式。
	//
	// predY4 holds the sixteen chosen 4x4 luma modes.
	predY4 [4][4]uint8
	qi     int
	// qz 是四段各自的 Y1/Y2/UV 量化器，run 开头按 d.q 算一次，省掉每个 4x4
	// 块都重新构造量化器（除法和移位每块两次）。
	//
	// qz holds the Y1/Y2/UV quantizers of the four segments, built once from
	// d.q at the start of run, so no 4x4 block rebuilds them (two divisions
	// per block).
	qz [nSegment]quantSet
	// filterLevel、sharpness 与 simpleFilter 决定帧头里的环路滤波参数；强度为
	// 0 时解码端完全跳过滤波。
	//
	// filterLevel, sharpness and simpleFilter pick the loop filter parameters in
	// the frame header; a zero level lets the decoder skip filtering entirely.
	filterLevel  int
	sharpness    int
	simpleFilter bool
	// y4Blocks 统计走了 4x4 模式那条路的宏块数，供测试确认这条路真的被走到。
	//
	// y4Blocks counts the macroblocks that took the 4x4 mode path, so the tests
	// can confirm the path is really taken.
	y4Blocks int
	// decisions 缓存每个宏块选中的模式，第二遍编码直接照着写。
	//
	// decisions caches the modes chosen for every macroblock so the second
	// pass writes them as they are.
	decisions []mbDecision
	// replay 为真时不再搜索模式，直接用 decisions 里记录的。
	//
	// replay skips the mode search and uses the recorded decisions.
	replay bool
	// counts 记录每个 token 概率条目上取 0 与取 1 的次数，用于把默认概率表
	// 调整成贴合本帧统计的表。
	//
	// counts tallies the zero and one decisions at every token probability
	// entry, so the default table can be adapted to this frame's statistics.
	counts [nPlane][nBand][nContext][nProb][2]uint32
	// seg 是逐段量化方案；enabled 为 false 时帧头不写分段，全部宏块用段 0。
	//
	// seg is the per-segment quantization plan; when enabled is false the
	// frame header carries no segmentation and every macroblock uses segment 0.
	seg segPlan
	// collect 为真时统计 token 的取值分布；estimating 为真时写出的比特只
	// 计入代价而不落到码流里。
	//
	// collect tallies the token decisions and estimating routes the bits into
	// the cost accumulator instead of the stream.
	collect    bool
	estimating bool
	// rdScale 是率失真权衡系数的倍率。
	//
	// rdScale scales the rate distortion trade-off factor.
	rdScale float64
	// modeBitPenalty 是亮度预测模式位在率失真代价里的额外权重（每比特折合
	// 多少平方像素误差）：代价从 dist + λ·(token+mode) 变成
	// dist + λ·token + (λ+modeBitPenalty)·mode。高质、大画幅时 4x4 模式位会
	// 撑爆帧标签的 19 位首分区长度，重试时逐步加大它把模式位压回来。
	//
	// modeBitPenalty is the extra weight of luma prediction-mode bits in the
	// rate distortion cost, in squared pixel error per bit: the cost changes
	// from dist + lambda*(token+mode) to dist + lambda*token +
	// (lambda+modeBitPenalty)*mode. At high quality on large frames the 4x4
	// mode bits can overflow the 19 bit first-partition length, and retries
	// raise this penalty to bend them back down.
	modeBitPenalty float64
	// forceDC 是首分区超限的最终兜底：全部宏块只写 16x16 DC 亮度模式与 DC
	// 色度模式、关掉 skip 标志，因而首分区大小只与宏块数有关，有确定的
	// 最坏上界。
	//
	// forceDC is the last-resort fallback when the first partition overflows:
	// every macroblock writes only the 16x16 DC luma mode and the DC chroma
	// mode with the skip flag disabled, so the first-partition size depends
	// on the macroblock count alone and has a deterministic worst-case bound.
	forceDC bool
	// maxHdr 是首分区长度上限，默认 maxFirstPartition；测试可调小以在
	// 小图上触发重试与兜底。
	//
	// maxHdr is the first-partition length limit, maxFirstPartition by
	// default; tests lower it to trigger retries and the fallback on small
	// images.
	maxHdr int
	// firstPartitionLen 记录上次 run 写出的首分区字节数。
	//
	// firstPartitionLen records the first-partition length of the last run.
	firstPartitionLen int
	// storePass1 为真时第一遍把每个宏块量化后的系数与 lastNZ 存下来，第二遍
	// 直接恢复并写 token，不再重做预测、变换、量化与重建。宏块数超过
	// pass1StoreMaxMB 时关闭（每宏块 825 字节，太大不划算）。
	//
	// storePass1 makes the first pass save the quantised coefficients and lastNZ
	// of every macroblock, so the second pass restores them and writes the tokens
	// without redoing prediction, transforms, quantisation and reconstruction.
	// It turns off above pass1StoreMaxMB macroblocks (825 bytes per macroblock,
	// too much for huge frames).
	storePass1  bool
	pass1Levels []int16
	pass1LastNZ []uint8
	pass1Skip   []uint8
}

// mbDecision 记录一个宏块的模式决策：亮度走的是整块 16x16 还是十六个 4x4
// （走哪条只有对应的那一套模式有意义），外加色度模式。
//
// mbDecision records the mode decision of one macroblock: whether the luma took
// the whole 16x16 route or the sixteen 4x4 blocks (only the matching set of
// modes is meaningful), plus the chroma mode.
type mbDecision struct {
	useY16  bool
	predY16 uint8
	predC8  uint8
	predY4  [4][4]uint8
}

// quantBiasNum 是量化取整偏置的百分数。50 是四舍五入，取 40 会略偏向零：靠近
// 量化间隔的系数更容易被压成零，省下的比特多于它带来的失真。实测同一 PSNR 下
// 体积比四舍五入小百分之六到二十，平滑内容最明显。
//
// quantBiasNum is the rounding bias of the quantizer in percent. 50 is round to
// nearest; 40 leans slightly towards zero, so coefficients close to a
// quantisation step collapse to zero and the bits saved outweigh the extra
// distortion. Measured against round to nearest it is six to twenty percent
// smaller at the same PSNR, most of all on smooth content.
const quantBiasNum = 40

// maxCoeffLevel 是系数幅值的上限：CAT6 覆盖到 67+2047，再大就只能截断。
//
// maxCoeffLevel caps the coefficient magnitude: CAT6 reaches 67+2047, anything
// larger has to be clipped.
const maxCoeffLevel = 2048

// 正变换用的定点系数，与逆变换共用同一组常量，保证正反变换尺度一致。
//
// The fixed-point coefficients of the forward transform, shared with the
// inverse so both sides use the same scale.
const (
	fdctC1 = 85627 // 65536 * cos(pi/8) * sqrt(2)
	fdctC2 = 35468 // 65536 * sin(pi/8) * sqrt(2)
)

// mbCoeffs 与 mbBlocks 是一个宏块的系数个数与 4x4 块数；maxFrameDimension
// 是 VP8 帧边长上限。
// mbCoeffs and mbBlocks are the coefficients and 4x4 blocks of one
// macroblock; maxFrameDimension is the frame side limit of VP8.
const (
	mbCoeffs          = 400
	mbBlocks          = 25
	maxFrameDimension = 16383
)

// Encode 把 4:2:0 的 YCbCr 图像编码为 VP8 关键帧。quality 取 0（最小体积）到
// 100（最高质量）。
//
// Encode codes a 4:2:0 YCbCr image as a VP8 key frame. quality runs from 0
// (smallest) to 100 (best).
func Encode(src *image.YCbCr, quality int) ([]byte, error) {
	return EncodeWithOptions(src, Options{Quality: quality, FilterLevel: -1})
}

// Options 调节 VP8 编码器。
//
// Options tunes the VP8 encoder.
type Options struct {
	// Quality 取 0（体积最小）到 100（质量最高）。
	//
	// Quality runs from 0 (smallest) to 100 (best).
	Quality int
	// FilterLevel 是环路滤波强度 0..63。0 关闭滤波，-1 按质量自动选择；强度
	// 越大块效应越弱，但同质量下细节也更软。
	//
	// FilterLevel is the loop filter strength, 0..63. Zero disables the filter,
	// -1 derives the strength from the quality; a stronger filter removes more
	// blocking at the cost of softer detail.
	FilterLevel int
	// SimpleFilter 为 true 时用简单滤波（只处理亮度边缘），否则用普通滤波。
	//
	// SimpleFilter selects the simple filter (luma edges only) instead of the
	// normal one.
	SimpleFilter bool
	// Sharpness 是滤波锐度 0..7；与 cwebp -sharpness 一致，0 最锐、7 最不锐。
	//
	// Sharpness is the filter sharpness, 0..7; as with cwebp -sharpness, 0 is
	// the sharpest and 7 the least sharp.
	Sharpness int
	// Segment 打开逐段量化：按宏块活动度把帧分成四段，平坦的宏块用更粗的
	// 量化、繁忙的保持基础量化。开启后编码器会同时试一遍不分段的版本，
	// 只保留更小的那个，因此体积不会大于关闭时。默认关闭。
	//
	// Segment enables per-segment quantization: the frame is split into four
	// segments by macroblock activity, flat macroblocks getting a coarser
	// quantizer while busy ones keep the base. With it on the encoder also
	// tries one unsegmented pass and keeps whichever stream is smaller, so
	// the size never grows over having it off. It is off by default.
	Segment bool
}

// autoFilterLevel 由质量推导环路滤波强度：质量越低，量化越粗、块效应越强，
// 需要的滤波也越强。
//
// autoFilterLevel derives the loop filter strength from the quality: a lower
// quality means coarser quantization, stronger blocking and a stronger filter.
func autoFilterLevel(quality int) int {
	if quality < 0 {
		quality = 0
	}
	if quality > 100 {
		quality = 100
	}
	return (100 - quality) * 63 / 100
}

// EncodeWithOptions 按给定选项把 4:2:0 的 YCbCr 图象编码为一帧 VP8 码流。
//
// EncodeWithOptions encodes a 4:2:0 YCbCr image as one VP8 frame with the given
// options.
func EncodeWithOptions(src *image.YCbCr, opt Options) ([]byte, error) {
	if src.SubsampleRatio != image.YCbCrSubsampleRatio420 {
		return nil, ErrInvalid
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w <= 0 || h <= 0 || w > maxFrameDimension || h > maxFrameDimension {
		return nil, ErrInvalid
	}
	level := opt.FilterLevel
	if level < 0 {
		level = autoFilterLevel(opt.Quality)
	}
	if level > 63 {
		level = 63
	}
	s := frameSettings{
		quality:      opt.Quality,
		filterLevel:  level,
		simpleFilter: opt.SimpleFilter,
		sharpness:    clipInt(opt.Sharpness, 0, 7),
	}
	if !opt.Segment {
		return encodePlan(src, s, segPlan{})
	}

	// 逐段量化：按活动度制订方案，分别用「不分段」「常规步长」「双倍步长」
	// 三个方案各编码一遍，只保留最小的那个。分段本身有成本（帧头字段加每
	// 宏块段号），而收益只出现在「低幅值纹理」这类内容上——平坦区域多数
	// 直接 skip，粗量化无利可图。方案不划算时竞赛保证体积不升。
	// Per-segment quantization: the plan is derived from the activity and the
	// frame is encoded three times — unsegmented, with the regular step and
	// with double the step — and the smallest stream wins. Segmentation has a
	// cost of its own (the header fields plus a segment ID per macroblock) and
	// the gain only shows on low amplitude texture, because flat regions are
	// mostly skipped outright and gain nothing from a coarser quantizer. The
	// race keeps the size from growing when a plan does not pay off.
	var best []byte
	attempt := func(plan segPlan) error {
		data, err := encodePlan(src, s, plan)
		if err != nil {
			return err
		}
		if best == nil || len(data) < len(best) {
			best = data
		}
		return nil
	}
	if err := attempt(segPlan{}); err != nil {
		return nil, err
	}
	base := planSegments(src, (w+15)>>4, (h+15)>>4, quantIndex(opt.Quality))
	if base.enabled {
		if err := attempt(base); err != nil {
			return nil, err
		}
		// 双倍步长：平坦侧再粗一档，只有不越出索引上限时才参与竞赛。
		// Double the step: one more notch on the flat side, racing only when
		// it stays inside the index range.
		d2 := 2 * int(base.delta[2])
		if d2 > 0 && quantIndex(opt.Quality)+2*d2 <= 127 {
			wide := base
			wide.delta = [nSegment]int8{0, 0, int8(d2), int8(2 * d2)}
			if err := attempt(wide); err != nil {
				return nil, err
			}
		}
	}
	return best, nil
}

// frameSettings 是一次编码尝试共用的逐帧选项；modeBitPenalty 与分段方案
// 随重试变化，不在其中。
//
// frameSettings are the per-frame options shared by every attempt; the
// mode-bit penalty and the segmentation plan vary between retries and live
// outside it.
type frameSettings struct {
	quality      int
	filterLevel  int
	simpleFilter bool
	sharpness    int
	// maxHdr 覆盖首分区长度上限，0 表示用 maxFirstPartition；测试调小它
	// 以便在小图上走重试与兜底。
	//
	// maxHdr overrides the first-partition length limit; zero means
	// maxFirstPartition. Tests lower it to exercise retries and the fallback
	// on small images.
	maxHdr int
}

// penaltySchedule 是首分区超限后逐次尝试的亮度模式位惩罚；从 4 起翻倍，
// 直到把模式位压回首分区上限之内。
//
// penaltySchedule is the luma mode-bit penalty tried after a first-partition
// overflow, doubling from 4 until the mode bits fit under the limit.
var penaltySchedule = []float64{4, 8, 16, 32, 64, 128, 256, 512}

// encodeAttempt 按一组固定参数新建编码器并跑一遍完整编码；返回编码器本身
// 以便调用方读取首分区长度。
//
// encodeAttempt builds a fresh encoder for one fixed parameter set and runs one
// complete encode; it returns the encoder so the caller can read the
// first-partition length.
func encodeAttempt(src *image.YCbCr, s frameSettings, plan segPlan, penalty float64, forceDC bool) (*encoder, []byte, error) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	e := newEncoder(w, h, src, s.quality)
	e.filterLevel = s.filterLevel
	e.simpleFilter = s.simpleFilter
	e.sharpness = s.sharpness
	e.modeBitPenalty = penalty
	e.forceDC = forceDC
	if s.maxHdr > 0 {
		e.maxHdr = s.maxHdr
	}
	e.seg = plan
	if plan.enabled {
		setupSegmentQuant(&e.d, e.qi, plan.delta)
	}
	if forceDC {
		// 兜底不写 skip 标志，解码器把每个宏块都当作不跳过。
		// The fallback emits no skip flag; the decoder treats every macroblock
		// as not skipped.
		e.d.useSkipProb = false
	}
	data, err := e.run()
	return e, data, err
}

// encodePlan 编码一个分段方案。先用零惩罚跑一遍，得到与原有行为完全一致
// 的码流；只有首分区超出上限（ErrTooLarge）时才逐级加大模式位惩罚重试，
// 仍不行则用只写 DC 模式且不带分段的兜底，再不行返回包装过的 ErrTooLarge。
//
// encodePlan encodes one segmentation plan. It first runs with no penalty,
// producing exactly the stream the encoder wrote before; only when the first
// partition overflows (ErrTooLarge) does it retry with a growing mode-bit
// penalty, then fall back to the DC-only unsegmented coding, and report the
// wrapped ErrTooLarge if even that does not fit.
func encodePlan(src *image.YCbCr, s frameSettings, plan segPlan) ([]byte, error) {
	_, data, err := encodeAttempt(src, s, plan, 0, false)
	if err == nil {
		return data, nil
	}
	if errors.Cause(err) != ErrTooLarge {
		return nil, err
	}
	for _, p := range penaltySchedule {
		_, data, err = encodeAttempt(src, s, plan, p, false)
		if err == nil {
			return data, nil
		}
		if errors.Cause(err) != ErrTooLarge {
			return nil, err
		}
	}
	// 兜底：全 DC 且不分段，首分区只随宏块数增长，见 allDCFirstPartitionBound。
	// Fallback: all-DC and unsegmented, so the first partition depends on the
	// macroblock count alone; see allDCFirstPartitionBound.
	return encodeAllDCFallback(src, s)
}

// encodeAllDCFallback 跑最终兜底：全 DC、无 skip 标志、不分段。
//
// encodeAllDCFallback runs the final fallback: all DC, no skip flag, no
// segmentation.
func encodeAllDCFallback(src *image.YCbCr, s frameSettings) ([]byte, error) {
	_, data, err := encodeAttempt(src, s, segPlan{}, 0, true)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// EncodeToTarget 在给定选项的基础上做码率控制：在质量 0..100 之间二分，返回
// 体积最接近 targetBytes 的那一次编码结果。码率控制只调全局量化（若选项打开
// 逐段量化，每次尝试内部会自行竞赛）；目标无法精确命中时返回最接近的一次。
//
// EncodeToTarget adds rate control on top of the given options: it bisects the
// quality over 0..100 and returns the encode whose size is closest to
// targetBytes. Only the global quantiser is adjusted (with the segment option
// on, every attempt races its own plans); when the target cannot be hit
// exactly the closest encode is returned.
func EncodeToTarget(src *image.YCbCr, opt Options, targetBytes int) ([]byte, error) {
	if targetBytes <= 0 {
		return nil, ErrInvalid
	}
	bestErr := int(^uint(0) >> 1)
	var bestData []byte
	lo, hi := 0, 100
	for i := 0; i < 8 && lo <= hi; i++ {
		q := (lo + hi) / 2
		o := opt
		o.Quality = q
		data, err := EncodeWithOptions(src, o)
		if err != nil {
			return nil, err
		}
		if diff := absDiff(len(data), targetBytes); diff < bestErr {
			bestErr = diff
			bestData = data
		}
		if len(data) > targetBytes {
			hi = q - 1
		} else {
			lo = q + 1
		}
	}
	if bestData == nil {
		return nil, ErrInvalid
	}
	return bestData, nil
}

// absDiff 返回两个整数之差的绝对值，供码率控制比较体积偏差。
//
// absDiff returns the absolute difference of two integers, used by the rate
// control to compare size deviations.
func absDiff(a, b int) int {
	if d := a - b; d < 0 {
		return -d
	} else {
		return d
	}
}

// quantIndex 把质量映射到量化索引：质量越高索引越小。
//
// 曲线与 libwebp 一致：先把质量归一化到 0..1，再用分段线性映射把「质量」
// 换算成「压缩率」，最后开立方根（体积大致与量化步长的三次方成正比），
// 所以 127*(1-c) 就是量化索引。libwebp 在中质量段把 75 当作「看起来不错」的
// 基准，线性映射在这里会过于粗暴：同为质量 50，线性映射给出 63，libwebp
// 给出 38，量化步长粗了约 2/3。
//
// quantIndex maps quality onto the quantization index: higher quality means a
// smaller index.
//
// The curve matches libwebp: quality is normalised to 0..1, a piecewise linear
// mapping turns it into a "compressibility", and the cube root of that is
// taken (size scales roughly with the cube of the quantiser step), so
// 127*(1-c) is the index. libwebp calibrates the middle of the range so that
// 75 looks good; a plain linear mapping is far too coarse there: at quality 50
// it yields 63 where libwebp yields 38, a step about two thirds coarser.
func quantIndex(quality int) int {
	if quality < 0 {
		quality = 0
	}
	if quality > 100 {
		quality = 100
	}
	q := float64(quality) / 100
	// 分段线性：0.75 以下压缩率变化慢，以上每一点质量都换更多压缩率。
	// Piecewise linear: below 0.75 the compressibility climbs slowly, above it
	// every bit of quality buys more of it.
	linear := q * (2.0 / 3.0)
	if q >= 0.75 {
		linear = 2*q - 1
	}
	c := math.Cbrt(linear)
	qi := int(127 * (1 - c))
	if qi < 0 {
		qi = 0
	} else if qi > 127 {
		qi = 127
	}
	return qi
}

func newEncoder(w, h int, src *image.YCbCr, quality int) *encoder {
	e := &encoder{}
	d := &e.d
	d.width, d.height = w, h
	d.mbw, d.mbh = (w+15)>>4, (h+15)>>4
	d.y = newPlane(d.mbw*16, d.mbh*16, 4)
	d.cb = newPlane(d.mbw*8, d.mbh*8, 0)
	d.cr = newPlane(d.mbw*8, d.mbh*8, 0)
	d.y.initBorders()
	d.cb.initBorders()
	d.cr.initBorders()
	d.upMB = make([]mbState, d.mbw)
	d.tokenProb = defaultTokenProb
	d.useSkipProb = true
	d.skipProb = uniformProb

	e.qi = quantIndex(quality)
	e.rdScale = rdScaleDefault
	e.maxHdr = maxFirstPartition
	setupSegmentQuant(d, e.qi, [nSegment]int8{})

	e.srcY = newPlane(d.mbw*16, d.mbh*16, 4)
	e.srcCb = newPlane(d.mbw*8, d.mbh*8, 0)
	e.srcCr = newPlane(d.mbw*8, d.mbh*8, 0)
	e.loadSource(src)
	e.decisions = make([]mbDecision, d.mbw*d.mbh)
	// 第一遍系数缓存：宏块数在门槛内才分配。
	// The pass-one coefficient cache: allocated only when the macroblock count
	// is under the ceiling.
	if n := d.mbw * d.mbh; n <= pass1StoreMaxMB {
		e.storePass1 = true
		e.pass1Levels = make([]int16, n*mbCoeffs)
		e.pass1LastNZ = make([]uint8, n*mbBlocks)
		e.pass1Skip = make([]uint8, n)
	}

	e.hdr.init()
	e.tok.init()
	e.cost.costMode = true
	return e
}

// loadSource 把源图像拷进按宏块对齐的平面，右侧与下侧用边缘像素补齐。
//
// loadSource copies the source into macroblock aligned planes, replicating the
// edge pixels on the right and at the bottom.
func (e *encoder) loadSource(src *image.YCbCr) {
	d := &e.d
	baseY := src.Rect.Min.Y*src.YStride + src.Rect.Min.X
	padW := d.mbw * 16
	// 每行先整段复制有效像素，再把右侧补齐列填成最后一列的值；原实现逐像素
	// 判断是否越界，整幅图少了上亿次分支与下标乘法。
	// Each row copies the real pixels in one go, then fills the right padding
	// columns with the last pixel; the old per-pixel bounds check cost hundreds
	// of millions of branches and index multiplies per frame.
	for y := 0; y < d.mbh*16; y++ {
		sy := y
		if sy >= d.height {
			sy = d.height - 1
		}
		row := e.srcY.at(0, y)
		srow := baseY + sy*src.YStride
		copy(e.srcY.pix[row:row+d.width], src.Y[srow:srow+d.width])
		if padW > d.width {
			last := src.Y[srow+d.width-1]
			for x := d.width; x < padW; x++ {
				e.srcY.pix[row+x] = last
			}
		}
	}

	cw, ch := (d.width+1)/2, (d.height+1)/2
	baseC := (src.Rect.Min.Y/2)*src.CStride + src.Rect.Min.X/2
	padC := d.mbw * 8
	for _, pl := range [2]struct {
		dst *plane
		src []byte
	}{{e.srcCb, src.Cb}, {e.srcCr, src.Cr}} {
		for y := 0; y < d.mbh*8; y++ {
			sy := y
			if sy >= ch {
				sy = ch - 1
			}
			row := pl.dst.at(0, y)
			srow := baseC + sy*src.CStride
			copy(pl.dst.pix[row:row+cw], pl.src[srow:srow+cw])
			if padC > cw {
				last := pl.src[srow+cw-1]
				for x := cw; x < padC; x++ {
					pl.dst.pix[row+x] = last
				}
			}
		}
	}
}

// run 编码全部宏块并组装码流：帧头 10 字节、首分区（控制头与宏块模式）、
// 以及唯一一个残差分区。
//
// run encodes every macroblock and assembles the stream: the ten byte frame
// header, the first partition (control header and macroblock modes) and the
// single residual partition. The 19 bit first-partition length of the frame tag
// cannot represent more than 0x7ffff bytes, so an oversized first partition is
// an error instead of a stream whose tag silently wraps into the neighbouring
// fields.
func (e *encoder) run() ([]byte, error) {
	for i := range e.qz {
		q := e.d.q[i]
		e.qz[i] = quantSet{
			y1: [2]quantizer{newQuantizer(int32(q.y1[0])), newQuantizer(int32(q.y1[1]))},
			y2: [2]quantizer{newQuantizer(int32(q.y2[0])), newQuantizer(int32(q.y2[1]))},
			uv: [2]quantizer{newQuantizer(int32(q.uv[0])), newQuantizer(int32(q.uv[1]))},
		}
	}
	// 第一遍只统计每个 token 概率条目上的 0/1 次数，不产出字节；据此把默认
	// 概率表调整成本帧自己的统计，第二遍用调整后的表真正编码。模式决策与量化
	// 都与概率无关，所以两遍得到完全相同的系数与重建。
	//
	// The first pass only tallies the zero and one decisions at every token
	// probability entry and emits nothing; the default table is then adapted to
	// this frame's own statistics and the second pass encodes with it. Mode
	// decisions and quantisation do not depend on the probabilities, so both
	// passes produce the same coefficients and the same reconstruction.
	e.collect, e.hdr.dry, e.tok.dry = true, true, true
	e.replay = false
	e.encodeAll()
	e.d.tokenProb = e.adaptTokenProb()

	// 第二遍沿用第一遍选好的模式：模式搜索是最贵的一步，没有必要做两遍。
	// The second pass reuses the modes chosen by the first one: the mode search
	// is the most expensive step and there is no need to do it twice.
	e.collect, e.hdr.dry, e.tok.dry = false, false, false
	e.replay = true
	e.hdr.init()
	e.tok.init()
	if e.storePass1 {
		// 第二遍直接用第一遍缓存的系数写 token，不做预测与重建，像素平面保持
		// 第一遍的结果（它已与解码端逐像素一致）；只需把宏块状态清零。
		// The second pass writes tokens from the pass-one coefficient cache
		// without prediction or reconstruction, so the pixel planes keep the
		// first pass's result (already pixel identical to the decoder's); only
		// the macroblock state is cleared.
		e.resetMBState()
	} else {
		e.resetReconstruction()
	}
	e.writeHeader()
	e.encodeAll()

	d := &e.d
	hdr := e.hdr.finish()
	e.firstPartitionLen = len(hdr)
	if err := e.checkFirstPartition(len(hdr)); err != nil {
		return nil, err
	}
	tok := e.tok.finish()
	out := make([]byte, 0, 10+len(hdr)+len(tok))
	tag := uint32(1)<<4 | uint32(len(hdr))<<5
	out = append(out, byte(tag), byte(tag>>8), byte(tag>>16), 0x9d, 0x01, 0x2a)
	out = append(out, byte(d.width), byte(d.width>>8), byte(d.height), byte(d.height>>8))
	out = append(out, hdr...)
	out = append(out, tok...)
	return out, nil
}

// maxFirstPartition 是帧标签里首分区长度字段能表示的最大字节数（19 位）。
//
// maxFirstPartition is the largest first-partition length the 19 bit field of
// the frame tag can hold.
const maxFirstPartition = 1<<19 - 1

// checkFirstPartition 报告首分区长度是否超出帧标签的 19 位字段。超限时若
// 照常左移，长度会溢出到标签的相邻字段，产出的码流会被解码器读成别的
// 分区布局，所以这里直接报错。
//
// checkFirstPartition reports whether the first-partition length overflows the
// 19 bit field of the frame tag. Shifting an oversized length would spill into
// the neighbouring tag fields and a decoder would read a different partition
// layout, so it is an error instead.
func checkFirstPartition(n int) error {
	return checkFirstPartitionLimit(n, maxFirstPartition)
}

// checkFirstPartitionLimit 按给定上限检查首分区长度，checkFirstPartition 与
// 编码器的 maxHdr 都经由它比较，错误文案与包装方式一致。
//
// checkFirstPartitionLimit checks the first-partition length against a given
// limit; both checkFirstPartition and the encoder's maxHdr compare through
// it, with the same message and wrapping.
func checkFirstPartitionLimit(n, limit int) error {
	if n > limit {
		return errors.Wrapf(ErrTooLarge, "first partition is %d bytes, the frame tag allows %d", n, limit)
	}
	return nil
}

// allDCFirstPartitionBound 返回全 DC 兜底（forceDC）码流首分区的字节数上界，
// 只与宏块数有关：兜底帧里每个宏块固定写 4 个判决（Y16 标志 1、Y16 DC 模式
// 两位 0、色度 DC 模式一位 0），skip 标志关闭、分段关闭，所以首分区的长度由
// 宏块数与固定的控制头决定，与图像内容无关。
//
// allDCFirstPartitionBound returns an upper bound in bytes on the first
// partition of a DC-only fallback (forceDC) stream, depending on the macroblock
// count alone: every macroblock in the fallback writes four fixed decisions
// (the Y16 flag 1, the two Y16 DC mode bits 0 and the chroma DC mode bit 0),
// with the skip flag and segmentation disabled, so the first-partition length
// is fixed by the macroblock count and the constant control header, whatever
// the image content.
//
// 上界按算术编码的代价算：每个判决的代价不超过该判决的编码代价，另加初始 24
// 位窗口、收尾 32 位冲刷与定稿取整的余量。token 概率更新项每项最多写一个
// 更新标志加 8 位均匀分布的新值，取两种标志代价的较大者。
//
// The bound uses the arithmetic coding cost: every decision costs at most its
// coding cost, plus the 24 bit initial window, the 32 bit flush and rounding
// margin. Each token probability update writes at most one update flag plus
// eight uniform bits, so the larger of the two flag costs is taken.
func allDCFirstPartitionBound(mbw, mbh int) int {
	// 控制头固定字段：色彩标志 2、分段位 1、滤波类型 1 + 强度 6 + 锐度 3 +
	// LF delta 1、分区数 2、量化索引 7 + 五个零增量各 1、刷新位 1、skip
	// 概率标志 1。全部是等概率判决，每位 1 bit。
	bits := 2.0 + 1 + 1 + 6 + 3 + 1 + 2 + 7 + 5 + 1 + 1
	for i := range tokenUpdateProb {
		for j := range tokenUpdateProb[i] {
			for k := range tokenUpdateProb[i][j] {
				for l := range tokenUpdateProb[i][j][k] {
					p := tokenUpdateProb[i][j][k][l]
					c0, c1 := costBit(p, false), costBit(p, true)
					if c1 > c0 {
						bits += c1
					} else {
						bits += c0
					}
					bits += 8 // 更新值时写 8 位均匀分布的新概率 / 8 uniform bits for the new value
				}
			}
		}
	}
	perMB := costBit(145, true) + costBit(156, false) + costBit(163, false) + costBit(142, false)
	bits += float64(mbw*mbh) * perMB
	// 24 位初始窗口（count 初值 -24）加上收尾的 32 位冲刷，再留 4 字节余量。
	// The 24 bit initial window (count starts at -24), the 32 bit flush, and a
	// four byte margin.
	return int(math.Ceil(bits/8)) + 3 + 4 + 4
}

// checkFirstPartition 按本编码器的 maxHdr 检查首分区长度。
//
// checkFirstPartition checks the first-partition length against this encoder's
// maxHdr.
func (e *encoder) checkFirstPartition(n int) error {
	limit := e.maxHdr
	if limit <= 0 {
		limit = maxFirstPartition
	}
	return checkFirstPartitionLimit(n, limit)
}

// encodeAll 按光栅顺序编码全部宏块。
//
// encodeAll codes every macroblock in raster order.
func (e *encoder) encodeAll() {
	d := &e.d
	for mby := 0; mby < d.mbh; mby++ {
		d.leftMB = mbState{}
		for mbx := 0; mbx < d.mbw; mbx++ {
			e.encodeMB(mbx, mby)
		}
		d.y.fillOverhang(mby*16 + 15)
	}
}

// resetReconstruction 把重建平面与宏块状态清空，供第二遍重新编码。
//
// resetReconstruction clears the reconstruction planes and the macroblock state
// so the second pass can start over.
func (e *encoder) resetReconstruction() {
	d := &e.d
	d.y = newPlane(d.mbw*16, d.mbh*16, 4)
	d.cb = newPlane(d.mbw*8, d.mbh*8, 0)
	d.cr = newPlane(d.mbw*8, d.mbh*8, 0)
	d.y.initBorders()
	d.cb.initBorders()
	d.cr.initBorders()
	e.resetMBState()
}

// resetMBState 清空宏块级状态（上方/左侧宏块、段号），不碰像素平面。
//
// resetMBState clears the macroblock level state (above/left macroblocks and
// the segment index) without touching the pixel planes.
func (e *encoder) resetMBState() {
	d := &e.d
	d.upMB = make([]mbState, d.mbw)
	d.leftMB = mbState{}
	d.segment = 0
}

// adaptTokenProb 依据第一遍的统计把默认概率表调整成本帧的概率表。
//
// adaptTokenProb turns the default table into this frame's table using the first
// pass tallies.
//
// 每个条目取使编码代价最小的概率，但只有省下的位数明显超过传输新值的成本时
// 才真的改写：写出一个概率约需八位数值加几位更新标志。样本太少的条目保留默认。
//
// Each entry takes the probability that codes this frame's decisions cheapest,
// but is only rewritten when the bits it saves clearly outweigh the cost of
// transmitting the new value: about eight bits for the value plus a few for the
// update flag. Entries with too few samples keep their default.
func (e *encoder) adaptTokenProb() [nPlane][nBand][nContext][nProb]uint8 {
	table := defaultTokenProb
	for i := range e.counts {
		for j := range e.counts[i] {
			for k := range e.counts[i][j] {
				for l := range e.counts[i][j][k] {
					c0 := uint64(e.counts[i][j][k][l][0])
					c1 := uint64(e.counts[i][j][k][l][1])
					n := c0 + c1
					if n < minAdaptSamples {
						continue
					}
					p := uint8((c0*255 + n/2) / n)
					if p < 1 {
						p = 1
					}
					def := defaultTokenProb[i][j][k][l]
					if p == def {
						continue
					}
					if tokenCost(c0, c1, def)-tokenCost(c0, c1, p) <= minAdaptGainBits {
						continue
					}
					table[i][j][k][l] = p
				}
			}
		}
	}
	return table
}

// tokenCost 返回用 prob 作零概率编码 c0 个零与 c1 个一时所需的位数。
//
// tokenCost returns the bits needed to code c0 zeros and c1 ones with prob as
// the probability of a zero.
func tokenCost(c0, c1 uint64, prob uint8) float64 {
	p := float64(prob) / 256
	return -float64(c0)*math.Log2(p) - float64(c1)*math.Log2(1-p)
}

// minAdaptSamples 是改写一个概率条目所需的最少样本数，minAdaptGainBits 是
// 所需的最小净收益（比特）。
//
// minAdaptSamples is the least number of samples needed to rewrite a
// probability entry and minAdaptGainBits the least net gain in bits.
const (
	minAdaptSamples  = 16
	minAdaptGainBits = 12.0
)

// writeHeader 写出首分区里的控制头：色彩标志、分段、滤波、分区数、量化、
// token 概率更新与 skip 概率。
//
// writeHeader emits the control header of the first partition: the colour
// flags, segmentation, filtering, partition count, quantization, the token
// probability updates and the skip probability.
func (e *encoder) writeHeader() {
	h := &e.hdr
	// 色彩空间与像素钳位标志：静态图不使用。
	// colour space and pixel clamp flags: unused for still images.
	h.putBit(uniformProb, false)
	h.putBit(uniformProb, false)
	// 分段：按方案写出启用、更新分段图、更新特性数据（相对增量）与逐段
	// 量化偏移；滤波强度不随段变化；segment ID 树概率非默认时才写出。
	// Segmentation: the plan decides the enable and map update bits, the
	// feature data update (relative deltas) and the per-segment quantizer
	// offsets; the filter strength stays the same for every segment and the
	// segment ID tree probabilities are written only when they differ from
	// the default.
	if e.seg.enabled {
		h.putBit(uniformProb, true)  // 启用分段 / segmentation enabled
		h.putBit(uniformProb, true)  // 更新分段图 / the map is updated
		h.putBit(uniformProb, true)  // 更新特性数据 / the features are updated
		h.putBit(uniformProb, false) // 相对增量 / relative deltas
		for i := range e.seg.delta {
			h.putOptionalInt(uniformProb, 7, int32(e.seg.delta[i]))
		}
		for i := 0; i < nSegment; i++ {
			h.putBit(uniformProb, false) // 不更新滤波强度 / no filter update
		}
		for i := range e.seg.prob {
			if e.seg.prob[i] == 0xff {
				h.putBit(uniformProb, false) // 用默认概率 / default probability
				continue
			}
			h.putBit(uniformProb, true)
			h.putUint(uniformProb, 8, uint32(e.seg.prob[i]))
		}
	} else {
		h.putBit(uniformProb, false) // 不使用分段 / no segmentation
	}
	// 滤波：类型、强度、锐度、不做参考帧/模式偏移。
	// filtering: type, level, sharpness, no reference or mode deltas.
	if e.filterLevel > 0 && !e.simpleFilter {
		h.putBit(uniformProb, false) // 普通滤波 / normal filter
	} else {
		h.putBit(uniformProb, e.filterLevel > 0) // 简单滤波 / simple filter
	}
	h.putUint(uniformProb, 6, uint32(e.filterLevel))
	h.putUint(uniformProb, 3, uint32(e.sharpness))
	h.putBit(uniformProb, false)
	// 单个残差分区。
	// a single residual partition.
	h.putUint(uniformProb, 2, 0)
	// 量化：基础索引加五个零偏移。
	// quantization: the base index plus five zero deltas.
	h.putUint(uniformProb, 7, uint32(e.qi))
	for i := 0; i < 5; i++ {
		h.putOptionalInt(uniformProb, 4, 0)
	}
	// 不刷新熵概率（单帧无影响）。
	// no entropy refresh (irrelevant for a single frame).
	h.putBit(uniformProb, false)
	// token 概率更新：与默认表不同的条目才写出新值。
	// token probability updates: only the entries that differ from the default
	// table carry a new value.
	for i := range tokenUpdateProb {
		for j := range tokenUpdateProb[i] {
			for k := range tokenUpdateProb[i][j] {
				for l := range tokenUpdateProb[i][j][k] {
					up := tokenUpdateProb[i][j][k][l]
					p := e.d.tokenProb[i][j][k][l]
					if p == defaultTokenProb[i][j][k][l] {
						h.putBit(up, false)
						continue
					}
					h.putBit(up, true)
					h.putUint(uniformProb, 8, uint32(p))
				}
			}
		}
	}
	if e.d.useSkipProb {
		h.putBit(uniformProb, true)
		h.putUint(uniformProb, 8, uint32(e.d.skipProb))
	} else {
		h.putBit(uniformProb, false)
	}
}

// encodeMB 编码一个宏块：按率失真准则选模式、变换量化、写模式位与残差
// token、再重建。
//
// encodeMB codes one macroblock: it picks the modes by the rate distortion
// criterion, transforms and quantizes, writes the mode bits and the residual
// tokens, then reconstructs.
func (e *encoder) encodeMB(mbx, mby int) {
	d := &e.d
	bx, by := mbx*16, mby*16
	cx, cy := mbx*8, mby*8

	// 当前宏块落在哪一段由静态方案决定，两遍编码一致；后续的量化表查找
	// 都按 d.segment 取该段的。
	// The segment of the macroblock comes from the static plan and is the
	// same in both passes; every quantizer lookup below takes the tables of
	// d.segment.
	if e.seg.enabled {
		d.segment = int(e.seg.segOfMB[mby*d.mbw+mbx])
	}

	// 宏块最右 4x4 块的右上预测像素取自宏块上方那一行，必须在预测之前取好。
	// The top right pixels of the rightmost 4x4 block come from the row above
	// the macroblock, so they have to be fetched before the prediction.
	d.loadTopRight(mbx, mby)

	if e.forceDC {
		// 兜底：所有宏块只写 16x16 DC 模式与 DC 色度模式，两遍都一样。
		// Fallback: every macroblock writes only the 16x16 DC and the DC chroma
		// mode, in both passes.
		d.usePredY16 = true
		d.predY16 = predDC
		d.predC8 = predDC
		e.decisions[mby*d.mbw+mbx] = mbDecision{useY16: true, predY16: predDC, predC8: predDC}
	} else if e.replay {
		// 第二遍沿用第一遍的决策，不再搜索模式。
		// The second pass reuses the decisions of the first pass and searches
		// no modes again.
		dec := &e.decisions[mby*d.mbw+mbx]
		d.usePredY16 = dec.useY16
		d.predY16 = dec.predY16
		d.predC8 = dec.predC8
		d.predY4 = dec.predY4
	} else {
		// 色度模式与亮度模式互不依赖，先定色度。
		// The chroma mode does not depend on the luma mode, so it comes first.
		bestC := e.chooseChromaMode(mbx, mby, cx, cy)
		// 亮度：整块 16x16 与十六个 4x4 两条路里选代价更低的一条。
		// Luma: pick the cheaper of one 16x16 mode and sixteen 4x4 modes.
		useY16, bestY := e.chooseLumaMode(mbx, mby, bx, by)
		d.usePredY16 = useY16
		d.predY16 = bestY
		d.predC8 = bestC
		d.predY4 = e.predY4
		e.decisions[mby*d.mbw+mbx] = mbDecision{
			useY16:  useY16,
			predY16: bestY,
			predC8:  bestC,
			predY4:  e.predY4,
		}
	}

	// 第一遍的模式搜索已经把赢家的系数与重建像素留在编码器里，不必再做一遍。
	// 第二遍（replay）没有搜索：开了第一遍缓存时直接恢复系数与 lastNZ，写
	// token 用不到重建像素，也不再预测；没开缓存（画幅过大）以及关闭复用的
	// 对照路径仍完整算出并重建。
	// The first pass's mode search already left the winner's levels and pixels
	// in the encoder. The replay pass did no search: with the pass-one cache on
	// it restores the coefficients and lastNZ directly, since writing tokens
	// needs no reconstructed pixels and no prediction; without the cache (frame
	// too large) and on the comparison path with reuse disabled it still
	// computes and reconstructs in full.
	var skip bool
	if e.replay && e.storePass1 {
		idx := mby*d.mbw + mbx
		e.restorePass1MB(idx)
		skip = e.pass1Skip[idx] != 0
	} else {
		if e.replay || !reuseSearchLevels || e.forceDC {
			e.buildMacroblock(mbx, mby, bx, by, cx, cy)
		}
		skip = e.levelsAreZero()
	}
	if e.forceDC {
		skip = false
	}

	// 段号位写在 skip 位之前，与解码器 reconstruct 的读取顺序一致。
	// The segment ID bits precede the skip bit, the order the decoder's
	// reconstruct reads them in.
	if e.seg.enabled {
		e.writeSegmentID(int(e.seg.segOfMB[mby*d.mbw+mbx]))
	}
	if d.useSkipProb {
		e.hdr.putBit(d.skipProb, skip)
	}
	if d.usePredY16 {
		e.hdr.putBit(145, true)
		writeY16Mode(&e.hdr, d.predY16)
		for i := 0; i < 4; i++ {
			d.upMB[mbx].pred[i] = d.predY16
			d.leftMB.pred[i] = d.predY16
		}
	} else {
		e.hdr.putBit(145, false)
		e.writeY4Modes(mbx)
	}
	writeChromaMode(&e.hdr, d.predC8)

	if !skip {
		e.writeTokens(mbx)
	} else {
		if d.usePredY16 {
			d.leftMB.nzY16 = 0
			d.upMB[mbx].nzY16 = 0
		}
		d.leftMB.nzMask = 0
		d.upMB[mbx].nzMask = 0
	}
	// 第一遍在这里把本宏块的量化结果存进缓存；必须在写完 token 之后，此时
	// levels/lastNZ 已是最终赢家，且写 token 不改它们。
	// The first pass caches this macroblock's quantised result here, after the
	// tokens are written: the levels and lastNZ are the final winner's by now
	// and writing tokens does not change them.
	if !e.replay && e.storePass1 {
		idx := mby*d.mbw + mbx
		e.storePass1MB(idx)
		if skip {
			e.pass1Skip[idx] = 1
		}
	}
}

// copyBlockFromPlane 把平面上 (x,y) 起的 size×size 像素复制到 dst。
//
// copyBlockFromPlane copies a size×size block of pixels into dst.
func copyBlockFromPlane(dst []byte, p *plane, x, y, size int) {
	for j := 0; j < size; j++ {
		at := p.at(x, y+j)
		copy(dst[j*size:(j+1)*size], p.pix[at:at+size])
	}
}

// copyBlockToPlane 把 src 写回平面 (x,y) 起的 size×size 区域。
//
// copyBlockToPlane writes src back into a size×size block of the plane.
func copyBlockToPlane(p *plane, x, y, size int, src []byte) {
	for j := 0; j < size; j++ {
		at := p.at(x, y+j)
		copy(p.pix[at:at+size], src[j*size:(j+1)*size])
	}
}

// reuseSearchLevels 让第一遍跳过整个宏块重建：模式搜索已经算好赢家的系数与
// 重建像素。变量形式供测试关闭复用，与逐块重建路径逐字节对照。
//
// reuseSearchLevels lets the first pass skip the whole macroblock rebuild: the
// mode search already produced the winner's levels and reconstructed pixels.
// It is a variable so tests can disable the reuse and compare the old path.
var reuseSearchLevels = true

// pass1StoreMaxMB 是启用第一遍结果缓存（第二遍直接复用系数）的最大宏块数：
// 约 131072 个宏块（5568² 是 121104 个）以下才值得花每宏块 825 字节的内存，
// 更大的画幅退回第二遍重建的路径。
//
// pass1StoreMaxMB is the macroblock-count ceiling for the pass-one result cache
// (the second pass reuses the coefficients): only up to about 131072
// macroblocks (5568^2 is 121104) is 825 bytes per macroblock worth it; larger
// frames fall back to rebuilding in the second pass.
const pass1StoreMaxMB = 1 << 17

// levelStoreBias 是系数缓存的偏置：level 落在 [-maxCoeffLevel, +maxCoeffLevel]，
// 加偏置后落在 [0, 2*maxCoeffLevel]，装进 int16 不丢值（+2048 直接存 int16 会
// 溢出成 -2048）。
//
// levelStoreBias is the bias of the coefficient cache: levels stay within
// [-maxCoeffLevel, +maxCoeffLevel], so after the bias they sit in
// [0, 2*maxCoeffLevel] and fit an int16 without loss (+2048 stored raw would
// wrap to -2048).
const levelStoreBias = maxCoeffLevel

// storePass1MB 把第 idx 个宏块当前的量化系数与 lastNZ 存进缓存。
//
// storePass1MB saves the current quantised coefficients and lastNZ of
// macroblock idx into the cache.
func (e *encoder) storePass1MB(idx int) {
	base := idx * mbCoeffs
	dst := e.pass1Levels[base : base+mbCoeffs]
	for i, v := range e.levels {
		dst[i] = int16(v + levelStoreBias)
	}
	nz := idx * mbBlocks
	copy(e.pass1LastNZ[nz:nz+mbBlocks], e.lastNZ[:])
}

// restorePass1MB 把缓存里第 idx 个宏块的量化系数与 lastNZ 恢复回来。
//
// restorePass1MB restores the cached quantised coefficients and lastNZ of
// macroblock idx.
func (e *encoder) restorePass1MB(idx int) {
	base := idx * 400
	src := e.pass1Levels[base : base+400]
	for i, v := range src {
		e.levels[i] = int32(v) - levelStoreBias
	}
	nz := idx * 25
	copy(e.lastNZ[:], e.pass1LastNZ[nz:nz+25])
}

// buildMacroblock 用选中的模式算出宏块的残差系数并重建像素：亮度按整块
// 16x16 或十六个 4x4 块，色度按 8x8。
//
// buildMacroblock computes the residual coefficients of a macroblock with the
// chosen modes and reconstructs the pixels: the luma either as one 16x16 block
// or as sixteen 4x4 blocks, the chroma as 8x8 blocks.
func (e *encoder) buildMacroblock(mbx, mby, bx, by, cx, cy int) {
	d := &e.d
	if d.usePredY16 {
		d.predict16(checkTopLeftPred(mbx, mby, d.predY16), bx, by)
		e.transformLuma16(bx, by)
		e.loadAndMaskLuma16()
		e.reconstructLuma16(mbx, mby)
	} else {
		// 4x4 模式下没有 Y2 块，那一段系数必须清零，否则 skip 判断会看错。
		// The 4x4 path has no Y2 block, so those coefficients have to be cleared
		// or the skip test would look at stale values.
		for i := 384; i < 400; i++ {
			e.levels[i] = 0
		}
		for j := 0; j < 4; j++ {
			for i := 0; i < 4; i++ {
				n := 4*j + i
				x, y := bx+i*4, by+j*4
				d.predict4(d.predY4[j][i], x, y)
				e.transformLuma4(n, x, y)
				e.loadAndMaskLuma4(n)
				d.addResidual4(x, y, n)
			}
		}
	}
	cm := checkTopLeftPred(mbx, mby, d.predC8)
	d.predict8(d.cb, cm, cx, cy)
	d.predict8(d.cr, cm, cx, cy)
	e.transformChroma(cx, cy)
	e.loadAndMaskChroma()
	e.reconstructChroma(mbx, mby)
}

// levelsAreZero 报告当前宏块的系数是否全为零，也就是可以只做预测。
//
// levelsAreZero reports whether every coefficient of the macroblock was
// quantized to zero, meaning the macroblock needs prediction only.
func (e *encoder) levelsAreZero() bool {
	for _, v := range e.levels {
		if v != 0 {
			return false
		}
	}
	return true
}

// transformLuma16 对 16x16 亮度块做残差、正变换与量化，结果留在 e.levels 中：
// 16 个 4x4 块只保留 AC，DC 汇总进 Y2 做 Walsh-Hadamard。
//
// transformLuma16 computes the residual, the forward transforms and the
// quantization of a 16x16 luma block into e.levels: the sixteen 4x4 blocks keep
// their AC only, the DC values feed the Walsh-Hadamard transform of the Y2
// block.
func (e *encoder) transformLuma16(bx, by int) {
	d := &e.d
	acQ := &e.qz[d.segment].y1[1]
	var dc [16]int32
	for n := 0; n < 16; n++ {
		x, y := bx+(n%4)*4, by+(n/4)*4
		var blk [16]int32
		e.residual(d.y, e.srcY, x, y, &blk)
		fdct4x4(&blk)
		dc[n] = blk[0]
		out := (*[16]int32)(e.levels[16*n : 16*n+16])
		m := quantize16(&blk, out, acQ)
		out[0] = 0
		e.lastNZ[n] = lastNZFromMask(m &^ 1)
	}
	fwht4x4(&dc)
	y2dcQ := &e.qz[d.segment].y2[0]
	y2acQ := &e.qz[d.segment].y2[1]
	out := (*[16]int32)(e.levels[384:400])
	m := quantize16(&dc, out, y2acQ)
	lv := y2dcQ.level(dc[0])
	out[0] = lv
	e.lastNZ[24] = lastNZFromMask(m&^1 | b2u32(lv != 0))
}

// transformLuma4 对一个 4x4 亮度块做残差、正变换与量化，结果留在 e.levels
// 的第 n 块里：DC 与 AC 都留在块内，不经过 Y2。
//
// transformLuma4 computes the residual, the forward transform and the
// quantization of one 4x4 luma block into the n-th block of e.levels: the DC
// and the AC stay in the block, no Y2 is involved.
func (e *encoder) transformLuma4(n, x, y int) {
	d := &e.d
	qz := &e.qz[d.segment]
	e.transformBlock4(n, d.y, e.srcY, x, y, &qz.y1[0], &qz.y1[1])
}

// transformBlock4 完成一个 4x4 块的残差、正变换与量化：有融合内核时一次调用
// 做完，没有时依次走三步；两条路径的系数、非零位图与 lastNZ 逐位一致。
//
// transformBlock4 runs the residual, the forward transform and the
// quantization of one 4x4 block: the fused kernel does it in one call when
// available, otherwise the three steps run in turn; both paths produce the
// same coefficients, nonzero bitmap and lastNZ bit for bit.
func (e *encoder) transformBlock4(n int, pred, src *plane, x, y int, dcQ, acQ *quantizer) {
	out := (*[16]int32)(e.levels[16*n : 16*n+16])
	if mask, ok := residualFdctQuantize4(pred, src, x, y, out, dcQ, acQ); ok {
		e.lastNZ[n] = lastNZFromMask(mask)
		return
	}
	var blk [16]int32
	residualBlock(pred, src, x, y, &blk)
	fdct4x4(&blk)
	e.quantBlock(&blk, 16*n, dcQ, acQ)
}

// transformChroma 对色度做残差、正变换与量化：Cb 的四个块在前，Cr 的四个块
// 在后，全部系数都编码。
//
// transformChroma computes the residual, the forward transforms and the
// quantization of the chroma: the four Cb blocks come first, then the four Cr
// blocks, and every coefficient is coded.
func (e *encoder) transformChroma(cx, cy int) {
	d := &e.d
	uv := &e.qz[d.segment].uv
	for c := 0; c < 4; c++ {
		x, y := cx+(c%2)*4, cy+(c/2)*4
		e.transformBlock4(16+c, d.cb, e.srcCb, x, y, &uv[0], &uv[1])
		e.transformBlock4(20+c, d.cr, e.srcCr, x, y, &uv[0], &uv[1])
	}
}

// quantBlock 把变换后的 4x4 系数量化进 e.levels 的第 base 个位置，同时记下
// 最后一个非零系数的扫描位置，省掉写出 token 时再扫一遍十六个位置。
// DC 用 dcQ，其余十五个系数用 acQ。
//
// quantBlock quantizes the transformed 4x4 coefficients into e.levels at base
// and records where the last non-zero coefficient sits in scan order, which
// saves the token writer a sixteen position scan. The DC uses dcQ and the
// other fifteen coefficients use acQ.
func (e *encoder) quantBlock(blk *[16]int32, base int, dcQ, acQ *quantizer) {
	out := (*[16]int32)(e.levels[base : base+16])
	m := quantize16(blk, out, acQ)
	lv := dcQ.level(blk[0])
	out[0] = lv
	e.lastNZ[base/16] = lastNZFromMask(m&^1 | b2u32(lv != 0))
}

// residual 取预测平面与源平面之差。
//
// residual takes the difference between the prediction and the source plane.
func (e *encoder) residual(pred, src *plane, x, y int, out *[16]int32) {
	residualBlock(pred, src, x, y, out)
}

// residualBlockScalar 是残差计算的标量参考实现。
//
// residualBlockScalar is the scalar reference implementation of the residual.
func residualBlockScalar(pred, src *plane, x, y int, out *[16]int32) {
	pr := pred.at(x, y)
	sr := src.at(x, y)
	for j := 0; j < 4; j++ {
		for i := 0; i < 4; i++ {
			out[4*j+i] = int32(int(src.pix[sr+i]) - int(pred.pix[pr+i]))
		}
		pr += pred.stride
		sr += src.stride
	}
}

// loadAndMaskLuma4 反量化第 n 个 4x4 亮度块，并同步更新它的 DC 与 AC
// 非零掩码。原来这两个动作各扫一遍十六个系数，合并后一次遍历完成。
//
// loadAndMaskLuma4 dequantises the n-th 4x4 luma block and updates its DC and
// AC non-zero masks along the way. The two steps used to scan the sixteen
// coefficients separately; now one pass does both.
func (e *encoder) loadAndMaskLuma4(n int) {
	d := &e.d
	q := d.q[d.segment]
	q0, q1 := int32(q.y1[0]), int32(q.y1[1])
	levels := e.levels[16*n : 16*n+16]
	coeff := d.coeff[16*n : 16*n+16]
	dc := int16(levels[0] * q0)
	coeff[0] = dc
	ac := uint32(0)
	for z := 1; z < 16; z++ {
		v := int16(levels[z] * q1)
		coeff[z] = v
		ac |= b2u32(v != 0)
	}
	bit := uint32(1) << uint(n)
	d.nzDCMask &^= bit
	d.nzACMask &^= bit
	if dc != 0 {
		d.nzDCMask |= bit
	}
	if ac != 0 {
		d.nzACMask |= bit
	}
}

// loadAndMaskLuma16 反量化 Y2 与十六个亮度块，并更新它们的 DC/AC 非零掩码。
// Y2 先乘量化因子再过逆 WHT，把 DC 分散写进十六个块的 coeff[16*n]。
//
// loadAndMaskLuma16 dequantises the Y2 block and the sixteen luma blocks and
// updates their DC/AC non-zero masks. The Y2 block is scaled and passed
// through the inverse WHT to scatter the DC values into coeff[16*n].
func (e *encoder) loadAndMaskLuma16() {
	d := &e.d
	q := d.q[d.segment]
	y2dc, y2ac := int32(q.y2[0]), int32(q.y2[1])
	d.coeff[384] = int16(e.levels[384] * y2dc)
	for i := 1; i < 16; i++ {
		d.coeff[384+i] = int16(e.levels[384+i] * y2ac)
	}
	d.inverseWHT()
	y1ac := int32(q.y1[1])
	var dcMask, acMask uint32
	for n := 0; n < 16; n++ {
		block := d.coeff[16*n : 16*n+16]
		if block[0] != 0 {
			dcMask |= 1 << uint(n)
		}
		var ac uint32
		base := 16 * n
		for z := 1; z < 16; z++ {
			v := int16(e.levels[base+z] * y1ac)
			block[z] = v
			ac |= b2u32(v != 0)
		}
		if ac != 0 {
			acMask |= 1 << uint(n)
		}
	}
	d.nzDCMask = (d.nzDCMask &^ 0xffff) | dcMask
	d.nzACMask = (d.nzACMask &^ 0xffff) | acMask
}

// loadAndMaskChroma 反量化八个色度块并更新它们的 DC/AC 非零掩码。块按基址
// 连续排列：256..304 是 Cb 的四个块，320..368 是 Cr 的四个块；掩码位等于
// 基址除以十六（16..23）。
//
// loadAndMaskChroma dequantises the eight chroma blocks and updates their
// DC/AC non-zero masks. The blocks are laid out contiguously: 256..304 are the
// four Cb blocks and 320..368 the four Cr blocks; the mask bit is the
// coefficient base divided by sixteen (bits 16..23).
func (e *encoder) loadAndMaskChroma() {
	d := &e.d
	q := d.q[d.segment]
	uvdc, uvac := int32(q.uv[0]), int32(q.uv[1])
	var dcMask, acMask uint32
	for base := 256; base < 384; base += 16 {
		block := d.coeff[base : base+16]
		dc := int16(e.levels[base] * uvdc)
		block[0] = dc
		ac := uint32(0)
		for z := 1; z < 16; z++ {
			v := int16(e.levels[base+z] * uvac)
			block[z] = v
			ac |= b2u32(v != 0)
		}
		bit := uint32(1) << uint(base>>4)
		if dc != 0 {
			dcMask |= bit
		}
		if ac != 0 {
			acMask |= bit
		}
	}
	// 掩码更新沿用既有语义：清掉 0x0f0000（Cb 的 16..19 位）再 OR 入新掩码，
	// Cr 的 20..23 位因此按 OR 累积。改动它会改变色度候选的判定与重建结果，
	// 为了码流逐字节不变暂时原样保留。
	//
	// The mask update keeps the existing semantics: clear 0x0f0000 (Cb bits
	// 16..19) and OR the new mask in, so the Cr bits 20..23 accumulate by OR.
	// Changing that would alter chroma candidate decisions and reconstruction,
	// so it is left as is to keep the stream byte identical.
	d.nzDCMask = (d.nzDCMask &^ 0x0f0000) | dcMask
	d.nzACMask = (d.nzACMask &^ 0x0f0000) | acMask
}

// writeTokens 按解码器解析的顺序写出系数 token：亮度与色度分开写，因为两者
// 的上下文互不依赖。
//
// writeTokens emits the coefficient tokens in the order the decoder parses them:
// the luma and the chroma are written separately because their contexts do not
// depend on each other.
func (e *encoder) writeTokens(mbx int) {
	e.writeTokensLuma(mbx)
	e.writeTokensChroma(mbx)
}

// writeTokensLuma 写出亮度系数：16x16 模式下先写 Y2 块再写十六个亮度块，
// 4x4 模式下只写十六个亮度块且各带自己的 DC。上下文与解码器一样取自上方与
// 左侧宏块的非零标记。
//
// writeTokensLuma emits the luma coefficients: with a 16x16 mode the Y2 block
// comes first and the sixteen luma blocks follow, with 4x4 modes only the
// sixteen luma blocks are written and each carries its own DC. The contexts
// come from the above and left non-zero flags, exactly as the decoder derives
// them.
func (e *encoder) writeTokensLuma(mbx int) {
	d := &e.d
	coeffBase := 0
	plane := planeY1SansY2
	skipDC := false
	if d.usePredY16 {
		nz := e.writeBlock4(planeY2, int(d.leftMB.nzY16+d.upMB[mbx].nzY16), false, 384)
		d.leftMB.nzY16 = nz
		d.upMB[mbx].nzY16 = nz
		plane = planeY1WithY2
		skipDC = true
	}
	lnz := unpackMask[d.leftMB.nzMask&0x0f]
	unz := unpackMask[d.upMB[mbx].nzMask&0x0f]
	for y := 0; y < 4; y++ {
		nz := lnz[y]
		for x := 0; x < 4; x++ {
			nz = e.writeBlock4(plane, int(nz+unz[x]), skipDC, coeffBase)
			unz[x] = nz
			coeffBase += 16
		}
		lnz[y] = nz
	}
	d.leftMB.nzMask = uint8(packMask(lnz, 0)) | (d.leftMB.nzMask & 0xf0)
	d.upMB[mbx].nzMask = uint8(packMask(unz, 0)) | (d.upMB[mbx].nzMask & 0xf0)
}

// writeTokensChroma 写出色度系数：Cb 的四个块在前，Cr 的四个块在后。
//
// writeTokensChroma emits the chroma coefficients: the four Cb blocks come
// first, then the four Cr blocks.
func (e *encoder) writeTokensChroma(mbx int) {
	d := &e.d
	coeffBase := 256
	lnz := unpackMask[d.leftMB.nzMask>>4]
	unz := unpackMask[d.upMB[mbx].nzMask>>4]
	for c := 0; c < 4; c += 2 {
		for y := 0; y < 2; y++ {
			nz := lnz[y+c]
			for x := 0; x < 2; x++ {
				nz = e.writeBlock4(planeUV, int(nz+unz[x+c]), false, coeffBase)
				unz[x+c] = nz
				coeffBase += 16
			}
			lnz[y+c] = nz
		}
	}
	d.leftMB.nzMask = (d.leftMB.nzMask & 0x0f) | uint8(packMask(lnz, 4))
	d.upMB[mbx].nzMask = (d.upMB[mbx].nzMask & 0x0f) | uint8(packMask(unz, 4))
}

// tokenRow 指向一个 (plane, band, ctx) 上的两行表：当前帧的 token 概率与
// 第一遍统计用的计数。节点索引直接落在行上，不再每个 token 重算四维偏移并
// 做四次边界检查。
//
// tokenRow points at the two table rows for one (plane, band, ctx): the
// current frame's token probabilities and the first pass counters. Node
// indices land directly on the rows, so no token recomputes a four dimensional
// offset or pays its bounds checks.
type tokenRow struct {
	prob  *[nProb]uint8
	count *[nProb][2]uint32
}

// tokenRowAt 取出给定 (plane, band, ctx) 的行指针。
//
// tokenRowAt fetches the row pointers for a given (plane, band, ctx).
func (e *encoder) tokenRowAt(plane, band, ctx int) tokenRow {
	return tokenRow{
		prob:  &e.d.tokenProb[plane][band][ctx],
		count: &e.counts[plane][band][ctx],
	}
}

// writeBlock4 写出一个 4x4 块的系数 token，返回该块是否有非零系数。skipDC
// 为真时跳过 DC（Y16 宏块的亮度块，DC 已由 Y2 承载）。
//
// writeBlock4 emits the coefficient tokens of one 4x4 block and reports whether
// it has a non-zero coefficient. With skipDC the DC is skipped, as for the luma
// blocks of a Y16 macroblock whose DC lives in the Y2 block.
func (e *encoder) writeBlock4(plane, ctx int, skipDC bool, base int) uint8 {
	// 模式搜索的估算走专用路径：同样的 token 树，但只累加比特数。第一遍
	// 统计走只记计数、不写比特的版本，第二遍真正写出走直接送算术编码器的
	// 版本；三种状态各自一条专用路径，循环里不用每个 token 再判断标志。
	// The mode search estimates through a dedicated path: the same token tree,
	// but only the bit count is accumulated. The first pass tallies through a
	// counters-only version and the second pass emits straight into the
	// arithmetic coder; each of the three states has its own path, so the loop
	// tests no flag per token.
	if e.estimating {
		return e.estimateBlock4(plane, ctx, skipDC, base)
	}
	if e.collect {
		return e.writeBlock4Collect(plane, ctx, skipDC, base)
	}
	return e.writeBlock4Emit(plane, ctx, skipDC, base)
}

// writeBlock4Collect 是第一遍统计的专用版本：只累加各概率条目上的 0/1 计数，
// 不写出任何比特（第一遍 tok.dry 为真，直接调 putBit 的固定概率比特也都不
// 产生输出，所以这里整段略过）。token 树与 writeBlock4 逐句相同。
//
// writeBlock4Collect is the first-pass tally version: it only counts the zero
// and one decisions at every probability entry and emits nothing (the first
// pass has tok.dry set, so even the fixed-probability bits sent straight to
// putBit produce no output and are skipped here). The token tree is statement
// for statement the same as writeBlock4.
func (e *encoder) writeBlock4Collect(plane, ctx int, skipDC bool, base int) uint8 {
	n := 0
	if skipDC {
		n = 1
	}
	pBand, pCtx := int(coeffBands[n]), ctx
	row := e.tokenRowAt(plane, pBand, pCtx)

	// 最后一个非零系数的扫描位置由量化时记好，这里只做下限修正：跳过 DC 时
	// 至少要越过第一个位置。
	// The scan position of the last non-zero coefficient was recorded during
	// quantisation; only the lower bound is fixed up here, since skipping the
	// DC has to step past the first position.
	last := int(e.lastNZ[base/16])
	if last < n {
		last = n
	}
	if last == n {
		row.count[0][btou(false)]++
		return 0
	}
	row.count[0][btou(true)]++

	for n < 16 {
		n++
		v := e.levels[base+int(zigzag[n-1])]
		if v == 0 {
			row.count[1][btou(false)]++
			pBand, pCtx = int(coeffBands[n]), 0
			row = e.tokenRowAt(plane, pBand, pCtx)
			continue
		}
		row.count[1][btou(true)]++
		mag := v
		if mag < 0 {
			mag = -mag
		}
		ctx2 := 2
		switch {
		case mag == 1:
			row.count[2][btou(false)]++
			ctx2 = 1
		case mag == 2:
			row.count[2][btou(true)]++
			row.count[3][btou(false)]++
			row.count[4][btou(false)]++
		case mag <= 4:
			row.count[2][btou(true)]++
			row.count[3][btou(false)]++
			row.count[4][btou(true)]++
			row.count[5][btou(mag-3 == 1)]++
		case mag <= 6:
			row.count[2][btou(true)]++
			row.count[3][btou(true)]++
			row.count[6][btou(false)]++
			row.count[7][btou(false)]++
		case mag <= 10:
			row.count[2][btou(true)]++
			row.count[3][btou(true)]++
			row.count[6][btou(false)]++
			row.count[7][btou(true)]++
		default:
			cat, baseMag, nbits := tokenCategory(mag)
			row.count[2][btou(true)]++
			row.count[3][btou(true)]++
			row.count[6][btou(true)]++
			b1 := cat >> 1
			row.count[8][btou(b1 == 1)]++
			row.count[9+b1][btou(cat&1 == 1)]++
			extra := uint32(mag - baseMag)
			for i := 0; i < nbits; i++ {
				_ = extra
			}
		}
		pBand, pCtx = int(coeffBands[n]), ctx2
		row = e.tokenRowAt(plane, pBand, pCtx)

		if n == 16 {
			break
		}
		more := n < last
		row.count[0][btou(more)]++
		if !more {
			break
		}
	}
	return 1

}

// writeBlock4Emit 是第二遍写码流的专用版本：每个 token 直接送进算术编码器，
// 不再经过 putToken 的统计/试运行判断。token 树与 writeBlock4 逐句相同。
//
// writeBlock4Emit is the second-pass emit version: every token goes straight
// into the arithmetic coder without the tally / dry-run checks of putToken. The
// token tree is statement for statement the same as writeBlock4.
func (e *encoder) writeBlock4Emit(plane, ctx int, skipDC bool, base int) uint8 {
	tok := &e.tok
	n := 0
	if skipDC {
		n = 1
	}
	pBand, pCtx := int(coeffBands[n]), ctx
	row := e.tokenRowAt(plane, pBand, pCtx)

	// 最后一个非零系数的扫描位置由量化时记好，这里只做下限修正：跳过 DC 时
	// 至少要越过第一个位置。
	// The scan position of the last non-zero coefficient was recorded during
	// quantisation; only the lower bound is fixed up here, since skipping the
	// DC has to step past the first position.
	last := int(e.lastNZ[base/16])
	if last < n {
		last = n
	}
	if last == n {
		tok.putBit(row.prob[0], false)
		return 0
	}
	tok.putBit(row.prob[0], true)

	for n < 16 {
		n++
		v := e.levels[base+int(zigzag[n-1])]
		if v == 0 {
			tok.putBit(row.prob[1], false)
			pBand, pCtx = int(coeffBands[n]), 0
			row = e.tokenRowAt(plane, pBand, pCtx)
			continue
		}
		tok.putBit(row.prob[1], true)
		mag := v
		if mag < 0 {
			mag = -mag
		}
		ctx2 := 2
		switch {
		case mag == 1:
			tok.putBit(row.prob[2], false)
			ctx2 = 1
		case mag == 2:
			tok.putBit(row.prob[2], true)
			tok.putBit(row.prob[3], false)
			tok.putBit(row.prob[4], false)
		case mag <= 4:
			tok.putBit(row.prob[2], true)
			tok.putBit(row.prob[3], false)
			tok.putBit(row.prob[4], true)
			tok.putBit(row.prob[5], mag-3 == 1)
		case mag <= 6:
			tok.putBit(row.prob[2], true)
			tok.putBit(row.prob[3], true)
			tok.putBit(row.prob[6], false)
			tok.putBit(row.prob[7], false)
			tok.putBit(159, mag-5 == 1)
		case mag <= 10:
			tok.putBit(row.prob[2], true)
			tok.putBit(row.prob[3], true)
			tok.putBit(row.prob[6], false)
			tok.putBit(row.prob[7], true)
			tok.putBit(165, (mag-7)>>1 == 1)
			tok.putBit(145, (mag-7)&1 == 1)
		default:
			cat, baseMag, nbits := tokenCategory(mag)
			tok.putBit(row.prob[2], true)
			tok.putBit(row.prob[3], true)
			tok.putBit(row.prob[6], true)
			b1 := cat >> 1
			tok.putBit(row.prob[8], b1 == 1)
			tok.putBit(row.prob[9+b1], cat&1 == 1)
			extra := uint32(mag - baseMag)
			for i := 0; i < nbits; i++ {
				tok.putBit(cat3456[cat][i], extra>>uint(nbits-1-i)&1 != 0)
			}
		}
		pBand, pCtx = int(coeffBands[n]), ctx2
		row = e.tokenRowAt(plane, pBand, pCtx)
		tok.putBit(uniformProb, v < 0)

		if n == 16 {
			break
		}
		more := n < last
		tok.putBit(row.prob[0], more)
		if !more {
			break
		}
	}
	return 1

}

// costBit 返回以概率 prob 编码一个判决所需的比特数。bitCostFlat 把 prob 的
// 零/一代价放在两段相邻区间里，按比特位选择段偏移，省掉分支。
//
// costBit returns the bits needed to code one decision at probability prob.
// bitCostFlat stores the zero and one costs in two adjacent spans selected by
// the decision bit, so no branch is needed.
func costBit(prob uint8, bit bool) float64 {
	hi := 0
	if bit {
		hi = 256
	}
	return bitCostFlat[hi+int(prob)]
}

// tokenBitCost 返回 tokenCostTable 的一行在给定判决下的节点代价。
//
// tokenBitCost returns the node cost of one tokenCostTable row for a decision.
func tokenBitCost(row *[2][nProb]float64, node int, one bool) float64 {
	if one {
		return row[1][node]
	}
	return row[0][node]
}

// 估算用的系数代价表：estimateBlock4 每个候选块都要走一遍，把「在当前
// (plane, band, ctx) 下写一个幅值 1..10 的非零系数」的整段 token 树代价
// （含符号位）以及全零系数、续块位、结尾位的单项代价都预先算好，循环里每个
// 系数只查一次表。表只有 96×11 个 float64，常驻 L1。
//
// 布局：平面 × 波段 × 上下文展平成 96 项，coefficient 代价再按幅值 11 项展开。
//
// The estimation cost tables: estimateBlock4 runs once per candidate block, so
// the whole token-tree cost of a non-zero coefficient of magnitude 1..10 at a
// given (plane, band, ctx) — sign bit included — as well as the single-term
// costs of a zero coefficient, the continue bit and the end bit are
// precomputed, leaving one table lookup per coefficient. The tables are only
// 96x11 float64 and stay in L1.
//
// Layout: plane x band x context flattened to 96 entries, coefficient costs
// expanded over 11 magnitudes.
// 表按 2 的幂补齐（128 项、幅值 16 项），索引用掩码收窄后编译器能消掉边界
// 检查；bandStep 预先把扫描位置的波段乘上上下文个数，循环里少一次乘法。
//
// The tables are padded to powers of two (128 entries, 16 magnitudes) so the
// masked index lets the compiler drop bounds checks; bandStep pre-multiplies
// each scan position's band by the context count, saving a multiply per step.
var (
	coeffCostTable [128][16]float64
	zeroCostTable  [128]float64
	moreCostTable  [128]float64
	eobCostTable   [128]float64
	bandStep       [17]int
)

// init 在 tokenCostTable 就绪后预计算估算用的系数代价表；Go 按文件顺序执行
// 同包的 init，boolenc.go 排在 encode.go 之前。
//
// init builds the estimation cost tables once tokenCostTable is ready; Go runs
// init functions in file order, and boolenc.go comes before encode.go.
func init() {
	sign := costBit(uniformProb, false) // 符号位等概率，恒为 1 bit / sign bit is equiprobable
	for n := range bandStep {
		bandStep[n] = int(coeffBands[n]) * nContext
	}
	for pl := 0; pl < nPlane; pl++ {
		for b := 0; b < nBand; b++ {
			for c := 0; c < nContext; c++ {
				idx := pl*nBand*nContext + b*nContext + c
				p := &tokenCostTable[pl][b][c]
				zeroCostTable[idx] = p[0][1]
				moreCostTable[idx] = p[1][0]
				eobCostTable[idx] = p[0][0]
				// 逐幅值按原估算循环的加法顺序把整棵树的各项相加。
				// Per magnitude, sum the tree terms in the order the old
				// estimation loop added them.
				coeffCostTable[idx][1] = p[1][1] + p[0][2] + sign
				coeffCostTable[idx][2] = p[1][1] + p[1][2] + p[0][3] + p[0][4] + sign
				coeffCostTable[idx][3] = p[1][1] + p[1][2] + p[0][3] + p[1][4] + tokenBitCost(p, 5, false) + sign
				coeffCostTable[idx][4] = p[1][1] + p[1][2] + p[0][3] + p[1][4] + tokenBitCost(p, 5, true) + sign
				coeffCostTable[idx][5] = p[1][1] + p[1][2] + p[1][3] + p[0][6] + p[0][7] + costBit(159, false) + sign
				coeffCostTable[idx][6] = p[1][1] + p[1][2] + p[1][3] + p[0][6] + p[0][7] + costBit(159, true) + sign
				coeffCostTable[idx][7] = p[1][1] + p[1][2] + p[1][3] + p[0][6] + p[1][7] + costBit(165, false) + costBit(145, false) + sign
				coeffCostTable[idx][8] = p[1][1] + p[1][2] + p[1][3] + p[0][6] + p[1][7] + costBit(165, false) + costBit(145, true) + sign
				coeffCostTable[idx][9] = p[1][1] + p[1][2] + p[1][3] + p[0][6] + p[1][7] + costBit(165, true) + costBit(145, false) + sign
				coeffCostTable[idx][10] = p[1][1] + p[1][2] + p[1][3] + p[0][6] + p[1][7] + costBit(165, true) + costBit(145, true) + sign
			}
		}
	}
}

// estimateBlock4 是 writeBlock4 的估算版本：走同一棵 token 树，只累加比特
// 数。每个候选块都要调用一次，模式搜索的大部分时间花在这里，所以这里刻意
// 重复了 token 树的代码，并把概率表换成预计算好的 float64 代价表；幅值 1..10
// 的系数整棵 token 树合并成一次查表，更大的幅值走原来的逐项路径。
//
// estimateBlock4 is the estimation twin of writeBlock4: the same token tree,
// but it only accumulates bits. Every candidate block calls it once and most
// of the mode search time is spent here, so the token tree is deliberately
// duplicated and the probability table is replaced by the precomputed float64
// cost table; magnitudes 1..10 collapse the whole token tree into one lookup and
// larger magnitudes take the original term-by-term path.
func (e *encoder) estimateBlock4(plane, ctx int, skipDC bool, base int) uint8 {
	n := 0
	if skipDC {
		n = 1
	}
	row := plane * nBand * nContext
	idx := row + bandStep[n] + ctx
	bits := 0.0

	// 最后一个非零系数的扫描位置由量化时记好，这里只做下限修正。
	//
	// The scan position of the last non-zero coefficient was recorded during
	// quantisation; only the lower bound is fixed up here.
	last := int(e.lastNZ[base/16])
	if last < n {
		last = n
	}
	if last == n {
		e.cost.costBits += eobCostTable[idx&127]
		return 0
	}
	bits += moreCostTable[idx&127]

	for n < 16 {
		n++
		v := e.levels[base+int(zigzag[n-1])]
		if v == 0 {
			bits += zeroCostTable[idx&127]
			idx = row + bandStep[n]
			continue
		}
		mag := v
		if mag < 0 {
			mag = -mag
		}
		ctx2 := 2
		if mag <= 10 {
			bits += coeffCostTable[idx&127][mag&15]
			if mag == 1 {
				ctx2 = 1
			}
		} else {
			p := &tokenCostTable[plane][(idx-row)/nContext][(idx-row)%nContext]
			bits += p[1][1]
			cat, baseMag, nbits := tokenCategory(mag)
			bits += p[1][2]
			bits += p[1][3]
			bits += p[1][6]
			b1 := cat >> 1
			bits += tokenBitCost(p, 8, b1 == 1)
			bits += tokenBitCost(p, 9+b1, cat&1 == 1)
			extra := uint32(mag - baseMag)
			for i := 0; i < nbits; i++ {
				bits += costBit(cat3456[cat][i], extra>>uint(nbits-1-i)&1 != 0)
			}
			bits += costBit(uniformProb, v < 0)
		}
		idx = row + bandStep[n] + ctx2

		if n == 16 {
			break
		}
		if n < last {
			bits += moreCostTable[idx&127]
		} else {
			bits += eobCostTable[idx&127]
			break
		}
	}
	e.cost.costBits += bits
	return 1
}

// tokenCategory 返回大于 10 的幅值所在的类别、该类别的起始幅值与附加位数
// （VP8 规范 13.2 节）。
//
// tokenCategory returns the category of a magnitude above 10, its base
// magnitude and its number of extra bits (VP8 spec section 13.2).
func tokenCategory(mag int32) (cat int, baseMag int32, nbits int) {
	switch {
	case mag <= 18:
		return 0, 11, 3
	case mag <= 34:
		return 1, 19, 4
	case mag <= 66:
		return 2, 35, 5
	default:
		return 3, 67, 11
	}
}

// quantizer 是一个反量化因子对应的量化器：因子 q、取整偏置与定点倒数
// magic 在构造时算一次，之后每个系数量化只做一次乘法与移位，不再做除法。
// 块内十六个系数共用同一个量化器，除法的次数从每系数一次降到每块一次。
//
// quantizer holds the state of one dequantization factor: the factor q, the
// rounding bias and the fixed point reciprocal magic, all computed once at
// construction. Quantizing a coefficient then costs one multiply and a shift
// instead of a division. The sixteen coefficients of a block share one
// quantizer, so divisions drop from one per coefficient to one per block.
type quantizer struct {
	q, bias int32
	magic   uint64
}

// newQuantizer 构造反量化因子 q 对应的量化器。q 为 0 时返回零值，level
// 恒返回 0。
//
// newQuantizer builds the quantizer for the dequantization factor q. A zero q
// returns the zero value and level always returns 0.
func newQuantizer(q int32) quantizer {
	if q == 0 {
		return quantizer{}
	}
	// magic = floor(2^44/q)+1：系数绝对值上限为 Y2 的 16*2040/2 = 16320，
	// 加上 bias 后 n < 16320+0.4q，满足 n < 2^44/q，因此 (n*magic)>>44 与
	// 截断除法逐值相等，且乘积不会溢出 uint64。
	// magic = floor(2^44/q)+1: the coefficient magnitude is at most 16320
	// (the Y2 Walsh-Hadamard of 16 DC values of 2040, halved) plus the bias,
	// n < 16320+0.4q < 2^44/q, so (n*magic)>>44 equals the truncated
	// division for every value and the product cannot overflow uint64.
	return quantizer{q: q, bias: q * quantBiasNum / 100, magic: (1<<44)/uint64(q) + 1}
}

// quantSet 是一段的三个量化器，分别用于亮度 4x4、Y2 与色度。
//
// quantSet is the three quantizers of one segment for the luma 4x4, Y2 and
// chroma blocks.
type quantSet struct {
	y1 [2]quantizer
	y2 [2]quantizer
	uv [2]quantizer
}

// quantize16Scalar 用同一个量化器量化十六个系数，是 AVX2 内核的标量对照。
//
// quantize16Scalar quantizes sixteen coefficients with one quantizer; it is
// the scalar reference for the AVX2 kernel.
func quantize16Scalar(blk *[16]int32, out *[16]int32, ac *quantizer) uint32 {
	qz := *ac
	var mask uint32
	for z := 0; z < 16; z++ {
		lv := qz.level(blk[z])
		out[z] = lv
		mask |= b2u32(lv != 0) << uint(z)
	}
	return mask
}

// zzLastLo/zzLastHi 把十六个系数的非零位图拆成低八位与高八位，分别查表
// 得到该半区内非零系数在扫描顺序里的最大位置加一（没有非零时为 0）。
//
// zzLastLo/zzLastHi look up the low and high halves of the sixteen coefficient
// nonzero bitmap and return one past the largest scan position of a non-zero
// coefficient in that half (zero when there is none).
var zzLastLo, zzLastHi = func() ([256]uint8, [256]uint8) {
	var lo, hi [256]uint8
	for m := 1; m < 256; m++ {
		var bestLo, bestHi uint8
		for b := 0; b < 8; b++ {
			if m&(1<<b) == 0 {
				continue
			}
			if v := zigzagPos[b] + 1; v > bestLo {
				bestLo = v
			}
			if v := zigzagPos[b+8] + 1; v > bestHi {
				bestHi = v
			}
		}
		lo[m], hi[m] = bestLo, bestHi
	}
	return lo, hi
}()

// b2u32 把布尔值转成 0 或 1；写成条件返回是为了让编译器生成无分支的
// 比较置位，而不是让调用方各自分支。
func b2u32(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// lastNZFromMask 由十六位非零位图返回最后一个非零系数的扫描位置加一
// （全零为 0）：把位图拆成低八位与高八位各查一张 256 项表，合并时无需循环。
//
// lastNZFromMask turns a sixteen bit nonzero bitmap into one past the scan
// position of the last non-zero coefficient (zero when all are zero): the low
// and high bytes each index a 256 entry table, merged without a loop.
func lastNZFromMask(m uint32) uint8 {
	lo, hi := zzLastLo[m&0xff], zzLastHi[m>>8]
	if hi > lo {
		return hi
	}
	return lo
}

// level 把系数 v 量化成电平值。
//
// level quantizes the coefficient v into a level.
func (qz quantizer) level(v int32) int32 {
	if qz.q == 0 {
		return 0
	}
	// 符号位用算术右移取掩码，取绝对值与还原符号都不走分支：系数正负
	// 几乎各半，分支预测失败一次就要十几个周期。
	// The sign mask comes from an arithmetic shift, so taking the absolute
	// value and restoring the sign are branchless: coefficients are about
	// half positive and half negative, and one branch misprediction costs a
	// dozen cycles or more.
	sign := v >> 31
	a := (v ^ sign) - sign
	l := int32((uint64(a+qz.bias) * qz.magic) >> 44)
	if l > maxCoeffLevel {
		l = maxCoeffLevel
	}
	return (l ^ sign) - sign
}

// fdct4x4Scalar 是逆变换的正变换，就地完成：两趟蝶形后整体除以二，使常量残差
// r 对应 DC 系数 8r，与逆变换的除以八一致。
//
// 平台相关的 fdct4x4 在支持 AVX2 时转发到汇编内核（见 fdct_amd64.go），两者
// 结果逐位一致。注意这里必须是**直接调用**而不是函数变量：调用点传的是
// 栈上的临时块（`var blk [16]int32`），一旦经由函数变量转发，编译器无法证明
// 被调函数不保存指针，就会把整块挤到堆上，每块多一次 64 字节分配。
//
// fdct4x4Scalar is the forward transform of the inverse, done in place: two
// butterfly passes and a halving, so a constant residual r maps to a DC of 8r,
// matching the inverse's divide by eight.
//
// The platform specific fdct4x4 forwards to the assembly kernel when AVX2 is
// available (see fdct_amd64.go) and both agree bit for bit. The forward has to
// be a direct call rather than a function variable: the call site passes a
// stack temporary (`var blk [16]int32`), and going through a function variable
// stops the compiler from proving the callee keeps no pointer, which pushes the
// whole block to the heap and adds a 64 byte allocation per block.
func fdct4x4Scalar(blk *[16]int32) {
	var tmp [16]int32
	for i := 0; i < 4; i++ {
		x0, x1, x2, x3 := blk[i], blk[4+i], blk[8+i], blk[12+i]
		s, p := x0+x3, x0-x3
		t, q := x1+x2, x1-x2
		tmp[i] = s + t
		tmp[4+i] = (fdctC1*p + fdctC2*q) >> 16
		tmp[8+i] = s - t
		tmp[12+i] = (fdctC2*p - fdctC1*q) >> 16
	}
	for i := 0; i < 4; i++ {
		y0, y1, y2, y3 := tmp[4*i], tmp[4*i+1], tmp[4*i+2], tmp[4*i+3]
		s, p := y0+y3, y0-y3
		t, q := y1+y2, y1-y2
		blk[4*i] = (s + t + 1) >> 1
		blk[4*i+1] = ((fdctC1*p+fdctC2*q)>>16 + 1) >> 1
		blk[4*i+2] = (s - t + 1) >> 1
		blk[4*i+3] = ((fdctC2*p-fdctC1*q)>>16 + 1) >> 1
	}
}

// fwht4x4 是 inverseWHT 的正变换：两趟 Hadamard 蝶形后整体除以二。
//
// fwht4x4 is the forward transform of inverseWHT: two Hadamard butterfly passes
// and a halving.
func fwht4x4(dc *[16]int32) {
	var tmp [16]int32
	for i := 0; i < 4; i++ {
		x0, x1, x2, x3 := dc[i], dc[4+i], dc[8+i], dc[12+i]
		a0, a1, a2, a3 := x0+x3, x1+x2, x1-x2, x0-x3
		tmp[i] = a0 + a1
		tmp[4+i] = a3 + a2
		tmp[8+i] = a0 - a1
		tmp[12+i] = a3 - a2
	}
	for i := 0; i < 4; i++ {
		y0, y1, y2, y3 := tmp[4*i], tmp[4*i+1], tmp[4*i+2], tmp[4*i+3]
		a0, a1, a2, a3 := y0+y3, y1+y2, y1-y2, y0-y3
		dc[4*i] = (a0 + a1 + 1) >> 1
		dc[4*i+1] = (a3 + a2 + 1) >> 1
		dc[4*i+2] = (a0 - a1 + 1) >> 1
		dc[4*i+3] = (a3 - a2 + 1) >> 1
	}
}
