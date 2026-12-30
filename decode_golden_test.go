package simple_webp

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDecodeIntoGoldenVectors 用 testdata 里带细节的奇数尺寸小图（有损 q75 与
// 无损 method 0/4，两侧都来自 libwebp 1.6.0 经 Pillow 解码的 RGBA 参考）走
// DecodeInto 路径，覆盖普通环路滤波、预测器模式、ARGB→NRGBA 重排与 alpha
// 融合等解码内核，要求与参考像素逐字节一致。
//
// TestDecodeIntoGoldenVectors runs the DecodeInto path over the small
// odd-sized detailed images in testdata (lossy q75 and lossless method 0/4,
// both with RGBA reference pixels produced by libwebp 1.6.0 through Pillow).
// It covers the normal loop filter, predictor modes, the ARGB to NRGBA reorder
// and alpha fusion, and must match the reference byte for byte.
func TestDecodeIntoGoldenVectors(t *testing.T) {
	names := []string{
		"av_181x143_q75.webp",
		"av_181x143_ll0.webp",
		"av_181x143_ll4.webp",
		"av_37x29_q75.webp",
		"av_37x29_ll0.webp",
		"av_37x29_ll4.webp",
	}
	for _, name := range names {
		t.Run(strings.TrimSuffix(name, ".webp"), func(t *testing.T) {
			stream, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			golden, err := os.ReadFile(filepath.Join("testdata", strings.TrimSuffix(name, ".webp")+".rgba"))
			if err != nil {
				t.Fatal(err)
			}
			w, err := ParseWebpBytes(stream)
			if err != nil {
				t.Fatal(err)
			}
			dst := image.NewNRGBA(image.Rect(0, 0, w.Width, w.Height))
			if err := w.DecodeInto(dst); err != nil {
				t.Fatal(err)
			}
			compareNRGBA(t, name, dst, golden)
		})
	}
}
