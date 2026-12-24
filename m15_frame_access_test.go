package simple_webp

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"reflect"
	"testing"
)

// frameAccessSpec 描述测试动画中的一帧几何与播放标志。
type frameAccessSpec struct {
	x, y, width, height int
	blend, dispose      bool
}

// fullCanvasSpecs 返回 n 帧「整画布且不混合」的帧规格，正好满足直接解码条件。
//
// fullCanvasSpecs returns n frames that cover the whole canvas without blending,
// which is exactly the direct decode condition.
func fullCanvasSpecs(n int) []frameAccessSpec {
	const canvas = 32
	specs := make([]frameAccessSpec, n)
	for i := range specs {
		specs[i] = frameAccessSpec{x: 0, y: 0, width: canvas, height: canvas, dispose: i%2 == 1}
	}
	return specs
}

// mixedFrameSpecs 混合整画布、部分矩形、混合与 dispose，覆盖快路径与回退路径。
//
// mixedFrameSpecs mixes full-canvas and partial frames, blending and disposal,
// covering both the direct and the composited paths.
func mixedFrameSpecs() []frameAccessSpec {
	return []frameAccessSpec{
		{x: 0, y: 0, width: 32, height: 32},
		{x: 0, y: 0, width: 16, height: 16, dispose: true},
		{x: 16, y: 16, width: 16, height: 16, blend: true},
		{x: 0, y: 0, width: 32, height: 32, blend: true},
		{x: 0, y: 0, width: 32, height: 32, dispose: true},
	}
}

// frameAccessImage 生成测试像素；transparent 为 true 时 alpha 全部落在 1..254。
//
// frameAccessImage builds test pixels; with transparent set every alpha value is
// in 1..254.
func frameAccessImage(width, height, seed int, transparent bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			a := uint8(255)
			if transparent {
				a = uint8(1 + (x*17+y*29+seed*11)%254)
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(seed*53 + x*11 + y*3),
				G: uint8(seed*97 + x*5 + y*17),
				B: uint8(seed*31 + x*13 + y*7),
				A: a,
			})
		}
	}
	return img
}

// encodeFrameAccessAnimation 用真实的编码器生成 32×32 画布动画。
//
// encodeFrameAccessAnimation builds a 32x32 canvas animation with the real
// encoder.
func encodeFrameAccessAnimation(t testing.TB, lossy, transparent bool, specs []frameAccessSpec) []byte {
	t.Helper()
	anim := &Animation{CanvasWidth: 32, CanvasHeight: 32}
	for i, s := range specs {
		anim.Frames = append(anim.Frames, Frame{
			Image:    frameAccessImage(s.width, s.height, i+1, transparent),
			X:        s.x,
			Y:        s.y,
			Duration: 10 + i,
			Blend:    s.blend,
			Dispose:  s.dispose,
		})
	}
	data, err := EncodeAnimationBytes(anim, &AnimationOptions{Lossy: lossy})
	if err != nil {
		t.Fatalf("encode animation (lossy=%v transparent=%v): %v", lossy, transparent, err)
	}
	return data
}

// corruptFrameBitstream 把一帧的图像码流换成无法解码的字节，用于验证调用方
// 是否真的解码了该帧。
//
// corruptFrameBitstream replaces a frame's image bitstream with bytes that
// cannot be decoded, to check whether a caller really decoded that frame.
func corruptFrameBitstream(f *ANMF) {
	switch {
	case f.VP8L != nil:
		f.VP8L.Data = []byte{0xff}
	case f.VP8 != nil:
		f.VP8.Data = []byte{0xff}
	}
}

// assertSameNRGBA 校验两张 NRGBA 的边界、步长与像素缓冲区完全一致。
//
// assertSameNRGBA checks that two NRGBA images have identical bounds, stride
// and pixel buffers.
func assertSameNRGBA(t *testing.T, got, want *image.NRGBA) {
	t.Helper()
	if got.Bounds() != want.Bounds() {
		t.Fatalf("bounds %v, want %v", got.Bounds(), want.Bounds())
	}
	if got.Stride != want.Stride {
		t.Fatalf("stride %d, want %d", got.Stride, want.Stride)
	}
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatalf("pixels differ from the sequential result")
	}
}

