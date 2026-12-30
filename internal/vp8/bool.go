package vp8

import "encoding/binary"

// boolDecoder 是 RFC 6386 第 7 节的算术（布尔）熵解码器。
// 采用“range 减一”表示法：rngM1 保存 range-1，值窗口是一个 64 位定点数，
// 高 8 位是整数部分，其余 56 位是小数部分；比特流按 MSB 优先从窗口高端填入。
//
// boolDecoder is the arithmetic (boolean) entropy decoder of section 7 of
// RFC 6386. It follows the "range minus one" formulation: rngM1 holds
// range-1, and the value window is a 64-bit fixed point number whose top 8
// bits are the integer part and whose remaining 56 bits are fractional; the
// bitstream fills the top of the window most significant bit first.
type boolDecoder struct {
	buf   []byte
	pos   int
	rngM1 uint32
	bits  uint64
	nBits uint8
	eof   bool
}

// uniformProb 表示 50% 概率（即等概率位）所用的概率值。
// uniformProb codes a bit with 50% probability.
const uniformProb = 128

// renormShift 给出 range 小于 128 时需要左移的位数：rngM1+1 在 1..127
// 之间，移 8-bits.Len8(rngM1+1) 位后 range 首次达到 >= 128；其余值不需要
// 移位。查表替代了逐位左移的循环。
//
// renormShift gives the number of left shifts needed while range is below
// 128: rngM1+1 lies in 1..127 and needs 8-bits.Len8(rngM1+1) shifts before
// range first reaches >= 128; all other values need none. The table replaces
// the bit-by-bit shift loop.
var renormShift = func() (t [256]uint8) {
	for r := 1; r < 128; r++ {
		s := uint8(0)
		for v := r; v < 128; v <<= 1 {
			s++
		}
		t[r-1] = s
	}
	return t
}()

// init 将解码器复位到流起始状态：range-1 置为 254，值窗口清空。
// init resets the decoder to the start-of-stream state: rngM1 becomes 254
// and the value window is emptied.
func (d *boolDecoder) init(buf []byte) {
	d.buf = buf
	d.pos = 0
	d.rngM1 = 254
	d.bits = 0
	d.nBits = 0
	d.eof = false
}

// refill 把接下来的字节补到值窗口里已有比特的下方。窗口容得下 4 字节时
// 一次装入 32 位（大端装载，保证比特流顺序仍然从窗口高端往下排），只剩
// 尾巴时逐字节补齐。
//
// refill appends the next bytes below the bits already in the window.
// Whenever the window has room for four bytes it loads 32 bits at once (big
// endian, so the stream order still runs down from the top of the window);
// the tail is appended byte by byte.
func (d *boolDecoder) refill() {
	if d.pos+4 <= len(d.buf) && d.nBits <= 24 {
		d.bits |= uint64(binary.BigEndian.Uint32(d.buf[d.pos:])) << (32 - d.nBits)
		d.pos += 4
		d.nBits += 32
		return
	}
	for d.pos < len(d.buf) && d.nBits <= 48 {
		d.bits |= uint64(d.buf[d.pos]) << (56 - d.nBits)
		d.pos++
		d.nBits += 8
	}
}

// readBit 以给定的“取零概率”解码一个比特。
// readBit decodes one bit with the given probability of being zero.
func (d *boolDecoder) readBit(prob uint8) bool {
	if d.nBits <= 24 {
		d.refill()
		if d.nBits < 8 && d.pos >= len(d.buf) {
			d.eof = true
		}
	}
	split := (d.rngM1*uint32(prob))>>8 + 1
	// 高 8 位 >= split 等价于窗口 >= split<<56（低 56 位是纯小数，不影响
	// 比较）；用 64 位窗口时两分支都只做一次移位与一次减法。
	// Top 8 bits >= split is the same as window >= split<<56 (the low 56
	// bits are fractional and never decide the comparison); with the 64-bit
	// window both branches cost one shift and one subtract.
	bit := d.bits >= uint64(split)<<56
	if bit {
		d.rngM1 -= split
		d.bits -= uint64(split) << 56
	} else {
		d.rngM1 = split - 1
	}
	// 重归一化：range 最多左移 7 次即可恢复到 >= 128，位数直接查表。
	// Renormalize: at most seven shifts bring range back to >= 128; the
	// shift count comes straight from the table.
	s := renormShift[d.rngM1]
	d.rngM1 = d.rngM1<<s | (uint32(1)<<s - 1)
	d.bits <<= s
	d.nBits -= s
	return bit
}

// readUint 解码一个 n 比特无符号整数，最高位在前。
// readUint decodes an n bit unsigned integer, most significant bit first.
func (d *boolDecoder) readUint(prob uint8, n uint8) uint32 {
	var v uint32
	for ; n > 0; n-- {
		v <<= 1
		if d.readBit(prob) {
			v |= 1
		}
	}
	return v
}

// readInt 解码一个 n 比特幅值，后跟一个符号位。
// readInt decodes an n bit magnitude followed by a sign bit.
func (d *boolDecoder) readInt(prob uint8, n uint8) int32 {
	v := d.readUint(prob, n)
	if d.readBit(prob) {
		return -int32(v)
	}
	return int32(v)
}

// readOptionalInt 解码一个“很可能为零”的值：先解码一个存在位，
// 为 0 时直接返回，否则再解码完整的 int。
// readOptionalInt decodes a value that is likely zero: it decodes a
// presence bit first and returns 0 when that bit is clear; otherwise it
// decodes a full int.
func (d *boolDecoder) readOptionalInt(prob uint8, n uint8) int32 {
	if !d.readBit(prob) {
		return 0
	}
	return d.readInt(prob, n)
}
