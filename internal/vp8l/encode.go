package vp8l

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"runtime"
	"sort"
	"sync"
)

// Options 是 EncodeARGB 的压缩策略选项。
//
// Options carries the compression strategy of EncodeARGB.
type Options struct {
	// Method 以速度换压缩率。0 不施加变换、不用颜色缓存，但 LZ77 与熵编码
	// 照常执行（并非只存字面量）；1（默认）追加减绿变换、颜色索引、按估算
	// 挑选 cache_bits 的颜色缓存、二维邻域距离码、package-merge 限长
	// Huffman，并让预测器开/关两种写法各编码一次取较短者；2 再让颜色变换
	// 开/关参与赛跑、按比特成本挑选 LZ77 匹配，并尝试 meta 前缀码。
	// Method trades speed for size. 0 applies no transform and no colour
	// cache, but LZ77 and entropy coding still run (it is not literals only);
	// 1 (the default) adds subtract green, colour indexing, a colour cache
	// whose cache_bits is picked by estimate, the two dimensional
	// neighbourhood distance codes, package-merge length limited Huffman, and
	// encodes with and without the predictor keeping the shorter stream; 2
	// also races the colour transform, picks LZ77 matches by bit cost and
	// tries meta prefix codes.
	Method int
	// DisableColorCache 关闭颜色缓存。默认在 Method >= 1 时按估算的写出比特
	// 数在 cache_bits = 0/4/6/8/10/11 中挑选最优者，0 表示不启用。
	//
	// DisableColorCache turns the colour cache off. By default Method >= 1
	// picks the best cache_bits among 0/4/6/8/10/11 by the estimated stream
	// bits, 0 meaning the cache is not used.
	DisableColorCache bool
	// DisableMetaHuffman 关闭 meta 前缀码（按块切换 Huffman 码组）。默认在
	// Method >= 2 且未启用颜色缓存时尝试，两种写法取更短的一个。
	//
	// DisableMetaHuffman turns the meta prefix codes (per block Huffman groups)
	// off. By default Method >= 2 tries them when the colour cache is not in
	// use, and the shorter of the two streams wins.
	DisableMetaHuffman bool
}

// 编码器调参：单个后向引用与搜索窗口的像素上限、哈希表位数、哈希链探测
// 深度、最短匹配长度，以及预测块边长的对数（块边长为 2^predictorBits 像素）。
// Encoder tuning: the pixel caps for one backward reference and for the search
// window, the hash table bits, the hash chain probe depth, the minimum match
// length, and the log2 of the predictor block edge (2^predictorBits pixels).
const (
	encoderMaxMatch = 4096
	encoderHashBits = 22
	encoderMaxChain = 96
	encoderMinMatch = 3
	predictorBits   = 4
)

// maxDistanceCode 是无损码流允许的最大距离码：规范里距离码的前缀码 39 覆盖
// 786433..1048576（18 位附加位），这就是上限。
//
// maxDistanceCode is the largest distance code the lossless bitstream allows:
// prefix code 39 of the distance code space covers 786433..1048576 with 18
// extra bits, and that is the end of the space.
const maxDistanceCode = 1 << 20

// encoderWindow 是后向引用的最大像素距离。距离以「距离码 = 距离 + 120」写出
// （1..120 是二维邻域的距离码），而距离码的上限是 maxDistanceCode，所以窗口
// 必须留出这 120 的偏移；否则距离码会越过码字空间，既找不到对应的前缀码，
// 也会让距离频次数组越界。窗口与距离码空间的这个换算由
// TestDistanceCodeFitsTheCodeSpace 钉住。
//
// encoderWindow is the largest backward reference distance in pixels. The
// distance is written as "distance code = distance + 120" (codes 1..120 are
// the two dimensional neighbourhood) and the distance code space ends at
// maxDistanceCode, so the window has to leave room for that offset; otherwise
// the distance code runs past the end of the code space, where there is no
// prefix code for it and the distance frequency array does not reach. The
// conversion between the window and the code space is pinned by
// TestDistanceCodeFitsTheCodeSpace.
const encoderWindow = maxDistanceCode - 120

// errEmptyImage 报告宽高非正、或像素缓冲短于 width*height 的输入。
//
// errEmptyImage reports a non-positive dimension or a pixel buffer shorter
// than width*height.
var errEmptyImage = errors.New("vp8l: empty image")

// EncodeARGB 把 0xAARRGGBB 像素压缩为 VP8L 码流（含 5 字节流头）。宽高必须
// 为正且不超过 maxDimension，len(pix) 不得小于 width*height，否则返回
// errEmptyImage 或 ErrTooLarge；opt 为 nil 时使用默认策略（Method 1）。
// Method >= 1 会把候选写法（预测器开/关，Method 2 再加颜色变换开/关）放在
// 各自的 goroutine 里并行编码，并并行做预测器模式搜索与颜色缓存候选估算，
// 因此单次调用会用到多个核；pix 只读，可安全并发调用。
//
// EncodeARGB compresses 0xAARRGGBB pixels into a VP8L bitstream, the 5-byte
// stream header included. The dimensions must be positive and within
// maxDimension and len(pix) must be at least width*height; otherwise
// EncodeARGB returns errEmptyImage or ErrTooLarge. A nil opt selects the
// default strategy (Method 1). Method >= 1 encodes the candidate variants
// (predictor on/off, plus colour transform on/off for Method 2) in parallel
// goroutines and also parallelises the predictor mode search and the colour
// cache candidate estimates, so one call uses several cores; pix is read only
// and concurrent calls are safe.
func EncodeARGB(pix []uint32, width, height int, opt *Options) ([]byte, error) {
	if width <= 0 || height <= 0 || len(pix) < width*height {
		return nil, errEmptyImage
	}
	if width > maxDimension || height > maxDimension {
		return nil, ErrTooLarge
	}
	method := 1
	colorCache := true
	metaHuffman := true
	if opt != nil {
		method = opt.Method
		colorCache = !opt.DisableColorCache
		metaHuffman = !opt.DisableMetaHuffman
	}
	if method < 1 {
		return encodeStream(pix, width, height, method, colorCache, false, false, false)
	}
	// 候选写法：Method 1 是预测器开/关两种；Method 2 再加颜色变换开/关，
	// 共四种。它们互不依赖，各在一个 goroutine 里并行编码，取最短者；长度
	// 相同时按上面的顺序取先出现的，保证结果确定。
	// Candidates: Method 1 races the predictor on/off; Method 2 also races the
	// colour transform on/off, four in total. They are independent, so each is
	// encoded in its own goroutine and the shortest wins; ties keep the first
	// in the order above, which keeps the result deterministic.
	type variant struct{ colorTransform, predictor bool }
	variants := []variant{{false, false}, {false, true}}
	if method >= 2 {
		variants = append(variants, variant{true, false}, variant{true, true})
	}
	useMeta := metaHuffman && method >= 2
	results := make([][]byte, len(variants))
	errs := make([]error, len(variants))
	var wg sync.WaitGroup
	for i, v := range variants {
		wg.Add(1)
		go func(i int, v variant) {
			defer wg.Done()
			results[i], errs[i] = encodeStream(pix, width, height, method, colorCache, v.colorTransform, useMeta, v.predictor)
		}(i, v)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	best := results[0]
	for _, r := range results[1:] {
		if len(r) < len(best) {
			best = r
		}
	}
	return best, nil
}

// encodeStream 按给定策略编码一份完整码流（含 5 字节流头）。useColorTransform
// 为 true 时在减绿与预测器之前先施加颜色变换，usePredictor 为 true 时在减绿
// 之后加预测变换。
//
// encodeStream encodes one complete bitstream (the 5-byte header included) for
// the given strategy. With useColorTransform it applies the colour transform
// before subtract green and the predictor; with usePredictor it applies the
// predictor transform after subtract green.
func encodeStream(pix []uint32, width, height, method int, colorCache, useColorTransform, metaHuffman, usePredictor bool) ([]byte, error) {
	e := &encoder{}
	e.useColorCache = method >= 1 && colorCache
	e.useMetaHuffman = method >= 1 && metaHuffman
	e.useLZCosts = method >= 2
	e.w.writeBits(0x2f, 8)
	e.w.writeBits(uint32(width-1), 14)
	e.w.writeBits(uint32(height-1), 14)
	e.w.writeBits(alphaUsed(pix), 1)
	e.w.writeBits(0, 3) // 流头 version 字段固定为 0 / the stream header version field is always 0

	cur := pix
	curW, curH := width, height

	if method >= 1 {
		if palette, indices, packedW, ok := colorIndex(cur, curW, curH); ok {
			e.writeColorIndexing(palette, curW, curH)
			cur, curW = indices, packedW
		} else {
			if useColorTransform {
				residuals, coeffs := forwardColor(cur, curW, curH, colorTransformBits)
				e.writeColorTransform(coeffs, curW, curH, colorTransformBits)
				cur = residuals
			}
			e.w.writeBits(1, 1) // 变换标志：1 表示还有变换 / transform flag: 1 means a transform follows
			e.w.writeBits(transformSubtractGreen, 2)
			cur = subtractGreen(cur)
			if usePredictor {
				cur = e.writePredictor(cur, curW, curH)
			}
		}
	}
	e.w.writeBits(0, 1) // 变换列表结束：0 表示没有更多变换 / end of the transform list: 0 means no more transforms

	e.writeEntropyImage(cur, curW, curH, true)
	return e.w.finish(), nil
}

// alphaUsed 报告是否存在 alpha 不等于 0xff 的像素；结果写入流头的
// alpha_used 位。
//
// alphaUsed reports whether any pixel is not fully opaque (alpha != 0xff);
// the result fills the alpha_used bit of the stream header.
func alphaUsed(pix []uint32) uint32 {
	for _, p := range pix {
		if p>>24 != 0xff {
			return 1
		}
	}
	return 0
}

// colorTransformBits 是颜色变换的块边长指数：每块 16×16 像素。
//
// colorTransformBits is the block size exponent of the colour transform: 16 by
// 16 pixels per block.
const colorTransformBits = 4

// absInt8 返回 int8 的绝对值。
//
// absInt8 returns the absolute value of an int8.
func absInt8(v int8) int64 {
	if v < 0 {
		return int64(-int(v))
	}
	return int64(v)
}

// searchColorCoeff 由粗到细搜索一个颜色变换系数：先按步长 16 扫遍 [-128,127]，
// 再在最优值附近按步长 4 与步长 1 细化，取残差绝对值之和最小的那个。
//
// searchColorCoeff searches a colour transform coefficient coarse to fine: it
// scans [-128,127] in steps of 16, then refines around the best value in steps of
// 4 and 1, keeping the coefficient with the smallest residual magnitude.
func searchColorCoeff(cost func(t int8) int64) int8 {
	best, bestCost := int8(0), int64(1)<<62
	consider := func(t int) {
		if t < -128 || t > 127 {
			return
		}
		if c := cost(int8(t)); c < bestCost {
			bestCost, best = c, int8(t)
		}
	}
	for t := -128; t <= 127; t += 16 {
		consider(t)
	}
	center := int(best)
	for t := center - 15; t <= center+15; t += 4 {
		consider(t)
	}
	center = int(best)
	for t := center - 3; t <= center+3; t++ {
		consider(t)
	}
	return best
}

// colorSample 返回估算系数时的采样步长：每隔 4 个像素取一个，既省时间又足够
// 反映整幅图的相关性。
//
// colorSample is the stride used while estimating coefficients: every fourth
// pixel is sampled, which is cheap and still represents the image.
const colorSample = 4

// forwardColor 估计颜色变换系数并返回残差图。系数由绿色通道分别预测红、蓝，
// 再用修正后的红预测蓝；这些系数在整幅图上共用，按解码端的块布局重复写出。
// 打包方式为 0xAARRGGBB：R 存 red_to_blue、G 存 green_to_blue、B 存
// green_to_red。
//
// forwardColor estimates the colour transform coefficients and returns the
// residual image. Green predicts red and blue, and the corrected red predicts
// blue; one coefficient set is shared by the whole image and repeated over the
// block layout the decoder expects. The packing is 0xAARRGGBB with
// R = red_to_blue, G = green_to_blue and B = green_to_red.
func forwardColor(pix []uint32, width, height, bits int) ([]uint32, []uint32) {
	n := width * height
	greenToRed := searchColorCoeff(func(t int8) int64 {
		var cost int64
		for i := 0; i < n; i += colorSample {
			p := pix[i]
			g := int8(p >> 8)
			r := int8(p >> 16)
			cost += absInt8(r - int8(colorDelta(t, g)))
		}
		return cost
	})
	greenToBlue := searchColorCoeff(func(t int8) int64 {
		var cost int64
		for i := 0; i < n; i += colorSample {
			p := pix[i]
			g := int8(p >> 8)
			b := int8(p)
			cost += absInt8(b - int8(colorDelta(t, g)))
		}
		return cost
	})
	redToBlue := searchColorCoeff(func(t int8) int64 {
		var cost int64
		for i := 0; i < n; i += colorSample {
			p := pix[i]
			g := int8(p >> 8)
			// 解码端的红蓝预测用的是「重建后」的红，也就是原始红；残差红只在
			// 比特流内部使用。
			// The decoder predicts blue from the reconstructed red, which is the
			// original one; the red residual only exists inside the bitstream.
			r := int8(p >> 16)
			b := int8(uint8(int8(p) - int8(colorDelta(greenToBlue, g))))
			cost += absInt8(b - int8(colorDelta(t, r)))
		}
		return cost
	})

	blockWidth := divRoundUp(width, 1<<bits)
	if blockWidth <= 0 {
		blockWidth = 1
	}
	blockHeight := divRoundUp(height, 1<<bits)
	coeff := 0xff000000 | uint32(uint8(redToBlue))<<16 |
		uint32(uint8(greenToBlue))<<8 | uint32(uint8(greenToRed))
	coeffs := make([]uint32, blockWidth*blockHeight)
	for i := range coeffs {
		coeffs[i] = coeff
	}

	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		p := pix[i]
		green := int8(p >> 8)
		red := int32(p>>16) & 0xff
		blue := int32(p) & 0xff
		// 红先用绿做修正，蓝的 red_to_blue 项要用「重建后」的红（即原始红），
		// 与解码端的顺序完全一致。
		// Red is corrected with green first; the blue red_to_blue term uses the
		// reconstructed red (the original one), exactly like the decoder.
		redResidual := (red - int32(colorDelta(greenToRed, green))) & 0xff
		blue = (blue - int32(colorDelta(greenToBlue, green))) & 0xff
		blue = (blue - int32(colorDelta(redToBlue, int8(red)))) & 0xff
		out[i] = p&0xff00ff00 | uint32(redResidual)<<16 | uint32(blue)
	}
	return out, coeffs
}

