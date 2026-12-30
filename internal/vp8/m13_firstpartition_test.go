package vp8

import (
	"bytes"
	"errors"
	"image"
	"testing"
)

// noiseYCbCrForTest 生成确定性伪随机噪声 YCbCr 图：噪声块预测很差，4x4 模式
// 位最多，容易把首分区顶到上限附近，用来触发重试与兜底。
//
// noiseYCbCrForTest builds a deterministic pseudo random noise YCbCr image: its
// blocks predict badly and carry the most 4x4 mode bits, so the first partition
// sits near the limit and triggers retries and the fallback.
func noiseYCbCrForTest(w, h int, seed uint32) *image.YCbCr {
	src := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	next := func() uint32 {
		seed = seed*1664525 + 1013904223
		return seed >> 16
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src.Y[y*src.YStride+x] = uint8(16 + next()%220)
		}
	}
	for y := 0; y < h/2; y++ {
		for x := 0; x < w/2; x++ {
			src.Cb[y*src.CStride+x] = uint8(16 + next()%220)
			src.Cr[y*src.CStride+x] = uint8(16 + next()%220)
		}
	}
	return src
}

// firstPartitionLenOf 从 VP8 帧标签读出首分区长度（19 位字段）。
//
// firstPartitionLenOf reads the first-partition length from the VP8 frame tag.
func firstPartitionLenOf(data []byte) int {
	tag := uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16
	return int(tag>>5) & maxFirstPartition
}

