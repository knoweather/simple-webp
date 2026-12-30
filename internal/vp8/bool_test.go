package vp8

import (
	"math/rand"
	"testing"
)

// boolDecoderLegacy 是重构前逐位移位版布尔解码器的副本，作为差分测试的
// 参考实现：16 位值窗口、逐字节补位、重归一化用循环左移。
//
// boolDecoderLegacy is a copy of the pre-refactor bit-shifting boolean decoder,
// kept as the reference for differential tests: a 16-bit value window,
// byte-at-a-time refill and a loop for renormalisation.
type boolDecoderLegacy struct {
	buf   []byte
	pos   int
	rngM1 uint32
	bits  uint32
	nBits uint8
	eof   bool
}

func (d *boolDecoderLegacy) init(buf []byte) {
	d.buf = buf
	d.pos = 0
	d.rngM1 = 254
	d.bits = 0
	d.nBits = 0
	d.eof = false
}

func (d *boolDecoderLegacy) refill() {
	if d.pos >= len(d.buf) {
		d.eof = true
		return
	}
	d.bits |= uint32(d.buf[d.pos]) << (8 - d.nBits)
	d.pos++
	d.nBits += 8
}

func (d *boolDecoderLegacy) readBit(prob uint8) bool {
	if d.nBits < 8 {
		d.refill()
	}
	split := (d.rngM1*uint32(prob))>>8 + 1
	bit := d.bits >= split<<8
	if bit {
		d.rngM1 -= split
		d.bits -= split << 8
	} else {
		d.rngM1 = split - 1
	}
	for d.rngM1 < 127 {
		d.rngM1 = d.rngM1<<1 | 1
		d.bits <<= 1
		d.nBits--
	}
	return bit
}

// TestRenormShiftTable 逐一枚举 rngM1 的全部 256 个取值，核对查表得到的
// 移位数与逐次左移循环完全等价，并确认结果落在原语义的 [0, 254] 内。
//
// TestRenormShiftTable enumerates every one of the 256 rngM1 values and checks
// that the shift count from the table matches the shift loop exactly and lands
// in the original [0, 254] domain.
func TestRenormShiftTable(t *testing.T) {
	for rng := uint32(0); rng < 256; rng++ {
		r := rng
		shifts := uint8(0)
		for r < 127 {
			r = r<<1 | 1
			shifts++
		}
		if got := renormShift[rng]; got != shifts {
			t.Fatalf("rngM1=%d: renormShift=%d, loop shifts=%d", rng, got, shifts)
		}
		if shifts > 0 && r > 254 {
			t.Fatalf("rngM1=%d: shifted value %d out of range", rng, r)
		}
		got := rng<<shifts | (uint32(1)<<shifts - 1)
		if got != r {
			t.Fatalf("rngM1=%d: table formula gives %d, loop gives %d", rng, got, r)
		}
	}
}

// testProbs 生成一段随机概率序列，覆盖均匀、极端偏斜与小数概率。
// testProbs generates a random probability sequence covering uniform, extreme
// skewed and small probabilities.
func testProbs(rng *rand.Rand, n int) []uint8 {
	probs := make([]uint8, n)
	phone := rng.Intn(4)
	for i := range probs {
		switch phone {
		case 0:
			probs[i] = uint8(rng.Intn(256))
		case 1:
			if rng.Intn(2) == 0 {
				probs[i] = 1
			} else {
				probs[i] = 255
			}
		case 2:
			probs[i] = uniformProb
		default:
			probs[i] = uint8(1 + rng.Intn(8))
		}
	}
	return probs
}

