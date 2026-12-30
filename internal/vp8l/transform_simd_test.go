//go:build goexperiment.simd && amd64

package vp8l

import (
	"math/rand"
	"testing"

	"simd/archsimd"
)

// TestAddGreenSliceMatchesScalar 校验减绿逆变换的每一档 SIMD 内核与标量
// 参考实现逐位一致，覆盖空切片、各种尾部长度与整块长度。
//
// TestAddGreenSliceMatchesScalar checks every SIMD tier of the inverse
// subtract green transform against the scalar reference bit for bit, covering
// empty slices, all tail lengths and full vector multiples.
func TestAddGreenSliceMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for _, n := range []int{0, 1, 7, 8, 9, 15, 16, 17, 31, 32, 33, 100, 1023, 1024, 1025} {
		src := make([]uint32, n)
		for i := range src {
			src[i] = rng.Uint32()
		}
		want := make([]uint32, n)
		for i, p := range src {
			want[i] = addGreen(p)
		}
		check := func(name string, got []uint32) {
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("%s n=%d: pixel %d got %08x want %08x", name, n, i, got[i], want[i])
				}
			}
		}
		got := append([]uint32(nil), src...)
		addGreenSlice(got)
		check("dispatch", got)
		if archsimd.X86.AVX2() && n >= 8 {
			got = append([]uint32(nil), src...)
			addGreenSIMD256(got)
			check("simd256", got)
		}
		if archsimd.X86.AVX512() && n >= 16 {
			got = append([]uint32(nil), src...)
			addGreenSIMD512(got)
			check("simd512", got)
		}
	}
}

// TestInverseColorSliceMatchesScalar 校验颜色逆变换的每一档 SIMD 内核与标量
// 参考实现逐位一致，覆盖多种宽度、块边长指数与极端系数。
//
// TestInverseColorSliceMatchesScalar checks every SIMD tier of the inverse
// colour transform against the scalar reference bit for bit, covering many
// widths, block size exponents and extreme coefficients.
func TestInverseColorSliceMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(12))
	coeffs := []uint32{0, 0x010203, 0x7f8081, 0x80ff7f, 0xff0080, 0x807f01, 0x0000ff, 0x7f7f7f}
	for _, bits := range []int{2, 3, 4} {
		blockSize := 1 << bits
		for _, width := range []int{1, 7, 8, 15, 16, 17, 31, 32, 33, 64, 129} {
			height := 1 + rng.Intn(12)
			blockWidth := divRoundUp(width, blockSize)
			blockHeight := divRoundUp(height, blockSize)
			data := make([]uint32, blockWidth*blockHeight)
			for i := range data {
				if rng.Intn(2) == 0 {
					data[i] = coeffs[rng.Intn(len(coeffs))]
				} else {
					data[i] = rng.Uint32() & 0x00ffffff
				}
			}
			src := make([]uint32, width*height)
			for i := range src {
				src[i] = rng.Uint32()
			}
			want := append([]uint32(nil), src...)
			inverseColor(want, width, height, bits, data)
			check := func(name string, got []uint32) {
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("%s bits=%d width=%d height=%d: pixel %d got %08x want %08x", name, bits, width, height, i, got[i], want[i])
					}
				}
			}
			got := append([]uint32(nil), src...)
			inverseColorSlice(got, width, height, bits, data)
			check("dispatch", got)
			if archsimd.X86.AVX2() && blockSize >= 8 {
				got = append([]uint32(nil), src...)
				inverseColorSIMD256(got, width, height, bits, data)
				check("simd256", got)
			}
			if archsimd.X86.AVX512() && blockSize >= 16 {
				got = append([]uint32(nil), src...)
				inverseColorSIMD512(got, width, height, bits, data)
				check("simd512", got)
			}
		}
	}
}
