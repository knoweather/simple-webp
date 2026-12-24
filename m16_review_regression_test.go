package simple_webp

import (
	"bytes"
	"errors"
	"image"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// cloneANMFForTest returns an independent copy of a parsed frame so edits can
// append it without sharing the mutable ANMF/ALPH/VP8/VP8L structs.
func cloneANMFForTest(f *ANMF) *ANMF {
	out := *f
	out.subs = nil
	if f.ALPH != nil {
		alpha := *f.ALPH
		alpha.Data = append([]byte(nil), f.ALPH.Data...)
		out.ALPH = &alpha
	}
	if f.VP8 != nil {
		v := *f.VP8
		v.Data = append([]byte(nil), f.VP8.Data...)
		out.VP8 = &v
	}
	if f.VP8L != nil {
		v := *f.VP8L
		v.Data = append([]byte(nil), f.VP8L.Data...)
		out.VP8L = &v
	}
	return &out
}

// clearAnimationFlagForTest flips the VP8X animation flag without touching the
// ANIM/ANMF chunks, producing a lenient-only stream that still parses frames.
func clearAnimationFlagForTest(t *testing.T, data []byte) []byte {
	t.Helper()
	out := append([]byte(nil), data...)
	for off := 12; off+8 <= len(out); {
		size := int(by.Uint32(out[off+4 : off+8]))
		if off+8+size > len(out) {
			t.Fatalf("truncated chunk at %d", off)
		}
		if FourCC(out[off:off+4]) == VP8XChunk {
			out[off+8] &^= FlagAnimation
			return out
		}
		off += chunkSize(size)
	}
	t.Fatal("stream has no VP8X chunk")
	return nil
}

func TestAnimationFrameRejectsBitstreamDimensionsBeforeDecode(t *testing.T) {
	data := encodeFrameAccessAnimation(t, true, false, fullCanvasSpecs(1))
	clean, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	index, err := clean.FrameIndex()
	if err != nil {
		t.Fatal(err)
	}
	if len(index) != 1 || index[0].DataOffset <= 0 {
		t.Fatalf("unexpected frame index: %+v", index)
	}

	const hackedSide = 11584
	bad := append([]byte(nil), data...)
	off := int(index[0].DataOffset)
	by.PutUint16(bad[off+6:off+8], uint16(hackedSide))
	by.PutUint16(bad[off+8:off+10], uint16(hackedSide))

	w, err := ParseWebpBytes(bad)
	if err != nil {
		t.Fatalf("lenient parse: %v", err)
	}
	f := w.ANMFs[0]
	if f.VP8 == nil || f.VP8.Width != hackedSide || f.VP8.Height != hackedSide {
		t.Fatalf("frame header did not take the hacked dimensions: %+v", f.VP8)
	}
	if f.Width != 32 || f.Height != 32 {
		t.Fatalf("ANMF header changed: %dx%d", f.Width, f.Height)
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, err = w.FrameAt(0, FrameOptions{})
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Fatal("a frame whose bitstream dimensions disagree with ANMF was decoded")
	}
	if !strings.Contains(err.Error(), "frame header says") {
		t.Fatalf("unexpected error: %v", err)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 16<<20 {
		t.Fatalf("rejected frame allocated %d bytes before the dimension check", grew)
	}
	if _, _, err := w.FramesWith(FrameOptions{}); err == nil {
		t.Fatal("FramesWith decoded a frame whose bitstream dimensions disagree with ANMF")
	}
}

func TestAnimationFrameBudgetIncludesCanvas(t *testing.T) {
	src := newTestImage(32, 32)
	stillData, err := EncodeLossyBytes(src, &LossyOptions{Quality: 10})
	if err != nil {
		t.Fatal(err)
	}
	still, err := ParseWebpBytes(stillData)
	if err != nil || still.VP8 == nil {
		t.Fatalf("lossy fixture: %v", err)
	}

	// The lenient parser accepts a frame rectangle larger than the canvas. Its
	// matching 32x32 bitstream must still be refused by the 16x16 canvas budget
	// before the decoder allocates its Y/Cb/Cr planes.
	stream := buildWebp(
		chunkBytes("VP8X", vp8xPayload(FlagAnimation, 16, 16)),
		chunkBytes("ANIM", make([]byte, 6)),
		strictANMF(0, 0, 32, 32, 10, 0x2, chunkBytes("VP8 ", still.VP8.Data)),
	)
	w, err := ParseWebpBytes(stream)
	if err != nil {
		t.Fatalf("lenient parse: %v", err)
	}
	if !w.HasAnimation || len(w.ANMFs) != 1 {
		t.Fatalf("animation metadata: flag=%v frames=%d", w.HasAnimation, len(w.ANMFs))
	}
	if _, _, err := w.FrameAt(0, FrameOptions{MaxPixels: 1 << 20}); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("oversized frame bitmap: got %v, want ErrImageTooLarge", err)
	}
}

func TestAddFrameAndWriterRejectALPHWithVP8L(t *testing.T) {
	data := encodeFrameAccessAnimation(t, false, true, fullCanvasSpecs(3))
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	before, err := w.MarshalBytes()
	if err != nil {
		t.Fatal(err)
	}

	bad := cloneANMFForTest(w.ANMFs[0])
	bad.ALPH = &ALPH{Compression: ALPHCompressionNone, Data: make([]byte, w.Width*w.Height)}
	if err := w.AddFrame(bad); err == nil {
		t.Fatal("AddFrame accepted a VP8L frame with an ALPH plane")
	}
	if len(w.ANMFs) != 3 {
		t.Fatalf("rejected AddFrame changed the frame count to %d", len(w.ANMFs))
	}
	after, err := w.MarshalBytes()
	if err != nil {
		t.Fatalf("marshal after rejected AddFrame: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("rejected AddFrame changed the serialized stream")
	}

	// Bypassing AddFrame must still fail when a consumed ANMF is serialized.
	w.ANMFs[0].ALPH = &ALPH{Compression: ALPHCompressionNone, Data: make([]byte, w.Width*w.Height)}
	if _, err := w.MarshalBytes(); err == nil {
		t.Fatal("WriteTo serialized a VP8L frame with an ALPH plane")
	}

	// Raw ANMF insertion shares the same validation.
	fresh, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	badChunk := strictANMF(0, 0, fresh.Width, fresh.Height, 10, 0x2,
		chunkBytes("ALPH", append([]byte{0}, make([]byte, fresh.Width*fresh.Height)...)),
		chunkBytes("VP8L", fresh.ANMFs[0].VP8L.Data),
	)
	badPayload := badChunk[8 : 8+int(by.Uint32(badChunk[4:8]))]
	if err := fresh.AddRawChunk(ANMFChunk, badPayload); err == nil {
		t.Fatal("AddRawChunk accepted an ANMF carrying ALPH and VP8L")
	}
}

func TestRemoveFrameReleasesFrameOffsets(t *testing.T) {
	data := encodeFrameAccessAnimation(t, false, true, fullCanvasSpecs(3))
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.frameOffsets) != 3 {
		t.Fatalf("parsed %d frame offsets, want 3", len(w.frameOffsets))
	}
	removed := w.ANMFs[1]
	if err := w.RemoveFrame(1); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.frameOffsets[removed]; ok {
		t.Fatal("the removed frame is still referenced by frameOffsets")
	}
	if len(w.frameOffsets) != 2 {
		t.Fatalf("frameOffsets has %d entries after removal, want 2", len(w.frameOffsets))
	}

	added := cloneANMFForTest(w.ANMFs[0])
	if err := w.AddFrame(added); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.frameOffsets[added]; ok {
		t.Fatal("an appended frame unexpectedly gained a parsed stream offset")
	}
	if len(w.frameOffsets) != 2 {
		t.Fatalf("AddFrame grew frameOffsets to %d entries", len(w.frameOffsets))
	}
	if err := w.RemoveFrame(2); err != nil {
		t.Fatal(err)
	}
	if len(w.frameOffsets) != 2 {
		t.Fatalf("removing the appended frame changed frameOffsets to %d entries", len(w.frameOffsets))
	}
	for _, f := range w.ANMFs[:cap(w.ANMFs)] {
		if f == added {
			t.Fatal("the removed appended frame is still retained by the slice backing array")
		}
	}

	out, err := w.MarshalBytes()
	if err != nil {
		t.Fatal(err)
	}
	reparsed, err := ParseWebpBytes(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(reparsed.frameOffsets) != 2 {
		t.Fatalf("reparsed %d frame offsets, want 2", len(reparsed.frameOffsets))
	}
	if n := reparsed.DeleteRawChunk(ANMFChunk); n != 3 {
		t.Fatalf("DeleteRawChunk(ANMF) removed %d chunks, want 3", n)
	}
	if len(reparsed.frameOffsets) != 0 {
		t.Fatalf("DeleteRawChunk(ANMF) left %d frame offsets", len(reparsed.frameOffsets))
	}
}

func TestConcurrentAnimationEditsAndReads(t *testing.T) {
	data := encodeFrameAccessAnimation(t, false, true, fullCanvasSpecs(2))
	w, err := ParseWebpBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	added := cloneANMFForTest(w.ANMFs[0])
	stop := make(chan struct{})
	var (
		wg   sync.WaitGroup
		once sync.Once
		fail = make(chan error, 1)
	)
	report := func(err error) {
		if err != nil {
			once.Do(func() { fail <- err })
		}
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(stop)
		for i := 0; i < 40; i++ {
			report(w.AddFrame(added))
			report(w.RemoveFrame(2))
			w.InvalidateCache()
		}
	}()

	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, _, err := w.FrameAt(0, FrameOptions{}); err != nil {
					report(err)
					return
				}
				frames, durations, err := w.FramesWith(FrameOptions{})
				if err != nil {
					report(err)
					return
				}
				if (len(frames) != 2 && len(frames) != 3) || len(durations) != len(frames) {
					report(errors.New("unexpected frame count during concurrent edit"))
					return
				}
				if _, err := w.FrameIndex(); err != nil {
					report(err)
					return
				}
				if _, err := w.AnimationInfo(); err != nil {
					report(err)
					return
				}
				if _, err := w.Image(); err != nil {
					report(err)
					return
				}
				if _, err := w.ToImageWith(DecodeOptions{Frame: 0}); err != nil {
					report(err)
					return
				}
				_ = w.At(0, 0)
				_ = w.Bounds()
			}
		}()
	}
	wg.Wait()
	select {
	case err := <-fail:
		t.Fatal(err)
	default:
	}
}

