package vp8l

import "math/bits"

// maxCodeLength 是规范允许的最长哈夫曼码长（比特）。
// maxCodeLength is the longest Huffman code length (bits) allowed by the spec.
const maxCodeLength = 15

// kCodeLengthCodeOrder 是位流中存储 19 个码长编码之码长的顺序表（规范 Table 3-3）。
// kCodeLengthCodeOrder is the order in which the 19 code length code lengths
// are stored in the bitstream (spec Table 3-3).
var kCodeLengthCodeOrder = [19]int{17, 18, 0, 1, 2, 3, 4, 5, 16, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}

// huffmanTree 是一棵规范前缀码树：符号按码长计数（counts）逐位解码，
// 方式与 DEFLATE 规范码的解码完全相同。
// huffmanTree is a canonical prefix code. Codes are decoded one bit at a time
// walking the code length counts, the same way the canonical codes of DEFLATE
// are decoded.
type huffmanTree struct {
	counts  [maxCodeLength + 1]uint32
	symbols []uint16
	// single 是只有一个叶子的树所对应的符号；这种树每个符号消耗 0 比特，
	// 普通树则取值 -1。
	// single is the symbol of a tree that has only one leaf; such a tree
	// consumes zero bits per symbol. It is -1 for a regular tree.
	single int32
	// table 是查表解码用的表：前 256 项是 8 位根表，后续是 128 项一块的
	// 二级表。根表条目 bit31 为 0 时是符号项 (len<<16)|sym（len 为 1..8）；
	// bit31 为 1 时 (e>>8)&0x7fffff 指向二级表起始下标，用接下来的 7 位
	// 索引；二级表条目同样是 (len<<16)|sym（len 为 9..15）。0 表示非法。
	// table is the lookup table of the fast decoder: the first 256 entries are
	// the 8-bit root table and later 128-entry blocks are secondary tables.
	// A root entry with bit 31 clear is a symbol entry (len<<16)|sym (len
	// 1..8); with bit 31 set, (e>>8)&0x7fffff points at the secondary table
	// indexed by the next 7 bits, whose entries are also (len<<16)|sym (len
	// 9..15). Zero marks an invalid entry.
	table []uint32
}

// 查表解码的参数：8 位根表 + 7 位二级表，覆盖最长 15 位的码。
// Lookup decoding parameters: an 8-bit root table plus 7-bit secondary tables,
// covering codes up to 15 bits.
const (
	huffRootBits = 8
	huffRootSize = 1 << huffRootBits
	huffSubBits  = maxCodeLength - huffRootBits
	huffSubSize  = 1 << huffSubBits

	// 查表条目的打包格式：低 16 位是符号，再往上是码长；根表高位置位表示
	// 这是一个二级表指针，余下的位存放二级表在 table 里的起始下标。
	// Packed table entry: the low 16 bits hold the symbol, the next bits hold
	// the code length; a root entry with the high bit set is a secondary-table
	// pointer whose remaining bits index into table.
	tableSubFlag    = 1 << 31
	tableSymbolMask = 0xffff
	tableLenShift   = 16
	tablePtrShift   = 8
	tablePtrMask    = 0x7fffff

	// maxHuffmanTableBytes 限制一次解码里查表结构的总量。正常图像的码组
	// 用不到 1 MB；畸形流可以声明最多 65536 个码组、每组五棵树，每棵树
	// 一张根表再加若干二级表，总量就能放大到数百 MB。预算用完后剩下的树
	// 不建表、退回逐位解码，结果不变。
	//
	// maxHuffmanTableBytes caps the lookup tables built in one decode. Normal
	// images use under 1 MB; a malformed stream can declare up to 65536 groups
	// of five trees each, each tree a root table plus secondary tables, which
	// would otherwise grow into hundreds of megabytes. Once the budget is
	// spent the remaining trees skip the table and decode bit by bit instead,
	// with identical results.
	tableEntryBytes      = 4
	maxHuffmanTableBytes = 8 << 20
)