// writeColorTransform 写出颜色变换：变换类型、块边长指数，再把每个块的系数
// 当作一张普通熵编码子图写出来。
//
// writeColorTransform writes the colour transform: the transform type, the block
// size exponent, and the per block coefficients as a plain entropy coded
// sub-image.
func (e *encoder) writeColorTransform(coeffs []uint32, width, height, bits int) {
	e.w.writeBits(1, 1) // 变换标志：1 表示还有变换 / transform flag: 1 means a transform follows
	e.w.writeBits(transformColor, 2)
	e.w.writeBits(uint32(bits-2), 3)
	e.writeEntropyImage(coeffs, divRoundUp(width, 1<<bits), divRoundUp(height, 1<<bits), false)
}

// subtractGreen 返回减绿变换后的像素：R、B 两通道各自减去 G（模 256），
// A 与 G 保持不变。这一无损预处理缩小了残差的数值范围，便于后续熵编码。
//
// subtractGreen applies the subtract green transform: channels R and B each
// have G subtracted (mod 256) while A and G stay unchanged. The lossless
// pre-pass narrows the residual range seen by the entropy coder.
func subtractGreen(pix []uint32) []uint32 {
	out := make([]uint32, len(pix))
	for i, p := range pix {
		g := p >> 8 & 0xff
		r := (p>>16&0xff - g) & 0xff
		b := (p&0xff - g) & 0xff
		out[i] = p&0xff00ff00 | r<<16 | b
	}
	return out
}

// subPixels 把两个 ARGB 像素逐通道按模 256 相减。四个通道必须一个一个
// 处理：若把两个通道打包进一次减法，借位会从蓝色通道泄漏进红色通道。
//
// subPixels subtracts two ARGB pixels channel by channel, modulo 256. The
// channels are handled one by one: packing two of them into one subtraction
// would let a borrow leak from blue into red.
func subPixels(a, b uint32) uint32 {
	var out uint32
	for shift := uint(0); shift < 32; shift += 8 {
		v := (a>>shift&0xff - b>>shift&0xff) & 0xff
		out |= v << shift
	}
	return out
}

// colorIndex 构造至多 256 色的调色板与打包后的索引图。像素总数不足 32、
// 或颜色种类超过 256 时放弃索引并返回 ok=false，由调用方回退到其他变换。
// 成功时索引按 bitsPerPixel（1/2/4/8）打包进绿色通道，packedW 为打包后的行宽。
//
// colorIndex builds a palette of at most 256 colours and the packed indices.
// It gives up and returns ok=false when the image has fewer than 32 pixels or
// more than 256 distinct colours, so the caller can fall back to the other
// transforms. On success the indices are packed into the green channel at
// bitsPerPixel (1/2/4/8) and packedW is the packed row width.
func colorIndex(pix []uint32, width, height int) (palette []uint32, indices []uint32, packedW int, ok bool) {
	if width*height < 32 {
		return nil, nil, 0, false
	}
	seen := make(map[uint32]int, 256)
	palette = make([]uint32, 0, 256)
	idx := make([]uint32, len(pix))
	for i, p := range pix {
		k, found := seen[p]
		if !found {
			if len(palette) >= 256 {
				return nil, nil, 0, false
			}
			k = len(palette)
			seen[p] = k
			palette = append(palette, p)
		}
		idx[i] = uint32(k)
	}
	bitsPerPixel := 8
	switch {
	case len(palette) <= 2:
		bitsPerPixel = 1
	case len(palette) <= 4:
		bitsPerPixel = 2
	case len(palette) <= 16:
		bitsPerPixel = 4
	}
	pixelsPerByte := 8 / bitsPerPixel
	packedW = divRoundUp(width, pixelsPerByte)
	out := make([]uint32, packedW*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			shift := uint(x&(pixelsPerByte-1)) * uint(bitsPerPixel)
			packed := out[y*packedW+x/pixelsPerByte]
			packed |= idx[y*width+x] << shift
			out[y*packedW+x/pixelsPerByte] = packed
		}
	}
	// 打包后的索引字节放进绿色通道；规范要求索引图的 alpha 为 255，解码端
	// 虽会用调色板整像素替换而忽略它，写出来仍要与 libwebp 一致。
	// The packed bytes ride in the green channel. The spec requires the index
	// image's alpha to be 255; the decoder replaces the whole pixel from the
	// palette, but conformant streams still carry 0xff in the alpha channel.
	for i := range out {
		out[i] = out[i]<<8 | 0xff000000
	}
	return palette, out, packedW, true
}

// writeColorIndexing 写出颜色索引变换：先写变换类型与调色板大小减一，
// 再把经差分编码的调色板作为一张单行熵编码图像写出。
//
// writeColorIndexing writes the colour indexing transform and its palette:
// the transform type and the palette size minus one come first, then the
// delta-coded palette is written as a one-row entropy coded image.
func (e *encoder) writeColorIndexing(palette []uint32, width, height int) {
	e.w.writeBits(1, 1)
	e.w.writeBits(transformColorIndexing, 2)
	e.w.writeBits(uint32(len(palette)-1), 8)

	// 调色板逐项差分编码，通道从 alpha 起算 / the palette is delta coded, alpha first
	delta := make([]uint32, len(palette))
	var prev uint32
	for i, c := range palette {
		delta[i] = subPixels(c, prev)
		prev = c
	}
	e.writeEntropyImage(delta, len(palette), 1, false)
}

// writePredictor 写出预测变换并返回残差图。图像划分为 2^predictorBits
// 见方的块，每块从固定候选模式中按残差绝对值之和选最优预测模式；模式图本身
// 作为一张熵编码图像写出，逐像素的预测残差则交给调用方继续熵编码。
//
// writePredictor writes the predictor transform and returns the residuals.
// The image is split into 2^predictorBits-square blocks; each block picks its
// predictor mode from a fixed candidate set by the summed absolute residual.
// The mode image is written as its own entropy coded image, and the per-pixel
// prediction residuals are returned to the caller for entropy coding.
// residualCost 返回两个像素逐通道模 256 相减后四个字节之和，等价于
// byteSum(subPixels(a, b))，但省掉先打包再拆字节。
//
// residualCost returns the sum of the four bytes of the per channel modulo 256
// difference of two pixels; it equals byteSum(subPixels(a, b)) without packing
// the residual first.
func residualCost(a, b uint32) int {
	return int((a&0xff)-(b&0xff))&0xff +
		int((a>>8&0xff)-(b>>8&0xff))&0xff +
		int((a>>16&0xff)-(b>>16&0xff))&0xff +
		int((a>>24&0xff)-(b>>24&0xff))&0xff
}

// predictorCostsInterior 在一次遍历里算出内部块七个候选模式
// {0,1,2,7,11,12,13} 的代价，顺序与数值都与逐模式调用 predict + subPixels
// 完全一致。模式 0 与 1 先算；任一为零时立刻返回，因为不可能有更小的代价，
// 这与逐模式循环在 cost==0 时提前结束的平局规则一致。
//
// predictorCostsInterior computes the cost of the seven candidate modes
// {0,1,2,7,11,12,13} of an interior block in one pass, in the same order and
// with the same values as calling predict + subPixels mode by mode. Modes 0
// and 1 come first; if either costs zero the function returns early since no
// later mode can be smaller, matching the early exit of the per mode loop.
func predictorCostsInterior(pix []uint32, width, x0, x1, y0, y1 int) (c0, c1, c2, c7, c11, c12, c13 int) {
	if a0, a1, a2, a7, a11, a12, a13, ok := predictorBlockFast(pix, width, x0, x1, y0, y1); ok {
		return a0, a1, a2, a7, a11, a12, a13
	}
	for y := y0; y < y1; y++ {
		idx := y*width + x0
		for x := x0; x < x1; x++ {
			cur := pix[idx]
			c0 += residualCost(cur, 0xff000000)
			c1 += residualCost(cur, pix[idx-1])
			idx++
		}
	}
	if c0 == 0 || c1 == 0 {
		return c0, c1, 0, 0, 0, 0, 0
	}
	for y := y0; y < y1; y++ {
		idx := y*width + x0
		for x := x0; x < x1; x++ {
			cur := pix[idx]
			left := pix[idx-1]
			top := pix[idx-width]
			tl := pix[idx-width-1]
			avg := average2(left, top)
			c2 += residualCost(cur, top)
			c7 += residualCost(cur, avg)
			c11 += residualCost(cur, selectPixel(left, top, tl))
			c12 += residualCost(cur, clampAddSubtractFull(left, top, tl))
			c13 += residualCost(cur, clampAddSubtractHalf(avg, tl))
			idx++
		}
	}
	return
}

func (e *encoder) writePredictor(pix []uint32, width, height int) []uint32 {
	blockW := divRoundUp(width, 1<<predictorBits)
	blockH := divRoundUp(height, 1<<predictorBits)
	modes := make([]uint32, blockW*blockH)
	residual := make([]uint32, len(pix))

	// 模式搜索与残差填充都是逐行独立的，大图按行切成几段并行处理；小块
	// 图像保持串行，避免为很小的块支付 goroutine 的开销。
	// Mode search and residual fill are independent per row, so large images
	// are split into row chunks and processed in parallel; small block counts
	// stay serial to avoid goroutine overhead.
	workers := 1
	if blockW*blockH >= 4096 {
		workers = runtime.GOMAXPROCS(0)
		if workers > 8 {
			workers = 8
		}
	}
	runRows := func(rows int, fn func(a, b int)) {
		if workers <= 1 || rows < workers {
			fn(0, rows)
			return
		}
		var wg sync.WaitGroup
		chunk := (rows + workers - 1) / workers
		for start := 0; start < rows; start += chunk {
			end := start + chunk
			if end > rows {
				end = rows
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				fn(a, b)
			}(start, end)
		}
		wg.Wait()
	}

	runRows(blockH, func(by0, by1 int) {
		for by := by0; by < by1; by++ {
			y0 := by << predictorBits
			y1 := y0 + 1<<predictorBits
			if y1 > height {
				y1 = height
			}
			for bx := 0; bx < blockW; bx++ {
				x0 := bx << predictorBits
				x1 := x0 + 1<<predictorBits
				if x1 > width {
					x1 = width
				}
				// 内部块没有首行、首列与最右列的特例，可以直接读四个邻居，
				// 省掉 predictorAt 每像素的边界分支；七个候选模式的代价在
				// 一次遍历里一起算，邻居像素只读一次，结果与逐模式遍历完全
				// 相同。
				// Interior blocks have no first row, first column or rightmost
				// column special cases, so the four neighbours can be read
				// directly and the per pixel branches of predictorAt disappear.
				// The seven candidate costs are computed in one pass that reads
				// the neighbours once, producing exactly the same costs as the
				// per mode loop.
				if x0 > 0 && y0 > 0 && x1 < width {
					c0, c1, c2, c7, c11, c12, c13 := predictorCostsInterior(pix, width, x0, x1, y0, y1)
					bestMode, bestCost := 0, c0
					if c1 < bestCost {
						bestMode, bestCost = 1, c1
					}
					if c2 < bestCost {
						bestMode, bestCost = 2, c2
					}
					if c7 < bestCost {
						bestMode, bestCost = 7, c7
					}
					if c11 < bestCost {
						bestMode, bestCost = 11, c11
					}
					if c12 < bestCost {
						bestMode, bestCost = 12, c12
					}
					if c13 < bestCost {
						bestMode, bestCost = 13, c13
					}
					modes[by*blockW+bx] = uint32(bestMode)
					continue
				}
				bestMode, bestCost := 1, -1
				for _, mode := range [...]int{0, 1, 2, 7, 11, 12, 13} {
					cost := 0
					for y := y0; y < y1; y++ {
						for x := x0; x < x1; x++ {
							r := subPixels(pix[y*width+x], predictorAt(pix, width, height, x, y, mode))
							cost += int(r>>24&0xff) + int(r>>16&0xff) + int(r>>8&0xff) + int(r&0xff)
						}
					}
					if bestCost < 0 || cost < bestCost {
						bestCost, bestMode = cost, mode
					}
					if cost == 0 {
						// 残差全为零，后面的模式不可能更小；保留先到的模式，与
						// 原来的平局规则一致。
						// Zero residual: no later mode can be smaller; the first
						// zero cost mode wins, matching the original tie rule.
						break
					}
				}
				modes[by*blockW+bx] = uint32(bestMode)
			}
		}
	})

	// 模式图把模式号放进绿色通道 / the predictor image stores the mode in the green channel
	predImage := make([]uint32, len(modes))
	for i, m := range modes {
		predImage[i] = 0xff000000 | m<<8
	}

	e.w.writeBits(1, 1)
	e.w.writeBits(transformPredictor, 2)
	e.w.writeBits(predictorBits-2, 3)
	e.writeEntropyImage(predImage, blockW, blockH, false)

	// 残差填充按块处理：内部块（不在首行、首列与最右列）整块交给 AVX2
	// 内核一次写完，边缘块走标量逐像素路径。
	// The residual fill works block by block: an interior block (not on the
	// first row, first column or rightmost column) is written in one call to
	// the AVX2 kernel, edge blocks use the scalar per pixel path.
	runRows(blockH, func(by0, by1 int) {
		for by := by0; by < by1; by++ {
			y0 := by << predictorBits
			y1 := y0 + 1<<predictorBits
			if y1 > height {
				y1 = height
			}
			for bx := 0; bx < blockW; bx++ {
				x0 := bx << predictorBits
				x1 := x0 + 1<<predictorBits
				if x1 > width {
					x1 = width
				}
				mode := int(modes[by*blockW+bx])
				if x0 > 0 && y0 > 0 && x1 < width &&
					predictorResidualFast(mode, &residual[y0*width+x0], &pix[y0*width+x0], width*4, y1-y0) {
					continue
				}
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						var pred uint32
						if x > 0 && y > 0 && x < width-1 {
							idx := y*width + x
							pred = predict(mode, pix[idx-1], pix[idx-width], pix[idx-width-1], pix[idx-width+1])
						} else {
							pred = predictorAt(pix, width, height, x, y, mode)
						}
						residual[y*width+x] = subPixels(pix[y*width+x], pred)
					}
				}
			}
		}
	})
	return residual
}

