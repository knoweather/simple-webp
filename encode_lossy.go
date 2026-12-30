package simple_webp

import (
	"image"

	"image/draw"
	"io"

	"github.com/pkg/errors"

	"github.com/knoweather/simple-webp/internal/vp8"
)

// LossyOptions 调节有损（VP8）编码器的行为。
//
// LossyOptions tunes the lossy (VP8) encoder.
type LossyOptions struct {
	// Quality 取 0（体积最小）到 100（质量最高）；超出 0..100 返回错误，不静默钳制。
	// 零值默认等同于 75，除非 QualityZero 为 true。
	//
	// Quality runs from 0 (smallest) to 100 (best); a value outside 0..100
	// returns an error instead of being silently clamped. The zero value means
	// the default 75 unless QualityZero is set.
	Quality int
	// QualityZero 让 Quality 的零值表示「质量 0」而不是默认的 75。
	// 不设置时保持旧语义：Quality == 0 等于默认质量。
	//
	// QualityZero makes the zero value of Quality mean quality 0 instead of
	// the default 75. When it is false the old meaning stays: Quality == 0
	// selects the default quality.
	QualityZero bool
	// ICCP 是内嵌的 ICC 色彩配置原始字节；非空时写出带标志位的 VP8X 与 ICCP。
	//
	// ICCP is the embedded ICC profile; when it is non-empty a flagged VP8X and
	// an ICCP chunk are written.
	ICCP []byte
	// EXIF 是内嵌的 EXIF 元数据原始字节；非空时写出带标志位的 VP8X 与 EXIF。
	//
	// EXIF is the embedded EXIF metadata; when it is non-empty a flagged VP8X
	// and an EXIF chunk are written.
	EXIF []byte
	// XMP 是内嵌的 XMP 元数据原始字节；非空时写出带标志位的 VP8X 与 XMP。
	//
	// XMP is the embedded XMP metadata; when it is non-empty a flagged VP8X and
	// an XMP chunk are written.
	XMP []byte
	// AlphaFilter 选择 ALPH 的行滤波方式：0 不滤波（默认）、1 水平、2 垂直、
	// 3 梯度；其它值返回错误。滤波只影响 alpha 的压缩率，不改变像素值。
	//
	// AlphaFilter selects the ALPH row filter: 0 none (the default), 1
	// horizontal, 2 vertical, 3 gradient; any other value is an error. The
	// filter changes only the compressed size, never the alpha values.
	AlphaFilter uint8
	// AlphaUncompressed 为 true 时 alpha 平面按 C=0 原样存储；默认按 C=1 用
	// VP8L 无损压缩。两种方式都不量化 alpha。
	//
	// AlphaUncompressed stores the alpha plane verbatim (C=0); by default it is
	// compressed losslessly with VP8L (C=1). Neither mode quantises the alpha.
	AlphaUncompressed bool
	// FilterLevel 是 VP8 环路滤波强度 1..63；0（默认）按质量自动选择，
	// -1 关闭滤波。强度越大块效应越弱，细节也更软。
	//
	// FilterLevel is the VP8 loop filter strength, 1..63. Zero (the default)
	// derives it from the quality, -1 disables the filter. A stronger filter
	// removes more blocking and softens detail.
	FilterLevel int
	// SimpleFilter 为 true 时用简单滤波（只处理亮度边缘），否则用普通滤波。
	//
	// SimpleFilter selects the simple filter (luma edges only).
	SimpleFilter bool
	// Sharpness 是环路滤波的锐度 0..7；与 cwebp -sharpness 一样，0 最锐、
	// 7 最不锐（滤波限制的门槛越高，实际滤波越少），超出范围返回错误。
	// 只有 FilterLevel > 0 打开滤波时才有可见效果。
	//
	// Sharpness is the loop-filter sharpness, 0..7. As with cwebp -sharpness,
	// 0 is the sharpest and 7 the least sharp; an out-of-range value returns an
	// error. It has no visible effect unless FilterLevel enables filtering.
	Sharpness int
	// TargetBytes 打开码率控制：在质量 0..100 之间二分，取最接近该体积的编码
	// 结果（只对 VP8 码流生效，alpha 与元数据不计入）。0 表示按 Quality 编码。
	//
	// TargetBytes enables rate control: the quality is bisected over 0..100 and the
	// encode closest to that size wins (it covers the VP8 bitstream only, alpha
	// and metadata are not counted). 0 encodes at Quality.
	TargetBytes int
	// Segment 打开逐段量化：按宏块活动度把帧分成四段，平坦区域用更粗的
	// 量化、繁忙区域保持基础量化。编码器会同时试一遍不分段的版本并只保留
	// 更小的，体积不会大于关闭时。默认关闭。
	//
	// Segment enables per-segment quantization: the frame is split into four
	// segments by macroblock activity, flat regions getting a coarser
	// quantizer while busy ones keep the base. The encoder also tries one
	// unsegmented pass and keeps the smaller stream, so the size never grows
	// over having it off. It is off by default.
	Segment bool
}

