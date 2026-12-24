package simple_webp

import (
	"image"
	"image/color"

	"github.com/pkg/errors"
)

// defaultMaxTotalPixels 限制一次 Frames 调用返回的全部帧像素总数（画布像素 ×
// 帧数）：1<<27 个像素对应 512 MB 的 NRGBA 缓冲，与单张图的预算一致。
//
// defaultMaxTotalPixels bounds the pixels of every frame returned by one Frames
// call (canvas pixels times frame count): 1<<27 pixels is 512 MB of NRGBA
// buffers, the same budget as a single image.
const defaultMaxTotalPixels = 1 << 27

// FrameOptions 调节动图解码。
//
// FrameOptions tunes animation decoding.
type FrameOptions struct {
	// MaxPixels 拒绝画布像素数超过该值的动画，0 表示 defaultMaxPixels。
	// 画布尺寸来自 VP8X，可能远大于实际帧，所以它必须单独受预算约束。
	//
	// MaxPixels rejects animations whose canvas is larger; 0 uses
	// defaultMaxPixels. The canvas comes from VP8X and can be far larger than
	// the frames themselves, so it needs a budget of its own.
	MaxPixels int
	// MaxTotalPixels 拒绝画布像素 × 帧数超过该值的动画，0 表示
	// defaultMaxTotalPixels。Frames 会一次性返回全部帧，总量必须有上限。
	//
	// MaxTotalPixels rejects animations whose canvas times frame count exceeds
	// it; 0 uses defaultMaxTotalPixels. Frames returns every frame at once, so
	// the total has to be bounded.
	MaxTotalPixels int
}

// AnimationInfo 描述一段动画的画布参数与帧数，不涉及像素解码。
//
// AnimationInfo describes the canvas parameters and the frame count of an
// animation without decoding any pixels.
type AnimationInfo struct {
	// Width、Height 是画布的像素尺寸。/ Width and Height are the canvas size in pixels.
	Width, Height int
	// BackgroundColor 是 ANIM 声明的背景色（straight alpha）。
	// BackgroundColor is the background colour ANIM declares (straight alpha).
	BackgroundColor color.NRGBA
	// LoopCount 是最后一帧之后的循环次数，0 表示无限循环。
	// LoopCount is how often playback repeats after the last frame; 0 loops forever.
	LoopCount uint16
	// FrameCount 是 ANMF 帧的数量。/ FrameCount is the number of ANMF frames.
	FrameCount int
}

// FrameInfo 描述动画中一帧的容器元数据与码流位置，不涉及像素解码。
//
// FrameInfo describes one animation frame's container metadata and bitstream
// location without decoding any pixels.
type FrameInfo struct {
	// X、Y 是帧左上角在画布上的坐标。/ X and Y are the frame's top-left position on the canvas.
	X, Y int
	// Width、Height 是帧尺寸。/ Width and Height are the frame size.
	Width, Height int
	// Duration 是本帧的显示时长（毫秒）。/ Duration is the display duration in milliseconds.
	Duration int
	// Blend、Dispose 与 ANMF 帧头中的混合、清理标志一致。
	// Blend and Dispose mirror the blend and disposal flags of the ANMF header.
	Blend, Dispose bool
	// Lossless 为 true 表示帧码流是 VP8L，否则是 VP8。
	// Lossless is true when the frame carries a VP8L bitstream, false for VP8.
	Lossless bool
	// HasAlpha 为 true 表示帧里可能有透明像素：带独立的 ALPH 平面，或者
	// VP8L 码流的 alpha_is_used 位已置起。
	//
	// HasAlpha reports whether the frame can contain transparent pixels: it
	// carries a separate ALPH plane or its VP8L bitstream has the alpha_is_used
	// flag set.
	HasAlpha bool
	// DataOffset、DataLength 定位帧的 VP8/VP8L 载荷：DataOffset 是从 WebP 流
	// 开头数起的绝对字节偏移（指向载荷首字节，不含 8 字节 chunk 头），
	// DataLength 是载荷字节数。解析后追加的帧没有流内位置，偏移为 0。
	//
	// DataOffset and DataLength locate the frame's VP8/VP8L payload:
	// DataOffset is the absolute byte offset from the start of the WebP
	// stream to the first payload byte (after the 8 byte chunk header) and
	// DataLength is the payload length. A frame appended after parsing has no
	// position in the parsed stream, so its offset is zero.
	DataOffset int64
	DataLength int
	// AlphaOffset、AlphaLength 以同样的口径定位独立的 ALPH 载荷；没有 ALPH
	// 时为 0。VP8L 的 alpha 在码流内部，没有单独的 ALPH 载荷。
	//
	// AlphaOffset and AlphaLength locate a separate ALPH payload the same way;
	// both are zero when there is none. A VP8L bitstream carries its alpha
	// inside the bitstream and has no separate ALPH payload.
	AlphaOffset int64
	AlphaLength int
}