// TestFirstPartitionNoPenaltyIdentity 校验惩罚为零的第一次尝试与旧编码路径
// 逐字节相同：没超限的输入永远走 pen=0，重试机制不得改变原本合法的输出。
//
// TestFirstPartitionNoPenaltyIdentity checks that the first attempt with a zero
// penalty is byte identical to the old encoding path: inputs that never
// overflow always take pen=0, so the retry machinery must not change output
// that used to be legal.
func TestFirstPartitionNoPenaltyIdentity(t *testing.T) {
	src := noiseYCbCrForTest(256, 256, 7)
	s := frameSettings{quality: 90, filterLevel: autoFilterLevel(90)}
	got, err := encodePlan(src, s, segPlan{})
	if err != nil {
		t.Fatalf("encodePlan: %v", err)
	}
	want, err := EncodeWithOptions(src, Options{Quality: 90, FilterLevel: -1})
	if err != nil {
		t.Fatalf("EncodeWithOptions: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("pen=0 stream differs from EncodeWithOptions: %d vs %d bytes", len(got), len(want))
	}
	if hdr := firstPartitionLenOf(got); hdr <= 0 || hdr > maxFirstPartition {
		t.Fatalf("first partition length %d out of range", hdr)
	}
}

// TestFirstPartitionRetry 把上限调到无约束首分区之下，校验编码器逐级加大
// 模式位惩罚后产出首分区不超限、可解码且质量接近未受限码流的码流。
//
// TestFirstPartitionRetry sets the limit below the unconstrained first
// partition and checks that growing the mode-bit penalty yields a stream whose
// first partition fits, that decodes, and whose quality stays close to the
// unconstrained one.
func TestFirstPartitionRetry(t *testing.T) {
	src := noiseYCbCrForTest(512, 512, 11)
	s := frameSettings{quality: 90, filterLevel: autoFilterLevel(90)}
	e0, base, err := encodeAttempt(src, s, segPlan{}, 0, false)
	if err != nil {
		t.Fatalf("unconstrained: %v", err)
	}
	const limit = 5000
	if e0.firstPartitionLen <= limit {
		t.Fatalf("unconstrained first partition %d does not exceed %d, the test would not retry", e0.firstPartitionLen, limit)
	}
	baseImg, err := Decode(base)
	if err != nil {
		t.Fatalf("decode baseline: %v", err)
	}
	basePSNR := psnr(src, baseImg)

	limited := s
	limited.maxHdr = limit
	got, err := encodePlan(src, limited, segPlan{})
	if err != nil {
		t.Fatalf("limited encode: %v", err)
	}
	if hdr := firstPartitionLenOf(got); hdr > limit {
		t.Fatalf("first partition %d exceeds the limit %d", hdr, limit)
	}
	if len(got) > len(base)*101/100 {
		t.Fatalf("limited stream %d bytes grew over 1%% above the baseline %d", len(got), len(base))
	}
	img, err := Decode(got)
	if err != nil {
		t.Fatalf("decode limited: %v", err)
	}
	if gotPSNR := psnr(src, img); basePSNR-gotPSNR > 0.3 {
		t.Fatalf("limited psnr %.2f dB is more than 0.3 dB below the baseline %.2f dB", gotPSNR, basePSNR)
	}
}

// TestFirstPartitionRetrySegment 校验分段方案下首分区超限也走同样的重试，
// 重试后的码流仍带分段并正常解码。
//
// TestFirstPartitionRetrySegment checks that a segmented plan retries the same
// way when its first partition overflows, and that the retried stream keeps
// its segmentation and decodes.
func TestFirstPartitionRetrySegment(t *testing.T) {
	src := noiseYCbCrForTest(512, 512, 13)
	mbw, mbh := 32, 32
	plan := planSegments(src, mbw, mbh, quantIndex(90))
	if !plan.enabled {
		t.Fatal("q=90 refused to segment")
	}
	s := frameSettings{quality: 90, filterLevel: autoFilterLevel(90)}
	e0, base, err := encodeAttempt(src, s, plan, 0, false)
	if err != nil {
		t.Fatalf("unconstrained: %v", err)
	}
	const limit = 5000
	if e0.firstPartitionLen <= limit {
		t.Fatalf("unconstrained first partition %d does not exceed %d, the test would not retry", e0.firstPartitionLen, limit)
	}
	baseImg, err := Decode(base)
	if err != nil {
		t.Fatalf("decode baseline: %v", err)
	}
	basePSNR := psnr(src, baseImg)

	limited := s
	limited.maxHdr = limit
	got, err := encodePlan(src, limited, plan)
	if err != nil {
		t.Fatalf("limited encode: %v", err)
	}
	if hdr := firstPartitionLenOf(got); hdr > limit {
		t.Fatalf("first partition %d exceeds the limit %d", hdr, limit)
	}
	var d decoder
	if err := d.parseHeaders(got); err != nil {
		t.Fatalf("parse headers: %v", err)
	}
	if !d.seg.useSegment {
		t.Fatal("the retried segmented stream lost its segmentation")
	}
	img, err := Decode(got)
	if err != nil {
		t.Fatalf("decode limited: %v", err)
	}
	if gotPSNR := psnr(src, img); basePSNR-gotPSNR > 0.5 {
		t.Fatalf("limited psnr %.2f dB is more than 0.5 dB below the baseline %.2f dB", gotPSNR, basePSNR)
	}
}

// TestFirstPartitionForceDCFallback 把上限压到只容得下全 DC 兜底，校验兜底
// 码流可解码、首分区恰好落在上限内、头部不带分段与 skip 标志，且每个宏块
// 都写 Y16 DC 亮度模式与 DC 色度模式。
//
// TestFirstPartitionForceDCFallback squeezes the limit down to what only the
// DC-only fallback fits and checks that the fallback decodes, that its first
// partition sits within the limit, that the header carries neither segmentation
// nor a skip flag, and that every macroblock writes the Y16 DC luma mode and
// the DC chroma mode.
func TestFirstPartitionForceDCFallback(t *testing.T) {
	src := noiseYCbCrForTest(512, 512, 17)
	s := frameSettings{quality: 90, filterLevel: autoFilterLevel(90)}
	_, dcData, err := encodeAttempt(src, s, segPlan{}, 0, true)
	if err != nil {
		t.Fatalf("forceDC attempt: %v", err)
	}
	dcHdr := firstPartitionLenOf(dcData)

	// 限值正好是全 DC 兜底的长度：惩罚重试用完后只能落到兜底。
	// The limit is exactly the DC-only fallback's length: the penalty retries
	// all miss and the encoder has to fall back.
	limited := s
	limited.maxHdr = dcHdr
	got, err := encodePlan(src, limited, segPlan{})
	if err != nil {
		t.Fatalf("fallback encode: %v", err)
	}
	if hdr := firstPartitionLenOf(got); hdr != dcHdr || hdr > limited.maxHdr {
		t.Fatalf("first partition %d, want the fallback's %d within limit %d", hdr, dcHdr, limited.maxHdr)
	}
	if !bytes.Equal(got, dcData) {
		t.Fatalf("encodePlan output differs from the direct forceDC attempt (%d vs %d bytes)", len(got), len(dcData))
	}

	var d decoder
	if err := d.parseHeaders(got); err != nil {
		t.Fatalf("parse headers: %v", err)
	}
	if d.seg.useSegment {
		t.Fatal("the fallback stream carries segmentation")
	}
	if d.useSkipProb {
		t.Fatal("the fallback stream carries a skip probability")
	}
	mbw, mbh := (512+15)>>4, (512+15)>>4
	for mby := 0; mby < mbh; mby++ {
		for mbx := 0; mbx < mbw; mbx++ {
			if !d.fp.readBit(145) {
				t.Fatalf("macroblock %d,%d: not a Y16 macroblock", mbx, mby)
			}
			// writeY16Mode(predDC) = 位 156 取 0、位 163 取 0。
			if d.fp.readBit(156) || d.fp.readBit(163) {
				t.Fatalf("macroblock %d,%d: luma mode is not DC", mbx, mby)
			}
			// writeChromaMode(predDC) = 位 142 取 0。
			if d.fp.readBit(142) {
				t.Fatalf("macroblock %d,%d: chroma mode is not DC", mbx, mby)
			}
		}
	}
	if d.fp.eof {
		t.Fatal("the first partition ran out of bits while walking the macroblocks")
	}

	img, err := Decode(got)
	if err != nil {
		t.Fatalf("decode fallback: %v", err)
	}
	if gotPSNR := psnr(src, img); gotPSNR < 12 {
		t.Fatalf("fallback psnr %.2f dB below 12", gotPSNR)
	}
}

// TestFirstPartitionImpossible 校验限值连全 DC 兜底都放不下时返回包装过的
// ErrTooLarge，而不是 panic 或写出帧标签溢出的码流。
//
// TestFirstPartitionImpossible checks that a limit too small even for the
// DC-only fallback returns a wrapped ErrTooLarge instead of panicking or
// emitting a stream whose frame tag overflows.
func TestFirstPartitionImpossible(t *testing.T) {
	src := noiseYCbCrForTest(128, 128, 19)
	s := frameSettings{quality: 90, filterLevel: autoFilterLevel(90), maxHdr: 8}
	data, err := encodePlan(src, s, segPlan{})
	if err == nil {
		t.Fatalf("impossible limit accepted, produced %d bytes", len(data))
	}
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("error %v does not wrap ErrTooLarge", err)
	}
	if data != nil {
		t.Fatalf("error path returned %d bytes", len(data))
	}
}