func TestFrameIndexMatchesParsedStream(t *testing.T) {
	cases := []struct {
		name        string
		lossy       bool
		transparent bool
	}{
		{name: "lossless"},
		{name: "lossless-alpha", transparent: true},
		{name: "lossy", lossy: true},
		{name: "lossy-alpha", lossy: true, transparent: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := encodeFrameAccessAnimation(t, tc.lossy, tc.transparent, fullCanvasSpecs(4))
			w, err := ParseWebpBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			if tc.transparent && !w.HasAlpha {
				t.Fatal("transparent animation parsed without an alpha flag")
			}
			index, err := w.FrameIndex()
			if err != nil {
				t.Fatal(err)
			}
			if len(index) != len(w.ANMFs) {
				t.Fatalf("FrameIndex returned %d entries, want %d", len(index), len(w.ANMFs))
			}
			for i, f := range w.ANMFs {
				info := index[i]
				if info.X != f.X || info.Y != f.Y || info.Width != f.Width || info.Height != f.Height ||
					info.Duration != f.Duration || info.Blend != f.Blend || info.Dispose != f.Dispose {
					t.Fatalf("frame %d metadata %+v does not match the ANMF", i, info)
				}
				if info.Lossless != (f.VP8L != nil) {
					t.Fatalf("frame %d Lossless=%v", i, info.Lossless)
				}
				hasAlpha := f.ALPH != nil || (f.VP8L != nil && f.VP8L.AlphaUsed)
				if info.HasAlpha != hasAlpha {
					t.Fatalf("frame %d HasAlpha=%v, want %v", i, info.HasAlpha, hasAlpha)
				}

				var bitstream []byte
				if f.VP8L != nil {
					bitstream = f.VP8L.Data
				} else {
					bitstream = f.VP8.Data
				}
				if info.DataLength != len(bitstream) {
					t.Fatalf("frame %d DataLength=%d, want %d", i, info.DataLength, len(bitstream))
				}
				end := info.DataOffset + int64(info.DataLength)
				if info.DataOffset < 12 || end > int64(len(data)) {
					t.Fatalf("frame %d bitstream span [%d,%d) is outside the %d byte file", i, info.DataOffset, end, len(data))
				}
				if !bytes.Equal(data[info.DataOffset:end], bitstream) {
					t.Fatalf("frame %d DataOffset does not point at its bitstream", i)
				}

				if f.ALPH != nil {
					wantAlpha := append([]byte{f.ALPH.header()}, f.ALPH.Data...)
					if info.AlphaLength != len(wantAlpha) {
						t.Fatalf("frame %d AlphaLength=%d, want %d", i, info.AlphaLength, len(wantAlpha))
					}
					alphaEnd := info.AlphaOffset + int64(info.AlphaLength)
					if info.AlphaOffset < 12 || alphaEnd > int64(len(data)) {
						t.Fatalf("frame %d alpha span [%d,%d) is outside the %d byte file", i, info.AlphaOffset, alphaEnd, len(data))
					}
					if !bytes.Equal(data[info.AlphaOffset:alphaEnd], wantAlpha) {
						t.Fatalf("frame %d AlphaOffset does not point at its ALPH payload", i)
					}
				} else if info.AlphaOffset != 0 || info.AlphaLength != 0 {
					t.Fatalf("frame %d reported alpha offset %d length %d without an ALPH chunk", i, info.AlphaOffset, info.AlphaLength)
				}
			}

			// io.Reader 入口建立同一份索引
			// The io.Reader entry point builds the same index.
			wr, err := ParseWebp(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			readerIndex, err := wr.FrameIndex()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(index, readerIndex) {
				t.Fatalf("FrameIndex differs between the bytes and reader entry points:\n%+v\n%+v", index, readerIndex)
			}

			// 索引不解码像素：把所有码流破坏掉以后仍然能建立索引。
			// The index does not decode pixels: it still succeeds after every
			// bitstream has been broken.
			for _, f := range w.ANMFs {
				corruptFrameBitstream(f)
			}
			if _, err := w.FrameIndex(); err != nil {
				t.Fatalf("FrameIndex decoded a bitstream: %v", err)
			}
		})
	}
}