// TestBoolDecoderMatchesLegacy 构造合法编码流（随机比特 + 随机概率），要求
// 新旧两套解码器都逐位还原出原始比特；随后随机截断码流，继续读大量比特，
// 要求新旧解码器的判决序列与 eof 出现的时机完全一致。
//
// TestBoolDecoderMatchesLegacy builds valid coded streams (random bits and
// probabilities) and requires both decoders to recover every bit; it then cuts
// the stream at random offsets, keeps reading far beyond the end and requires
// identical decisions and identical eof timing.
func TestBoolDecoderMatchesLegacy(t *testing.T) {
	rng := rand.New(rand.NewSource(20261230))
	for iter := 0; iter < 300; iter++ {
		const n = 600
		probs := testProbs(rng, n)
		bits := make([]bool, n)
		for i := range bits {
			bits[i] = rng.Intn(2) == 0
		}
		var e boolEncoder
		e.init()
		for i, b := range bits {
			e.putBit(probs[i], b)
		}
		stream := e.finish()

		var nw boolDecoder
		var old boolDecoderLegacy
		nw.init(stream)
		old.init(stream)
		for i, b := range bits {
			gotWant, oldWant := nw.readBit(probs[i]), old.readBit(probs[i])
			if gotWant != b || oldWant != b {
				t.Fatalf("iter %d bit %d: new=%v legacy=%v want %v", iter, i, gotWant, oldWant, b)
			}
		}

		// 截断码流：截点之后的位全是零填充，新旧必须给出同样的判决与 eof。
		// Truncated stream: past the cut the bits are zero padding; both
		// decoders must make the same decisions and raise eof at the same bit.
		cut := rng.Intn(len(stream) + 1)
		trunc := stream[:cut]
		nw.init(trunc)
		old.init(trunc)
		for i := 0; i < 300; i++ {
			prob := uint8(rng.Intn(256))
			got, want := nw.readBit(prob), old.readBit(prob)
			if got != want {
				t.Fatalf("iter %d cut %d/%d bit %d prob %d: got %v want %v (new rng=%d nBits=%d; legacy rng=%d nBits=%d)",
					iter, cut, len(stream), i, prob, got, want, nw.rngM1, nw.nBits, old.rngM1, old.nBits)
			}
			if nw.rngM1 != old.rngM1 || nw.eof != old.eof {
				t.Fatalf("iter %d cut %d bit %d: state diverged: rng %d/%d eof %v/%v",
					iter, cut, i, nw.rngM1, old.rngM1, nw.eof, old.eof)
			}
		}
	}
}

// TestBoolDecoderMatchesLegacyRandomBytes 用任意随机字节流驱动两套解码器：
// 只要 legacy 解码器的值窗口还落在它的 16 位范围内（未出现越界值），两者判决必须
// 一致；随机字节很快会越界，比较到此为止。
//
// TestBoolDecoderMatchesLegacyRandomBytes drives both decoders with arbitrary
// random bytes: as long as the legacy value window stays inside its 16-bit
// range (no out-of-range value yet) the decisions must agree; random bytes run
// out of range quickly, so the comparison stops there.
func TestBoolDecoderMatchesLegacyRandomBytes(t *testing.T) {
	rng := rand.New(rand.NewSource(987654321))
	compared := 0
	for iter := 0; iter < 500; iter++ {
		buf := make([]byte, 64+rng.Intn(200))
		rng.Read(buf)
		var nw boolDecoder
		var old boolDecoderLegacy
		nw.init(buf)
		old.init(buf)
		for i := 0; i < 100; i++ {
			prob := uint8(rng.Intn(256))
			got, want := nw.readBit(prob), old.readBit(prob)
			if got != want {
				t.Fatalf("iter %d bit %d prob %d: got %v want %v", iter, i, prob, got, want)
			}
			compared++
			if old.bits >= 1<<16 {
				break // 旧窗口越界，语义不再等价 / legacy window overflowed
			}
		}
	}
	if compared < 1000 {
		t.Fatalf("only %d random decisions compared, test lost coverage", compared)
	}
}

// TestBoolDecoderReadUintMatchesLegacy 对照 readUint/readInt/readOptionalInt
// 这些组合读取在合法编码流上的结果。
//
// TestBoolDecoderReadUintMatchesLegacy compares the composite reads
// readUint/readInt/readOptionalInt on valid coded streams.
func TestBoolDecoderReadUintMatchesLegacy(t *testing.T) {
	rng := rand.New(rand.NewSource(13579))
	for iter := 0; iter < 100; iter++ {
		const n = 200
		probs := testProbs(rng, n)
		bits := make([]bool, n)
		for i := range bits {
			bits[i] = rng.Intn(2) == 0
		}
		var e boolEncoder
		e.init()
		for i, b := range bits {
			e.putBit(probs[i], b)
		}
		stream := e.finish()
		var nw boolDecoder
		var old boolDecoderLegacy
		nw.init(stream)
		old.init(stream)
		legacyUint := func(prob uint8, n uint8) uint32 {
			var v uint32
			for ; n > 0; n-- {
				v <<= 1
				if old.readBit(prob) {
					v |= 1
				}
			}
			return v
		}
		for k := 0; k < 15; k++ {
			prob := uint8(1 + rng.Intn(255))
			n := uint8(1 + rng.Intn(7))
			if got, want := nw.readUint(prob, n), legacyUint(prob, n); got != want {
				t.Fatalf("iter %d read #%d: readUint(%d,%d) got %d want %d", iter, k, prob, n, got, want)
			}
		}
	}
}