// predictorAt 按解码器相同的规则计算单个像素的预测值：原点取不透明黑，
// 首行、首列分别退化为左邻、上邻；最右列的 topRight 取本行首像素
// （VP8L 规范的回绕规则）。
//
// predictorAt computes the predicted value of one pixel with the same rules
// the decoder uses: the origin is opaque black, the first row and the first
// column degrade to the left and top neighbours, and on the rightmost column
// topRight wraps to the first pixel of the same row (the VP8L wrap-around rule).
func predictorAt(pix []uint32, width, height, x, y, mode int) uint32 {
	if x == 0 && y == 0 {
		return 0xff000000
	}
	if y == 0 {
		return pix[y*width+x-1]
	}
	if x == 0 {
		return pix[(y-1)*width]
	}
	left := pix[y*width+x-1]
	top := pix[(y-1)*width+x]
	topLeft := pix[(y-1)*width+x-1]
	topRight := pix[(y-1)*width+x+1]
	if x == width-1 {
		topRight = pix[y*width]
	}
	return predict(mode, left, top, topLeft, topRight)
}

// vp8lEvent 是熵编码像素流中的一步：字面量、颜色缓存引用或后向引用。
//
// vp8lEvent is one step of the entropy coded pixel stream: a literal, a colour
// cache reference or a backward reference.
type vp8lEvent struct {
	kind   int
	pixel  uint32
	index  int
	length int
	dist   int
}

// 事件类型 / event kinds.
const (
	evLiteral = iota
	evCacheRef
	evCopy
)

// cacheBitsChoices 是尝试的颜色缓存位数：0 表示不用缓存。顺序上让 8 先于
// 其他非零值，代价相同时沿用历史上最常用的 8 bit。
//
// cacheBitsChoices are the colour cache sizes that are tried: 0 means no cache.
// 8 comes before the other non-zero values so ties keep the historically
// preferred 8 bit cache.
var cacheBitsChoices = [...]int{0, 8, 6, 10, 11}

// sectionEstimate 是一段熵编码图像的代价估算：写出的比特数（含缓存标志与
// 位数）、五棵前缀码树，以及字面量与颜色缓存引用的总代价和个数。
//
// sectionEstimate is the cost estimate of one entropy coded image: the bits it
// writes (cache flag and size included), the five prefix code trees, and the
// total cost and count of literals and colour cache references.
type sectionEstimate struct {
	bits     int
	trees    [5]huffmanCode
	litBits  int
	litCount int
}

// lzCosts 由估算结果生成第二遍 LZ77 的成本模型，width 是当前图像的宽度。
//
// lzCosts turns the estimate into the cost model of the second LZ77 pass;
// width is the width of the image being coded.
func (s sectionEstimate) lzCosts(width int) *lzCosts {
	litCost := 1
	if s.litCount > 0 {
		litCost = (s.litBits + s.litCount - 1) / s.litCount
		if litCost < 1 {
			litCost = 1
		}
	}
	return &lzCosts{width: width, litCost: litCost, green: s.trees[0].lengths, dist: s.trees[4].lengths}
}

// estimateSection 估算 token 序列在指定 cacheBits 下写成一段熵编码图像的
// 比特数。统计规则与 buildEvents / writeEntropySection 完全一致，但不分配
// 事件切片：边模拟颜色缓存边累计五组符号频次与附加位数，再按建出的前缀码
// 累加码长。单符号码表不消耗比特，与 writeSymbol 的行为一致。
//
// estimateSection estimates the bits of the token sequence as one entropy coded
// image under the given cacheBits. It follows the same rules as buildEvents and
// writeEntropySection without allocating the event slice: it simulates the
// colour cache while counting the five symbol tables and the extra bits, then
// sums the code lengths of the trees it built. A single symbol code spends no
// bits, matching writeSymbol.
func estimateSection(pix []uint32, tokens []token, width, cacheBits int) (sectionEstimate, bool) {
	greenAlphabet := greenAlphabetBase
	if cacheBits > 0 {
		greenAlphabet += 1 << cacheBits
	}
	var freq [5][]uint32
	freq[0] = make([]uint32, greenAlphabet)
	freq[1] = make([]uint32, 256)
	freq[2] = make([]uint32, 256)
	freq[3] = make([]uint32, 256)
	freq[4] = make([]uint32, 40)

	var cache []uint32
	var shift uint
	if cacheBits > 0 {
		cache = make([]uint32, 1<<cacheBits)
		shift = uint(32 - cacheBits)
	}
	extra := 0
	litCount := 0
	pos := 0
	for _, t := range tokens {
		if t.length() == 0 {
			litCount++
			p := t.literal()
			if cache != nil {
				h := (pixelHashMul * p) >> shift
				if cache[h] == p {
					freq[0][greenAlphabetBase+int(h)]++
					pos++
					continue
				}
				cache[h] = p
			}
			freq[0][p>>8&0xff]++
			freq[1][p>>16&0xff]++
			freq[2][p&0xff]++
			freq[3][p>>24&0xff]++
			pos++
			continue
		}
		if pos+t.length() > len(pix) {
			return sectionEstimate{}, false
		}
		prefix, _, n := encodePrefix(t.length())
		freq[0][256+prefix]++
		dprefix, _, dn := encodePrefix(distanceCodeForWidth(width, t.dist()))
		freq[4][dprefix]++
		extra += int(n) + int(dn)
		if cache != nil {
			for i := 0; i < t.length(); i++ {
				q := pix[pos+i]
				cache[(pixelHashMul*q)>>shift] = q
			}
		}
		pos += t.length()
	}
	if pos != len(pix) {
		return sectionEstimate{}, false
	}
	return finishEstimate(&freq, cacheBits, extra, litCount), true
}

// finishEstimate 由五组频次、附加位数与字面量个数算出估算结果：建五棵
// 前缀码树并累加码长，单符号码表不消耗比特。它是 estimateSection 与
// chooseCacheBits 共用的收尾步骤。
//
// finishEstimate turns the five frequency tables, the extra bit count and the
// literal count into a sectionEstimate: it builds the five prefix code trees
// and sums their code lengths, a single symbol code spending no bits. It is the
// shared tail of estimateSection and chooseCacheBits.
func finishEstimate(freq *[5][]uint32, cacheBits, extra, litCount int) sectionEstimate {
	var est sectionEstimate
	est.litCount = litCount
	for i := range freq {
		est.trees[i] = newHuffmanCode(freq[i], 15)
	}
	// 缓存标志 1 位（不用缓存）或 1+4 位（用缓存）。
	// The cache header is one bit without a cache, five bits with one.
	est.bits = extra + 1
	if cacheBits > 0 {
		est.bits += 4
	}
	for i := range freq {
		if est.trees[i].single {
			continue
		}
		lengths := est.trees[i].lengths
		for sym, f := range freq[i] {
			if f == 0 {
				continue
			}
			cost := int(f) * int(lengths[sym])
			est.bits += cost
			switch {
			case i == 0 && sym < 256:
				est.litBits += cost
			case i == 0 && sym >= greenAlphabetBase:
				est.litBits += cost
			case i != 0 && i != 4:
				est.litBits += cost
			}
		}
	}
	return est
}

