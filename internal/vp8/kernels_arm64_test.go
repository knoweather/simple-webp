//go:build arm64 && !purego

package vp8

import (
	"math/rand"
	"testing"
)

func TestBlockKernelsNEONMatchScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(9))
	for iter := 0; iter < 400; iter++ {
		stride := 24 + rng.Intn(24)
		a := newPlane(32, 32, 24)
		b := newPlane(32, 32, 24)
		for i := range a.pix {
			a.pix[i] = byte(rng.Intn(256))
			b.pix[i] = byte(rng.Intn(256))
		}
		a.stride, b.stride = stride, stride
		x, y := rng.Intn(8), rng.Intn(8)
		if got, want := sadBlock4NEON(a, b, x, y), sadBlock4Scalar(a, b, x, y); got != want {
			t.Fatalf("iter %d: sadBlock4 got %d want %d", iter, got, want)
		}
		for _, n := range []int{4, 8, 16} {
			if got, want := ssePlaneNEON(a, b, x, y, n), ssePlaneScalar(a, b, x, y, n); got != want {
				t.Fatalf("iter %d n=%d: ssePlane got %d want %d", iter, n, got, want)
			}
		}
		var outWant, outGot [16]int32
		residualBlockScalar(a, b, x, y, &outWant)
		residual4NEON(&a.pix[a.at(x, y)], &b.pix[b.at(x, y)], a.stride, b.stride, &outGot)
		if outGot != outWant {
			t.Fatalf("iter %d: residual got %v want %v", iter, outGot, outWant)
		}
	}
}

func TestSsePlaneStrideVariantsNEON(t *testing.T) {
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
				if got, want := ssePlaneNEON(a, b, x, y, n), ssePlaneScalar(a, b, x, y, n); got != want {
					t.Fatalf("n=%d stride=%d pos=(%d,%d): got %d want %d", n, stride, x, y, got, want)
				}
			}
		}
	}
}

func TestFDCT4x4NEONMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	cases := make([][16]int32, 0, 4096)
	for i := 0; i < 4000; i++ {
		var blk [16]int32
		for j := range blk {
			blk[j] = int32(rng.Intn(8193) - 4096)
		}
		cases = append(cases, blk)
	}
	for _, edge := range []int32{-1 << 20, -1 << 16, -32768, -1, 0, 1, 32767, 1 << 16, 1 << 20} {
		var blk [16]int32
		for j := range blk {
			blk[j] = edge
		}
		cases = append(cases, blk)
	}
	var allMax [16]int32
	for j := range allMax {
		allMax[j] = 1<<31 - 1
	}
	cases = append(cases, allMax)

	for i, in := range cases {
		want := in
		got := in
		fdct4x4Scalar(&want)
		fdct4x4NEON(&got)
		if got != want {
			t.Fatalf("case %d: NEON %v != scalar %v (input %v)", i, got, want, in)
		}
	}
}

func TestSadBlock16NEONMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for iter := 0; iter < 300; iter++ {
		a := newPlane(32, 32, 4)
		b := newPlane(32, 32, 4)
		for i := range a.pix {
			a.pix[i] = byte(rng.Intn(256))
			b.pix[i] = byte(rng.Intn(256))
		}
		if iter == 0 {
			for i := range a.pix {
				a.pix[i], b.pix[i] = 0, 255
			}
		}
		x, y := rng.Intn(8), rng.Intn(8)
		if got, want := sadBlock16NEON(a, b, x, y), sadBlock16Scalar(a, b, x, y); got != want {
			t.Fatalf("iter %d: got %d want %d", iter, got, want)
		}
	}
}

func TestIDCT4x4NEONMatchesScalar(t *testing.T) {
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
		size := stride*5 + offset + 8
		pix := make([]byte, size)
		for i := range pix {
			pix[i] = byte(rng.Intn(256))
		}
		want := append([]byte(nil), pix...)
		got := append([]byte(nil), pix...)
		addIDCT4PlaneScalar(coeff[:], want[offset:], stride)
		addIDCT4PlaneAsmNEON(&coeff[0], &got[offset], stride)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("iter %d stride %d offset %d: byte %d got %d want %d",
					iter, stride, offset, i, got[i], want[i])
			}
		}
	}
}
