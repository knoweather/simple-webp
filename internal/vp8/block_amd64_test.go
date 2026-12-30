//go:build amd64 && !purego

package vp8

import (
	"math/rand"
	"testing"
)

// TestBlockKernelsAVX2MatchScalar 校验 4x4 块的 SAD、SSE（4/8/16）与残差
// 汇编内核与标量参考实现逐位一致，覆盖随机平面、0/255 极值、不同步长与块位置。
//
// TestBlockKernelsAVX2MatchScalar checks that the assembly kernels for the 4x4
// SAD, the SSE (4, 8 and 16) and the residual agree with the scalar references
// bit for bit, covering random planes, 0/255 extremes, several strides and
// block positions.
func TestBlockKernelsAVX2MatchScalar(t *testing.T) {
	if !cpuHasAVX2() {
		t.Skip("CPU has no AVX2")
	}
	rng := rand.New(rand.NewSource(9))
	for iter := 0; iter < 400; iter++ {
		stride := 24 + rng.Intn(24)
		a := newPlane(32, 32, 24)
		b := newPlane(32, 32, 24)
		switch iter % 5 {
		case 0:
			for i := range a.pix {
				a.pix[i] = 0
				b.pix[i] = 255
			}
		case 1:
			for i := range a.pix {
				a.pix[i] = 255
				b.pix[i] = 0
			}
		case 2:
			for i := range a.pix {
				v := byte(rng.Intn(2) * 255)
				a.pix[i] = v
				b.pix[i] = 255 - v
			}
		default:
			for i := range a.pix {
				a.pix[i] = byte(rng.Intn(256))
				b.pix[i] = byte(rng.Intn(256))
			}
		}
		a.stride, b.stride = stride, stride
		x, y := rng.Intn(8), rng.Intn(8)
		if got, want := sadBlock4AVX2(a, b, x, y), sadBlock4Scalar(a, b, x, y); got != want {
			t.Fatalf("iter %d: sadBlock4 got %d want %d", iter, got, want)
		}
		for _, n := range []int{4, 8, 16} {
			if got, want := ssePlaneAVX2(a, b, x, y, n), ssePlaneScalar(a, b, x, y, n); got != want {
				t.Fatalf("iter %d n=%d: ssePlane got %d want %d", iter, n, got, want)
			}
		}
		var outWant, outGot [16]int32
		residualBlockScalar(a, b, x, y, &outWant)
		residual4AVX2(&a.pix[a.at(x, y)], &b.pix[b.at(x, y)], a.stride, b.stride, &outGot)
		if outGot != outWant {
			t.Fatalf("iter %d: residual got %v want %v", iter, outGot, outWant)
		}
	}
}

// TestSsePlaneStrideVariants 用非标准步长与边缘位置单独覆盖 ssePlane 的三个
// 宽度：读取不越过块宽，结果与标量一致。
//
// TestSsePlaneStrideVariants covers the three ssePlane widths at edge positions
// and unusual strides: no read goes past the block width and the results match
// the scalar version.
func TestSsePlaneStrideVariants(t *testing.T) {
	if !cpuHasAVX2() {
		t.Skip("CPU has no AVX2")
	}
	rng := rand.New(rand.NewSource(10))
	for _, n := range []int{4, 8, 16} {
		for _, stride := range []int{n, n + 1, n + 5, 40} {
			a := newPlane(64, 64, 0)
			b := newPlane(64, 64, 0)
			for i := range a.pix {
				a.pix[i] = byte(rng.Intn(256))
				b.pix[i] = byte(rng.Intn(256))
			}
			a.stride, b.stride = stride, stride
			for _, pos := range [][2]int{{0, 0}, {1, 1}, {5, 7}, {63 - n, 63 - n}} {
				x, y := pos[0], pos[1]
				if got, want := ssePlaneAVX2(a, b, x, y, n), ssePlaneScalar(a, b, x, y, n); got != want {
					t.Fatalf("n=%d stride=%d pos=(%d,%d): got %d want %d", n, stride, x, y, got, want)
				}
			}
		}
	}
}