// defaultLossyQuality 是未指定质量时使用的取值。
//
// defaultLossyQuality is used when no quality is given.
const defaultLossyQuality = 75

// EncodeLossy 把 m 编码为有损 WebP 文件并写入 w。
//
// EncodeLossy writes m as a lossy WebP file.
func EncodeLossy(w io.Writer, m image.Image, opt *LossyOptions) error {
	data, err := EncodeLossyBytes(m, opt)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// lossyVP8Options 把 LossyOptions 解析成内部 VP8 编码选项，并把目标体积单列
// 出来。静态图与动画帧共用这份解析，避免一边改了默认值另一边没跟上。
//
// lossyVP8Options resolves LossyOptions into the internal VP8 options and
// separates the target size. Still images and animation frames share this
// parsing so a default changed in one path cannot be missed in the other.
func lossyVP8Options(opt *LossyOptions) (vp8.Options, int, error) {
	quality := defaultLossyQuality
	filterLevel := -1 // 默认按质量自动 / derive the filter strength from quality
	var simpleFilter, segment bool
	var sharpness, targetBytes int
	if opt != nil {
		if opt.QualityZero {
			quality = opt.Quality
		} else if opt.Quality != 0 {
			quality = opt.Quality
		}
		filterLevel = opt.FilterLevel
		if filterLevel == 0 {
			filterLevel = -1
		}
		simpleFilter = opt.SimpleFilter
		sharpness = opt.Sharpness
		segment = opt.Segment
		targetBytes = opt.TargetBytes
	}
	if quality < 0 || quality > 100 {
		return vp8.Options{}, 0, errors.Errorf("webp: quality %d out of range 0..100", quality)
	}
	if filterLevel < -1 || filterLevel > 63 {
		return vp8.Options{}, 0, errors.Errorf("webp: filter level %d out of range -1..63", filterLevel)
	}
	if sharpness < 0 || sharpness > 7 {
		return vp8.Options{}, 0, errors.Errorf("webp: sharpness %d out of range 0..7", sharpness)
	}
	if targetBytes < 0 {
		return vp8.Options{}, 0, errors.Errorf("webp: target size %d must not be negative", targetBytes)
	}
	return vp8.Options{
		Quality:      quality,
		FilterLevel:  filterLevel,
		SimpleFilter: simpleFilter,
		Sharpness:    sharpness,
		Segment:      segment,
	}, targetBytes, nil
}

// EncodeLossyBytes 把 m 编码为完整的有损 WebP 文件并保留在内存中返回。
// 非空的 ICCP/EXIF/XMP 直接随文件写出；三者都为空时输出仍是不带 VP8X 的简单容器。
//
// 带透明度的输入写成扩展格式：VP8X（Alpha 位）+ ALPH + VP8，alpha 平面无损
// 压缩（或按 AlphaUncompressed 原样存储），完全不透明的输入仍走简单格式。
//
// EncodeLossyBytes encodes m as a lossy WebP file held in memory. Non-empty
// ICCP/EXIF/XMP are written straight into the file; when all three are empty
// the output is still the simple container without a VP8X chunk.
//
// An input with transparency is written in the extended format: VP8X (alpha
// flag) + ALPH + VP8, with the alpha plane compressed losslessly (or stored
// verbatim with AlphaUncompressed); a fully opaque input still uses the simple
// format.
//
// A Quality outside 0..100 returns an error rather than being clamped.
func EncodeLossyBytes(m image.Image, opt *LossyOptions) ([]byte, error) {
	if m == nil {
		return nil, errors.New("webp: nil image")
	}
	b := m.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, errors.New("webp: empty image")
	}
	vp8Opt, targetBytes, err := lossyVP8Options(opt)
	if err != nil {
		return nil, err
	}
	var iccp, exif, xmp []byte
	var alphaFilter uint8
	var alphaUncompressed bool
	if opt != nil {
		iccp, exif, xmp = opt.ICCP, opt.EXIF, opt.XMP
		alphaFilter = opt.AlphaFilter
		alphaUncompressed = opt.AlphaUncompressed
	}
	if alphaFilter > ALPHFilterGradient {
		return nil, errors.Errorf("webp: unsupported alpha filter %d", alphaFilter)
	}

	ycc := imageToYCbCr420(m)
	var payload []byte
	if targetBytes > 0 {
		payload, err = vp8.EncodeToTarget(ycc, vp8Opt, targetBytes)
	} else {
		payload, err = vp8.EncodeWithOptions(ycc, vp8Opt)
	}
	if err != nil {
		return nil, errors.Wrap(err, "webp: vp8 encode")
	}

	var alpha []byte
	if plane, hasAlpha := alphaPlane(m); hasAlpha {
		alpha, err = encodeAlphaChunk(plane, b.Dx(), b.Dy(), alphaFilter, alphaUncompressed)
		if err != nil {
			return nil, err
		}
	}

	chunks, err := encodeChunks(VP8Chunk, payload, b.Dx(), b.Dy(), iccp, exif, xmp, alpha)
	if err != nil {
		return nil, err
	}
	return marshalWebpFile(chunks)
}

