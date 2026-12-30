package vp8l

import "fmt"

const (
	maxDimension  = 1 << 14
	maxTransforms = 4
	maxDepth      = 8
	// maxHuffmanGroups 限制 meta 前缀码引用的码组数量，防止损坏的码流无节制地分配 Huffman 树。
	//
	// maxHuffmanGroups bounds the meta prefix code count so a corrupt file
	// cannot allocate an unbounded number of trees.
	maxHuffmanGroups = 1 << 16

	// 绿通道字母表由字面量、长度码与颜色缓存引用拼成；红、蓝、alpha 各 256 个
	// 字面量符号，距离码 40 个。
	// The green alphabet holds literals, length codes and cache references; red,
	// blue and alpha hold 256 literal symbols each, and the distance code has 40.
	numLiteralCodes  = 256
	numLengthCodes   = 24
	numDistanceCodes = 40
	// greenAlphabetBase 是绿通道字母表的基址：字面量与长度码。颜色缓存引用
	// 排在其后，故完整的绿字母表还要加上缓存容量。
	// greenAlphabetBase is the base of the green alphabet (literals and length codes).
	greenAlphabetBase = numLiteralCodes + numLengthCodes
	// pixelHashMul 是颜色缓存与 LZ 标签共用的像素哈希乘子。
	// pixelHashMul is the pixel hash multiplier shared by the colour cache and
	// the LZ tag.
	pixelHashMul = 0x1e35a7bd
	// lzMix1 / lzMix2 是 lzHash 三像素混洗的另两个乘数。
	// lzMix1 and lzMix2 are the other two multipliers in the three-pixel lzHash mix.
	lzMix1 = 0x85ebca6b
	lzMix2 = 0xc2b2ae35
	// metaGroupMask 从 meta 图像像素的绿色与红色通道里取出码组下标。
	// metaGroupMask extracts the group index from the green and red channels of
	// a meta-image pixel.
	metaGroupMask = 0xffff
)

// planeCodeToXY 把 120 个短距离码映射为 (x, y) 偏移；码值本身按 1 起始（索引 = 码 - 1）。
//
// planeCodeToXY maps the 120 short distance codes to a (x, y) offset.
// Codes are 1-based, so index = code - 1.
var planeCodeToXY = [120][2]int8{
	{0, 1}, {1, 0}, {1, 1}, {-1, 1}, {0, 2}, {2, 0}, {1, 2},
	{-1, 2}, {2, 1}, {-2, 1}, {2, 2}, {-2, 2}, {0, 3}, {3, 0},
	{1, 3}, {-1, 3}, {3, 1}, {-3, 1}, {2, 3}, {-2, 3}, {3, 2},
	{-3, 2}, {0, 4}, {4, 0}, {1, 4}, {-1, 4}, {4, 1}, {-4, 1},
	{3, 3}, {-3, 3}, {2, 4}, {-2, 4}, {4, 2}, {-4, 2}, {0, 5},
	{3, 4}, {-3, 4}, {4, 3}, {-4, 3}, {5, 0}, {1, 5}, {-1, 5},
	{5, 1}, {-5, 1}, {2, 5}, {-2, 5}, {5, 2}, {-5, 2}, {4, 4},
	{-4, 4}, {3, 5}, {-3, 5}, {5, 3}, {-5, 3}, {0, 6}, {6, 0},
	{1, 6}, {-1, 6}, {6, 1}, {-6, 1}, {2, 6}, {-2, 6}, {6, 2},
	{-6, 2}, {4, 5}, {-4, 5}, {5, 4}, {-5, 4}, {3, 6}, {-3, 6},
	{6, 3}, {-6, 3}, {0, 7}, {7, 0}, {1, 7}, {-1, 7}, {5, 5},
	{-5, 5}, {7, 1}, {-7, 1}, {4, 6}, {-4, 6}, {6, 4}, {-6, 4},
	{2, 7}, {-2, 7}, {7, 2}, {-7, 2}, {3, 7}, {-3, 7}, {7, 3},
	{-7, 3}, {5, 6}, {-5, 6}, {6, 5}, {-6, 5}, {8, 0}, {4, 7},
	{-4, 7}, {7, 4}, {-7, 4}, {8, 1}, {8, 2}, {6, 6}, {-6, 6},
	{8, 3}, {5, 7}, {-5, 7}, {7, 5}, {-7, 5}, {8, 4}, {6, 7},
	{-6, 7}, {7, 6}, {-7, 6}, {8, 5}, {7, 7}, {-7, 7}, {8, 6},
	{8, 7},
}

// huffmanGroup 是对一个块组编码的五棵前缀码树（绿、红、蓝、alpha 与距离）。
//
// huffmanGroup is the set of five prefix codes that codes one block group.
type huffmanGroup struct {
	green, red, blue, alpha, dist *huffmanTree
}

