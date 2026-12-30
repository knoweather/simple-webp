package vp8

import "testing"

// TestQuantizerMatchesDivision 校验量化器的定点倒数与截断除法逐值一致：
// 覆盖反量化因子的常见范围、Y2 系数可能达到的最大绝对值与偏置边界。
//
// TestQuantizerMatchesDivision checks the quantizer's fixed point reciprocal
// against truncated division for every value: covering the usual factor range,
// the largest coefficient magnitude the Y2 can reach and the bias boundary.
func TestQuantizerMatchesDivision(t *testing.T) {
	check := func(q int32, maxN int32) {
		qz := newQuantizer(q)
		wantBias := q * quantBiasNum / 100
		if qz.bias != wantBias {
			t.Fatalf("q=%d bias=%d want %d", q, qz.bias, wantBias)
		}
		for n := int32(0); n <= maxN; n++ {
			got := qz.level(n)
			want := (n + wantBias) / q
			if want > maxCoeffLevel {
				want = maxCoeffLevel
			}
			if got != want {
				t.Fatalf("q=%d n=%d: got %d want %d", q, n, got, want)
			}
			if neg := qz.level(-n); neg != -want {
				t.Fatalf("q=%d n=%d: negative got %d want %d", q, n, neg, -want)
			}
		}
	}
	for q := int32(1); q <= 512; q++ {
		check(q, 16320+q*quantBiasNum/100)
	}
	for _, q := range []int32{1000, 2048, 4096, 8192, 16384, 32767, 65535} {
		check(q, 16320+q*quantBiasNum/100)
	}
	if got := newQuantizer(0).level(12345); got != 0 {
		t.Fatalf("q=0: got %d want 0", got)
	}
	if got := newQuantizer(0).level(-12345); got != 0 {
		t.Fatalf("q=0 negative: got %d want 0", got)
	}
}

// TestQuantizerLargeCoefficients 校验超过常见范围的系数（如 Y2 的 WHT 输出）
// 同样与除法一致。
//
// TestQuantizerLargeCoefficients checks that coefficients beyond the usual
// range (the WHT output of the Y2, say) also agree with division.
func TestQuantizerLargeCoefficients(t *testing.T) {
	for _, q := range []int32{1, 7, 31, 100, 1024} {
		qz := newQuantizer(q)
		bias := q * quantBiasNum / 100
		for n := int32(16320); n <= 16320+20000; n += 37 {
			got := qz.level(n)
			want := (n + bias) / q
			if want > maxCoeffLevel {
				want = maxCoeffLevel
			}
			if got != want {
				t.Fatalf("q=%d n=%d: got %d want %d", q, n, got, want)
			}
		}
	}
}

func BenchmarkQuantizerLevel(b *testing.B) {
	vals := make([]int32, 4096)
	for i := range vals {
		vals[i] = int32((i*2654435761)%4097 - 2048)
	}
	qzs := []quantizer{newQuantizer(13), newQuantizer(37), newQuantizer(101), newQuantizer(317)}
	var sink int32
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var s int32
		qz := qzs[i&3]
		for j, v := range vals {
			_ = j
			s += qz.level(v)
		}
		sink = s
	}
	_ = sink
}