// imageToYCbCr420 把任意 image.Image 转成 4:2:0 的 YCbCr：亮度逐像素取，色度
// 按 2x2 块平均。借助 image/draw 统一处理所有源布局。
//
// imageToYCbCr420 converts any image.Image into 4:2:0 YCbCr: luma per pixel and
// chroma averaged over each 2x2 block. image/draw normalises the source layout.
func imageToYCbCr420(m image.Image) *image.YCbCr {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	var src *image.NRGBA
	if n, ok := m.(*image.NRGBA); ok && n.Bounds() == image.Rect(0, 0, w, h) {
		src = n
	} else {
		src = image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(src, src.Bounds(), m, b.Min, draw.Src)
	}

	dst := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	if ycbcr420TryAVX2(src, dst, w, h) {
		return dst
	}
	for y := 0; y < h; y += 2 {
		ycbcr420ScalarRowPair(src, dst, 0, w, y)
	}
	return dst
}

// ycbcr420ScalarRowPair 把第 y 行与（存在时）第 y+1 行的 x∈[x0,x1) 像素
// 转换成 YCbCr 4:2:0 并写进 dst；x0 必须是偶数。
//
// ycbcr420ScalarRowPair converts row y and, when present, row y+1 for
// x in [x0, x1) into YCbCr 4:2:0 in dst; x0 must be even.
func ycbcr420ScalarRowPair(src *image.NRGBA, dst *image.YCbCr, x0, x1, y int) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	pix := src.Pix
	yOff := y * src.Stride
	yOff2 := y * dst.YStride
	yOffNext := yOff + src.Stride
	yOffNext2 := yOff2 + dst.YStride
	ci := (y / 2) * dst.CStride
	hasNextRow := y+1 < h
	for x := x0; x < x1; x += 2 {
		o := yOff + x*4
		y0, cb0, cr0 := rgbToYCbCrLimited(pix[o], pix[o+1], pix[o+2])
		dst.Y[yOff2+x] = y0
		if x+1 < w && hasNextRow {
			// 内点的 2x2 块全部走常量 4 的路径，省掉逐个像素的计数与
			// 运行时除法；累加顺序与原逐像素循环相同。
			//
			// Interior 2x2 blocks take the constant 4 path, dropping the
			// per pixel count and runtime division; the accumulation order
			// is the same as the original per pixel loop.
			y1, cb1, cr1 := rgbToYCbCrLimited(pix[o+4], pix[o+5], pix[o+6])
			dst.Y[yOff2+x+1] = y1
			o2 := yOffNext + x*4
			y2, cb2, cr2 := rgbToYCbCrLimited(pix[o2], pix[o2+1], pix[o2+2])
			dst.Y[yOffNext2+x] = y2
			y3, cb3, cr3 := rgbToYCbCrLimited(pix[o2+4], pix[o2+5], pix[o2+6])
			dst.Y[yOffNext2+x+1] = y3
			sumCb := int(cb0) + int(cb1) + int(cb2) + int(cb3)
			sumCr := int(cr0) + int(cr1) + int(cr2) + int(cr3)
			dst.Cb[ci+x/2] = uint8((sumCb + 2) >> 2)
			dst.Cr[ci+x/2] = uint8((sumCr + 2) >> 2)
			continue
		}
		sumCb, sumCr, n := int(cb0), int(cr0), 1
		if x+1 < w {
			o1 := o + 4
			y1, cb1, cr1 := rgbToYCbCrLimited(pix[o1], pix[o1+1], pix[o1+2])
			dst.Y[yOff2+x+1] = y1
			sumCb += int(cb1)
			sumCr += int(cr1)
			n++
		}
		if hasNextRow {
			o2 := yOffNext + x*4
			y2, cb2, cr2 := rgbToYCbCrLimited(pix[o2], pix[o2+1], pix[o2+2])
			dst.Y[yOffNext2+x] = y2
			sumCb += int(cb2)
			sumCr += int(cr2)
			n++
			if x+1 < w {
				o3 := o2 + 4
				y3, cb3, cr3 := rgbToYCbCrLimited(pix[o3], pix[o3+1], pix[o3+2])
				dst.Y[yOffNext2+x+1] = y3
				sumCb += int(cb3)
				sumCr += int(cr3)
				n++
			}
		}
		dst.Cb[ci+x/2] = uint8((sumCb + n/2) / n)
		dst.Cr[ci+x/2] = uint8((sumCr + n/2) / n)
	}
}

// rgbToYCbCrLimited 按 BT.601 的有限范围（亮度 16-235、色度 16-240）把 RGB 转成
// YCbCr，也就是 VP8 解码端使用的范围约定。
//
// rgbToYCbCrLimited converts RGB to YCbCr in the BT.601 limited range (luma
// 16-235, chroma 16-240), the range convention the VP8 decoder assumes.
func rgbToYCbCrLimited(r, g, b uint8) (uint8, uint8, uint8) {
	ri, gi, bi := int32(r), int32(g), int32(b)
	y := 16 + (16829*ri+33039*gi+6416*bi+(1<<15))>>16
	cb := 128 + (-9714*ri-19071*gi+28784*bi+(1<<15))>>16
	cr := 128 + (28784*ri-24103*gi-4681*bi+(1<<15))>>16
	return clampByte(y), clampByte(cb), clampByte(cr)
}

// clampByte 把整数钳制到 [0,255]。
//
// clampByte clamps an integer into [0,255].
func clampByte(v int32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