func TestFrameAtDirectPathMatchesFrames(t *testing.T) {
	cases := []struct {
		name        string
		lossy       bool
		transparent bool
	}{
		{name: "lossless"},
		{name: "lossless-alpha", transparent: true},
		{name: "lossy", lossy: true},
		{name: "lossy-alpha", lossy: true, transparent: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := encodeFrameAccessAnimation(t, tc.lossy, tc.transparent, fullCanvasSpecs(5))
			w, err := ParseWebpBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			for i, f := range w.ANMFs {
				if !frameReplacesCanvas(w, f) {
					t.Fatalf("frame %d does not satisfy the direct-path condition", i)
				}
			}
			frames, durations, err := w.Frames(0)
			if err != nil {
				t.Fatal(err)
			}
			strict, err := ParseWebpBytesWith(data, ParseOptions{Strict: true})
			if err != nil {
				t.Fatalf("strict parse: %v", err)
			}

			for i := range frames {
				got, dur, err := w.FrameAt(i, FrameOptions{})
				if err != nil {
					t.Fatalf("FrameAt(%d): %v", i, err)
				}
				if dur != durations[i] {
					t.Fatalf("FrameAt(%d) duration %d, want %d", i, dur, durations[i])
				}
				assertSameNRGBA(t, got, frames[i])

				img, err := w.ToImageWith(DecodeOptions{Frame: i})
				if err != nil {
					t.Fatalf("ToImageWith(Frame=%d): %v", i, err)
				}
				decoded, ok := img.(*image.NRGBA)
				if !ok {
					t.Fatalf("ToImageWith(Frame=%d) returned %T, want *image.NRGBA", i, img)
				}
				assertSameNRGBA(t, decoded, frames[i])

				readerImg, err := DecodeWebp(bytes.NewReader(data), DecodeOptions{Frame: i})
				if err != nil {
					t.Fatalf("DecodeWebp(Frame=%d): %v", i, err)
				}
				readerDecoded, ok := readerImg.(*image.NRGBA)
				if !ok {
					t.Fatalf("DecodeWebp(Frame=%d) returned %T, want *image.NRGBA", i, readerImg)
				}
				assertSameNRGBA(t, readerDecoded, frames[i])

				rgbaImg, err := w.ToImageWith(DecodeOptions{Frame: i, Format: PixelFormatRGBA})
				if err != nil {
					t.Fatalf("ToImageWith(Frame=%d, RGBA): %v", i, err)
				}
				gotRGBA, ok := rgbaImg.(*image.RGBA)
				if !ok {
					t.Fatalf("ToImageWith(Frame=%d, RGBA) returned %T, want *image.RGBA", i, rgbaImg)
				}
				wantRGBA, ok := toPixelFormat(frames[i], PixelFormatRGBA).(*image.RGBA)
				if !ok {
					t.Fatal("toPixelFormat did not return *image.RGBA")
				}
				if gotRGBA.Bounds() != wantRGBA.Bounds() || !bytes.Equal(gotRGBA.Pix, wantRGBA.Pix) {
					t.Fatalf("ToImageWith(Frame=%d, RGBA) pixels differ from the reference conversion", i)
				}

				strictFrame, _, err := strict.FrameAt(i, FrameOptions{})
				if err != nil {
					t.Fatalf("strict FrameAt(%d): %v", i, err)
				}
				assertSameNRGBA(t, strictFrame, frames[i])
			}
		})
	}
}

func TestFrameAtDirectPathSkipsEarlierFrames(t *testing.T) {
	for _, lossy := range []bool{false, true} {
		name := "lossless"
		if lossy {
			name = "lossy"
		}
		t.Run(name+"/direct", func(t *testing.T) {
			data := encodeFrameAccessAnimation(t, lossy, true, fullCanvasSpecs(5))
			clean, err := ParseWebpBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			frames, _, err := clean.Frames(0)
			if err != nil {
				t.Fatal(err)
			}

			w, err := ParseWebpBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < len(w.ANMFs)-1; i++ {
				corruptFrameBitstream(w.ANMFs[i])
			}
			if _, _, err := w.FrameAt(0, FrameOptions{}); err == nil {
				t.Fatal("a corrupted frame decoded successfully; the corruption is ineffective")
			}

			last := len(w.ANMFs) - 1
			got, dur, err := w.FrameAt(last, FrameOptions{})
			if err != nil {
				t.Fatalf("direct FrameAt(%d) decoded an earlier frame: %v", last, err)
			}
			if dur != 10+last {
				t.Fatalf("FrameAt(%d) duration %d, want %d", last, dur, 10+last)
			}
			assertSameNRGBA(t, got, frames[last])

			img, err := w.ToImageWith(DecodeOptions{Frame: last})
			if err != nil {
				t.Fatalf("ToImageWith(Frame=%d) decoded an earlier frame: %v", last, err)
			}
			decoded, ok := img.(*image.NRGBA)
			if !ok {
				t.Fatalf("ToImageWith returned %T, want *image.NRGBA", img)
			}
			assertSameNRGBA(t, decoded, frames[last])
		})
		t.Run(name+"/fallback", func(t *testing.T) {
			data := encodeFrameAccessAnimation(t, lossy, true, mixedFrameSpecs())
			clean, err := ParseWebpBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			frames, _, err := clean.Frames(0)
			if err != nil {
				t.Fatal(err)
			}

			w, err := ParseWebpBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			corruptFrameBitstream(w.ANMFs[0])

			// 第 3 帧是整画布但 Blend=true：必须回退到顺序合成，因此会碰到损坏的第 0 帧。
			// Frame 3 covers the canvas but blends, so it must use sequential
			// compositing and hit the corrupted frame 0.
			if frameReplacesCanvas(w, w.ANMFs[3]) {
				t.Fatal("frame 3 unexpectedly satisfies the direct-path condition")
			}
			if _, _, err := w.FrameAt(3, FrameOptions{}); err == nil {
				t.Fatal("a composited frame decoded without reading the corrupted frame 0")
			}
			if _, err := w.ToImageWith(DecodeOptions{Frame: 3}); err == nil {
				t.Fatal("ToImageWith decoded a composited frame without reading the corrupted frame 0")
			}

			last := len(w.ANMFs) - 1
			got, _, err := w.FrameAt(last, FrameOptions{})
			if err != nil {
				t.Fatalf("direct FrameAt(%d) after a corrupted earlier frame: %v", last, err)
			}
			assertSameNRGBA(t, got, frames[last])
		})
	}
}

