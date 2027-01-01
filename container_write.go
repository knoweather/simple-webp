package simple_webp

import (
	"bytes"
	"math"

	"github.com/pkg/errors"
)

// marshalWebpFile 按给定顺序把 chunk 序列写成完整的 RIFF/WEBP 文件，RIFF 的
// 大小字段按实际内容计算。
//
// marshalWebpFile writes the given chunk sequence, in order, as a complete
// RIFF/WEBP file; the RIFF size field is computed from the actual content.
func marshalWebpFile(chunks []riffChunk) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write(riffTag)
	total := 4
	for _, c := range chunks {
		total += chunkSize(len(c.data))
	}
	if int64(total) > math.MaxUint32 {
		return nil, errors.New("webp stream too large")
	}
	var size [4]byte
	by.PutUint32(size[:], uint32(total))
	buf.Write(size[:])
	buf.Write(webpTag)
	for _, c := range chunks {
		if err := writeRiffChunk(&buf, c.name, c.data); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

// encodeChunks 按容器顺序拼出 chunk 序列：有元数据时先写带标志位的 VP8X，
// 然后 ICCP、ALPH（若有）、图像数据、EXIF、XMP。
//
// encodeChunks assembles the chunk sequence in container order: a flagged VP8X
// first when metadata or an alpha plane is present, then ICCP, ALPH, the image
// data, EXIF and XMP.
func encodeChunks(imageChunk FourCC, payload []byte, width, height int, iccp, exif, xmp, alpha []byte) ([]riffChunk, error) {
	if width <= 0 || height <= 0 || width > 1<<24 || height > 1<<24 {
		return nil, errors.Errorf("webp: image size %dx%d out of range", width, height)
	}
	var flags uint8
	if len(iccp) > 0 {
		flags |= FlagICC
	}
	if len(exif) > 0 {
		flags |= FlagEXIF
	}
	if len(xmp) > 0 {
		flags |= FlagXMP
	}
	if alpha != nil {
		flags |= FlagAlpha
	}
	// 无损 VP8L 把 alpha 编在码流里，没有独立的 ALPH 块；但只要写出 VP8X，
	// 其中的 alpha 标志就必须与码流头 alpha_used 位一致，否则按 VP8X 标志
	// 决定输出通道数的解码器（如 OpenCV 的 IMREAD_UNCHANGED）只给出 RGB，
	// 丢掉 alpha 平面。没有元数据时不写 VP8X，简单容器照常从码流头解 alpha。
	// VP8L 码流头第 36 位（第 5 字节 bit4）是 alpha_used。
	// VP8L carries alpha inside the bitstream and has no separate ALPH chunk,
	// but whenever a VP8X is written its alpha flag has to match the alpha_used
	// bit in the VP8L header; decoders that pick the output channels from the
	// VP8X flag (OpenCV's IMREAD_UNCHANGED, for instance) otherwise return RGB
	// only and drop the alpha plane. Without metadata no VP8X is written and
	// the simple container still decodes alpha from the header. The alpha_used
	// bit is bit 36 of the VP8L bitstream header (bit 4 of byte 4).
	if flags != 0 && imageChunk == VP8LChunk && len(payload) >= 5 && payload[4]&0x10 != 0 {
		flags |= FlagAlpha
	}
	chunks := make([]riffChunk, 0, 6)
	if flags != 0 {
		p := make([]byte, 10)
		p[0] = flags
		writeUint24(p[4:7], uint32(width-1))
		writeUint24(p[7:10], uint32(height-1))
		chunks = append(chunks, riffChunk{name: VP8XChunk, data: p})
	}
	if len(iccp) > 0 {
		chunks = append(chunks, riffChunk{name: ICCPChunk, data: iccp})
	}
	if alpha != nil {
		chunks = append(chunks, riffChunk{name: ALPHChunk, data: alpha})
	}
	chunks = append(chunks, riffChunk{name: imageChunk, data: payload})
	if len(exif) > 0 {
		chunks = append(chunks, riffChunk{name: EXIFChunk, data: exif})
	}
	if len(xmp) > 0 {
		chunks = append(chunks, riffChunk{name: XMPChunk, data: xmp})
	}
	return chunks, nil
}