// chooseCacheBits 用估算的写出比特数在候选 cache_bits 里挑最小者，0 表示
// 不用颜色缓存，同时把选中者的估算结果一并返回给写出阶段复用。估算覆盖
// 缓存头与缓存符号带来的绿色字母表变长，所以不再需要命中率阈值：只有真的
// 更小才会启用缓存。
//
// 所有候选在同一次 token 遍历里一起模拟：token 只读一遍，拷贝覆盖的每个
// 像素只算一次哈希再写入各候选的缓存，因此比逐个候选各跑一遍
// estimateSection 省掉五遍 token 读取与哈希计算，估算结果与逐候选完全一致。
//
// chooseCacheBits picks the cache_bits with the smallest estimated stream among
// the candidates, 0 meaning no colour cache, and returns the winning estimate so
// the writer can reuse its trees. The estimate covers the cache header and the
// wider green alphabet the cache symbols need, so no hit rate threshold is
// needed: the cache is only switched on when it really shrinks the stream.
//
// All candidates are simulated in one pass over the tokens: the tokens are read
// once and every pixel covered by a copy is hashed once before being written
// into every candidate cache, saving five token reads and hash computations
// compared with running estimateSection per candidate, with identical results.
func chooseCacheBits(pix []uint32, tokens []token, width int) (int, sectionEstimate, bool) {
	if len(pix) < 512 {
		return 0, sectionEstimate{}, false
	}
	// 各候选的频次共用一份底账：拷贝 token 对每个候选的贡献都相同，字面
	// 量只在命中缓存时把它四个通道的计数换成一个缓存符号。模拟循环因此
	// 只在 miss 时写缓存、命中时记命中计数，收尾再用「底账 − 命中 + 缓存
	// 符号」得到各候选的频次，与逐候选调用 estimateSection 的结果一致。
	// 四个候选展开写：没有内层循环，移位量是常量，缓存切片头与命中表
	// 都在局部变量里。
	//
	// The candidates share one frequency ledger: a copy token contributes the
	// same to every candidate and a literal replaces its four channel counts
	// with a cache symbol only on a hit. The simulation loop therefore writes
	// the cache on a miss and records hit counters on a hit; the tables are
	// derived afterwards as ledger minus hits plus cache symbols, matching
	// per-candidate estimation. The four candidates are unrolled: no inner
	// loop, constant shift amounts, and the cache headers and hit tables stay
	// in locals.
	c8 := make([]uint32, 1<<8)
	c6 := make([]uint32, 1<<6)
	c10 := make([]uint32, 1<<10)
	c11 := make([]uint32, 1<<11)
	g8, r8, b8, a8, s8 := make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 1<<8)
	g6, r6, b6, a6, s6 := make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 1<<6)
	g10, r10, b10, a10, s10 := make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 1<<10)
	g11, r11, b11, a11, s11 := make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 256), make([]uint32, 1<<11)
	baseG := make([]uint32, greenAlphabetBase+1<<11)
	baseR := make([]uint32, 256)
	baseB := make([]uint32, 256)
	baseA := make([]uint32, 256)
	baseD := make([]uint32, 40)
	litCount := 0
	extra := 0
	pos := 0
	for _, t := range tokens {
		if t.length() == 0 {
			litCount++
			p := t.literal()
			pg, pr, pb, pa := p>>8&0xff, p>>16&0xff, p&0xff, p>>24&0xff
			baseG[pg]++
			baseR[pr]++
			baseB[pb]++
			baseA[pa]++
			hash := pixelHashMul * p
			if h := hash >> 24; c8[h] == p {
				s8[h]++
				g8[pg]++
				r8[pr]++
				b8[pb]++
				a8[pa]++
			} else {
				c8[h] = p
			}
			if h := hash >> 26; c6[h] == p {
				s6[h]++
				g6[pg]++
				r6[pr]++
				b6[pb]++
				a6[pa]++
			} else {
				c6[h] = p
			}
			if h := hash >> 22; c10[h] == p {
				s10[h]++
				g10[pg]++
				r10[pr]++
				b10[pb]++
				a10[pa]++
			} else {
				c10[h] = p
			}
			if h := hash >> 21; c11[h] == p {
				s11[h]++
				g11[pg]++
				r11[pr]++
				b11[pb]++
				a11[pa]++
			} else {
				c11[h] = p
			}
			pos++
			continue
		}
		if pos+t.length() > len(pix) {
			return 0, sectionEstimate{}, false
		}
		prefix, _, nb := encodePrefix(t.length())
		dprefix, _, dn := encodePrefix(distanceCodeForWidth(width, t.dist()))
		baseG[256+prefix]++
		baseD[dprefix]++
		extra += int(nb) + int(dn)
		for k := 0; k < t.length(); k++ {
			q := pix[pos+k]
			hash := pixelHashMul * q
			c8[hash>>24] = q
			c6[hash>>26] = q
			c10[hash>>22] = q
			c11[hash>>21] = q
		}
		pos += t.length()
	}
	if pos != len(pix) {
		return 0, sectionEstimate{}, false
	}
	bestBits, bestCost := 0, -1
	var best sectionEstimate
	have := false
	// 按 cacheBitsChoices 的顺序评估，平局取先出现的候选。
	// 绿色字母表按候选裁剪：码长表尾部的零码长会被游程编码，字母表长度本身
	// 也是码流成本的一部分。
	noCache := [5][]uint32{baseG[:greenAlphabetBase], baseR, baseB, baseA, baseD}
	est0 := finishEstimate(&noCache, 0, extra, litCount)
	bestCost, bestBits, best, have = est0.bits, 0, est0, true
	evalSim := func(bits int, hg, hr, hb, ha, hsym []uint32) {
		g := make([]uint32, greenAlphabetBase+len(hsym))
		copy(g, baseG[:len(g)])
		for sym := 0; sym < 256; sym++ {
			g[sym] -= hg[sym]
		}
		for h, n := range hsym {
			g[greenAlphabetBase+h] += n
		}
		r := make([]uint32, 256)
		bl := make([]uint32, 256)
		al := make([]uint32, 256)
		for sym := 0; sym < 256; sym++ {
			r[sym] = baseR[sym] - hr[sym]
			bl[sym] = baseB[sym] - hb[sym]
			al[sym] = baseA[sym] - ha[sym]
		}
		freq := [5][]uint32{g, r, bl, al, baseD}
		est := finishEstimate(&freq, bits, extra, litCount)
		if est.bits < bestCost {
			bestCost, bestBits, best = est.bits, bits, est
		}
	}
	evalSim(8, g8, r8, b8, a8, s8)
	evalSim(6, g6, r6, b6, a6, s6)
	evalSim(10, g10, r10, b10, a10, s10)
	evalSim(11, g11, r11, b11, a11, s11)
	return bestBits, best, have
}

// buildEvents 把 LZ77 的 token 序列翻译成写比特时的事件序列，并在过程中维护
// 与解码端完全一致的颜色缓存：字面量与后向引用覆盖的像素都入缓存，缓存引用
// 本身不再入缓存。
//
// buildEvents turns the LZ77 token sequence into the event sequence written to
// the bitstream and maintains the colour cache exactly like the decoder: literal
// pixels and every pixel covered by a backward reference are inserted, while a
// cache reference inserts nothing.
func buildEvents(pix []uint32, tokens []token, cacheBits int) []vp8lEvent {
	events := make([]vp8lEvent, 0, len(tokens))
	var cache []uint32
	var shift uint
	if cacheBits > 0 {
		cache = make([]uint32, 1<<cacheBits)
		shift = uint(32 - cacheBits)
	}
	pos := 0
	for _, t := range tokens {
		if t.length() == 0 {
			p := t.literal()
			if cache != nil {
				h := (pixelHashMul * p) >> shift
				if cache[h] == p {
					events = append(events, vp8lEvent{kind: evCacheRef, index: int(h)})
					pos++
					continue
				}
				cache[h] = p
			}
			events = append(events, vp8lEvent{kind: evLiteral, pixel: p})
			pos++
			continue
		}
		events = append(events, vp8lEvent{kind: evCopy, length: t.length(), dist: t.dist()})
		if cache != nil {
			for i := 0; i < t.length(); i++ {
				p := pix[pos+i]
				cache[(pixelHashMul*p)>>shift] = p
			}
		}
		pos += t.length()
	}
	return events
}

// eventFreq 统计一段事件流的五组符号频次（绿、红、蓝、alpha、距离），
// cacheBits 决定绿色字母表是否包含颜色缓存符号。
//
// eventFreq counts the five symbol frequency tables of an event stream (green,
// red, blue, alpha and distance); cacheBits decides whether the green alphabet
// includes the colour cache symbols.
func eventFreq(events []vp8lEvent, cacheBits, width int) [5][]uint32 {
	greenAlphabet := greenAlphabetBase
	if cacheBits > 0 {
		greenAlphabet += 1 << cacheBits
	}
	var freq [5][]uint32
	freq[0] = make([]uint32, greenAlphabet)
	freq[1] = make([]uint32, 256)
	freq[2] = make([]uint32, 256)
	freq[3] = make([]uint32, 256)
	freq[4] = make([]uint32, 40)
	for _, ev := range events {
		switch ev.kind {
		case evLiteral:
			freq[0][ev.pixel>>8&0xff]++
			freq[1][ev.pixel>>16&0xff]++
			freq[2][ev.pixel&0xff]++
			freq[3][ev.pixel>>24&0xff]++
		case evCacheRef:
			freq[0][greenAlphabetBase+ev.index]++
		case evCopy:
			prefix, _, _ := encodePrefix(ev.length)
			freq[0][256+prefix]++
			dprefix, _, _ := encodePrefix(distanceCodeForWidth(width, ev.dist))
			freq[4][dprefix]++
		}
	}
	return freq
}

// writeEntropyImage 写出一张熵编码图像：颜色缓存标志、五组前缀码（绿、红、
// 蓝、码长、距离）以及 LZ77 切分后的像素流。level0 为真时（流的最外层图像）
// 再写一位，声明不使用元前缀图像；颜色缓存只在外层图像上启用。
//
// writeEntropyImage writes one entropy coded image: the colour cache flags, the
// five prefix codes (green, red, blue, code length and distance) and the LZ77
// coded pixels. When level0 is true (the outermost image of the stream) it also
// writes the bit that disables the meta prefix image; the colour cache is used
// on the outermost image only.
func (e *encoder) writeEntropyImage(pix []uint32, width, height int, level0 bool) {
	tokens := lz77(pix)
	cacheBits := 0
	var est sectionEstimate
	haveEst := false
	if level0 && e.useColorCache {
		cacheBits, est, haveEst = chooseCacheBits(pix, tokens, width)
	}
	if e.useLZCosts {
		// 第一遍的估算给出各符号的码长，第二遍按这些比特成本重选匹配。
		// The first pass estimate yields the code length of every symbol; the
		// second pass re-picks the matches with those bit costs.
		if !haveEst {
			est, haveEst = estimateSection(pix, tokens, width, cacheBits)
		}
		if haveEst {
			tokens = lz77WithCosts(pix, est.lzCosts(width))
			if level0 && e.useColorCache {
				cacheBits, est, haveEst = chooseCacheBits(pix, tokens, width)
			} else {
				est, haveEst = estimateSection(pix, tokens, width, cacheBits)
			}
		}
	}
	if level0 && e.useMetaHuffman && cacheBits == 0 {
		if e.writeBestMeta(pix, tokens, width, height) {
			return
		}
	}
	// chooseCacheBits 已经按估算的写出比特数选出了最优的 cache_bits（0 表示
	// 不用缓存），直接写这一段即可；估算结果里的树直接复用。
	// chooseCacheBits already picked the cache_bits with the smallest estimated
	// stream (0 meaning no cache), so the section can be written as is and the
	// trees of the winning estimate are reused.
	if haveEst {
		e.writeEntropySection(pix, tokens, width, cacheBits, level0, &est)
	} else {
		e.writeEntropySection(pix, tokens, width, cacheBits, level0, nil)
	}
}

// writeEntropySection 写出一段熵编码图像：颜色缓存标志、五组前缀码与事件流。
// width 用于把距离写成邻域码或线性码；est 非空时直接复用其中的前缀码树，
// 为空时现算一份。
//
// writeEntropySection writes one entropy coded image section: the colour cache
// flags, the five prefix codes and the event stream. width selects between the
// neighbourhood and the linear distance code; a non-nil est supplies the prefix
// code trees, otherwise they are estimated on the spot.
func (e *encoder) writeEntropySection(pix []uint32, tokens []token, width, cacheBits int, level0 bool, est *sectionEstimate) {
	if cacheBits > 0 {
		e.w.writeBits(1, 1)
		e.w.writeBits(uint32(cacheBits), 4)
	} else {
		e.w.writeBits(0, 1) // 不使用颜色缓存 / no colour cache
	}
	if level0 {
		e.w.writeBits(0, 1) // 不使用元前缀图像 / no meta prefix image
	}

	var trees [5]huffmanCode
	if est != nil {
		trees = est.trees
	} else if got, ok := estimateSection(pix, tokens, width, cacheBits); ok {
		trees = got.trees
	} else {
		events := buildEvents(pix, tokens, cacheBits)
		freq := eventFreq(events, cacheBits, width)
		for i := range freq {
			trees[i] = newHuffmanCode(freq[i], 15)
		}
	}
	for i := range trees {
		e.writeHuffmanCode(trees[i])
	}
	e.writeEventStream(pix, tokens, width, cacheBits, &trees)
}

// writeEventStream 按像素顺序直接写出符号流：维护与解码端一致的颜色缓存
// （字面量与后向引用覆盖的像素入缓存，缓存引用不入缓存），但不先分配事件
// 切片，省掉上千万条事件的分配与二次遍历。
//
// writeEventStream writes the symbol stream in pixel order: it maintains the
// colour cache exactly like the decoder (literals and pixels covered by a
// backward reference are inserted, a cache reference inserts nothing) without
// allocating the event slice first, which saves the allocation and a second
// pass over millions of events.
func (e *encoder) writeEventStream(pix []uint32, tokens []token, width, cacheBits int, trees *[5]huffmanCode) {
	var cache []uint32
	var shift uint
	if cacheBits > 0 {
		cache = make([]uint32, 1<<cacheBits)
		shift = uint(32 - cacheBits)
	}
	// 五棵码表的字段提到局部变量：循环里不再通过 trees 指针逐次解引用。
	// The fields of the five code tables are hoisted into locals: the loop no
	// longer dereferences the trees pointer for every symbol.
	t0, t1, t2, t3, t4 := &trees[0], &trees[1], &trees[2], &trees[3], &trees[4]
	enc0, single0 := t0.enc, t0.single
	enc1, single1 := t1.enc, t1.single
	enc2, single2 := t2.enc, t2.single
	enc3, single3 := t3.enc, t3.single
	enc4, single4 := t4.enc, t4.single
	// 位写入状态放在局部变量里：循环内每个符号都要更新 bits/n 与缓冲头，
	// 留在 e.w 上会反复读写内存；收尾再写回。
	// The bit writer state lives in locals: every symbol updates bits/n and
	// the buffer header, which would bounce through e.w in memory; it is
	// written back at the end.
	buf, bits, nw := e.w.buf, e.w.bits, e.w.n
	pos := 0
	for _, t := range tokens {
		if t.length() == 0 {
			p := t.literal()
			if cache != nil {
				h := (pixelHashMul * p) >> shift
				if cache[h] == p {
					v := codeFor(enc0, single0, uint32(greenAlphabetBase+int(h)))
					bits |= (v & 0xffffffff) << nw
					nw += uint(v >> 32)
					if nw >= 32 {
						buf = binary.LittleEndian.AppendUint32(buf, uint32(bits))
						bits >>= 32
						nw -= 32
					}
					pos++
					continue
				}
				cache[h] = p
			}
			// 字面量的四个通道码两两合成一个不超过 30 位的值一次写入：
			// 原来四次写比特四次边界判断，现在两次。
			// The four channel codes of a literal are paired into two values of
			// at most 30 bits: two writes and two flushes instead of four.
			v0 := codeFor(enc0, single0, p>>8&0xff)
			v1 := codeFor(enc1, single1, p>>16&0xff)
			b0 := uint(v0 >> 32)
			bits |= ((v0 & 0xffffffff) | ((v1 & 0xffffffff) << b0)) << nw
			nw += b0 + uint(v1>>32)
			if nw >= 32 {
				buf = binary.LittleEndian.AppendUint32(buf, uint32(bits))
				bits >>= 32
				nw -= 32
			}
			v2 := codeFor(enc2, single2, p&0xff)
			v3 := codeFor(enc3, single3, p>>24)
			b2 := uint(v2 >> 32)
			bits |= ((v2 & 0xffffffff) | ((v3 & 0xffffffff) << b2)) << nw
			nw += b2 + uint(v3>>32)
			if nw >= 32 {
				buf = binary.LittleEndian.AppendUint32(buf, uint32(bits))
				bits >>= 32
				nw -= 32
			}
			pos++
			continue
		}
		prefix, extra, nb := encodePrefix(t.length())
		v := codeFor(enc0, single0, 256+prefix)
		b0 := uint(v >> 32)
		bits |= ((v & 0xffffffff) | (uint64(extra) << b0)) << nw
		nw += b0 + nb
		if nw >= 32 {
			buf = binary.LittleEndian.AppendUint32(buf, uint32(bits))
			bits >>= 32
			nw -= 32
		}
		dprefix, dextra, dn := encodePrefix(distanceCodeForWidth(width, t.dist()))
		v = codeFor(enc4, single4, dprefix)
		b4 := uint(v >> 32)
		bits |= ((v & 0xffffffff) | (uint64(dextra) << b4)) << nw
		nw += b4 + dn
		// 距离码最长 15 位加 18 位附加位共 33 位，一次刷写后可能仍满 32 位。
		// A distance code is up to 15 bits plus 18 extra bits: 33 bits, so one
		// flush may leave another full 32 bits buffered.
		for nw >= 32 {
			buf = binary.LittleEndian.AppendUint32(buf, uint32(bits))
			bits >>= 32
			nw -= 32
		}
		if cache != nil {
			for i := 0; i < t.length(); i++ {
				q := pix[pos+i]
				cache[(pixelHashMul*q)>>shift] = q
			}
		}
		pos += t.length()
	}
	e.w.buf, e.w.bits, e.w.n = buf, bits, nw
}

