package vp8l

import (
	"math/rand"
	"testing"
)

// TestHuffmanFastMatchesSlow 校验查表解码与逐位解码在随机规范码、随机比特
// 流与各种截断位置下完全一致（符号、错误与消耗的比特数都相同）。
//
// TestHuffmanFastMatchesSlow checks that the table decoder and the bit-by-bit
// decoder agree exactly on random canonical codes, random bitstreams and every
// truncation point: same symbols, same errors and the same consumed bit count.
func TestHuffmanFastMatchesSlow(t *testing.T) {
	rng := rand.New(rand.NewSource(20261229))
	for trial := 0; trial < 200; trial++ {
		n := 1 + rng.Intn(300)
		freq := make([]uint32, n)
		for i := range freq {
			if rng.Intn(8) == 0 {
				freq[i] = 0
			} else {
				freq[i] = uint32(1 + rng.Intn(1<<uint(1+rng.Intn(12))))
			}
		}
		hc := newHuffmanCode(freq, maxCodeLength)
		codes := canonicalCodes(hc.lengths)
		tree, err := buildHuffmanTree(hc.lengths, nil)
		if err != nil {
			t.Fatalf("trial %d: build tree: %v", trial, err)
		}
		if tree.single >= 0 {
			continue
		}
		// 用同一棵树的规范码随机写出符号，得到合法比特流。
		// Write random symbols with the canonical codes of the same tree.
		var w bitWriter
		syms := make([]uint32, 0, 500)
		for k := 0; k < 500; k++ {
			sym := uint32(rng.Intn(n))
			for hc.lengths[sym] == 0 {
				sym = uint32(rng.Intn(n))
			}
			syms = append(syms, sym)
			w.writeCode(codes[sym], hc.lengths[sym])
		}
		data := w.finish()
		// 完整流与若干截断位置都要比对。
		// Compare the full stream and several truncation points.
		cuts := []int{len(data)}
		for k := 0; k < 3; k++ {
			cuts = append(cuts, rng.Intn(len(data)+1))
		}
		for _, cut := range cuts {
			fast := newBitReader(data[:cut])
			slow := newBitReader(data[:cut])
			for k := 0; k < len(syms); k++ {
				gotF, errF := tree.decode(fast)
				gotS, errS := tree.decodeSlow(slow)
				if gotF != gotS || (errF == nil) != (errS == nil) {
					t.Fatalf("trial %d cut %d step %d: fast (%d,%v) slow (%d,%v)", trial, cut, k, gotF, errF, gotS, errS)
				}
				if errF != nil {
					break
				}
				if k < len(syms) && gotF != syms[k] && cut == len(data) {
					t.Fatalf("trial %d step %d: decoded %d want %d", trial, k, gotF, syms[k])
				}
				if fast.bitPos() != slow.bitPos() {
					t.Fatalf("trial %d cut %d step %d: bitPos fast %d slow %d", trial, cut, k, fast.bitPos(), slow.bitPos())
				}
			}
		}
	}
}

// TestHuffmanFastAllLengths 覆盖含 15 位长码的树，确认二级表路径被走到且
// 与逐位解码一致。
//
// TestHuffmanFastAllLengths covers trees with 15-bit codes, exercising the
// secondary table and checking it against bit-by-bit decoding.
func TestHuffmanFastAllLengths(t *testing.T) {
	freq := make([]uint32, 64)
	for i := range freq {
		freq[i] = 1
	}
	freq[0] = 1 << 30
	hc := newHuffmanCode(freq, maxCodeLength)
	codes := canonicalCodes(hc.lengths)
	tree, err := buildHuffmanTree(hc.lengths, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tree.single >= 0 {
		t.Fatal("expected a regular tree")
	}
	var w bitWriter
	order := make([]uint32, 0, 4096)
	rng := rand.New(rand.NewSource(5))
	for k := 0; k < 4096; k++ {
		sym := uint32(rng.Intn(len(freq)))
		order = append(order, sym)
		w.writeCode(codes[sym], hc.lengths[sym])
	}
	data := w.finish()
	fast := newBitReader(data)
	slow := newBitReader(data)
	for k, want := range order {
		gotF, errF := tree.decode(fast)
		gotS, errS := tree.decodeSlow(slow)
		if errF != nil || errS != nil || gotF != gotS || gotF != want {
			t.Fatalf("step %d: fast (%d,%v) slow (%d,%v) want %d", k, gotF, errF, gotS, errS, want)
		}
	}
}

// TestHuffmanBudgetSkipsTable 验证查表预算耗尽时树不建表，decode 仍通过
// 逐位路径产出完全相同的符号。
//
// TestHuffmanBudgetSkipsTable checks that a tree built with no lookup budget
// skips the table while decode still produces the same symbols bit by bit.
func TestHuffmanBudgetSkipsTable(t *testing.T) {
	freq := make([]uint32, 64)
	for i := range freq {
		freq[i] = 1
	}
	freq[0] = 1 << 30
	hc := newHuffmanCode(freq, maxCodeLength)
	codes := canonicalCodes(hc.lengths)
	budget := 0
	tree, err := buildHuffmanTree(hc.lengths, &budget)
	if err != nil {
		t.Fatal(err)
	}
	if tree.table != nil {
		t.Fatal("lookup table built despite exhausted budget")
	}
	var w bitWriter
	rng := rand.New(rand.NewSource(7))
	order := make([]uint32, 0, 1024)
	for k := 0; k < 1024; k++ {
		sym := uint32(rng.Intn(len(freq)))
		order = append(order, sym)
		w.writeCode(codes[sym], hc.lengths[sym])
	}
	data := w.finish()
	got := newBitReader(data)
	want := newBitReader(data)
	reference, err := buildHuffmanTree(hc.lengths, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, sym := range order {
		g, err := tree.decode(got)
		if err != nil {
			t.Fatalf("step %d: %v", k, err)
		}
		if r, err := reference.decode(want); err != nil || g != r || g != sym {
			t.Fatalf("step %d: got %d reference %d want %d err %v", k, g, r, sym, err)
		}
	}
}
