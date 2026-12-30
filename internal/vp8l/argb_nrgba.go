package vp8l

// ARGBToNRGBA 把 0xAARRGGBB 像素重排成 NRGBA 字节序列，每个像素依次写 R、G、B、A。
// opaque 为真时把 alpha 直接写成 255，等价于先做一遍 pix[i] |= 0xff000000 再重排，
// 省掉单独的一遍全图扫描；这正是位流头 alpha-used 为 0 时的语义。
//
// ARGBToNRGBA reorders 0xAARRGGBB pixels into the NRGBA byte sequence, writing
// R, G, B, A per pixel. With opaque set the alpha byte is written as 255, the
// same as running pix[i] |= 0xff000000 first and then reordering, saving a
// separate full-image pass; that is exactly the semantics when the bitstream
// header's alpha-used bit is 0.
func ARGBToNRGBA(dst []byte, pix []uint32, opaque bool) {
	if len(dst) < len(pix)*4 {
		return
	}
	if argbToNRGBASIMD(dst, pix, opaque) {
		return
	}
	argbToNRGBAScalar(dst, pix, opaque)
}

// argbToNRGBAScalar 是 ARGBToNRGBA 的标量参考实现，也是没有专用内核时的回退。
// argbToNRGBAScalar is the scalar reference of ARGBToNRGBA and the fallback
// where no dedicated kernel exists.
func argbToNRGBAScalar(dst []byte, pix []uint32, opaque bool) {
	o := 0
	for _, p := range pix {
		dst[o+0] = byte(p >> 16)
		dst[o+1] = byte(p >> 8)
		dst[o+2] = byte(p)
		if opaque {
			dst[o+3] = 0xff
		} else {
			dst[o+3] = byte(p >> 24)
		}
		o += 4
	}
}
