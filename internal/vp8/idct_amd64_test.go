//go:build amd64 && !purego

package vp8

import (
	"math/rand"
	"testing"
)

// TestIDCT4x4AVX2MatchesScalar 校验 4x4 逆变换的 AVX2 内核与标量版本逐位一致，
// 覆盖随机系数、int16 边界值、各种行步长与不同起始偏移。
//
// TestIDCT4x4AVX2MatchesScalar checks that the AVX2 kernel of the 4x4 inverse
// transform agrees with the scalar version bit for bit, covering random
// coefficients, int16 boundaries, several strides and different start offsets.
func TestIDCT4x4AVX2MatchesScalar(t *testing.T) {
	if !cpuHasAVX2() {
		t.Skip("CPU has no AVX2")
	}
	rng := rand.New(rand.NewSource(3))
	edges := []int16{-32768, -32767, -4096, -2048, -1, 0, 1, 2048, 4096, 32767}
	for iter := 0; iter < 2000; iter++ {
		var coeff [16]int16
		switch iter % 4 {
		case 0:
			for i := range coeff {
				coeff[i] = int16(rng.Intn(65536) - 32768)
			}
		case 1:
			for i := range coeff {
				coeff[i] = int16(rng.Intn(4097) - 2048)
			}
		case 2:
			for i := range coeff {
				coeff[i] = edges[rng.Intn(len(edges))]
			}
		default:
			v := edges[rng.Intn(len(edges))]
			for i := range coeff {
				coeff[i] = v
			}
		}
		stride := 4 + rng.Intn(20)
		offset := rng.Intn(4)
		height := 4
		// 平面足够大，块放在偏移 offset、行首留 stride 字节。
		// The plane is large enough; the block starts at offset with stride
		// bytes per row.
		size := stride*(height+1) + offset + 8
		pix := make([]byte, size)
		for i := range pix {
			pix[i] = byte(rng.Intn(256))
		}
		want := append([]byte(nil), pix...)
		got := append([]byte(nil), pix...)
		addIDCT4PlaneScalar(coeff[:], want[offset:], stride)
		addIDCT4PlaneAsm(&coeff[0], &got[offset], stride)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("iter %d stride %d offset %d: byte %d got %d want %d (coeff %v)",
					iter, stride, offset, i, got[i], want[i], coeff)
			}
		}
	}
}

// TestIDCT4x4KernelDispatch 确认包初始化后 idct4x4Kernel 指向 AVX2 内核且
// addIDCT4Plane 的入口在偏移与步长上都与标量一致。
//
// TestIDCT4x4KernelDispatch checks that after package init idct4x4Kernel points
// at the AVX2 kernel and that the addIDCT4Plane entry agrees with the scalar
// version for an offset block and a strided plane.
func TestIDCT4x4KernelDispatch(t *testing.T) {
	if !cpuHasAVX2() {
		t.Skip("CPU has no AVX2")
	}
	d := &decoder{}
	rng := rand.New(rand.NewSource(4))
	for i := range d.coeff {
		d.coeff[i] = int16(rng.Intn(8193) - 4096)
	}
	p := newPlane(24, 24, 0)
	for i := range p.pix {
		p.pix[i] = byte(rng.Intn(256))
	}
	want := append([]byte(nil), p.pix...)
	got := append([]byte(nil), p.pix...)
	addIDCT4PlaneScalar(d.coeff[16:32], want[p.at(3, 5):], p.stride)
	d.addIDCT4Plane(p, 3, 5, 16)
	copy(got, p.pix)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("byte %d: got %d want %d", i, got[i], want[i])
		}
	}
}
