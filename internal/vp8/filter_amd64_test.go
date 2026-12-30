//go:build amd64 && !purego

package vp8

import (
	"image"
	"math/rand"
	"testing"
)

// filterProfiles 是每条边八（或十六）个取样位置上的像素轮廓：平坦、缓坡
// （三种模式都可能命中）、陡阶（HEV）与小噪声随机轮廓（过不过门限都随机）。
// filterProfiles are pixel profiles along the eight (or sixteen) sample
// positions of every edge: flat, gentle slope (all three modes can hit),
// steep step (HEV) and a small noise profile (gate passes or fails at random).
var filterProfiles = [][8]byte{
	{128, 128, 128, 128, 128, 128, 128, 128},
	{100, 100, 104, 108, 112, 116, 120, 120},
	{30, 60, 90, 120, 190, 220, 220, 220},
	{126, 130, 133, 125, 131, 136, 129, 124},
	{0, 255, 0, 255, 0, 255, 0, 255},
	{10, 12, 14, 15, 18, 20, 21, 22},
}

// makeProfilePlane 把轮廓铺满整个平面：垂直边走向时轮廓沿列展开（每一行
// 一样），水平边走向时沿行展开（每一列一样）。
// makeProfilePlane tiles a profile over the whole plane: the profile runs along
// columns for the vertical edge orientation (every row alike) and along rows
// for the horizontal one (every column alike).
func makeProfilePlane(prof [8]byte, w, h, margin int, vertical bool) *plane {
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

// TestFilter246AVX2MatchesScalar 对拍 filter246 的 AVX2 内核与标量参考：
// 覆盖 16/8 条边、两种走向、4/6 像素滤波、六种像素轮廓与多组
// level/ilevel/hlevel，每个像素逐个比较。
//
// TestFilter246AVX2MatchesScalar compares the filter246 AVX2 kernel against
// the scalar reference: it covers 16/8 edges, both orientations, four/six
// pixel smoothing, six pixel profiles and several level/ilevel/hlevel sets,
// one pixel at a time.
func TestFilter246AVX2MatchesScalar(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available")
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
				for pi, prof := range filterProfiles {
					// 轮廓在每条边附近再叠加逐行/逐列的随机偏移，让不同边
					// 各自独立地通过或跳过门限，并覆盖随机改动。
					// Add a per-edge random jitter to the profile so each
					// edge independently passes or fails the gates and the
					// updates vary.
					w, h := 32, 32
					if n == 8 {
						w, h = 16, 16
					}
					for trial := 0; trial < 6; trial++ {
						src := makeProfilePlane(prof, w, h, margin, vertical)
						// 沿边方向给每条边加小抖动 / jitter each edge along the band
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
							// 垂直边：n 行，每行往列方向取 8 个取样。
							index = (margin+4)*src.stride + margin + 4
							iStep, jStep = src.stride, 1
						} else {
							// 水平边：n 列，每列往行方向取 8 个取样。
							index = (margin+4)*src.stride + margin + 4
							iStep, jStep = 1, src.stride
						}
						filter246Scalar(ref, n, pr.level, pr.ilevel, pr.hlevel, index, iStep, jStep, four)
						if !filter246SIMD(got, n, pr.level, pr.ilevel, pr.hlevel, index, iStep, jStep, four) {
							t.Fatal("filter246SIMD refused a supported shape")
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

// TestFilter246ForceScalarDispatch 确认 forceScalar 能切回标量路径，且结果
// 与默认（AVX2）路径完全一致。
//
// TestFilter246ForceScalarDispatch checks that forceScalar switches back to the
// scalar path and produces exactly the same pixels as the default (AVX2) path.
func TestFilter246ForceScalarDispatch(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available")
	}
	rng := rand.New(rand.NewSource(777))
	const margin = 6
	src := makeProfilePlane(filterProfiles[3], 32, 32, margin, true)
	_ = rng
	for _, vertical := range []bool{false, true} {
		for _, four := range []bool{true, false} {
			got := &plane{pix: append([]byte(nil), src.pix...), stride: src.stride}
			want := &plane{pix: append([]byte(nil), src.pix...), stride: src.stride}
			var index, iStep, jStep int
			if vertical {
				index = (margin+2)*src.stride + margin + 4
				iStep, jStep = src.stride, 1
			} else {
				index = (margin+4)*src.stride + margin + 2
				iStep, jStep = 1, src.stride
			}
			forceScalar = false
			filter246(got, 16, 30, 12, 1, index, iStep, jStep, four)
			forceScalar = true
			filter246(want, 16, 30, 12, 1, index, iStep, jStep, four)
			forceScalar = false
			for i := range got.pix {
				if got.pix[i] != want.pix[i] {
					t.Fatalf("vertical=%v four=%v: pixel %d got %d want %d", vertical, four, i, got.pix[i], want.pix[i])
				}
			}
		}
	}
}

// TestFilter246EndToEndMatchesScalar 用真实编码帧（解码生成的平面）跑整帧
// 普通滤波，确认 AVX2 与标量两条路径解码出的 YCbCr 平面逐字节一致。
//
// TestFilter246EndToEndMatchesScalar runs the full frame normal filter on real
// encoded frames and checks that the AVX2 and scalar paths produce identical
// YCbCr planes byte for byte.
func TestFilter246EndToEndMatchesScalar(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available")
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
			t.Fatalf("q=%d: filtered planes differ between AVX2 and scalar", q)
		}
	}
}
