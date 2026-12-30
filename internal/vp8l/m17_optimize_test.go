package vp8l

import (
	"math/rand"
	"testing"
)

// TestPlaneDistanceCodeRoundTrip 校验编码端的邻域距离码：只要
// planeDistanceCode 给出非零码，解码端就必须还原出同一个像素距离；没有邻域
// 表示的距禈则退回线性码 dist+120。
//
// TestPlaneDistanceCodeRoundTrip checks the encoder side neighbourhood distance
// code: whenever planeDistanceCode returns a non-zero code, the decoder must
// restore exactly the same pixel distance; distances without a neighbourhood
// representation fall back to the linear code dist+120.
func TestPlaneDistanceCodeRoundTrip(t *testing.T) {
	for _, w := range []int{1, 2, 3, 5, 8, 16, 17, 33, 64, 320, 5568} {
		for d := 1; d <= 2*w+300; d++ {
			code := planeDistanceCode(w, d)
			if code == 0 {
				if got := distanceCodeForWidth(w, d); got != d+120 {
					t.Fatalf("width %d dist %d: fallback code %d, want %d", w, d, got, d+120)
				}
				continue
			}
			if code < 1 || code > 120 {
				t.Fatalf("width %d dist %d: plane code %d out of range", w, d, code)
			}
			if got := planeCodeToDistance(w, code); got != d {
				t.Fatalf("width %d dist %d: plane code %d decodes to %d", w, d, code, got)
			}
			if got := distanceCodeForWidth(w, d); got != code {
				t.Fatalf("distanceCodeForWidth(%d, %d) = %d, want %d", w, d, got, code)
			}
		}
	}
}

// TestPlaneDistanceCodeKnown 钉住几个常用偏移的码值，并校验在足够宽的图上
// 120 个邻域码都能被编码端选中且往返一致。
//
// TestPlaneDistanceCodeKnown pins the codes of a few common offsets and checks
// that on a wide enough image all 120 neighbourhood codes can be chosen by the
// encoder and survive a round trip.
func TestPlaneDistanceCodeKnown(t *testing.T) {
	const w = 5568
	for _, tc := range []struct {
		dist int
		want int
	}{
		{1, 2},         // (1, 0) 左邻
		{w, 1},         // (0, 1) 正上方
		{w - 1, 4},     // (-1, 1) 上一行左一列
		{w + 1, 3},     // (1, 1)
		{2 * w, 5},     // (0, 2)
		{2, 6},         // (2, 0)
		{w + 2, 9},     // (2, 1)
		{7*w + 8, 120}, // 最大的邻域偏移 (8, 7)
	} {
		if got := planeDistanceCode(w, tc.dist); got != tc.want {
			t.Fatalf("dist %d: code %d, want %d", tc.dist, got, tc.want)
		}
	}
	for c := 1; c <= len(planeCodeToXY); c++ {
		d := planeCodeToDistance(w, c)
		if got := planeDistanceCode(w, d); got != c {
			t.Fatalf("plane code %d (dist %d) encodes back to %d", c, d, got)
		}
	}
	if got := planeDistanceCode(w, encoderWindow+1); got != 0 {
		t.Fatalf("dist beyond the window got code %d", got)
	}
}

// bruteForceLengthCost 枚举所有满足 Kraft 等式的码长分配，返回最小代价，
// 用于在小字母表上校验 package-merge 的最优性。
//
// bruteForceLengthCost enumerates every length assignment that satisfies the
// Kraft equality and returns the smallest cost, used to check package-merge
// optimality on small alphabets.
func bruteForceLengthCost(freq []uint32, limit int) int64 {
	n := len(freq)
	full := int64(1) << uint(limit)
	best := int64(1) << 62
	var rec func(i int, used, cost int64)
	rec = func(i int, used, cost int64) {
		if used > full || cost >= best {
			return
		}
		if i == n {
			if used == full && cost < best {
				best = cost
			}
			return
		}
		for l := 1; l <= limit; l++ {
			rec(i+1, used+int64(1)<<uint(limit-l), cost+int64(freq[i])*int64(l))
		}
	}
	rec(0, 0, 0)
	return best
}

// TestPackageMergeOptimal 用暴力枚举校验 package-merge 在小字母表上给出的
// 就是限长最优码。
//
// TestPackageMergeOptimal checks with brute force that package-merge returns
// the optimal length limited code on small alphabets.
func TestPackageMergeOptimal(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for _, limit := range []int{3, 4} {
		for n := 2; n <= 6; n++ {
			if n > 1<<uint(limit) {
				continue
			}
			for trial := 0; trial < 40; trial++ {
				freq := make([]uint32, n)
				for i := range freq {
					freq[i] = uint32(1 + rng.Intn(1000))
				}
				want := bruteForceLengthCost(freq, limit)
				lengths := packageMergeLengths(freq, limit)
				var got int64
				var kraft int64
				for sym, l := range lengths {
					if l > uint32(limit) {
						t.Fatalf("limit %d n %d: length %d exceeds the limit", limit, n, l)
					}
					if freq[sym] == 0 {
						if l != 0 {
							t.Fatalf("limit %d n %d: zero frequency symbol got length %d", limit, n, l)
						}
						continue
					}
					got += int64(freq[sym]) * int64(l)
					kraft += int64(1) << uint(limit-int(l))
				}
				if kraft != int64(1)<<uint(limit) {
					t.Fatalf("limit %d n %d: Kraft sum %d, want %d", limit, n, kraft, int64(1)<<uint(limit))
				}
				if got != want {
					t.Fatalf("limit %d n %d: cost %d, brute force optimum %d (freq %v, lengths %v)", limit, n, got, want, freq, lengths)
				}
			}
		}
	}
}