// TestAllDCFirstPartitionBound 校验全 DC 兜底首分区的算术上界：16383² 帧
// （1024×1024 宏块）的兜底首分区必在帧标签 19 位字段之内，且若干实际尺寸
// 的兜底码流首分区不超过该上界。
//
// TestAllDCFirstPartitionBound checks the arithmetic upper bound of the DC-only
// fallback's first partition: a 16383^2 frame (1024x1024 macroblocks) fits
// inside the 19 bit frame-tag field, and the actual fallback streams of several
// sizes stay under the bound.
func TestAllDCFirstPartitionBound(t *testing.T) {
	// 帧标签的 19 位字段最大 524287：全 DC 兜底在最大画幅下仍有约 70 KB 余量。
	bound16383 := allDCFirstPartitionBound(1024, 1024)
	if bound16383 > maxFirstPartition {
		t.Fatalf("16383x16383 fallback bound %d exceeds the frame tag limit %d", bound16383, maxFirstPartition)
	}
	t.Logf("16383x16383 all-DC first partition bound: %d bytes (limit %d, margin %d)", bound16383, maxFirstPartition, maxFirstPartition-bound16383)

	for _, size := range []int{16, 64, 128, 256, 512} {
		src := noiseYCbCrForTest(size, size, 23)
		s := frameSettings{quality: 90, filterLevel: autoFilterLevel(90)}
		e, data, err := encodeAttempt(src, s, segPlan{}, 0, true)
		if err != nil {
			t.Fatalf("%d: forceDC: %v", size, err)
		}
		bound := allDCFirstPartitionBound((size+15)>>4, (size+15)>>4)
		if e.firstPartitionLen > bound {
			t.Fatalf("%d: actual first partition %d exceeds the bound %d", size, e.firstPartitionLen, bound)
		}
		if hdr := firstPartitionLenOf(data); hdr != e.firstPartitionLen {
			t.Fatalf("%d: recorded first partition %d differs from the tag %d", size, e.firstPartitionLen, hdr)
		}
		t.Logf("%dx%d: fallback first partition %d bytes, bound %d", size, size, e.firstPartitionLen, bound)
	}
}