// decode 从位流中解出一个符号；遇到非法码时返回 errBadHuffmanCode。
// 正常情况下走查表快路径：窗口里不足 15 位时先补位，根表命中就消耗码长
// 并返回；根表指向二级表时再用接下来的 7 位查二级表。窗口剩余比特不足、
// 表项非法或位流截断时退回逐位路径，错误行为与逐位解码完全一致。
//
// decode reads one symbol from the bitstream. It returns errBadHuffmanCode
// when the bits walked do not match any code. The normal case takes the
// table lookup fast path: it refills the window when fewer than 15 bits are
// buffered, a root hit consumes the code length and returns, and a root
// pointer looks up the secondary table with the next 7 bits. Short windows,
// invalid entries and truncated input fall back to the bit-by-bit path, so
// the error behaviour is identical to bit-by-bit decoding.
func (h *huffmanTree) decode(br *bitReader) (uint32, error) {
	// 普通树（table 非空）走查表快路径；单叶树（table 为空）直接给符号；
	// 其余情况（窗口不足、非法表项、截断）退回逐位参考路径。
	// Regular trees (non-nil table) take the table fast path; single leaf
	// trees (nil table) return their symbol; everything else (short window,
	// invalid entry, truncation) falls back to the bit-by-bit reference path.
	if h.table != nil {
		if br.nbits < maxCodeLength {
			br.fill()
		}
		if br.nbits >= huffRootBits {
			e := h.table[br.bits&(huffRootSize-1)]
			if e&tableSubFlag == 0 {
				if e != 0 {
					n := uint(e >> tableLenShift)
					br.bits >>= n
					br.nbits -= n
					return e & tableSymbolMask, nil
				}
			} else if br.nbits >= maxCodeLength {
				base := int(e>>tablePtrShift) & tablePtrMask
				sub := h.table[base+int((br.bits>>huffRootBits)&(huffSubSize-1))]
				if sub != 0 {
					n := uint(sub >> tableLenShift)
					br.bits >>= n
					br.nbits -= n
					return sub & tableSymbolMask, nil
				}
			}
		}
		return h.decodeSlow(br)
	}
	if h.single >= 0 {
		return uint32(h.single), nil
	}
	return h.decodeSlow(br)
}

// decodeSlow 是逐位遍历规范码表的参考解码，用于快路径无法处理的边界情况。
//
// decodeSlow walks the canonical code table bit by bit; it handles the edge
// cases the fast path leaves alone.
func (h *huffmanTree) decodeSlow(br *bitReader) (uint32, error) {
	var code, first, index uint32
	for l := 1; l <= maxCodeLength; l++ {
		code |= br.readBits(1)
		count := h.counts[l]
		if code-first < count {
			return uint32(h.symbols[index+code-first]), nil
		}
		index += count
		first = (first + count) << 1
		code <<= 1
	}
	return 0, errBadHuffmanCode
}

// buildTable 为规范码建查表结构：码字按码长升序、同码长按符号升序分配，
// 与 h.symbols 的排列一致；流里的比特按 MSB 优先进入码字，而位窗口是
// LSB 优先，所以索引前先把码字反转。
//
// buildTable builds the lookup tables for the canonical code: codes are
// assigned by ascending length and ascending symbol within a length, matching
// the layout of h.symbols. Bits enter the code MSB first while the bit window
// is LSB first, so the code word is bit-reversed before indexing.
func (h *huffmanTree) buildTable(budget *int) {
	var next [maxCodeLength + 1]uint32
	var code uint32
	for l := 1; l <= maxCodeLength; l++ {
		code = (code + h.counts[l-1]) << 1
		next[l] = code
	}
	// 先数出需要几块二级表，按预算决定要不要建，避免畸形流先分配再丢弃。
	// Count the secondary tables first and check the budget before allocating,
	// so a malformed stream cannot trigger the allocation up front.
	var longPrefix [huffRootSize]bool
	subTables := 0
	for l := huffRootBits + 1; l <= maxCodeLength; l++ {
		for c := uint32(0); c < h.counts[l]; c++ {
			rev := bits.Reverse32(next[l]+c) >> (32 - l)
			if prefix := rev & (huffRootSize - 1); !longPrefix[prefix] {
				longPrefix[prefix] = true
				subTables++
			}
		}
	}
	bytes := (huffRootSize + subTables*huffSubSize) * tableEntryBytes
	if budget != nil {
		if bytes > *budget {
			return
		}
		*budget -= bytes
	}
	table := make([]uint32, huffRootSize)
	idx := 0
	for l := 1; l <= maxCodeLength; l++ {
		for c := uint32(0); c < h.counts[l]; c++ {
			sym := uint32(h.symbols[idx])
			idx++
			rev := bits.Reverse32(next[l]+c) >> (32 - l)
			entry := uint32(l)<<tableLenShift | sym
			if l <= huffRootBits {
				step := uint32(1) << l
				for i := rev; i < huffRootSize; i += step {
					table[i] = entry
				}
				continue
			}
			prefix := rev & (huffRootSize - 1)
			ptr := table[prefix]
			if ptr&tableSubFlag == 0 {
				ptr = uint32(len(table))<<tablePtrShift | tableSubFlag
				table[prefix] = ptr
				table = append(table, make([]uint32, huffSubSize)...)
			}
			base := int(ptr>>tablePtrShift) & tablePtrMask
			sub := rev >> huffRootBits
			step := uint32(1) << (l - huffRootBits)
			for i := sub; i < huffSubSize; i += step {
				table[base+int(i)] = entry
			}
		}
	}
	h.table = table
}