// TestPackageMergeBeatsBalanced 校验深树回退：频率极不均匀时最优树深度超过
// 15，buildLengths 必须给出合法的限长码，并且明显优于把所有符号压成 14/15
// 两位的平衡码。
//
// TestPackageMergeBeatsBalanced checks the deep tree fallback: with very skewed
// frequencies the optimal tree is deeper than 15 bits, so buildLengths must
// return a valid length limited code that is clearly cheaper than the balanced
// code which flattens every symbol into 14 or 15 bits.
func TestPackageMergeBeatsBalanced(t *testing.T) {
	const limit = 15
	freq := make([]uint32, 300)
	for i := 0; i < 30; i++ {
		freq[i] = 1 << uint(29-i)
	}
	for i := 30; i < len(freq); i++ {
		freq[i] = uint32(1 + i%3)
	}
	lengths := buildLengths(freq, limit)
	balanced := balancedLengths(freq, limit)
	unconstrained := buildLengths(freq, 32)

	var cost, balancedCost, unconstrainedCost int64
	var kraft int64
	for sym, l := range lengths {
		if l > limit {
			t.Fatalf("symbol %d length %d exceeds %d", sym, l, limit)
		}
		if freq[sym] > 0 && l == 0 {
			t.Fatalf("symbol %d has frequency %d but no code", sym, freq[sym])
		}
		cost += int64(freq[sym]) * int64(l)
		kraft += int64(1) << uint(limit-int(l))
		balancedCost += int64(freq[sym]) * int64(balanced[sym])
		unconstrainedCost += int64(freq[sym]) * int64(unconstrained[sym])
	}
	if kraft != int64(1)<<uint(limit) {
		t.Fatalf("Kraft sum %d, want %d", kraft, int64(1)<<uint(limit))
	}
	if cost < unconstrainedCost {
		t.Fatalf("limited cost %d below the unconstrained optimum %d", cost, unconstrainedCost)
	}
	if cost >= balancedCost {
		t.Fatalf("package-merge cost %d is not better than the balanced code %d", cost, balancedCost)
	}
}

// TestPlaneDistanceEncodeRoundTrip 在编码流里逼出邻域距离码并验证解码逐像素
// 一致：重复的整行、错位一列的上一行与行内连续重复分别对应 dist=width、
// dist=width±1 与 dist=1。
//
// TestPlaneDistanceEncodeRoundTrip forces neighbourhood distance codes into the
// stream and checks pixel exact decoding: repeated rows, a previous row shifted
// by one column and in-row runs map to dist=width, dist=width±1 and dist=1.
func TestPlaneDistanceEncodeRoundTrip(t *testing.T) {
	const w, h = 257, 48
	pix := make([]uint32, w*h)
	state := uint32(1)
	next := func() uint32 {
		state = state*1664525 + 1013904223
		return 0xff000000 | state&0x00ffffff
	}
	// 第一行：长短不一的同色段，制造 dist=1 的匹配。
	// First row: runs of different lengths create dist=1 matches.
	for x := 0; x < w; {
		c := next()
		run := 1 + int(state>>28)%5
		for k := 0; k < run && x < w; k++ {
			pix[x] = c
			x++
		}
	}
	// 其余各行：上一行左移一列（dist=width+1）、右移一列（dist=width-1）
	// 或原样重复（dist=width）。
	// Remaining rows: the previous row shifted left (dist=width+1), right
	// (dist=width-1) or copied verbatim (dist=width).
	for y := 1; y < h; y++ {
		for x := 0; x < w; x++ {
			var src int
			switch y % 3 {
			case 0:
				src = (y-1)*w + x
			case 1:
				src = (y-1)*w + (x+w-1)%w
			default:
				src = (y-1)*w + (x+1)%w
			}
			pix[y*w+x] = pix[src]
		}
	}
	for _, method := range []int{0, 1, 2} {
		out, err := EncodeARGB(pix, w, h, &Options{Method: method})
		if err != nil {
			t.Fatalf("method %d: %v", method, err)
		}
		got, gw, gh, err := DecodeARGB(out)
		if err != nil {
			t.Fatalf("method %d decode: %v", method, err)
		}
		if gw != w || gh != h {
			t.Fatalf("method %d: decoded %dx%d, want %dx%d", method, gw, gh, w, h)
		}
		for i := range pix {
			if got[i] != pix[i] {
				t.Fatalf("method %d: pixel %d differs: got %08x want %08x", method, i, got[i], pix[i])
			}
		}
	}
}