func TestFrameAccessBudgets(t *testing.T) {
	data := encodeFrameAccessAnimation(t, false, false, fullCanvasSpecs(5))
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	const canvasPixels = 32 * 32

	if _, _, err := w.FrameAt(4, FrameOptions{MaxPixels: canvasPixels - 1}); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("MaxPixels below the canvas: got %v, want ErrImageTooLarge", err)
	}
	if _, _, err := w.FrameAt(4, FrameOptions{MaxPixels: canvasPixels, MaxTotalPixels: canvasPixels*5 - 1}); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("MaxTotalPixels over i+1 frames: got %v, want ErrImageTooLarge", err)
	}
	if _, _, err := w.FrameAt(4, FrameOptions{MaxPixels: canvasPixels, MaxTotalPixels: canvasPixels * 5}); err != nil {
		t.Fatalf("budget exactly large enough was rejected: %v", err)
	}
	if _, err := w.ToImageWith(DecodeOptions{Frame: 4, MaxPixels: canvasPixels - 1}); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("ToImageWith MaxPixels below the canvas: got %v, want ErrImageTooLarge", err)
	}
	if _, err := w.ToImageWith(DecodeOptions{Frame: 4, MaxPixels: canvasPixels}); err != nil {
		t.Fatalf("ToImageWith with a large enough budget: %v", err)
	}
}

func TestFrameAccessEdges(t *testing.T) {
	data := encodeFrameAccessAnimation(t, false, false, fullCanvasSpecs(3))
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.FrameAt(-1, FrameOptions{}); err == nil {
		t.Fatal("negative frame index was accepted")
	}
	if _, _, err := w.FrameAt(3, FrameOptions{}); err == nil {
		t.Fatal("out-of-range frame index was accepted")
	}
	if _, err := w.ToImageWith(DecodeOptions{Frame: -1}); err == nil {
		t.Fatal("ToImageWith accepted a negative frame index")
	}
	if _, err := w.ToImageWith(DecodeOptions{Frame: 3}); err == nil {
		t.Fatal("ToImageWith accepted an out-of-range frame index")
	}
	if _, err := DecodeWebp(bytes.NewReader(data), DecodeOptions{Frame: 3}); err == nil {
		t.Fatal("DecodeWebp accepted an out-of-range frame index")
	}

	// 静态文件没有帧索引与 FrameAt；但 DecodeOptions.Frame 对静态图仍然无害，
	// 继续保持原有行为。
	// A still file has no frame index and no FrameAt, while
	// DecodeOptions.Frame stays harmless for stills as before.
	stillData := readFixture(t, "gradient.webp")
	still, err := ParseWebpBytes(stillData)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := still.FrameIndex(); err == nil {
		t.Fatal("FrameIndex accepted a still image")
	}
	if _, _, err := still.FrameAt(0, FrameOptions{}); err == nil {
		t.Fatal("FrameAt accepted a still image")
	}
	if _, err := still.ToImageWith(DecodeOptions{Frame: 2}); err != nil {
		t.Fatalf("DecodeOptions.Frame on a still image: %v", err)
	}

	// 当前帧损坏必须报错。
	// A corrupted current frame must be an error.
	corruptFrameBitstream(w.ANMFs[2])
	if _, _, err := w.FrameAt(2, FrameOptions{}); err == nil {
		t.Fatal("FrameAt decoded a corrupted frame")
	}
	if _, err := w.ToImageWith(DecodeOptions{Frame: 2}); err == nil {
		t.Fatal("ToImageWith decoded a corrupted frame")
	}
}