// buildHuffmanTree 由每个符号的码长构造规范前缀码：码集必须完备，
// 唯一例外是只有一个叶子的树（该符号用 0 比特编码）。
// buildHuffmanTree builds a canonical prefix code out of per-symbol code
// lengths. The code must be complete, except for the single leaf case where
// the one symbol is coded with zero bits.
func buildHuffmanTree(lengths []uint32, budget *int) (*huffmanTree, error) {
	h := &huffmanTree{single: -1}
	total := 0
	last := -1
	for sym, l := range lengths {
		if l > maxCodeLength {
			return nil, errBadHuffmanCode
		}
		if l > 0 {
			h.counts[l]++
			total++
			last = sym
		}
	}
	if total == 0 {
		return nil, errBadHuffmanCode
	}
	if total == 1 {
		h.single = int32(last)
		return h, nil
	}

	// 码集必须完备：二叉树的每个分支都要被用到（Kraft 不等式取等）。
	// The code must be complete: every branch of the binary tree is used
	// (Kraft inequality holds with equality).
	left := 1
	for l := 1; l <= maxCodeLength; l++ {
		left <<= 1
		left -= int(h.counts[l])
		if left < 0 {
			return nil, errBadHuffmanCode
		}
	}
	if left != 0 {
		return nil, errBadHuffmanCode
	}

	// symbols 先按码长、再按符号值排序，正是解码器逐位遍历所依赖的规范序。
	// Symbols are stored ordered by code length, then by symbol value, which
	// is the canonical ordering the decoder walks.
	h.symbols = make([]uint16, total)
	var offsets [maxCodeLength + 2]uint32
	for l := 1; l <= maxCodeLength; l++ {
		offsets[l+1] = offsets[l] + h.counts[l]
	}
	for sym, l := range lengths {
		if l > 0 {
			h.symbols[offsets[l]] = uint16(sym)
			offsets[l]++
		}
	}
	h.buildTable(budget)
	return h, nil
}

// readHuffmanCode 从位流读取一段前缀码描述，并为 alphabetSize 个符号的字母表
// 构建解码树。
// readHuffmanCode reads one prefix code description from the bitstream and
// builds the tree for an alphabet of alphabetSize symbols.
func readHuffmanCode(br *bitReader, alphabetSize int, budget *int) (*huffmanTree, error) {
	lengths := make([]uint32, alphabetSize)

	// 简单码：一或两个符号，各用 1 比特编码。
	// Simple code: one or two symbols, each coded with one bit.
	if br.readBit() == 1 {
		numSymbols := int(br.readBits(1)) + 1
		firstIs8Bits := br.readBits(1)
		sym0 := int(br.readBits(uint(1 + 7*firstIs8Bits)))
		if sym0 >= alphabetSize {
			return nil, errBadHuffmanCode
		}
		lengths[sym0] = 1
		if numSymbols == 2 {
			sym1 := int(br.readBits(8))
			if sym1 >= alphabetSize {
				return nil, errBadHuffmanCode
			}
			lengths[sym1] = 1
		}
		return buildHuffmanTree(lengths, budget)
	}

	// 普通码：码长本身再用一层前缀码编码。
	// Normal code: the code lengths are themselves prefix coded.
	numCodeLengths := int(br.readBits(4)) + 4
	var clLengths [19]uint32
	for i := 0; i < numCodeLengths; i++ {
		clLengths[kCodeLengthCodeOrder[i]] = br.readBits(3)
	}
	clTree, err := buildHuffmanTree(clLengths[:], budget)
	if err != nil {
		return nil, err
	}

	maxSymbol := alphabetSize
	if br.readBit() == 1 {
		nbits := 2 + 2*int(br.readBits(3))
		maxSymbol = 2 + int(br.readBits(uint(nbits)))
		if maxSymbol > alphabetSize {
			return nil, errBadHuffmanCode
		}
	}

	// 码 16 重复上一个非零码长，17 和 18 输出连续的零。
	// Code 16 repeats the previous non zero length; 17 and 18 emit zero runs.
	prevCodeLen := uint32(8)
	symbol := 0
	for symbol < alphabetSize && maxSymbol > 0 {
		maxSymbol--
		codeLen, err := clTree.decode(br)
		if err != nil {
			return nil, err
		}
		if codeLen < 16 {
			lengths[symbol] = codeLen
			if codeLen != 0 {
				prevCodeLen = codeLen
			}
			symbol++
			continue
		}
		var repeat int
		value := uint32(0)
		switch codeLen {
		case 16:
			repeat = int(br.readBits(2)) + 3
			value = prevCodeLen
		case 17:
			repeat = int(br.readBits(3)) + 3
		case 18:
			repeat = int(br.readBits(7)) + 11
		default:
			return nil, errBadHuffmanCode
		}
		if symbol+repeat > alphabetSize {
			return nil, errBadHuffmanCode
		}
		for i := 0; i < repeat; i++ {
			lengths[symbol] = value
			symbol++
		}
	}
	if br.err != nil {
		return nil, br.err
	}
	return buildHuffmanTree(lengths, budget)
}
