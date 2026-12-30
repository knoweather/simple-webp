package vp8

import (
	"testing"
)

// TestSegmentReconstructionMatchesDecode 校验分段编码时编码器自己维护的重建
// 像素与真正的解码结果逐像素一致——段号写错（段 2/3 对调）会让解码端用错
// 量化器，而编码器按自己的重建继续预测，误差沿预测累积，这条测试会在第一个
// 宏块就报出来。
//
// TestSegmentReconstructionMatchesDecode checks that with segmentation on the
// reconstruction the encoder keeps matches the decoded samples exactly — a
// wrong segment ID (segments 2 and 3 swapped) makes the decoder pick the wrong
// quantiser while the encoder predicts from its own reconstruction, so the
// error accumulates and this test fails on the first macroblock.
func TestSegmentReconstructionMatchesDecode(t *testing.T) {
	w, h := 256, 192
	mixed := ycbcrFromFunc(w, h, func(x, y int) (uint8, uint8, uint8) {
		if x < w/2 {
			return uint8(40 + x/2), uint8(100 + y/4), uint8(150 - x/3)
		}
		v := uint8((x*7 + y*13) ^ (x * y >> 3))
		return uint8(60 + int(v)/2), uint8(90 + (x-y)/4), uint8(120 + (x+y)/16)
	})
	for _, q := range []int{50, 75, 90} {
		e := newEncoder(w, h, mixed, q)
		e.filterLevel = 0
		plan := planSegments(mixed, e.d.mbw, e.d.mbh, e.qi)
		if !plan.enabled {
			t.Fatalf("q=%d: the plan refused to segment", q)
		}
		e.seg = plan
		setupSegmentQuant(&e.d, e.qi, plan.delta)
		data, err := e.run()
		if err != nil {
			t.Fatalf("q=%d: run: %v", q, err)
		}
		dec, err := Decode(data)
		if err != nil {
			t.Fatalf("q=%d: decode: %v", q, err)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if got, want := e.d.y.pix[e.d.y.at(x, y)], dec.Y[y*dec.YStride+x]; got != want {
					t.Fatalf("q=%d: luma (%d,%d) encoder %d != decoded %d", q, x, y, got, want)
				}
			}
		}
		cw, ch := (w+1)/2, (h+1)/2
		for y := 0; y < ch; y++ {
			for x := 0; x < cw; x++ {
				if got, want := e.d.cb.pix[e.d.cb.at(x, y)], dec.Cb[y*dec.CStride+x]; got != want {
					t.Fatalf("q=%d: Cb (%d,%d) encoder %d != decoded %d", q, x, y, got, want)
				}
				if got, want := e.d.cr.pix[e.d.cr.at(x, y)], dec.Cr[y*dec.CStride+x]; got != want {
					t.Fatalf("q=%d: Cr (%d,%d) encoder %d != decoded %d", q, x, y, got, want)
				}
			}
		}
	}
}

// TestSegmentQualityCloseToUnsegmented 校验分段方案的画面质量与不分段接近：
// 分段只是把平坦区域再粗化一到两档，掉 1 dB 以上说明段号或量化表对不上。
//
// TestSegmentQualityCloseToUnsegmented checks that the segmented plan stays
// close in quality to the unsegmented encode: segmentation only coarsens the
// flat regions by one or two steps, and losing more than a decibel means the
// segment IDs or quantiser tables do not line up.
func TestSegmentQualityCloseToUnsegmented(t *testing.T) {
	w, h := 256, 192
	mixed := ycbcrFromFunc(w, h, func(x, y int) (uint8, uint8, uint8) {
		if x < w/2 {
			return uint8(40 + x/2), uint8(100 + y/4), uint8(150 - x/3)
		}
		v := uint8((x*7 + y*13) ^ (x * y >> 3))
		return uint8(60 + int(v)/2), uint8(90 + (x-y)/4), uint8(120 + (x+y)/16)
	})
	for _, q := range []int{50, 75, 90} {
		segData := encodeSegmentedForTest(t, mixed, q)
		plainData, err := Encode(mixed, q)
		if err != nil {
			t.Fatalf("q=%d: unsegmented encode: %v", q, err)
		}
		segImg, err := Decode(segData)
		if err != nil {
			t.Fatalf("q=%d: decode segmented: %v", q, err)
		}
		plainImg, err := Decode(plainData)
		if err != nil {
			t.Fatalf("q=%d: decode unsegmented: %v", q, err)
		}
		pSeg, pPlain := psnr(mixed, segImg), psnr(mixed, plainImg)
		if pPlain-pSeg > 1.0 {
			t.Fatalf("q=%d: segmented psnr %.2f dB is more than 1 dB below the unsegmented %.2f dB", q, pSeg, pPlain)
		}
		t.Logf("q=%d: segmented %d bytes / %.2f dB, unsegmented %d bytes / %.2f dB", q, len(segData), pSeg, len(plainData), pPlain)
	}
}