func TestAnimationFlagIsAuthoritativeForFrameEntryPoints(t *testing.T) {
	data := encodeFrameAccessAnimation(t, false, true, fullCanvasSpecs(2))
	flagless := clearAnimationFlagForTest(t, data)
	w, err := ParseWebpBytes(flagless)
	if err != nil {
		t.Fatalf("lenient parse: %v", err)
	}
	if w.HasAnimation {
		t.Fatal("HasAnimation is still true after clearing the VP8X flag")
	}
	if len(w.ANMFs) != 2 {
		t.Fatalf("the flagless stream still carries %d parsed ANMFs", len(w.ANMFs))
	}
	if _, _, err := w.FramesWith(FrameOptions{}); err == nil {
		t.Fatal("FramesWith treated a flagless file as animated")
	}
	if _, _, err := w.FrameAt(0, FrameOptions{}); err == nil {
		t.Fatal("FrameAt treated a flagless file as animated")
	}
	if _, err := w.FrameIndex(); err == nil {
		t.Fatal("FrameIndex treated a flagless file as animated")
	}
	if _, err := w.AnimationInfo(); err == nil {
		t.Fatal("AnimationInfo treated a flagless file as animated")
	}
	if _, err := w.ToImage(); err == nil {
		t.Fatal("ToImage decoded the animation frames despite the cleared flag")
	}
	if _, err := w.Image(); err == nil {
		t.Fatal("Image decoded the animation frames despite the cleared flag")
	}
	img, _, err := image.Decode(bytes.NewReader(flagless))
	if err == nil || img != nil {
		t.Fatalf("image.Decode decoded a flagless animation-only file: %v, %v", img, err)
	}
}