// decoder 持有码流读取器与递归深度计数；深度计数用于限制子图像的嵌套层数。
//
// decoder holds the bit-stream reader and a recursion depth counter; the
// depth counter bounds how deeply sub-images may nest.
type decoder struct {
	br    *bitReader
	depth int
	// tableBudget 是本次解码还能用来建查表结构的字节数，见
	// maxHuffmanTableBytes。
	//
	// tableBudget is how many more bytes of lookup tables this decode may
	// allocate, see maxHuffmanTableBytes.
	tableBudget int
}

// decodeImageStream 解码一幅空间编码图像：仅顶层图像可携带变换，子分辨率图像
// （预测器数据、颜色数据、meta 前缀数据与调色板）都是普通熵编码图像。
// 变换按写入顺序读取，逆变换按相反顺序应用。
//
// decodeImageStream decodes one spatially coded image. Only the top level
// image carries transforms, the sub-resolution images (predictor data, color
// data, meta prefix data and the palette) are plain entropy coded images.
// Transforms are read in stream order and applied in reverse order.
func (d *decoder) decodeImageStream(width, height int, isLevel0 bool) ([]uint32, error) {
	if width <= 0 || height <= 0 || width > maxDimension || height > maxDimension {
		return nil, errBadBitstream
	}
	if d.depth > maxDepth {
		return nil, errBadBitstream
	}
	d.depth++
	defer func() { d.depth-- }()

	var transforms []*transform
	if isLevel0 {
		// 规范允许每种变换最多出现一次；libwebp 把重复视为损坏码流，解码端
		// 也要拒绝，否则会按与编码器不同的顺序叠加逆变换。
		// The spec allows each transform type at most once. libwebp rejects
		// repeats as corrupt, and so must we: applying two inverse transforms
		// of the same kind would disagree with a conformant decoder.
		var seen uint8
		for d.br.readBit() == 1 {
			if len(transforms) >= maxTransforms {
				return nil, errBadBitstream
			}
			t, err := d.readTransform(width, height)
			if err != nil {
				return nil, fmt.Errorf("transform %d: %w", len(transforms), err)
			}
			bit := uint8(1) << uint(t.kind)
			if seen&bit != 0 {
				return nil, errBadBitstream
			}
			seen |= bit
			transforms = append(transforms, t)
			if t.kind == transformColorIndexing {
				// 索引打包使存储宽度按 1<<t.bits 缩小，此处还原为子图像宽度。
				// Index packing downsamples the stored image by 1<<t.bits;
				// recover the stored sub-image width here.
				width = divRoundUp(width, 1<<t.bits)
			}
		}
		if d.br.err != nil {
			return nil, d.br.err
		}
	}

	pix, err := d.decodeEntropyImage(width, height, isLevel0)
	if err != nil {
		return nil, err
	}
	for i := len(transforms) - 1; i >= 0; i-- {
		pix, err = transforms[i].inverse(pix)
		if err != nil {
			return nil, err
		}
	}
	return pix, nil
}

// readTransform 读取一条变换描述及其数据；子图像宽度按各变换的块大小缩放。
//
// readTransform reads one transform description and its data. The sub-image
// dimensions are scaled down by the transform's block size.
func (d *decoder) readTransform(width, height int) (*transform, error) {
	kind := int(d.br.readBits(2))
	t := &transform{kind: kind, xsize: width, ysize: height}
	switch kind {
	case transformPredictor, transformColor:
		t.bits = int(d.br.readBits(3)) + 2
		subW := divRoundUp(width, 1<<t.bits)
		subH := divRoundUp(height, 1<<t.bits)
		data, err := d.decodeImageStream(subW, subH, false)
		if err != nil {
			return nil, err
		}
		t.data = data
	case transformSubtractGreen:
		// 该变换不携带数据 / this transform carries no data
	case transformColorIndexing:
		numColors := int(d.br.readBits(8)) + 1
		data, err := d.decodeImageStream(numColors, 1, false)
		if err != nil {
			return nil, err
		}
		t.data = expandColorMap(data, numColors)
		t.bits = packingBits(numColors)
	}
	if d.br.err != nil {
		return nil, d.br.err
	}
	return t, nil
}