// codeFor 返回符号对应的打包码字（低 32 位位反转码字，高 32 位码长）；
// 单符号码表或越界符号返回 0，表示不写任何比特。
//
// codeFor returns the packed code word of a symbol (bit-reversed code in the
// low 32 bits, length in the high 32 bits); a single symbol table or an
// out-of-range symbol returns zero, meaning nothing is written.
func codeFor(enc []uint64, single bool, sym uint32) uint64 {
	if single || int(sym) >= len(enc) {
		return 0
	}
	return enc[sym]
}

// metaBlockBits 是 meta 前缀码的块边长指数：每块 16×16 像素。
//
// metaBlockBits is the block size exponent of the meta prefix codes: 16 by 16
// pixels per block.
const metaBlockBits = 4

// blockEvent 是归属于某一个块的事件，供按码组写出时使用。
//
// blockEvent is an event that belongs to one block, used when writing per group.
type blockEvent struct {
	ev    vp8lEvent
	block int
}

// metaPlan 是一次 meta 前缀码编码方案：块到码组的映射、按像素顺序排列的事件
// 以及两组 Huffman 树。
//
// metaPlan is one meta prefix code scheme: the block to group mapping, the events
// in pixel order and the two sets of Huffman trees.
type metaPlan struct {
	prefixBits   int
	width        int
	blockWidth   int
	blockHeight  int
	groupOfBlock []int
	events       []blockEvent
	trees        [2][5]huffmanCode
}

// splitBlockEvents 把 token 序列切成不跨块的块内事件：字面量本来就是一像素，
// 后向引用在块边界处拆成多段（距离不变，逐像素复制语义不受影响）。
//
// splitBlockEvents cuts the token sequence into block local events: a literal is
// one pixel already, a backward reference is split at block boundaries (the
// distance stays the same and the pixel by pixel copy semantics are unchanged).
func splitBlockEvents(tokens []token, width, height, bits, blockWidth int) []blockEvent {
	out := make([]blockEvent, 0, len(tokens))
	pos := 0
	for _, t := range tokens {
		if t.length() == 0 {
			y, x := pos/width, pos%width
			out = append(out, blockEvent{
				ev:    vp8lEvent{kind: evLiteral, pixel: t.literal()},
				block: (y>>bits)*blockWidth + (x >> bits),
			})
			pos++
			continue
		}
		remaining := t.length()
		for remaining > 0 {
			y, x := pos/width, pos%width
			blockRight := (((x >> bits) + 1) << bits) - 1
			if blockRight >= width {
				blockRight = width - 1
			}
			run := blockRight - x + 1
			if run > remaining {
				run = remaining
			}
			out = append(out, blockEvent{
				ev:    vp8lEvent{kind: evCopy, length: run, dist: t.dist()},
				block: (y>>bits)*blockWidth + (x >> bits),
			})
			pos += run
			remaining -= run
		}
	}
	return out
}

// planMeta 规划一次 meta 前缀码编码：按块的活动度（横向相邻像素差之和）把块
// 分成两组，再为每组统计符号并建树。块数太少、只用到一个组或某些符号无法编码
// 时放弃。
//
// planMeta plans one meta prefix code encode: the blocks are split into two groups
// by their activity (the sum of horizontal neighbour differences), and every group
// gets its own symbol statistics and trees. It gives up when there are too few
// blocks, only one group is used or a symbol table cannot be built.
func planMeta(pix []uint32, tokens []token, width, height int) (metaPlan, bool) {
	bits := metaBlockBits
	blockWidth := divRoundUp(width, 1<<bits)
	blockHeight := divRoundUp(height, 1<<bits)
	blocks := blockWidth * blockHeight
	if blocks < 4 {
		return metaPlan{}, false
	}
	events := splitBlockEvents(tokens, width, height, bits, blockWidth)
	if len(events) < blocks {
		return metaPlan{}, false
	}

	// 每块先统计绿色符号分布，再按 L1 距离做两簇的 k-means：符号分布相近的
	// 块共用一组 Huffman 树，这才是 meta 前缀码要利用的结构。
	// Every block gets a green symbol histogram, then two k-means clusters are
	// formed on the L1 distance: blocks that use similar symbols share one set of
	// Huffman trees, which is the structure the meta prefix codes exploit.
	const alphabet = greenAlphabetBase
	hist := make([][]float64, blocks)
	for i := range hist {
		hist[i] = make([]float64, alphabet)
	}
	blockEvents := make([]int, blocks)
	for _, be := range events {
		blockEvents[be.block]++
		switch be.ev.kind {
		case evLiteral:
			hist[be.block][be.ev.pixel>>8&0xff]++
		case evCopy:
			prefix, _, _ := encodePrefix(be.ev.length)
			hist[be.block][256+prefix]++
		}
	}
	for b := range hist {
		if blockEvents[b] == 0 {
			return metaPlan{}, false
		}
		for i := range hist[b] {
			hist[b][i] /= float64(blockEvents[b])
		}
	}
	dist := func(a, b []float64) float64 {
		var d float64
		for i := range a {
			if a[i] > b[i] {
				d += a[i] - b[i]
			} else {
				d += b[i] - a[i]
			}
		}
		return d
	}
	// 以「离第一块最远」的块作为第二簇的起点。
	// The block farthest from the first one seeds the second cluster.
	seedA, seedB := 0, 0
	bestDist := -1.0
	for i := 1; i < blocks; i++ {
		if d := dist(hist[0], hist[i]); d > bestDist {
			bestDist = d
			seedB = i
		}
	}
	centerA := append([]float64(nil), hist[seedA]...)
	centerB := append([]float64(nil), hist[seedB]...)
	if bestDist <= 0 {
		return metaPlan{}, false
	}
	group := make([]int, blocks)
	for iter := 0; iter < 4; iter++ {
		counts := [2]int{}
		means := [2][]float64{make([]float64, alphabet), make([]float64, alphabet)}
		for b := range hist {
			if dist(hist[b], centerA) <= dist(hist[b], centerB) {
				group[b] = 0
			} else {
				group[b] = 1
			}
			counts[group[b]]++
			for i, v := range hist[b] {
				means[group[b]][i] += v
			}
		}
		if counts[0] == 0 || counts[1] == 0 {
			return metaPlan{}, false
		}
		for g := 0; g < 2; g++ {
			for i := range means[g] {
				means[g][i] /= float64(counts[g])
			}
		}
		centerA, centerB = means[0], means[1]
	}

	plan := metaPlan{
		prefixBits:   bits,
		width:        width,
		blockWidth:   blockWidth,
		blockHeight:  blockHeight,
		groupOfBlock: group,
		events:       events,
	}
	groupCount := [2]int{}
	for _, be := range events {
		groupCount[plan.groupOfBlock[be.block]]++
	}
	if groupCount[0] == 0 || groupCount[1] == 0 {
		return metaPlan{}, false
	}

	var freq [2][5][]uint32
	for g := 0; g < 2; g++ {
		freq[g][0] = make([]uint32, greenAlphabetBase)
		freq[g][1] = make([]uint32, 256)
		freq[g][2] = make([]uint32, 256)
		freq[g][3] = make([]uint32, 256)
		freq[g][4] = make([]uint32, 40)
	}
	for _, be := range events {
		g := plan.groupOfBlock[be.block]
		ev := be.ev
		switch ev.kind {
		case evLiteral:
			freq[g][0][ev.pixel>>8&0xff]++
			freq[g][1][ev.pixel>>16&0xff]++
			freq[g][2][ev.pixel&0xff]++
			freq[g][3][ev.pixel>>24&0xff]++
		case evCopy:
			prefix, _, _ := encodePrefix(ev.length)
			freq[g][0][256+prefix]++
			dprefix, _, _ := encodePrefix(distanceCodeForWidth(width, ev.dist))
			freq[g][4][dprefix]++
		}
	}
	for g := 0; g < 2; g++ {
		for i := 0; i < 5; i++ {
			plan.trees[g][i] = newHuffmanCode(freq[g][i], 15)
		}
	}
	return plan, true
}

// writeMetaSection 写出一段带 meta 前缀码的熵编码图像：不使用颜色缓存、写 meta
// 标志与块边长、把码组索引写成一张子图、再按组写五组前缀码与逐块的事件流。
//
// writeMetaSection writes one entropy coded image with meta prefix codes: no
// colour cache, the meta flag and block size, the group indices as a sub-image,
// then the five prefix codes per group and the per block event stream.
func (e *encoder) writeMetaSection(plan metaPlan) {
	e.w.writeBits(0, 1) // 不使用颜色缓存 / no colour cache
	e.w.writeBits(1, 1) // 使用元前缀图像 / meta prefix codes present
	e.w.writeBits(uint32(plan.prefixBits-2), 3)
	metaPix := make([]uint32, len(plan.groupOfBlock))
	for i, g := range plan.groupOfBlock {
		metaPix[i] = uint32(g) << 8
	}
	e.writeEntropyImage(metaPix, plan.blockWidth, plan.blockHeight, false)
	for g := 0; g < 2; g++ {
		for i := 0; i < 5; i++ {
			e.writeHuffmanCode(plan.trees[g][i])
		}
	}
	// 事件必须按像素顺序写出，码组只是决定用哪棵树；块在画布上并不连续。
	// The events go in pixel order; the group only selects the tree. A block is
	// not contiguous in the pixel stream.
	for _, be := range plan.events {
		e.writeEvent(&plan.trees[plan.groupOfBlock[be.block]], be.ev, plan.width)
	}
}

// writeEvent 用给定的五棵树写出一个事件；width 用于选择距离码。
//
// writeEvent writes one event with the given five trees; width selects the
// distance code.
func (e *encoder) writeEvent(trees *[5]huffmanCode, ev vp8lEvent, width int) {
	switch ev.kind {
	case evLiteral:
		e.writeSymbol(&trees[0], ev.pixel>>8&0xff)
		e.writeSymbol(&trees[1], ev.pixel>>16&0xff)
		e.writeSymbol(&trees[2], ev.pixel&0xff)
		e.writeSymbol(&trees[3], ev.pixel>>24&0xff)
	case evCacheRef:
		e.writeSymbol(&trees[0], uint32(greenAlphabetBase+ev.index))
	case evCopy:
		prefix, extra, n := encodePrefix(ev.length)
		e.writeSymbol(&trees[0], 256+prefix)
		e.w.writeBits(extra, n)
		dprefix, dextra, dn := encodePrefix(distanceCodeForWidth(width, ev.dist))
		e.writeSymbol(&trees[4], dprefix)
		e.w.writeBits(dextra, dn)
	}
}

// writeBestMeta 试写 meta 前缀码版本与普通版本，留下更短的那个；返回 true
// 表示已经写出了一段完整内容。
//
// writeBestMeta tries the meta prefix code version and the plain one and keeps
// the shorter; a true return means a complete section has been written.
func (e *encoder) writeBestMeta(pix []uint32, tokens []token, width, height int) bool {
	plan, ok := planMeta(pix, tokens, width, height)
	if !ok {
		return false
	}
	mark := e.w.mark()
	e.writeMetaSection(plan)
	withMeta := e.w.mark()
	e.w.restore(mark)
	e.writeEntropySection(pix, tokens, width, 0, true, nil)
	if withMeta.pos() < e.w.bitPos() {
		e.w.restore(mark)
		e.writeMetaSection(plan)
	}
	return true
}

