//go:build riscv64 && !purego

package vp8

import (
	"math/rand"
	"testing"
)

// TestQuantize16RVVMatchesScalar 校验十六系数量化的 RVV 内核与标量量化器
// 逐值一致，覆盖常见量化因子、Y2 大系数范围、极值与一段连续区间。没有 V
// 扩展时跳过。
//
// TestQuantize16RVVMatchesScalar checks that the RVV sixteen coefficient
// quantiser agrees with the scalar quantiser value for value, covering the
// usual factors, the Y2 large coefficient range, extremes and a full
// contiguous range. It skips when the CPU has no V extension.
func TestQuantize16RVVMatchesScalar(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
	qss := []int32{0, 1, 2, 3, 7, 13, 31, 63, 100, 127, 255, 512, 1024, 4096}
	rng := rand.New(rand.NewSource(17))
	for _, q := range qss {
		ac := newQuantizer(q)
		var blk [16]int32
		for iter := 0; iter < 2000; iter++ {
			for i := range blk {
				switch iter % 4 {
				case 0:
					blk[i] = int32(rng.Intn(16321 + int(q)*40/100))
				case 1:
					blk[i] = int32(rng.Intn(40001) - 20000)
				case 2:
					blk[i] = int32(rng.Intn(2)*2-1) * int32(rng.Intn(2049))
				default:
					blk[i] = int32(iter)
				}
			}
			var want, got [16]int32
			wantMask := quantize16Scalar(&blk, &want, &ac)
			gotMask := quantize16RVV(&blk, &got, &ac)
			if got != want || gotMask != wantMask {
				t.Fatalf("q=%d iter=%d blk=%v: got %v mask %#x want %v mask %#x", q, iter, blk, got, gotMask, want, wantMask)
			}
		}
	}
	// 连续区间：从 0 到 16320 + 0.4q 的每个值都走一遍，覆盖偏置边界。
	// Contiguous range: every value from 0 to 16320 + 0.4q, covering the bias
	// boundary.
	for _, q := range []int32{1, 7, 31, 100, 512} {
		ac := newQuantizer(q)
		limit := 16320 + q*quantBiasNum/100
		for base := int32(0); base <= limit; base += 16 {
			var blk, want, got [16]int32
			for i := range blk {
				v := base + int32(i)
				if int32(i)%2 == 1 {
					v = -v
				}
				blk[i] = v
			}
			wantMask := quantize16Scalar(&blk, &want, &ac)
			gotMask := quantize16RVV(&blk, &got, &ac)
			if got != want || gotMask != wantMask {
				t.Fatalf("q=%d base=%d blk=%v: got %v mask %#x want %v mask %#x", q, base, blk, got, gotMask, want, wantMask)
			}
		}
	}
}

// TestQuantize16RVVDispatch 校验 forceScalar 能在同一份二进制里切换向量与标量
// 两条路径，且两条路径逐值一致。
//
// TestQuantize16RVVDispatch checks that forceScalar switches between the
// vector and the scalar path inside one binary and that both agree value for
// value.
func TestQuantize16RVVDispatch(t *testing.T) {
	if !useRVV {
		t.Skip("CPU has no RVV")
	}
	rng := rand.New(rand.NewSource(23))
	for _, q := range []int32{0, 1, 7, 31, 100, 512} {
		ac := newQuantizer(q)
		for iter := 0; iter < 200; iter++ {
			var blk [16]int32
			for i := range blk {
				blk[i] = int32(rng.Intn(32769) - 16384)
			}
			var s, v [16]int32
			forceScalar = true
			sm := quantize16(&blk, &s, &ac)
			forceScalar = false
			vm := quantize16(&blk, &v, &ac)
			if s != v || sm != vm {
				t.Fatalf("q=%d iter=%d: RVV %v mask %#x scalar %v mask %#x", q, iter, v, vm, s, sm)
			}
		}
	}
	forceScalar = false
}