// frameLimits 校验动画标志、画布与「画布 × 帧数」预算，返回调用方
// 预算与画布像素数的较小值；decodeAnimationFrame 会再把它收紧到
// 帧头声明的像素数。超限返回 ErrImageTooLarge，任何像素缓冲都不会
// 被分配；调用方必须持有读锁。
//
// frameLimits checks the animation flag, the canvas and the canvas-times-frames
// budgets and returns the smaller of the caller's budget and the canvas pixels;
// decodeAnimationFrame tightens that further to the frame header's pixels.
// Exceeding a budget returns ErrImageTooLarge before any pixel buffer is
// allocated; the caller must hold the read lock.
func (w *Webp) frameLimits(opt FrameOptions, frames int) (int, error) {
	if !w.HasAnimation || len(w.ANMFs) == 0 {
		return 0, errors.New("webp: not an animated file")
	}
	maxPixels := opt.MaxPixels
	if maxPixels <= 0 {
		maxPixels = defaultMaxPixels
	}
	if w.Width <= 0 || w.Height <= 0 {
		return 0, errors.Errorf("webp: bad canvas size %dx%d", w.Width, w.Height)
	}
	canvasPixels := int64(w.Width) * int64(w.Height)
	if canvasPixels > int64(maxPixels) {
		return 0, errors.Wrapf(ErrImageTooLarge, "%dx%d canvas", w.Width, w.Height)
	}
	maxTotal := opt.MaxTotalPixels
	if maxTotal <= 0 {
		maxTotal = defaultMaxTotalPixels
	}
	if canvasPixels*int64(frames) > int64(maxTotal) {
		return 0, errors.Wrapf(ErrImageTooLarge, "%dx%d canvas x %d frames", w.Width, w.Height, frames)
	}
	if canvasPixels < int64(maxPixels) {
		maxPixels = int(canvasPixels)
	}
	return maxPixels, nil
}

// Frames 逐帧解码动图，返回按画布尺寸合成的各帧（NRGBA）及其显示时长
// （毫秒）。maxPixels 像素预算同时约束画布尺寸与单帧解码规模，0 表示
// defaultMaxPixels；等价于 FramesWith(FrameOptions{MaxPixels: maxPixels})。
//
// Frames decodes every frame of an animated file and returns the composited
// frames at canvas size together with their display duration in milliseconds.
// The maxPixels budget caps both the canvas size and the per-frame decoding
// size; 0 means defaultMaxPixels. It is FramesWith(FrameOptions{MaxPixels:
// maxPixels}).
func (w *Webp) Frames(maxPixels int) ([]*image.NRGBA, []int, error) {
	return w.FramesWith(FrameOptions{MaxPixels: maxPixels})
}