// token 是 LZ77 的一步：length 为零时 literal 保存一个字面像素，否则
// (length, dist) 表示从 dist 个像素之前的位置复制 length 个像素。
//
// token is one LZ77 step: a literal when length is zero (literal holds the
// pixel value), a backward reference otherwise: (length, dist) copies length
// pixels from dist pixels back.
type token struct {
	// a 是字面量像素（b 为 0 时有效）；b 非零时是后向引用，低 12 位存
	// length-2、高 20 位存 dist-1。打包成 8 字节把 token 切片的读写量从
	// 每 token 24 字节降到 8 字节——大图有上千万 token，省下的内存带宽
	// 相当可观。长度上限 4096（length-2 最大 4094）与距离上限 1048456
	// （dist-1 最大 1048455 < 2^20）正好放得下。
	//
	// a is the literal pixel (valid when b is zero); a non-zero b marks a
	// backward reference, with length-2 in the low 12 bits and dist-1 in the
	// high 20 bits. Packing into eight bytes cuts the token slice traffic from
	// 24 bytes to 8 bytes per token; large images have tens of millions of
	// tokens, so the saved memory bandwidth matters. The length bound 4096
	// (length-2 at most 4094) and the distance bound 1048456 (dist-1 at most
	// 1048455 < 2^20) fit exactly.
	a, b uint32
}

// literalToken 构造一个字面量 token。
//
// literalToken builds a literal token.
func literalToken(p uint32) token { return token{a: p} }

// copyToken 构造一个后向引用 token，length 至少为 encoderMinMatch、至多为
// encoderMaxMatch，dist 至少为 1、至多为 encoderWindow。
//
// copyToken builds a backward reference token; length is between
// encoderMinMatch and encoderMaxMatch and dist between 1 and encoderWindow.
func copyToken(length, dist int) token {
	return token{b: uint32(dist-1)<<12 | uint32(length-2)}
}

// length 返回 token 的长度，字面量返回 0。
//
// length returns the token length; a literal returns 0.
func (t token) length() int {
	if t.b == 0 {
		return 0
	}
	return int(t.b&0xfff) + 2
}

// dist 返回后向引用的距离。
//
// dist returns the backward reference distance.
func (t token) dist() int { return int(t.b>>12) + 1 }

// literal 返回字面量像素。
//
// literal returns the literal pixel.
func (t token) literal() uint32 { return t.a }

// lzCosts 是第二遍 LZ77 的比特成本模型：第一遍的码流给出字面量平均代价与
// 各符号的码长，第二遍用它们比较不同切分的总代价。
//
// lzCosts is the bit cost model of the second LZ77 pass: the first pass yields
// the average literal cost and the symbol code lengths, and the second pass
// compares alternative parses by their total cost.
type lzCosts struct {
	width   int
	litCost int
	green   []uint32
	dist    []uint32
}

// symbolBits 返回符号的码长；第一遍没出现过的符号按 missing 位估计，避免
// 因为码长为 0 而把它当成免费符号。
//
// symbolBits returns the code length of a symbol; a symbol that did not occur
// in the first pass is estimated at missing bits instead of being treated as
// free because its code length is zero.
func (c *lzCosts) symbolBits(lengths []uint32, sym, missing int) int {
	if sym >= 0 && sym < len(lengths) && lengths[sym] > 0 {
		return int(lengths[sym])
	}
	return missing
}

// copyCost 估算一个后向引用写出的比特数：长度符号与附加位，加上距离符号与
// 附加位（距离优先按二维邻域码计价）。
//
// copyCost estimates the bits of one backward reference: the length symbol and
// its extra bits, plus the distance symbol and its extra bits (priced with the
// neighbourhood code when one exists).
func (c *lzCosts) copyCost(length, dist int) int {
	prefix, _, n := encodePrefix(length)
	cost := int(n) + c.symbolBits(c.green, 256+int(prefix), 8)
	dprefix, _, dn := encodePrefix(distanceCodeForWidth(c.width, dist))
	cost += int(dn) + c.symbolBits(c.dist, int(dprefix), 8)
	return cost
}

// lz77 把像素序列切成字面量与后向引用。哈希表以连续三个像素的混合值索引，
// 每个位置最多沿冲突链探测 encoderMaxChain 个候选，且匹配长度至少为
// encoderMinMatch 才成立；被匹配覆盖的每个位置同样入表，让后续位置能够
// 延续出更长的匹配。
//
// lz77 turns the pixels into literals and backward references. The hash table
// is keyed by a mix of three consecutive pixels; at most encoderMaxChain chain
// candidates are probed per position and a run needs at least encoderMinMatch
// pixels to count. Every position covered by a match is inserted as well, so
// later positions can extend it into a longer match.
func lz77(pix []uint32) []token {
	return lz77Search(pix, nil)
}

// lz77WithCosts 按成本模型切分像素：每个候选匹配按「匹配长度 × 字面量代价 −
// 后向引用代价」打分，取收益最大的那个，收益不为正时写字面量。距离代价按
// 实际写出的距离码（邻域码优先）计算，所以稍短但近得多的匹配可能胜过更长的
// 远距离匹配。
//
// lz77WithCosts parses the pixels by a cost model: every candidate match scores
// length * literal cost - copy cost, the best score wins and a non-positive
// score yields a literal. The distance cost is priced with the distance code
// that is actually written (the neighbourhood code when one exists), so a
// slightly shorter but much nearer match can beat a longer distant one.
func lz77WithCosts(pix []uint32, costs *lzCosts) []token {
	return lz77Search(pix, costs)
}

// lzHashBits 按像素数挑选哈希表位数：每个桶平均放约 8 个位置，上限是
// encoderHashBits（22 位）。20 位表虽然更小，但冲突链明显变长，在 31M 像素
// 的图上实测比 22 位慢约 15%（findMatch 从 0.9 s 涨到 2.1 s），所以大图仍
// 用满 22 位。
//
// lzHashBits picks the hash table size from the pixel count: about eight
// positions per bucket on average, capped at encoderHashBits (22 bits). A 20
// bit table is smaller, but its longer collision chains measured about fifteen
// percent slower on a 31M pixel image (findMatch grew from 0.9 s to 2.1 s), so
// large images still use all 22 bits.
func lzHashBits(n int) uint {
	hashBits := uint(12)
	for hashBits < encoderHashBits && (1<<hashBits)*8 < n {
		hashBits++
	}
	return hashBits
}

// lzHash 计算位置 i 的三像素哈希（取结果的高 hashBits 位）。调用方保证
// i+encoderMinMatch <= len(pix)。
//
// lzHash hashes the three pixels at position i (taking the top hashBits bits of
// the mix). The caller guarantees i+encoderMinMatch <= len(pix).
// tagKeepMask 是 lzTag 打包值的符号位以上的位，保证打包值非负。
// tagKeepMask holds the bits above the sign bit of the packed LZ tag, keeping
// the packed value non-negative so -1 remains a valid end-of-chain sentinel.
const tagKeepMask = 0x7fffffff

func lzHash(pix []uint32, i int, hashBits uint) uint32 {
	h := pix[i]*pixelHashMul + pix[i+1]*lzMix1 + pix[i+2]*lzMix2
	return h >> (32 - hashBits)
}

// findMatch 从候选链的 start 开始，在位置 i 沿 prev 链找最优匹配：costs 为
// nil 时取最长匹配（同样长时取最近的），否则取净收益最大的匹配。
//
// 链上的节点把「像素标签 | 位置」打包成 int32（低 logN 位是位置，高位是
// 标签），链指针与标签一次访存同时拿到。标签不同的候选首像素必然不同，
// 直接跳过，省掉随机读像素数组；标签相同仍会完整比较，所以结果与不带标签
// 的实现逐位一致。
//
// findMatch walks the prev chain starting at start to find the best match at
// position i: the longest one (nearest on ties) when costs is nil, the one with
// the largest net saving otherwise.
//
// Chain nodes pack "pixel tag | position" into one int32 (the low logN bits
// hold the position, the rest the tag), so the link and the tag arrive in a
// single memory access. Candidates with a different tag cannot share the first
// pixel and are skipped without touching the pixel array; matching tags still
// go through the full compare, so the result is identical to the tag-free
// implementation.
func findMatch(pix []uint32, prev []int32, start int32, i, n int, costs *lzCosts, logN uint) (bestLen, bestDist, bestScore int) {
	if i+encoderMinMatch > n {
		return
	}
	maxLen := n - i
	if maxLen > encoderMaxMatch {
		maxLen = encoderMaxMatch
	}
	// 两个长度都为 maxLen 的切片：边界检查可以被证明在界内，内层比较
	// 只剩数据访问。j < i 保证 j+maxLen < n。
	// Both slices have length maxLen so the bounds checks are provably in
	// range and the inner compare only touches memory. j < i keeps
	// j+maxLen < n.
	cur := pix[i : i+maxLen]
	mask := int32(1)<<logN - 1
	curTag := int32(uint32(cur[0])*pixelHashMul) & (tagKeepMask &^ mask)
	chain := 0
	link := start
	for link >= 0 && chain < encoderMaxChain {
		j := int(link & mask)
		dist := i - j
		if dist > encoderWindow {
			break
		}
		if link&^mask == curTag {
			cand := pix[j : j+maxLen]
			// costs 为 nil 时只认更长的匹配（同样长取更近的，链按距离
			// 递增），所以已有 bestLen 时先查 cand[bestLen]：不相等就说明
			// 这个候选最多与当前最优一样长，连比较都省了。结果与完整比较
			// 完全一致。
			// With nil costs only a longer match wins (ties keep the nearer
			// one and the chain goes nearest first), so once bestLen is known
			// check cand[bestLen] first: a mismatch means the candidate is no
			// longer than the current best and the full compare can be
			// skipped. The result is identical to a full compare.
			if !(costs == nil && bestLen > 0 && cand[bestLen] != cur[bestLen]) && cand[0] == cur[0] {
				l := 1
				for l+4 <= maxLen {
					if cand[l] != cur[l] || cand[l+1] != cur[l+1] || cand[l+2] != cur[l+2] || cand[l+3] != cur[l+3] {
						break
					}
					l += 4
				}
				for l < maxLen && cand[l] == cur[l] {
					l++
				}
				if l >= encoderMinMatch {
					if costs == nil {
						if l > bestLen {
							bestLen, bestDist = l, dist
							if l >= maxLen {
								return
							}
						}
					} else {
						if score := l*costs.litCost - costs.copyCost(l, dist); score > bestScore {
							bestLen, bestDist, bestScore = l, dist, score
						}
					}
				}
			}
		}
		link = prev[j]
		chain++
	}
	return
}

// lz77Search 是 LZ77 的实现：costs 为 nil 时取最长匹配（同样长时取最近的），
// 否则按 costs 最大化每个 token 的净收益。边切分边把经过的每个位置按顺序
// 插入哈希链，每个位置入表恰好一次。
//
// lz77Search is the LZ77 implementation: a nil costs picks the longest match
// (the nearest one on ties); otherwise it maximises the net saving of every
// token according to costs. It inserts every position it passes into the hash
// chain in order, each position exactly once.
func lz77Search(pix []uint32, costs *lzCosts) []token {
	n := len(pix)
	out := make([]token, 0, n)
	hashBits := lzHashBits(n)
	logN := uint(bits.Len(uint(n - 1)))
	if logN < 1 {
		logN = 1
	}
	// 标签只占符号位以上的位，打包值恒为非负，-1 可以安全地当链尾哨兵。
	// The tag stays within 31 bits so the packed link is never negative and
	// -1 remains a safe end-of-chain sentinel.
	tagMask := int32(1)<<logN - 1
	tagKeep := tagKeepMask &^ tagMask
	head := make([]int32, 1<<hashBits)
	for i := range head {
		head[i] = -1
	}
	prev := make([]int32, n)
	for i := 0; i < n; {
		// 哈希桶头的随机访问是 LZ77 的主要延迟来源；提前一个位置预取，
		// 让当前迭代的匹配搜索时间用来掩盖下一次访问的延迟。预取只是提示，
		// 不影响结果。
		// The random bucket head access dominates LZ77 latency; prefetching one
		// position ahead lets the current match search hide the next access.
		// A prefetch is only a hint and never changes the result.
		if i+16+encoderMinMatch <= n {
			prefetchHead(&head[lzHash(pix, i+16, hashBits)])
		}
		var bestLen, bestDist, bestScore int
		if i+encoderMinMatch <= n {
			bestLen, bestDist, bestScore = findMatch(pix, prev, head[lzHash(pix, i, hashBits)], i, n, costs, logN)
		}
		if bestLen >= encoderMinMatch && (costs == nil || bestScore > 0) {
			out = append(out, copyToken(bestLen, bestDist))
			if i+bestLen+encoderMinMatch <= n {
				prefetchHead(&head[lzHash(pix, i+bestLen, hashBits)])
			}
			// 滑动窗口插入：每个位置恰好入表一次、按位置递增；哈希用的
			// 三个像素沿位置复用，每个位置只读一个新像素。
			// Sliding window insertion: each position enters the table once,
			// in increasing order; the three pixels of the hash slide along so
			// only one new pixel is loaded per position.
			limit := bestLen
			if m := n - i - encoderMinMatch + 1; limit > m {
				limit = m
			}
			if limit > 0 {
				a, b, c := pix[i], pix[i+1], pix[i+2]
				shift := 32 - hashBits
				for k := 0; k < limit-1; k++ {
					h := (a*pixelHashMul + b*lzMix1 + c*lzMix2) >> shift
					prev[i+k] = head[h]
					head[h] = int32(uint32(a)*pixelHashMul)&tagKeep | int32(i+k)
					a, b, c = b, c, pix[i+k+3]
				}
				k := limit - 1
				h := (a*pixelHashMul + b*lzMix1 + c*lzMix2) >> shift
				prev[i+k] = head[h]
				head[h] = int32(uint32(a)*pixelHashMul)&tagKeep | int32(i+k)
			}
			i += bestLen
			continue
		}
		out = append(out, literalToken(pix[i]))
		if i+encoderMinMatch <= n {
			h := lzHash(pix, i, hashBits)
			prev[i] = head[h]
			head[h] = int32(uint32(pix[i])*pixelHashMul)&tagKeep | int32(i)
		}
		i++
	}
	return out
}

