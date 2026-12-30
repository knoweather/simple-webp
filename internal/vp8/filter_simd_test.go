//go:build (arm64 || riscv64) && !purego

package vp8

import (
	"image"
	"math/rand"
	"testing"
)

// filterProfilesSIMD 是每条边取样位置上的像素轮廓，与 amd64 对照测试相同。
//
// filterProfilesSIMD are pixel profiles along the sample positions of an edge,
// the same as the amd64 comparison test.
var filterProfilesSIMD = [][8]byte{
	{128, 128, 128, 128, 128, 128, 128, 128},
	{100, 100, 104, 108, 112, 116, 120, 120},
	{30, 60, 90, 120, 190, 220, 220, 220},
	{126, 130, 133, 125, 131, 136, 129, 124},
	{0, 255, 0, 255, 0, 255, 0, 255},
	{10, 12, 14, 15, 18, 20, 21, 22},
}

func makeProfilePlaneSIMD(prof [8]byte, w, h, margin int, vertical bool) *plane {
	stride := w + 2*margin
	p := &plane{pix: make([]byte, stride*(h+2*margin)), stride: stride, width: w, height: h}
	for y := 0; y < h+2*margin; y++ {
		for x := 0; x < w+2*margin; x++ {
			v := byte(110)
			var c int
			if vertical {
				c = x - (margin + 4)
			} else {
				c = y - (margin + 4)
			}
			if c >= 0 && c < 8 {
				v = prof[c]
			}
			p.pix[y*stride+x] = v
		}
	}
	return p
}

func filterSIMDActive() bool {
	src := makeProfilePlaneSIMD(filterProfilesSIMD[3], 16, 16, 6, true)
	got := &plane{pix: append([]byte(nil), src.pix...), stride: src.stride}
	return filter246SIMD(got, 8, 5, 3, 0, (6+4)*src.stride+6+4, src.stride, 1, true)
}

func TestFilter246SIMDMatchesScalar(t *testing.T) {
	if !filterSIMDActive() {
		t.Skip("no SIMD kernel active")
	}
	rng := rand.New(rand.NewSource(424242))
	type params struct{ level, ilevel, hlevel int }
	paramSets := []params{
		{0, 1, 0}, {5, 3, 0}, {10, 5, 1}, {20, 6, 2}, {63, 63, 0}, {63, 63, 1},
		{63, 63, 2}, {63, 17, 1}, {4, 4, 4}, {40, 40, 5}, {189, 63, 2}, {100, 20, 1},
	}
	const margin = 6
	nCases := 0
	for _, n := range []int{8, 16} {
		for _, vertical := range []bool{false, true} {
			for _, four := range []bool{true, false} {
				for pi, prof := range filterProfilesSIMD {
					w, h := 32, 32
					if n == 8 {
						w, h = 16, 16
					}
					for trial := 0; trial < 6; trial++ {
						src := makeProfilePlaneSIMD(prof, w, h, margin, vertical)
						for e := 0; e < n; e++ {
							d := rng.Intn(5) - 2
							if pi == 0 || pi == 4 {
								d = 0
							}
							if vertical {
								y := margin + 4 + e
								for k := 0; k < 8; k++ {
									x := margin + k
									idx := y*src.stride + x
									if k > 0 && k < 7 {
										src.pix[idx] = byte(int(src.pix[idx])+d) & 0xff
									}
								}
							} else {
								x := margin + 4 + e
								for k := 0; k < 8; k++ {
									y := margin + k
									idx := y*src.stride + x
									if k > 0 && k < 7 {
										src.pix[idx] = byte(int(src.pix[idx])+d) & 0xff
									}
								}
							}
						}
						pr := paramSets[rng.Intn(len(paramSets))]
						ref := &plane{pix: append([]byte(nil), src.pix...), stride: src.stride}
						got := &plane{pix: append([]byte(nil), src.pix...), stride: src.stride}
						var index, iStep, jStep int
						if vertical {
							index = (margin+4)*src.stride + margin + 4
							iStep, jStep = src.stride, 1
						} else {
							index = (margin+4)*src.stride + margin + 4
							iStep, jStep = 1, src.stride
						}
						filter246Scalar(ref, n, pr.level, pr.ilevel, pr.hlevel, index, iStep, jStep, four)
						if !filter246SIMD(got, n, pr.level, pr.ilevel, pr.hlevel, index, iStep, jStep, four) {
							t.Fatalf("n=%d vertical=%v: filter246SIMD refused supported shape", n, vertical)
						}
						nCases++
						for i := range ref.pix {
							if got.pix[i] != ref.pix[i] {
								t.Fatalf("n=%d vertical=%v four=%v prof=%d %+v: pixel %d (row %d col %d) got %d want %d",
									n, vertical, four, pi, pr, i, i/src.stride, i%src.stride, got.pix[i], ref.pix[i])
							}
						}
					}
				}
			}
		}
	}
	if nCases == 0 {
		t.Fatal("no cases exercised")
	}
}

func TestFilter246EndToEndMatchesScalarSIMD(t *testing.T) {
	if !filterSIMDActive() {
		t.Skip("no SIMD kernel active")
	}
	for _, q := range []int{20, 60, 90} {
		const w, h = 96, 80
		src := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				src.Y[y*src.YStride+x] = byte((x*5 + y*3) % 256)
			}
		}
		for i := range src.Cb {
			src.Cb[i] = byte(128 + (i%17)*3)
			src.Cr[i] = byte(128 - (i%13)*4)
		}
		frame, err := EncodeWithOptions(src, Options{Quality: q, FilterLevel: 30})
		if err != nil {
			t.Fatal(err)
		}
		forceScalar = false
		got, err := Decode(frame)
		if err != nil {
			t.Fatal(err)
		}
		forceScalar = true
		want, err := Decode(frame)
		forceScalar = false
		if err != nil {
			t.Fatal(err)
		}
		if string(got.Y) != string(want.Y) || string(got.Cb) != string(want.Cb) || string(got.Cr) != string(want.Cr) {
			t.Fatalf("q=%d: filtered planes differ between SIMD and scalar", q)
		}
	}
}