// FramesWith 按给定选项逐帧解码动图，见 Frames。每帧先解码为静止图像再混合到
// 画布上，随后克隆整块画布作为输出帧；画布尺寸与「画布 × 帧数」的总量都会在
// 分配像素缓冲之前按预算预检，超限返回 ErrImageTooLarge。
//
// FramesWith decodes an animated file frame by frame with the given options,
// see Frames. Each frame is decoded as a still image, blended onto the canvas,
// and the whole canvas is then cloned as the output frame. The canvas size and
// the canvas-times-frames total are checked against the budget before any pixel
// buffer is allocated; exceeding it returns ErrImageTooLarge.
func (w *Webp) FramesWith(opt FrameOptions) ([]*image.NRGBA, []int, error) {
	w.RLock()
	defer w.RUnlock()
	maxPixels, err := w.frameLimits(opt, len(w.ANMFs))
	if err != nil {
		return nil, nil, err
	}

	canvas := image.NewNRGBA(image.Rect(0, 0, w.Width, w.Height))
	frames := make([]*image.NRGBA, 0, len(w.ANMFs))
	durations := make([]int, 0, len(w.ANMFs))

	for _, f := range w.ANMFs {
		img, err := w.decodeAnimationFrame(f, maxPixels)
		if err != nil {
			return nil, nil, errors.Wrapf(err, "webp: frame at %d,%d", f.X, f.Y)
		}
		blendFrame(canvas, img, f)
		frames = append(frames, cloneNRGBA(canvas))
		durations = append(durations, f.Duration)
		if f.Dispose {
			bg := uint32(0)
			if w.ANIM != nil {
				bg = w.ANIM.BackgroundColor
			}
			clearFrame(canvas, f, bg)
		}
	}
	return frames, durations, nil
}

// FrameAt 只解码并返回第 i 帧（0 起）及其显示时长。覆盖整块画布且不混合的
// 帧是自足的，只解码该帧本身；需要前面帧的帧按顺序合成到第 i 帧，中间帧不
// 克隆，因此内存只需要一块画布，而不是「帧数 × 画布」。像素预算与 FramesWith
// 相同，总量按 i+1 帧计算；i 越界返回错误。
//
// FrameAt decodes and returns only frame i (zero based) and its display
// duration. A frame that covers the whole canvas without blending is
// self-contained, so only that frame is decoded; frames that depend on earlier
// ones are composited sequentially up to i without cloning the intermediate
// frames, so one canvas is enough instead of frames times canvas. The budgets
// are the ones of FramesWith, with the total counted over i+1 frames; an
// out-of-range index is an error.
func (w *Webp) FrameAt(i int, opt FrameOptions) (*image.NRGBA, int, error) {
	w.RLock()
	defer w.RUnlock()
	return w.frameAtLocked(i, opt, i+1)
}

// frameAtLocked 是持有读锁的 frameAt 实现，totalFrames 是该调用计入
// MaxTotalPixels 的帧数。整块画布且不混合的帧直接解码返回；其余帧
// 按顺序合成。每帧的位流尺寸必须先与帧头声明一致，且解码预算取
// 调用方预算、画布与帧头声明三者的最小值。
//
// frameAtLocked is frameAt with the read lock held; totalFrames is the frame
// count charged against MaxTotalPixels. A frame that covers the whole canvas
// and does not blend is decoded and returned directly; other frames go through
// sequential compositing. Every frame's bitstream dimensions must first match
// its ANMF header, and its decode budget is the smallest of the caller budget,
// the canvas and the frame header.
func (w *Webp) frameAtLocked(i int, opt FrameOptions, totalFrames int) (*image.NRGBA, int, error) {
	if i < 0 || i >= len(w.ANMFs) {
		return nil, 0, errors.Errorf("webp: frame %d out of range (%d frames)", i, len(w.ANMFs))
	}
	maxPixels, err := w.frameLimits(opt, totalFrames)
	if err != nil {
		return nil, 0, err
	}
	f := w.ANMFs[i]
	if frameReplacesCanvas(w, f) {
		img, err := w.decodeAnimationFrame(f, maxPixels)
		if err != nil {
			return nil, 0, errors.Wrapf(err, "webp: frame at %d,%d", f.X, f.Y)
		}
		return img, f.Duration, nil
	}
	return w.compositeFrameAt(i, maxPixels)
}