// encodePrefix 把长度或距离值拆成 VP8L 的变长编码：前缀码、附加位数值与
// 附加位数；v-1 小于 4 时全部落在前缀码内，不带附加位。
//
// encodePrefix splits a length or distance value into its VP8L variable length
// code: the prefix code, the extra bits value and the number of extra bits.
// Values with v-1 < 4 fit in the prefix alone and carry no extra bits.
func encodePrefix(v int) (prefix uint32, extra uint32, nbits uint) {
	e := v - 1
	if e < 4 {
		return uint32(e), 0, 0
	}
	b := bits.Len(uint(e)) - 2
	bit := uint32(e>>b) & 1
	prefix = uint32(2+2*b) + bit
	offset := (2 + int(bit)) << b
	return prefix, uint32(e - offset), uint(b)
}

// distanceCode 把像素距离转成无损码流里的距离码：线性距离从 121 开始，1..120
// 留给二维邻域的距离码。调用方必须保证距离不超过 encoderWindow，这样得到的
// 距离码才落在码字空间里。
//
// distanceCode turns a pixel distance into the distance code of the lossless
// bitstream: linear distances start at 121, codes 1..120 are reserved for the
// two dimensional neighbourhood. The caller must keep the distance within
// encoderWindow so that the distance code stays inside the code space.
func distanceCode(dist int) int {
	return dist + 120
}

// planeXYCode 把二维偏移 (dx, dy) 映射回邻域距离码（1..120）：索引为
// [dy][dx+8]，0 表示该偏移没有对应的码。表由解码端的 planeCodeToXY 反推，
// 两边共用同一张表，不会出现编解码对不上的情况。
//
// planeXYCode maps a two dimensional offset (dx, dy) back to its neighbourhood
// distance code (1..120): the index is [dy][dx+8] and 0 means no code exists
// for that offset. It is derived from the decoder's planeCodeToXY so both sides
// share one table and cannot disagree.
var planeXYCode = func() (t [8][17]int) {
	for code, xy := range planeCodeToXY {
		dx, dy := int(xy[0]), int(xy[1])
		if dy >= 0 && dy < len(t) && dx+8 >= 0 && dx+8 < len(t[0]) && t[dy][dx+8] == 0 {
			t[dy][dx+8] = code + 1
		}
	}
	return t
}()

// planeDistanceCode 返回像素距离 dist 在宽 width 的图像上对应的邻域距离码
// （1..120），没有邻域表示时返回 0。邻域码按二维偏移编码，把「上一行同一列」
// 「左一像素」这类偏移压到最短的 1 bit 码，而线性距离一律走 dist+120 的前缀码
// 加附加位（1 像素约 10 bit）。
//
// planeDistanceCode returns the neighbourhood distance code (1..120) of the
// pixel distance dist on an image of width width, or 0 when the distance has no
// neighbourhood representation. A neighbourhood code addresses a two
// dimensional offset, so offsets like "same column one row up" or "one pixel to
// the left" take the shortest one bit code, while a linear distance always
// costs the dist+120 prefix code plus its extra bits (about 10 bits for one
// pixel).
func planeDistanceCode(width, dist int) int {
	if width <= 0 || dist <= 0 || dist > encoderWindow {
		return 0
	}
	dy := dist / width
	if dy > 7 {
		return 0
	}
	dx := dist - dy*width
	best := 0
	consider := func(dx, dy int) {
		if dy < 0 || dy >= len(planeXYCode) || dx+8 < 0 || dx+8 >= len(planeXYCode[0]) {
			return
		}
		code := planeXYCode[dy][dx+8]
		// 解码端按 dy*width+dx 还原距离，必须与编码距离一致；宽度很小时
		// 邻域码会落到别的像素上，这种码不能选。
		if code == 0 || dy*width+dx != dist {
			return
		}
		if best == 0 || code < best {
			best = code
		}
	}
	consider(dx, dy)
	if dy < 7 {
		// 行尾向左的偏移等价于下一行的负列偏移，例如 dist=width-1 是
		// (-1, 1)，它比 (width-1, 0) 的线性距离便宜得多。
		// A leftward offset near the end of a row is the negative column
		// offset of the next row: dist=width-1 is (-1, 1), far cheaper than
		// the linear distance (width-1, 0).
		consider(dx-width, dy+1)
	}
	return best
}

// distanceCodeForWidth 返回写出时使用的距离码：能落到邻域码时用邻域码，否则
// 退回线性距离 dist+120。
//
// distanceCodeForWidth returns the distance code to write: the neighbourhood
// code when one exists, the linear distance dist+120 otherwise.
func distanceCodeForWidth(width, dist int) int {
	if code := planeDistanceCode(width, dist); code != 0 {
		return code
	}
	return distanceCode(dist)
}

/*
--------------------------------------------------------------------------------------
Huffman coding / Huffman 编码
--------------------------------------------------------------------------------------
*/

// huffmanCode 是可直接写出的规范前缀码：码长、预计算的规范码字，以及
// “码表是否只有一个符号”的标记。
//
// huffmanCode is a canonical prefix code ready for writing: the code lengths,
// the precomputed canonical code words, and the flag telling whether the code
// has a single symbol.
type huffmanCode struct {
	lengths []uint32
	// enc 把写出一个符号需要的两个量打包进一个 uint64：低 32 位是位反转
	// 后的码字，高 32 位是码长。写出时一次装载取到两者，省掉第二次查表。
	// enc packs the two values needed to write a symbol into one uint64: the
	// low 32 bits are the bit-reversed code word and the high 32 bits the
	// code length. Writing a symbol loads both with one table access instead
	// of two.
	enc []uint64
	// single 为真表示码表只有一个符号，写出该符号不消耗比特
	// single is true when the code has one symbol and therefore costs no bits
	single bool
}

// newHuffmanCode 由符号频次构造限长 Huffman 码，并预计算规范码字。
//
// newHuffmanCode builds a length-limited Huffman code from the symbol
// frequencies and precomputes the canonical code words.
func newHuffmanCode(freq []uint32, limit int) huffmanCode {
	lengths := buildLengths(freq, limit)
	codes := canonicalCodes(lengths)
	enc := make([]uint64, len(codes))
	for sym, n := range lengths {
		if n > 0 {
			rev := bits.Reverse32(codes[sym]) >> (32 - n)
			enc[sym] = uint64(n)<<32 | uint64(rev)
		}
	}
	h := huffmanCode{lengths: lengths, enc: enc}
	count := 0
	for _, l := range lengths {
		if l > 0 {
			count++
		}
	}
	h.single = count == 1
	return h
}

// writeSymbol 写出一个符号：码表只有一个符号时（解码端可自行推断）以及
// 符号越界时（防御性保护）都不写任何比特。
//
// writeSymbol writes one symbol; it emits no bits when the code has a single
// symbol (the decoder can infer it) and when the symbol is out of range (a
// defensive guard).
func (e *encoder) writeSymbol(h *huffmanCode, sym uint32) {
	if h.single || int(sym) >= len(h.enc) {
		return
	}
	v := h.enc[sym]
	e.w.writeBits(uint32(v), uint(v>>32))
}

// buildLengths 按符号频次构造限长码长：先建最优 Huffman 树并以深度优先
// 遍历按深度赋予码长，树深超过 limit 时改用 package-merge 求最优限长码。
// 频次为零的符号不分配码长；频次全为零时退化为给符号 0 一个 1 位码。
//
// buildLengths returns length limited code lengths for the symbol
// frequencies: it first builds the optimal Huffman tree and assigns the
// lengths by a depth first walk; when the tree is deeper than limit it falls
// back to package-merge, which yields the optimal length limited code.
// Symbols with a zero frequency get no code; an all-zero frequency vector
// degenerates to a one-bit code on symbol 0.
func buildLengths(freq []uint32, limit int) []uint32 {
	lengths := make([]uint32, len(freq))
	type leaf struct {
		freq  uint32
		sym   int
		left  int
		right int
	}
	var nodes []leaf
	var live []int
	for sym, f := range freq {
		if f > 0 {
			nodes = append(nodes, leaf{freq: f, sym: sym, left: -1, right: -1})
			live = append(live, len(nodes)-1)
		}
	}
	if len(live) == 0 {
		lengths[0] = 1
		return lengths
	}
	if len(live) == 1 {
		lengths[nodes[live[0]].sym] = 1
		return lengths
	}

	// 反复合并活动集合中频次最小的两个节点 / repeatedly merge the two least frequent nodes
	for len(live) > 1 {
		// 找出当前频次最小的两个节点 / find the two smallest
		a, b := 0, 1
		if nodes[live[b]].freq < nodes[live[a]].freq {
			a, b = b, a
		}
		for i := 2; i < len(live); i++ {
			if f := nodes[live[i]].freq; f < nodes[live[a]].freq {
				b = a
				a = i
			} else if f < nodes[live[b]].freq {
				b = i
			}
		}
		na, nb := live[a], live[b]
		nodes = append(nodes, leaf{freq: nodes[na].freq + nodes[nb].freq, sym: -1, left: na, right: nb})
		merged := len(nodes) - 1
		// 从活动集合移除 a、b（a 下标更小纯属巧合）/ drop a and b (a being the smaller index is only by chance)
		if a > b {
			a, b = b, a
		}
		live = append(live[:b], live[b+1:]...)
		live = append(live[:a], live[a+1:]...)
		live = append(live, merged)
	}

	// 深度优先遍历按深度赋予码长 / the depth first walk assigns the code lengths
	var walk func(idx, depth int)
	maxDepth := 0
	walk = func(idx, depth int) {
		if nodes[idx].sym >= 0 {
			lengths[nodes[idx].sym] = uint32(depth)
			if depth > maxDepth {
				maxDepth = depth
			}
			return
		}
		walk(nodes[idx].left, depth+1)
		walk(nodes[idx].right, depth+1)
	}
	walk(live[0], 0)

	if maxDepth > limit {
		return packageMergeLengths(freq, limit)
	}
	return lengths
}

