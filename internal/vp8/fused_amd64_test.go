//go:build amd64 && !purego

package vp8

import (
	"math/rand"
	"testing"
)

// TestFusedTransformKernelMatchesScalar 校验残差、正变换与量化的融合内核与
// 标量参考链路（残差、正变换、量化，DC 另用量化器）的系数与位图逐值一致，
// 覆盖随机与极端像素、多个块位置与量化因子（含 0 因子）。
//
// TestFusedTransformKernelMatchesScalar checks the fused residual/transform/
// quantise kernel against the scalar chain (residual, forward transform,
// quantise, with the DC quantised separately) value for value, covering random
// and extreme pixels, several block positions and quantisation factors
// (including zero).
func TestFusedTransformKernelMatchesScalar(t *testing.T) {
	if !cpuHasAVX2() {
		t.Skip("CPU has no AVX2")
	}
	rng := rand.New(rand.NewSource(11))
	quantFactors := []int32{0, 1, 2, 3, 4, 7, 8, 12, 16, 24, 40, 56, 80, 128, 208}
	for iter := 0; iter < 1500; iter++ {
		pred := newPlane(32, 32, 4)
		src := newPlane(32, 32, 4)
		switch iter % 6 {
		case 0:
			for i := range src.pix {
				pred.pix[i] = 0
				src.pix[i] = 255
			}
		case 1:
			for i := range src.pix {
				pred.pix[i] = 255
				src.pix[i] = 0
			}
		case 2:
			for i := range src.pix {
				v := byte(iter & 0xff)
				pred.pix[i] = v
				src.pix[i] = v
			}
		default:
			for i := range pred.pix {
				pred.pix[i] = byte(rng.Intn(256))
				src.pix[i] = byte(rng.Intn(256))
			}
		}
		x, y := rng.Intn(28), rng.Intn(28)
		dcQ := newQuantizer(quantFactors[rng.Intn(len(quantFactors))])
		acQ := newQuantizer(quantFactors[rng.Intn(len(quantFactors))])

		var blk, wantLevels, gotLevels [16]int32
		residualBlockScalar(pred, src, x, y, &blk)
		fdct4x4Scalar(&blk)
		wantMask := quantize16Scalar(&blk, &wantLevels, &acQ)
		lv := dcQ.level(blk[0])
		wantLevels[0] = lv
		wantMask = wantMask&^1 | b2u32(lv != 0)

		gotMask := residualFdctQuantize4AVX2(&pred.pix[pred.at(x, y)], &src.pix[src.at(x, y)],
			pred.stride, src.stride, &gotLevels, &dcQ, &acQ)
		if gotMask != wantMask {
			t.Fatalf("iter %d: mask got %#x want %#x, levels got %v want %v", iter, gotMask, wantMask, gotLevels, wantLevels)
		}
		if gotLevels != wantLevels {
			t.Fatalf("iter %d: levels got %v want %v", iter, gotLevels, wantLevels)
		}
	}
}