// compositeFrameAt 从第 0 帧顺序合成到第 i 帧，返回合成后的第 i 帧与时长。
//
// compositeFrameAt composites frames 0 through i in order and returns the
// composited frame i and its duration.
func (w *Webp) compositeFrameAt(i, maxPixels int) (*image.NRGBA, int, error) {
	canvas := image.NewNRGBA(image.Rect(0, 0, w.Width, w.Height))
	for n := 0; n <= i; n++ {
		f := w.ANMFs[n]
		img, err := w.decodeAnimationFrame(f, maxPixels)
		if err != nil {
			return nil, 0, errors.Wrapf(err, "webp: frame at %d,%d", f.X, f.Y)
		}
		blendFrame(canvas, img, f)
		if n == i {
			return cloneNRGBA(canvas), f.Duration, nil
		}
		if f.Dispose {
			bg := uint32(0)
			if w.ANIM != nil {
				bg = w.ANIM.BackgroundColor
			}
			clearFrame(canvas, f, bg)
		}
	}
	return nil, 0, errors.Errorf("webp: frame %d out of range (%d frames)", i, len(w.ANMFs))
}

// decodeAnimationFrame 在分配像素缓冲之前校验 ANMF 帧头与位流尺寸，
// 并把交给子解码器的像素预算收紧到帧头声明的宽高。位流尺寸必须与
// 帧头一致；即使帧头矩形超出画布或预算，也不会先解码再裁剪。错误
// 返回 ErrImageTooLarge 时不会分配像素缓冲。
//
// decodeAnimationFrame checks the ANMF header against the bitstream dimensions
// before allocating pixel buffers and tightens the sub-decoder budget to the
// declared frame size. The bitstream dimensions must match the frame header;
// even a frame rectangle outside the canvas or over budget is refused before
// decoding instead of being decoded and clipped. Errors wrapped from
// ErrImageTooLarge leave no pixel buffer allocated.
func (w *Webp) decodeAnimationFrame(f *ANMF, maxPixels int) (*image.NRGBA, error) {
	var lossy *VP8
	var lossless *VP8L
	switch {
	case f.VP8 != nil && f.VP8L != nil:
		return nil, errors.New("webp: frame carries both VP8 and VP8L bitstreams")
	case f.VP8L != nil:
		lossless = f.VP8L
		if lossless.Width != f.Width || lossless.Height != f.Height {
			return nil, errors.Errorf("webp: frame bitstream is %dx%d, frame header says %dx%d",
				lossless.Width, lossless.Height, f.Width, f.Height)
		}
	case f.VP8 != nil:
		lossy = f.VP8
		if lossy.Width != f.Width || lossy.Height != f.Height {
			return nil, errors.Errorf("webp: frame bitstream is %dx%d, frame header says %dx%d",
				lossy.Width, lossy.Height, f.Width, f.Height)
		}
	default:
		return nil, errors.New("webp: no image data")
	}
	if f.Width <= 0 || f.Height <= 0 {
		return nil, errors.Errorf("webp: bad frame size %dx%d", f.Width, f.Height)
	}
	framePixels := int64(f.Width) * int64(f.Height)
	if maxPixels <= 0 || framePixels > int64(maxPixels) {
		return nil, errors.Wrapf(ErrImageTooLarge, "%dx%d frame exceeds the %d pixel budget", f.Width, f.Height, maxPixels)
	}
	img, err := w.decodeStill(lossy, lossless, f.ALPH, int(framePixels))
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Min.X != 0 || b.Min.Y != 0 || b.Dx() != f.Width || b.Dy() != f.Height {
		return nil, errors.Errorf("webp: decoded frame is %dx%d, frame header says %dx%d",
			b.Dx(), b.Dy(), f.Width, f.Height)
	}
	return img, nil
}

// frameReplacesCanvas 报告第 i 帧是否覆盖整块画布且不混合：这样的帧直接
// 决定整块画布的像素，不依赖前面任何一帧。
//
// frameReplacesCanvas reports whether a frame covers the whole canvas and does
// not blend: such a frame determines every canvas pixel on its own and does not
// depend on any earlier frame.
func frameReplacesCanvas(w *Webp, f *ANMF) bool {
	return f.X == 0 && f.Y == 0 && f.Width == w.Width && f.Height == w.Height && !f.Blend
}

