//go:build riscv64 && !purego

package vp8

import (
	"bytes"
	"math/rand"
	"testing"
)

func TestBlockKernelsRVV(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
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
		if got, want := sadBlock4RVV(a, b, x, y), sadBlock4Scalar(a, b, x, y); got != want {
			t.Fatalf("iter %d: sadBlock4 got %d want %d", iter, got, want)
		}
		for _, n := range []int{4, 8, 16} {
			if got, want := ssePlaneRVV(a, b, x, y, n), ssePlaneScalar(a, b, x, y, n); got != want {
				t.Fatalf("iter %d n=%d: ssePlane got %d want %d", iter, n, got, want)
			}
		}
		var outWant, outGot [16]int32
		residualBlockScalar(a, b, x, y, &outWant)
		residual4RVV(&a.pix[a.at(x, y)], &b.pix[b.at(x, y)], a.stride, b.stride, &outGot)
		if outGot != outWant {
			t.Fatalf("iter %d: residual got %v want %v", iter, outGot, outWant)
		}
	}
}

func TestSsePlaneStrideVariantsRVV(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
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
				if got, want := ssePlaneRVV(a, b, x, y, n), ssePlaneScalar(a, b, x, y, n); got != want {
					t.Fatalf("n=%d stride=%d pos=(%d,%d): got %d want %d", n, stride, x, y, got, want)
				}
			}
		}
	}
}

func TestFDCT4x4RVVMatchesScalar(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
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
	var allZero, allMax [16]int32
	for j := range allMax {
		allMax[j] = 1<<31 - 1
	}
	cases = append(cases, allZero, allMax)

	for i, in := range cases {
		want := in
		got := in
		fdct4x4Scalar(&want)
		fdct4x4RVV(&got)
		if got != want {
			t.Fatalf("case %d: RVV %v != scalar %v (input %v)", i, got, want, in)
		}
	}
}

func TestSadBlock16RVVMatchesScalar(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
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
		if got, want := sadBlock16RVV(a, b, x, y), sadBlock16Scalar(a, b, x, y); got != want {
			t.Fatalf("iter %d: got %d want %d", iter, got, want)
		}
	}
}

func TestIDCT4x4RVVMatchesScalar(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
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
		size := stride*5 + offset + 8
		pix := make([]byte, size)
		for i := range pix {
			pix[i] = byte(rng.Intn(256))
		}
		want := append([]byte(nil), pix...)
		got := append([]byte(nil), pix...)
		addIDCT4PlaneScalar(coeff[:], want[offset:], stride)
		addIDCT4PlaneAsmRVV(&coeff[0], &got[offset], stride)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("iter %d stride %d offset %d: byte %d got %d want %d",
					iter, stride, offset, i, got[i], want[i])
			}
		}
	}
}

// TestRVVKernelsMatchScalarBitstream 校验向量内核与标量实现产出完全相同的码流。
//
// TestRVVKernelsMatchScalarBitstream checks that the vector kernels produce
// exactly the same bitstream as the scalar implementations.
func TestRVVKernelsMatchScalarBitstream(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
	encode := func(w, h, q int) []byte {
		t.Helper()
		src := testImage(w, h)
		e := newEncoder(w, h, src, q)
		data, err := e.run()
		if err != nil {
			t.Fatalf("%dx%d q=%d: run: %v", w, h, q, err)
		}
		return data
	}
	for _, tc := range []struct {
		w, h, q int
	}{{64, 64, 50}, {96, 72, 75}, {129, 97, 30}, {160, 120, 90}} {
		withRVV := encode(tc.w, tc.h, tc.q)

		// 所有内核同时切回标量，确保差异不会被其中一个掩盖。
		// All kernels go back to scalar together so none can mask a difference
		// in another.
		savedSAD := sadBlock16
		savedIDCT := idct4x4Kernel
		savedSAD4 := sadBlock4Kernel
		savedSSE := ssePlaneKernel
		forceScalar = true
		sadBlock16 = sadBlock16Scalar
		idct4x4Kernel = addIDCT4PlaneScalar
		sadBlock4Kernel = sadBlock4Scalar
		ssePlaneKernel = ssePlaneScalar
		scalar := encode(tc.w, tc.h, tc.q)
		sadBlock16 = savedSAD
		idct4x4Kernel = savedIDCT
		sadBlock4Kernel = savedSAD4
		ssePlaneKernel = savedSSE
		forceScalar = false

		if !bytes.Equal(withRVV, scalar) {
			t.Fatalf("%dx%d q=%d: streams differ (len %d vs %d)", tc.w, tc.h, tc.q, len(withRVV), len(scalar))
		}
	}
}