func TestFrameIndexAccountsForUnknownSubChunks(t *testing.T) {
	const canvas = 1
	stillData := readFixture(t, "tiny.webp")
	still, err := ParseWebpBytes(stillData)
	if err != nil {
		t.Fatal(err)
	}
	if still.VP8L == nil {
		t.Skip("tiny.webp is not a VP8L still")
	}

	head := make([]byte, 16)
	writeUint24(head[6:9], uint32(canvas-1))
	writeUint24(head[9:12], uint32(canvas-1))
	writeUint24(head[12:15], 70)
	head[15] = 0x2 // overwrite, no dispose

	frameData := append([]byte(nil), head...)
	frameData = append(frameData, marshalRiffChunk("ZZZZ", []byte{1, 2, 3, 4, 5})...)
	frameData = append(frameData, marshalRiffChunk(VP8LChunk, still.VP8L.Data)...)
	stream := buildWebp(
		chunkBytes("VP8X", vp8xPayload(FlagAnimation, canvas, canvas)),
		chunkBytes("ANIM", make([]byte, 6)),
		chunkBytes("ANMF", frameData),
	)
	w, err := ParseWebpBytes(stream)
	if err != nil {
		t.Fatal(err)
	}
	index, err := w.FrameIndex()
	if err != nil {
		t.Fatal(err)
	}
	if len(index) != 1 {
		t.Fatalf("FrameIndex returned %d entries, want 1", len(index))
	}
	info := index[0]
	if info.X != 0 || info.Y != 0 || info.Width != canvas || info.Height != canvas ||
		info.Duration != 70 || info.Blend || info.Dispose || !info.Lossless {
		t.Fatalf("unexpected frame metadata: %+v", info)
	}
	if info.DataLength != len(still.VP8L.Data) {
		t.Fatalf("DataLength=%d, want %d", info.DataLength, len(still.VP8L.Data))
	}
	end := info.DataOffset + int64(info.DataLength)
	if info.DataOffset < 12 || end > int64(len(stream)) {
		t.Fatalf("bitstream span [%d,%d) is outside the %d byte file", info.DataOffset, end, len(stream))
	}
	if !bytes.Equal(stream[info.DataOffset:end], still.VP8L.Data) {
		t.Fatal("DataOffset skipped the unknown sub-chunk incorrectly")
	}
	if _, _, err := w.FrameAt(0, FrameOptions{}); err != nil {
		t.Fatalf("the frame with an unknown sub-chunk does not decode: %v", err)
	}
}

func TestFrameIndexOffsetsAfterAddFrame(t *testing.T) {
	data := encodeFrameAccessAnimation(t, false, false, fullCanvasSpecs(2))
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	src := w.ANMFs[0]
	added := &ANMF{
		X:        0,
		Y:        0,
		Width:    w.Width,
		Height:   w.Height,
		Duration: 50,
		Blend:    false,
	}
	if src.VP8L != nil {
		added.VP8L = &VP8L{Data: append([]byte(nil), src.VP8L.Data...)}
	} else {
		added.VP8 = &VP8{Data: append([]byte(nil), src.VP8.Data...)}
	}
	if err := w.AddFrame(added); err != nil {
		t.Fatal(err)
	}
	index, err := w.FrameIndex()
	if err != nil {
		t.Fatal(err)
	}
	if len(index) != 3 {
		t.Fatalf("FrameIndex returned %d entries, want 3", len(index))
	}
	last := index[2]
	if last.DataOffset != 0 {
		t.Fatalf("a frame appended after parsing reported offset %d, want 0", last.DataOffset)
	}
	var wantLen int
	if added.VP8L != nil {
		wantLen = len(added.VP8L.Data)
	} else {
		wantLen = len(added.VP8.Data)
	}
	if last.DataLength != wantLen {
		t.Fatalf("appended frame DataLength %d, want %d", last.DataLength, wantLen)
	}
}