// FrameIndex 返回动画每一帧的元数据与码流位置，不解码任何像素；非动画文件
// 返回错误。偏移量以解析时的 WebP 流为基准；解析后追加的帧没有流内位置，
// 偏移报告为 0，需要新偏移时重新解析序列化后的文件。
//
// FrameIndex returns the metadata and bitstream location of every animation
// frame without decoding any pixels; a non-animated file is an error. Offsets
// are relative to the WebP stream as parsed; frames appended after parsing
// have no position in that stream and report a zero offset, so re-parse the
// serialized file when fresh offsets are needed.
func (w *Webp) FrameIndex() ([]FrameInfo, error) {
	w.RLock()
	defer w.RUnlock()
	if !w.HasAnimation || len(w.ANMFs) == 0 {
		return nil, errors.New("webp: not an animated file")
	}
	index := make([]FrameInfo, len(w.ANMFs))
	for i, f := range w.ANMFs {
		info := FrameInfo{
			X:        f.X,
			Y:        f.Y,
			Width:    f.Width,
			Height:   f.Height,
			Duration: f.Duration,
			Blend:    f.Blend,
			Dispose:  f.Dispose,
			Lossless: f.VP8L != nil,
			HasAlpha: f.ALPH != nil || (f.VP8L != nil && f.VP8L.AlphaUsed),
		}
		if base, ok := w.frameOffsets[f]; ok {
			alphaRel, imageRel, alphaLen, imageLen := frameDataLocations(f)
			if f.ALPH != nil && alphaRel >= 0 {
				info.AlphaOffset = base + int64(alphaRel)
				info.AlphaLength = alphaLen
			}
			if imageRel >= 0 {
				info.DataOffset = base + int64(imageRel)
				info.DataLength = imageLen
			}
		}
		if info.DataLength == 0 {
			switch {
			case f.VP8L != nil:
				info.DataLength = len(f.VP8L.Data)
			case f.VP8 != nil:
				info.DataLength = len(f.VP8.Data)
			}
		}
		if info.AlphaLength == 0 && f.ALPH != nil {
			info.AlphaLength = len(f.ALPH.Data) + 1
		}
		index[i] = info
	}
	return index, nil
}

// frameDataLocations 扫描帧头之后的子 chunk，返回 ALPH 与图像码流载荷在
// ANMF 载荷内的相对偏移与长度；没有对应子 chunk 时偏移为 -1。子 chunk 的
// 顺序就是解析时的文件顺序。
//
// frameDataLocations scans the sub-chunks behind the frame header and returns
// the offsets and lengths of the ALPH and image bitstream payloads relative to
// the start of the ANMF payload; an absent sub-chunk has offset -1. The
// sub-chunk order is the file order recorded while parsing.
func frameDataLocations(f *ANMF) (alphaRel, imageRel, alphaLen, imageLen int) {
	alphaRel, imageRel = -1, -1
	off := 16
	for _, sub := range f.subs {
		switch sub.name {
		case ALPHChunk:
			alphaRel = off + 8
			alphaLen = len(sub.data)
		case VP8Chunk, VP8LChunk:
			imageRel = off + 8
			imageLen = len(sub.data)
		}
		off += chunkSize(len(sub.data))
	}
	return
}

// AnimationInfo 返回动画的画布尺寸、背景色、循环次数与帧数；非动画文件返回错误。
//
// AnimationInfo returns the canvas size, background colour, loop count and frame
// count of the animation; a non-animated file is an error.
func (w *Webp) AnimationInfo() (AnimationInfo, error) {
	w.RLock()
	defer w.RUnlock()
	if !w.HasAnimation || len(w.ANMFs) == 0 {
		return AnimationInfo{}, errors.New("webp: not an animated file")
	}
	info := AnimationInfo{
		Width:      w.Width,
		Height:     w.Height,
		FrameCount: len(w.ANMFs),
	}
	if w.ANIM != nil {
		bg := w.ANIM.BackgroundColor
		info.BackgroundColor = color.NRGBA{
			R: byte(bg >> 16),
			G: byte(bg >> 8),
			B: byte(bg),
			A: byte(bg >> 24),
		}
		info.LoopCount = w.ANIM.LoopCount
	}
	return info, nil
}

