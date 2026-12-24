package simple_webp

import (
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
)

const (
	benchFrameSize  = 451
	benchFrameCount = 41
)

// benchFrameImage451 生成 451×451 的渐变测试图。
//
// benchFrameImage451 builds a 451x451 gradient test image.
func benchFrameImage451() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, benchFrameSize, benchFrameSize))
	for y := 0; y < benchFrameSize; y++ {
		for x := 0; x < benchFrameSize; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: byte(x * 255 / (benchFrameSize - 1)),
				G: byte(y * 255 / (benchFrameSize - 1)),
				B: byte((x + y) * 255 / (2 * (benchFrameSize - 1))),
				A: 255,
			})
		}
	}
	return img
}

var (
	benchFrameOnce sync.Once
	benchFrameAnim []byte
	benchFrameErr  error
)

// benchAnimation41 生成 41 帧、451×451、整画布且不混合的动画字节流；只编码一帧
// 有损图像，再把同一码流放进 41 个 ANMF，以免基准准备阶段把编码时间算进来。
//
// benchAnimation41 builds a 41 frame, 451x451 animation in which every frame
// covers the canvas without blending. Only one lossy image is encoded; that
// bitstream is placed in all 41 ANMF chunks so the benchmark setup does not pay
// for 41 encodes.
func benchAnimation41(b *testing.B) []byte {
	b.Helper()
	benchFrameOnce.Do(func() {
		stillData, err := EncodeLossyBytes(benchFrameImage451(), &LossyOptions{Quality: 75})
		if err != nil {
			benchFrameErr = err
			return
		}
		still, err := ParseWebpBytes(stillData)
		if err != nil {
			benchFrameErr = err
			return
		}
		if still.VP8 == nil {
			benchFrameErr = errors.New("the benchmark still has no VP8 bitstream")
			return
		}
		vp8 := chunkBytes("VP8 ", still.VP8.Data)
		chunks := [][]byte{
			chunkBytes("VP8X", vp8xPayload(FlagAnimation, benchFrameSize, benchFrameSize)),
			chunkBytes("ANIM", make([]byte, 6)),
		}
		for i := 0; i < benchFrameCount; i++ {
			head := make([]byte, 16)
			writeUint24(head[6:9], uint32(benchFrameSize-1))
			writeUint24(head[9:12], uint32(benchFrameSize-1))
			writeUint24(head[12:15], 40)
			head[15] = 0x2 // overwrite (Blend=false)
			chunks = append(chunks, chunkBytes("ANMF", append(head, vp8...)))
		}
		benchFrameAnim = buildWebp(chunks...)
	})
	if benchFrameErr != nil {
		b.Fatal(benchFrameErr)
	}
	return benchFrameAnim
}

func BenchmarkFrameAt41Direct(b *testing.B) {
	data := benchAnimation41(b)
	w, err := ParseWebpBytes(data)
	if err != nil {
		b.Fatal(err)
	}
	if !frameReplacesCanvas(w, w.ANMFs[benchFrameCount-1]) {
		b.Fatal("the last benchmark frame does not satisfy the direct-path condition")
	}
	b.ReportAllocs()
	b.SetBytes(benchFrameSize * benchFrameSize)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		img, _, err := w.FrameAt(benchFrameCount-1, FrameOptions{})
		if err != nil {
			b.Fatal(err)
		}
		if img == nil {
			b.Fatal("FrameAt returned a nil image")
		}
	}
}

func BenchmarkFrameAt41Composited(b *testing.B) {
	data := benchAnimation41(b)
	w, err := ParseWebpBytes(data)
	if err != nil {
		b.Fatal(err)
	}
	// 最后一帧改成混合，强制走顺序合成路径。
	// Make the last frame blend so the sequential compositing path runs.
	w.ANMFs[benchFrameCount-1].Blend = true
	if frameReplacesCanvas(w, w.ANMFs[benchFrameCount-1]) {
		b.Fatal("the last benchmark frame still satisfies the direct-path condition")
	}
	b.ReportAllocs()
	b.SetBytes(benchFrameSize * benchFrameSize)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		img, _, err := w.FrameAt(benchFrameCount-1, FrameOptions{})
		if err != nil {
			b.Fatal(err)
		}
		if img == nil {
			b.Fatal("FrameAt returned a nil image")
		}
	}
}

func BenchmarkFrameIndex41(b *testing.B) {
	data := benchAnimation41(b)
	w, err := ParseWebpBytes(data)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		index, err := w.FrameIndex()
		if err != nil {
			b.Fatal(err)
		}
		if len(index) != benchFrameCount {
			b.Fatalf("FrameIndex returned %d entries, want %d", len(index), benchFrameCount)
		}
	}
}