// packageMergeLengths 用 package-merge 算法求长度不超过 limit 的最优前缀码
// 码长。权重按频次升序排列；第 i 层列表由「叶子」与「上一层相邻两个元素合并
// 出的包」归并而成。取最顶层列表的前 2n-2 项，把每个包递归展开成叶子，叶子
// 被覆盖的次数就是它的码长。相比把所有符号压成 limit-1/limit 两档的平衡码，
// 它只截断过深的低频符号，不会浪费高频符号的短码。
//
// packageMergeLengths computes optimal prefix code lengths bounded by limit
// with the package-merge algorithm. Weights are sorted by frequency; list i is
// the merge of the leaves and the packages formed by pairing adjacent items of
// list i-1. The first 2n-2 items of the last list are taken and every package
// is expanded back into leaves; how often a leaf is covered is its code
// length. Unlike a balanced code that flattens every symbol into limit-1 and
// limit bits, it only shortens the deepest low frequency symbols and keeps the
// short codes of the frequent ones.
func packageMergeLengths(freq []uint32, limit int) []uint32 {
	lengths := make([]uint32, len(freq))
	type symFreq struct {
		sym  int
		freq uint32
	}
	syms := make([]symFreq, 0, len(freq))
	for sym, f := range freq {
		if f > 0 {
			syms = append(syms, symFreq{sym, f})
		}
	}
	n := len(syms)
	if n == 0 {
		lengths[0] = 1
		return lengths
	}
	if n == 1 {
		lengths[syms[0].sym] = 1
		return lengths
	}
	if n > 1<<uint(limit) {
		return balancedLengths(freq, limit)
	}
	sort.Slice(syms, func(i, j int) bool {
		if syms[i].freq != syms[j].freq {
			return syms[i].freq < syms[j].freq
		}
		return syms[i].sym < syms[j].sym
	})

	// node 是 package-merge 列表里的一项：叶子记录符号下标，包记录它在上一
	// 层列表里两个子节点的起始下标。
	// A node is one item of a package-merge list: a leaf records its symbol
	// index and a package records the start index of its two children in the
	// list below.
	type node struct {
		weight uint64
		leaf   int32
		child  int32
	}
	leaves := make([]node, n)
	for i, s := range syms {
		leaves[i] = node{weight: uint64(s.freq), leaf: int32(i), child: -1}
	}
	lists := make([][]node, limit)
	lists[0] = leaves
	for level := 1; level < limit; level++ {
		prev := lists[level-1]
		pkgs := make([]node, 0, len(prev)/2)
		for k := 0; k+1 < len(prev); k += 2 {
			pkgs = append(pkgs, node{weight: prev[k].weight + prev[k+1].weight, leaf: -1, child: int32(k)})
		}
		// 归并两个升序列表：叶子与包 / merge two ascending lists: leaves and packages
		merged := make([]node, 0, n+len(pkgs))
		i, j := 0, 0
		for i < n && j < len(pkgs) {
			if leaves[i].weight <= pkgs[j].weight {
				merged = append(merged, leaves[i])
				i++
			} else {
				merged = append(merged, pkgs[j])
				j++
			}
		}
		merged = append(merged, leaves[i:]...)
		merged = append(merged, pkgs[j:]...)
		lists[level] = merged
	}

	// 从顶层选中的项往下展开，统计每个叶子被覆盖的次数。
	// Expand the selected items of the top list downwards and count how often
	// every leaf is covered.
	top := len(lists) - 1
	counts := make([][]int32, len(lists))
	for level := range lists {
		counts[level] = make([]int32, len(lists[level]))
	}
	for k := 0; k < 2*n-2; k++ {
		counts[top][k]++
	}
	for level := top; level >= 0; level-- {
		for k, c := range counts[level] {
			if c == 0 {
				continue
			}
			nd := lists[level][k]
			if nd.leaf >= 0 {
				lengths[syms[nd.leaf].sym] += uint32(c)
				continue
			}
			counts[level-1][nd.child] += c
			counts[level-1][nd.child+1] += c
		}
	}
	return lengths
}

// balancedLengths 构造只含 limit-1 与 limit 两种码长的完备码，用于最优树
// 深超过格式上限的情形。频次最高的符号分到较短的码长，两种长度的符号个数
// 按完备性条件分配。
//
// balancedLengths builds a complete code whose lengths are only limit-1 and
// limit, used when the optimal tree is deeper than the format allows. The most
// frequent symbols get the shorter length, and the split between the two
// lengths keeps the code complete.
func balancedLengths(freq []uint32, limit int) []uint32 {
	lengths := make([]uint32, len(freq))
	type symFreq struct {
		sym  int
		freq uint32
	}
	var syms []symFreq
	for sym, f := range freq {
		if f > 0 {
			syms = append(syms, symFreq{sym, f})
		}
	}
	if len(syms) == 0 {
		lengths[0] = 1
		return lengths
	}
	l := bits.Len(uint(len(syms) - 1))
	if l > limit {
		l = limit
	}
	if l < 1 {
		l = 1
	}
	// 频次最高的符号分到较短的码长 / the most frequent symbols get the shorter code
	for i := 0; i < len(syms); i++ {
		for j := i + 1; j < len(syms); j++ {
			if syms[j].freq > syms[i].freq {
				syms[i], syms[j] = syms[j], syms[i]
			}
		}
	}
	short := 1<<l - len(syms)
	if short < 0 {
		short = 0
	}
	if short > len(syms) {
		short = len(syms)
	}
	for i, s := range syms {
		if i < short {
			lengths[s.sym] = uint32(l - 1)
		} else {
			lengths[s.sym] = uint32(l)
		}
	}
	return lengths
}

// canonicalCodes 按码长为每个符号分配规范码字：同一码长组内的符号按符号
// 升序编号，码字连续递增。
//
// canonicalCodes assigns the canonical code of every symbol from its length:
// symbols sharing one length are numbered in ascending symbol order with
// consecutive code words.
func canonicalCodes(lengths []uint32) []uint32 {
	var count [16]uint32
	for _, l := range lengths {
		if l > 0 && l < 16 {
			count[l]++
		}
	}
	var next [16]uint32
	var code uint32
	for l := 1; l < 16; l++ {
		code = (code + count[l-1]) << 1
		next[l] = code
	}
	codes := make([]uint32, len(lengths))
	for sym, l := range lengths {
		if l > 0 && l < 16 {
			codes[sym] = next[l]
			next[l]++
		}
	}
	return codes
}

// writeHuffmanCode 写出一份前缀码描述：至多两个符号且都小于 256 时走
// simple code 快速路径；否则以码长码（code length code）对码长做游程
// 编码后写出完整码表。
//
// writeHuffmanCode writes one prefix code description: codes with at most two
// symbols, all below 256, take the simple code fast path; everything else is
// written in full, with the code lengths run-length encoded through the code
// length code.
func (e *encoder) writeHuffmanCode(h huffmanCode) {
	count := 0
	last := 0
	for sym, l := range h.lengths {
		if l > 0 {
			count++
			last = sym
		}
	}
	if count <= 2 && last < 256 {
		// 简单码：一或两个符号且都小于 256 / simple code: one or two symbols, both below 256
		e.w.writeBits(1, 1)
		e.w.writeBits(uint32(count-1), 1)
		first := uint32(0)
		for sym, l := range h.lengths {
			if l > 0 {
				first = uint32(sym)
				break
			}
		}
		if first > 1 {
			e.w.writeBits(1, 1) // 首符号大于 1，需要八位编码 / the first symbol needs eight bits
			e.w.writeBits(first, 8)
		} else {
			e.w.writeBits(0, 1)
			e.w.writeBits(first, 1)
		}
		if count == 2 {
			e.w.writeBits(uint32(last), 8)
		}
		return
	}

	// 普通码：用码长码编码全部码长 / normal code: encode the code lengths with the code length code
	type clToken struct {
		sym   uint32
		extra uint32
		nbits uint
	}
	var seq []clToken
	for sym := 0; sym < len(h.lengths); {
		l := h.lengths[sym]
		run := 1
		for sym+run < len(h.lengths) && h.lengths[sym+run] == l {
			run++
		}
		sym += run
		if l == 0 {
			for run >= 11 {
				n := run
				if n > 138 {
					n = 138
				}
				seq = append(seq, clToken{sym: 18, extra: uint32(n - 11), nbits: 7})
				run -= n
			}
			if run >= 3 {
				n := run
				if n > 10 {
					n = 10
				}
				seq = append(seq, clToken{sym: 17, extra: uint32(n - 3), nbits: 3})
				run -= n
			}
			for ; run > 0; run-- {
				seq = append(seq, clToken{sym: 0})
			}
			continue
		}
		seq = append(seq, clToken{sym: l})
		run--
		for run >= 3 {
			n := run
			if n > 6 {
				n = 6
			}
			seq = append(seq, clToken{sym: 16, extra: uint32(n - 3), nbits: 2})
			run -= n
		}
		for ; run > 0; run-- {
			seq = append(seq, clToken{sym: l})
		}
	}

	var clFreq [19]uint32
	for _, t := range seq {
		clFreq[t.sym]++
	}
	clLengths := buildLengths(clFreq[:], 7)
	clCodes := canonicalCodes(clLengths)

	e.w.writeBits(0, 1) // 0 = 普通码 / 0 = normal code
	e.w.writeBits(19-4, 4)
	for i := 0; i < 19; i++ {
		e.w.writeBits(clLengths[kCodeLengthCodeOrder[i]], 3)
	}
	e.w.writeBits(0, 1) // 不写显式最大符号 / no explicit max symbol

	singleCL := true
	for sym, l := range clLengths {
		if l > 0 && sym != int(clLengths[0]) {
			singleCL = false
		}
	}
	for _, t := range seq {
		if !singleCL {
			e.w.writeCode(clCodes[t.sym], clLengths[t.sym])
		}
		if t.nbits > 0 {
			e.w.writeBits(t.extra, t.nbits)
		}
	}
}

/*
--------------------------------------------------------------------------------------
Bit writer / 比特写入器
--------------------------------------------------------------------------------------
*/

// encoder 汇集编码过程产生的全部输出比特。
//
// encoder collects the output bits produced during encoding.
type encoder struct {
	w bitWriter
	// useColorCache 决定最外层图像是否按颜色重复率启用颜色缓存。
	// useColorCache decides whether the outermost image uses the colour cache
	// when the colours repeat enough.
	useColorCache bool
	// useMetaHuffman 决定最外层图像是否尝试按块切换 Huffman 码组。
	// useMetaHuffman decides whether the outermost image tries per block Huffman
	// groups.
	useMetaHuffman bool
	// useLZCosts 决定 LZ77 是否按比特成本挑选匹配：第一遍编码估计各符号的
	// 码长，第二遍据此比较「后向引用 vs 字面量」以及不同距离的代价。
	// useLZCosts decides whether the LZ77 search picks matches by bit cost: the
	// first pass estimates the symbol code lengths and the second pass uses them
	// to weigh a backward reference against literals and against other
	// distances.
	useLZCosts bool
}

// bitWriter 按 VP8L 的要求以最低有效位优先写比特。
//
// bitWriter writes bits least significant bit first, as VP8L requires.
type bitWriter struct {
	buf  []byte
	bits uint64
	n    uint
}

// writeBits 把 v 的低 n 位按最低有效位优先追加进输出，n 为 0 时什么都不写。
//
// writeBits appends the low n bits of v, least significant bit first; n == 0
// writes nothing.
func (w *bitWriter) writeBits(v uint32, n uint) {
	if n == 0 {
		return
	}
	w.bits |= uint64(v&(1<<n-1)) << w.n
	w.n += n
	// 攒满 32 位再一次追加 4 字节：逐个符号只移一次位，字节写入的次数
	// 降到原来的四分之一；调用方保证单次 n 不超过 32，所以一次刷写足够。
	// Accumulate until 32 bits are buffered and append four bytes at once:
	// each symbol only shifts once and the byte appends drop to a quarter.
	// Callers keep n at most 32, so one flush is enough.
	if w.n >= 32 {
		w.buf = binary.LittleEndian.AppendUint32(w.buf, uint32(w.bits))
		w.bits >>= 32
		w.n -= 32
	}
}

// writeCode 按最高有效位优先写出一个 n 位的规范前缀码；码字本身不含长度
// 信息，长度由所属码表另行描述。
//
// writeCode writes an n-bit canonical prefix code, most significant bit first;
// the code word carries no length of its own, the length comes from the code
// table it belongs to.
func (w *bitWriter) writeCode(code uint32, n uint32) {
	if n == 0 {
		return
	}
	// 规范码字按最高有效位优先写出，而位写入器按最低有效位优先：把低 n 位
	// 反转后一次写入，省掉逐位调用。
	// A canonical code is written most significant bit first while the writer
	// is least significant bit first: reverse the low n bits and write them in
	// one call instead of one call per bit.
	w.writeBits(bits.Reverse32(code)>>(32-n), uint(n))
}

// bitPos 返回迄今为止写出的比特总数（含尚未凑满一个字节的余位）。
//
// bitPos returns the number of bits written so far, including the trailing
// bits that do not yet fill a byte.
func (w *bitWriter) bitPos() int {
	return len(w.buf)*8 + int(w.n)
}

// writerState 保存 bitWriter 的状态，让编码器可以试写一段再回退。
//
// writerState saves the state of a bitWriter so the encoder can try a section and
// roll it back.
type writerState struct {
	bufLen int
	bits   uint64
	n      uint
}

// pos 返回该状态对应的比特位置。
//
// pos returns the bit position of the state.
func (s writerState) pos() int { return s.bufLen*8 + int(s.n) }

// mark 记录当前写入位置。/ mark records the current write position.
func (w *bitWriter) mark() writerState {
	return writerState{bufLen: len(w.buf), bits: w.bits, n: w.n}
}

// restore 回退到 mark 记录的位置，之后写入的内容覆盖旧数据。
// restore returns to a mark; later writes overwrite the discarded bits.
func (w *bitWriter) restore(s writerState) {
	w.buf = w.buf[:s.bufLen]
	w.bits = s.bits
	w.n = s.n
}

// finish 把末尾不足一个字节的余位补零成整字节，并返回输出缓冲区。
//
// finish zero-pads the trailing partial byte and returns the output buffer.
func (w *bitWriter) finish() []byte {
	// writeBits 可能留下最多 31 位未刷写，按字节补齐到字节边界。
	// writeBits may leave up to 31 bits unflushed; pad them up to a byte
	// boundary.
	for w.n > 0 {
		w.buf = append(w.buf, byte(w.bits))
		w.bits >>= 8
		if w.n >= 8 {
			w.n -= 8
		} else {
			w.n = 0
		}
	}
	return w.buf
}
