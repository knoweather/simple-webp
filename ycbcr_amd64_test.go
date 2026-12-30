//go:build amd64 && !purego

package simple_webp

import (
	"bytes"
	"image"
	"math/rand"
	"testing"
)

// TestYCbCr420AVX2MatchesScalar 校验 AVX2 转换路径与标量路径逐字节一致，
// 覆盖 8 的倍数宽度、非 8 倍数宽度、奇数宽度与奇数高度。
//
// TestYCbCr420AVX2MatchesScalar checks that the AVX2 conversion path matches
// the scalar path byte for byte, covering widths that are and are not
// multiples of eight and odd widths and heights.
func TestYCbCr420AVX2MatchesScalar(t *testing.T) {
	if !useAVX2 {
		t.Skip("CPU has no AVX2")
	}
	rng := rand.New(rand.NewSource(5))
	sizes := [][2]int{{8, 2}, {9, 2}, {16, 3}, {17, 4}, {31, 7}, {32, 32}, {64, 64}, {100, 101}, {320, 240}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		pix := make([]byte, w*h*4)
		for i := 0; i < len(pix); i += 4 {
			pix[i] = byte(rng.Intn(256))
			pix[i+1] = byte(rng.Intn(256))
			pix[i+2] = byte(rng.Intn(256))
			pix[i+3] = 0xff
		}
		src := &image.NRGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}

		got := imageToYCbCr420(src)
		useAVX2 = false
		want := imageToYCbCr420(src)
		useAVX2 = true

		if !bytes.Equal(got.Y, want.Y) {
			for i := range want.Y {
				if got.Y[i] != want.Y[i] {
					t.Fatalf("%dx%d: Y[%d] = %d, want %d", w, h, i, got.Y[i], want.Y[i])
				}
			}
		}
		if !bytes.Equal(got.Cb, want.Cb) {
			for i := range want.Cb {
				if got.Cb[i] != want.Cb[i] {
					t.Fatalf("%dx%d: Cb[%d] = %d, want %d", w, h, i, got.Cb[i], want.Cb[i])
				}
			}
		}
		if !bytes.Equal(got.Cr, want.Cr) {
			for i := range want.Cr {
				if got.Cr[i] != want.Cr[i] {
					t.Fatalf("%dx%d: Cr[%d] = %d, want %d", w, h, i, got.Cr[i], want.Cr[i])
				}
			}
		}
	}
}