// decodeEntropyImage 解码颜色缓存信息、meta 前缀码图像与 LZ77 编码的像素流。
// 仅顶层图像可携带 meta 前缀图像，子分辨率图像是普通熵编码图像。
// 码组数量由 meta 图像中的最大索引推导，并受 maxHuffmanGroups 限制。
//
// decodeEntropyImage decodes the color cache info, the meta prefix codes and
// the LZ77 coded pixel stream. Only the top level image may carry a meta
// prefix image, the sub-resolution images are plain entropy coded images.
// The group count derives from the largest index in the meta image and is
// bounded by maxHuffmanGroups.
func (d *decoder) decodeEntropyImage(width, height int, allowMeta bool) ([]uint32, error) {
	cacheBits := 0
	if d.br.readBit() == 1 {
		cacheBits = int(d.br.readBits(4))
		if cacheBits < 1 || cacheBits > 11 {
			return nil, errBadBitstream
		}
	}

	var huffImage []uint32
	metaBits := 0
	metaWidth := 0
	if allowMeta && d.br.readBit() == 1 {
		metaBits = int(d.br.readBits(3)) + 2
		metaWidth = divRoundUp(width, 1<<metaBits)
		metaHeight := divRoundUp(height, 1<<metaBits)
		img, err := d.decodeImageStream(metaWidth, metaHeight, false)
		if err != nil {
			return nil, err
		}
		huffImage = img
	}
	if d.br.err != nil {
		return nil, d.br.err
	}

	numGroups := 1
	if huffImage != nil {
		maxIndex := 0
		for _, p := range huffImage {
			if index := int(p >> 8 & metaGroupMask); index > maxIndex {
				maxIndex = index
			}
		}
		numGroups = maxIndex + 1
	}
	if numGroups > maxHuffmanGroups {
		return nil, errBadBitstream
	}

	cacheSize := 0
	if cacheBits > 0 {
		cacheSize = 1 << cacheBits
	}
	greenAlphabet := greenAlphabetBase + cacheSize
	groups := make([]*huffmanGroup, numGroups)
	for i := 0; i < numGroups; i++ {
		g := &huffmanGroup{}
		var err error
		if g.green, err = readHuffmanCode(d.br, greenAlphabet, &d.tableBudget); err != nil {
			return nil, fmt.Errorf("group %d green tree at bit %d: %w", i, d.br.bitPos(), err)
		}
		if g.red, err = readHuffmanCode(d.br, numLiteralCodes, &d.tableBudget); err != nil {
			return nil, fmt.Errorf("group %d red tree at bit %d: %w", i, d.br.bitPos(), err)
		}
		if g.blue, err = readHuffmanCode(d.br, numLiteralCodes, &d.tableBudget); err != nil {
			return nil, fmt.Errorf("group %d blue tree at bit %d: %w", i, d.br.bitPos(), err)
		}
		if g.alpha, err = readHuffmanCode(d.br, numLiteralCodes, &d.tableBudget); err != nil {
			return nil, fmt.Errorf("group %d alpha tree at bit %d: %w", i, d.br.bitPos(), err)
		}
		if g.dist, err = readHuffmanCode(d.br, numDistanceCodes, &d.tableBudget); err != nil {
			return nil, fmt.Errorf("group %d dist tree at bit %d: %w", i, d.br.bitPos(), err)
		}
		groups[i] = g
	}
	return d.decodePixels(width, height, groups, huffImage, metaBits, cacheBits)
}