// blendFrame 按 ANMF 中的偏移把一帧合成到画布上：超出画布边界的像素被裁掉；
// f.Blend 为 false 时直接覆盖（不混合），为 true 时按 straight alpha 做
// source-over 混合。
//
// blendFrame composites one frame onto the canvas at its ANMF offset: pixels
// outside the canvas are clipped away. When f.Blend is false the pixels are
// copied verbatim (no blending); when true they are composited with a
// straight-alpha source-over blend.
func blendFrame(canvas, frame *image.NRGBA, f *ANMF) {
	cw, ch := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	fw := frame.Bounds().Dx()
	fh := frame.Bounds().Dy()
	for y := 0; y < fh; y++ {
		cy := f.Y + y
		if cy < 0 || cy >= ch {
			continue
		}
		for x := 0; x < fw; x++ {
			cx := f.X + x
			if cx < 0 || cx >= cw {
				continue
			}
			src := frame.Pix[y*frame.Stride+x*4:]
			dst := canvas.Pix[cy*canvas.Stride+cx*4:]
			if !f.Blend {
				copy(dst[:4], src[:4])
				continue
			}
			blendPixel(dst, src)
		}
	}
}

// blendPixel 就地执行 straight alpha 的 source-over 合成：dst = src over dst。
// sa==255 时整像素直接覆盖；sa==0 时保留目标像素；结果 alpha 为 0 时把
// RGB 一并清零，避免残留脏色。
//
// blendPixel performs an in-place straight-alpha source-over composite:
// dst = src over dst. When sa==255 the destination pixel is overwritten
// outright; when sa==0 it is kept; if the resulting alpha is 0 the RGB
// channels are zeroed too, so no stale color is left behind.
func blendPixel(dst, src []byte) {
	sa := int(src[3])
	if sa == 255 {
		copy(dst[:4], src[:4])
		return
	}
	if sa == 0 {
		return
	}
	da := int(dst[3])
	// 输出 alpha = sa + da * (1 - sa)
	// out alpha = sa + da * (1 - sa)
	outA := sa + da*(255-sa)/255
	if outA == 0 {
		dst[0], dst[1], dst[2], dst[3] = 0, 0, 0, 0
		return
	}
	for c := 0; c < 3; c++ {
		sc := int(src[c])
		dc := int(dst[c])
		// 先按预乘 alpha 求和，再除以输出 alpha 转回 straight alpha
		// premultiplied sum, then back to straight alpha
		v := (sc*sa + dc*da*(255-sa)/255) / outA
		if v > 255 {
			v = 255
		}
		dst[c] = byte(v)
	}
	dst[3] = byte(outA)
}

// clearFrame 按 "dispose to background" 处置方式，把帧矩形区域重置为
// 背景色（ARGB 打包，a 在最高字节）。与混合一样，越界的像素会被裁掉。
//
// clearFrame resets the frame rectangle to the background color, as the
// "dispose to background" disposal method requires. The background is packed
// ARGB (alpha in the top byte); out-of-bounds pixels are clipped just like in
// blending.
func clearFrame(canvas *image.NRGBA, f *ANMF, bg uint32) {
	r := byte(bg >> 16)
	g := byte(bg >> 8)
	b := byte(bg)
	a := byte(bg >> 24)
	cw, ch := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	for y := 0; y < f.Height; y++ {
		cy := f.Y + y
		if cy < 0 || cy >= ch {
			continue
		}
		for x := 0; x < f.Width; x++ {
			cx := f.X + x
			if cx < 0 || cx >= cw {
				continue
			}
			off := cy*canvas.Stride + cx*4
			canvas.Pix[off], canvas.Pix[off+1], canvas.Pix[off+2], canvas.Pix[off+3] = r, g, b, a
		}
	}
}

// cloneNRGBA 返回与 src 同边界的新图像，像素内容整块拷贝，
// 调用方随后修改 src 不会影响返回值。
//
// cloneNRGBA returns a new image with the same bounds as src and a full pixel
// copy, so later mutation of src never affects the returned value.
func cloneNRGBA(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}
