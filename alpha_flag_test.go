package simple_webp

import (
	"image"
	"testing"
)

func TestEncodeLosslessAlphaWithMetadataSetsVP8XFlag(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i] = uint8(i)
		src.Pix[i+1] = uint8(i + 1)
		src.Pix[i+2] = uint8(i + 2)
		src.Pix[i+3] = uint8(i/4 + 1) // 非 255 的 alpha
	}
	data, err := EncodeBytes(src, &EncodeOptions{XMP: []byte("<x:xmpmeta/>")})
	if err != nil {
		t.Fatalf("EncodeBytes: %v", err)
	}
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatalf("ParseWebpBytes: %v", err)
	}
	if w.VP8X == nil || !w.VP8X.HasAlpha() || !w.VP8X.HasXMP() {
		t.Fatalf("VP8X flags = %+v, want alpha + XMP", w.VP8X)
	}
	got, err := w.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	nrgba := got.(*image.NRGBA)
	for i := range src.Pix {
		if nrgba.Pix[i] != src.Pix[i] {
			t.Fatalf("pixel byte %d = %d, want %d", i, nrgba.Pix[i], src.Pix[i])
		}
	}
}

func TestEncodeLosslessAlphaWithoutMetadataKeepsSimpleContainer(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i] = uint8(i)
		src.Pix[i+3] = uint8(i/4 + 1)
	}
	data, err := EncodeBytes(src, nil)
	if err != nil {
		t.Fatalf("EncodeBytes: %v", err)
	}
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatalf("ParseWebpBytes: %v", err)
	}
	if w.VP8X != nil {
		t.Fatalf("VP8X present without metadata (flags=0x%02x)", w.VP8X.Flags)
	}
	got, err := w.ToImage()
	if err != nil {
		t.Fatalf("ToImage: %v", err)
	}
	nrgba := got.(*image.NRGBA)
	for i := range src.Pix {
		if nrgba.Pix[i] != src.Pix[i] {
			t.Fatalf("pixel byte %d = %d, want %d", i, nrgba.Pix[i], src.Pix[i])
		}
	}
}

func TestEncodeLosslessOpaqueWithMetadataLeavesAlphaFlagClear(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i] = uint8(i)
		src.Pix[i+1] = uint8(i + 1)
		src.Pix[i+2] = uint8(i + 2)
		src.Pix[i+3] = 0xff
	}
	data, err := EncodeBytes(src, &EncodeOptions{XMP: []byte("<x:xmpmeta/>")})
	if err != nil {
		t.Fatalf("EncodeBytes: %v", err)
	}
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatalf("ParseWebpBytes: %v", err)
	}
	if w.VP8X == nil || w.VP8X.HasAlpha() || !w.VP8X.HasXMP() {
		t.Fatalf("VP8X flags = %+v, want XMP without alpha", w.VP8X)
	}
}