// decodePixels 在图像上运行 LZ77 解码器：绿通道符号决定 literal、copy 或
// 缓存引用；copy 的重叠拷贝语义与 VP8L 规范一致（逐像素向前推进）。
//
// decodePixels runs the LZ77 decoder over the image. The green symbol selects
// a literal, a copy or a cache reference; overlapping copies advance one
// pixel at a time, matching the VP8L specification.
func (d *decoder) decodePixels(width, height int, groups []*huffmanGroup, huffImage []uint32, metaBits, cacheBits int) ([]uint32, error) {
	pix := make([]uint32, width*height)
	var cache []uint32
	if cacheBits > 0 {
		cache = make([]uint32, 1<<cacheBits)
	}
	cacheShift := uint(32 - cacheBits)
	metaWidth := 0
	if huffImage != nil {
		metaWidth = divRoundUp(width, 1<<metaBits)
	}

	br := d.br
	group := groups[0]
	blockX, blockY := -1, -1
	x, y := 0, 0
	// pos 与 x、y 同步推进：省掉每像素的 y*width+x 乘法。
	// pos advances together with x and y, saving the y*width+x multiply per
	// pixel.
	pos := 0
	nPix := len(pix)
	for y < height {
		if huffImage != nil {
			bx, by := x>>metaBits, y>>metaBits
			if bx != blockX || by != blockY {
				blockX, blockY = bx, by
				index := int(huffImage[by*metaWidth+bx] >> 8 & metaGroupMask)
				if index >= len(groups) {
					return nil, errBadBitstream
				}
				group = groups[index]
			}
		}

		symbol, err := group.green.decode(br)
		if err != nil {
			return nil, err
		}
		switch {
		case symbol < numLiteralCodes:
			red, err := group.red.decode(br)
			if err != nil {
				return nil, err
			}
			blue, err := group.blue.decode(br)
			if err != nil {
				return nil, err
			}
			// 单叶 alpha 树很常见（整幅 alpha 恒定），这里省掉一次查表调用。
			// A single leaf alpha tree is common (constant alpha over the whole
			// image); this skips a whole decode call.
			var alpha uint32
			if single := group.alpha.single; single >= 0 {
				alpha = uint32(single)
			} else {
				alpha, err = group.alpha.decode(br)
				if err != nil {
					return nil, err
				}
			}
			p := alpha<<24 | red<<16 | symbol<<8 | blue
			pix[pos] = p
			if cache != nil {
				cache[(pixelHashMul*p)>>cacheShift] = p
			}
			pos++
			x++
			if x == width {
				x = 0
				y++
			}

		case symbol < greenAlphabetBase:
			length := prefixValue(br, symbol-numLiteralCodes)
			distSymbol, err := group.dist.decode(br)
			if err != nil {
				return nil, err
			}
			distCode := int(prefixValue(br, distSymbol))
			dist := planeCodeToDistance(width, distCode)
			if dist > pos || int(length) > nPix-pos {
				return nil, errBadBitstream
			}
			if cache == nil {
				// 没有颜色缓存时拷贝是一整段周期序列：按段拷贝，重叠部分用
				// 复制倍增填满，长拷贝不再逐像素走循环。
				// Without a colour cache the copy is a periodic sequence: copy
				// in segments, filling overlapping copies by doubling, so long
				// copies no longer step pixel by pixel.
				copyOverlapPixels(pix, pos, dist, int(length))
				pos += int(length)
				x += int(length)
				y += x / width
				x %= width
			} else {
				for i := uint32(0); i < length; i++ {
					p := pix[pos-dist]
					pix[pos] = p
					cache[(pixelHashMul*p)>>cacheShift] = p
					pos++
					x++
					if x == width {
						x = 0
						y++
					}
				}
			}

		default:
			index := int(symbol) - greenAlphabetBase
			if cache == nil || index >= len(cache) {
				return nil, errBadBitstream
			}
			pix[pos] = cache[index]
			pos++
			x++
			if x == width {
				x = 0
				y++
			}
		}
		if br.err != nil {
			return nil, br.err
		}
	}
	return pix, nil
}

// copyOverlapPixels 把 pix[pos-dist:pos] 处的模式向前复制到 pix[pos:pos+n]，
// 允许源与目标重叠（VP8L 规定重叠拷贝逐像素向前推进）。dst 序列因此以 dist
// 为周期；先搬 dist 个像素，再以倍增方式把已填好的前缀反复复制到后面，
// 每次都是一次整段拷贝。
//
// copyOverlapPixels copies the pattern at pix[pos-dist:pos] forward to
// pix[pos:pos+n], allowing source and destination to overlap (VP8L defines
// overlapping copies as advancing one pixel at a time). The destination
// sequence is therefore periodic with period dist; it copies the first dist
// pixels and then doubles the filled prefix into the rest, one bulk copy per
// step.
func copyOverlapPixels(pix []uint32, pos, dist, n int) {
	if dist >= n {
		copy(pix[pos:pos+n], pix[pos-dist:pos-dist+n])
		return
	}
	copy(pix[pos:pos+dist], pix[pos-dist:pos])
	filled := dist
	for filled < n {
		m := filled
		if n-filled < m {
			m = n - filled
		}
		copy(pix[pos+filled:pos+filled+m], pix[pos:pos+m])
		filled += m
	}
}

// prefixValue 解码长度或距离的前缀码及其附加位：前缀 < 4 直接返回 prefix+1，
// 否则按规范的分段表用附加位扩展。
//
// prefixValue decodes a length or distance prefix code with its extra bits:
// prefixes below 4 return prefix+1 directly, larger ones are extended per the
// specification's segmented table.
func prefixValue(br *bitReader, prefix uint32) uint32 {
	if prefix < 4 {
		return prefix + 1
	}
	extraBits := (prefix - 2) >> 1
	offset := (2 + (prefix & 1)) << extraBits
	return offset + br.readBits(uint(extraBits)) + 1
}

// planeCodeToDistance 把距离码转换为像素距离：不超过 120 的码表示当前像素
// 邻域内的 (x, y) 偏移，更大的码是整体偏移 120 后的直线距离；结果至少为 1。
//
// planeCodeToDistance converts a distance code to a pixel distance. Codes up
// to 120 address the neighborhood of the current pixel, larger codes are
// plain distances offset by 120. The result is clamped to at least 1.
func planeCodeToDistance(width, planeCode int) int {
	if planeCode > len(planeCodeToXY) {
		return planeCode - len(planeCodeToXY)
	}
	xy := planeCodeToXY[planeCode-1]
	dist := int(xy[0]) + int(xy[1])*width
	if dist < 1 {
		dist = 1
	}
	return dist
}
