//go:build js && wasm

// Package wasm 是 WebP 的 WebAssembly（WASM）前端，供浏览器与 Node.js 使用：
// 把 WebP 字节流解码成 RGBA 像素，也提供 RGBA→WebP 的编码函数供差分测试；
// 不依赖 libwebp 或 cgo。构建方式见仓库的 wasm/README.md。
//
// Package wasm is the WebAssembly (WASM) front end for WebP in the browser and
// in Node.js: it decodes a WebP byte stream into RGBA pixels and also exposes
// RGBA→WebP encoding for differential testing, with no libwebp and no cgo.
// See wasm/README.md for the build.
package wasm

import (
	"errors"
	"syscall/js"
)

// Register 在 JavaScript 全局对象上安装 WebP 解码函数：
//
//	webpDecode(bytes)              -> { width, height, hasAlpha, hasAnimation, rgba } | { error }
//	webpDecodeFrames(bytes)        -> [ { width, height, duration, rgba }, ... ]       | { error }
//	webpDecodeFrame(bytes, index)  -> { width, height, duration, rgba }                | { error }
//	webpFrameIndex(bytes)          -> [ { x, y, width, height, duration, blend, dispose,
//	                                     lossless, hasAlpha, dataOffset, dataLength,
//	                                     alphaOffset, alphaLength }, ... ]             | { error }
//	webpInfo(bytes)                -> { width, height, hasAlpha, hasAnimation,
//	                                    hasICC, hasEXIF, hasXMP, frameCount }          | { error }
//	webpEncodeLossless(rgba, w, h)  -> Uint8Array                                      | { error }
//	webpEncodeLossy(rgba, w, h, q)  -> Uint8Array                                      | { error }
//
// bytes 可为 Uint8Array 或 ArrayBuffer。rgba 是直通 alpha 像素的 Uint8Array
// （行优先，Width*Height*4 字节）。调用方必须同步消费它，例如
// new ImageData(new Uint8ClampedArray(res.rgba), w, h)；其底层内存由 Go 管理，
// 不得跨 wasm 调用持有引用。webpDecodeFrame 的 index 从 0 起；静态图只接受 0。
// webpFrameIndex 只解析容器元数据，不解码像素；静态图会返回错误。
//
// Register installs the WebP decode functions on the JavaScript global object:
//
//	webpDecode(bytes)              -> { width, height, hasAlpha, hasAnimation, rgba } | { error }
//	webpDecodeFrames(bytes)        -> [ { width, height, duration, rgba }, ... ]       | { error }
//	webpDecodeFrame(bytes, index)  -> { width, height, duration, rgba }                | { error }
//	webpFrameIndex(bytes)          -> [ { x, y, width, height, duration, blend, dispose,
//	                                     lossless, hasAlpha, dataOffset, dataLength,
//	                                     alphaOffset, alphaLength }, ... ]             | { error }
//	webpInfo(bytes)                -> { width, height, hasAlpha, hasAnimation,
//	                                    hasICC, hasEXIF, hasXMP, frameCount }          | { error }
//	webpEncodeLossless(rgba, w, h)  -> Uint8Array                                      | { error }
//	webpEncodeLossy(rgba, w, h, q)  -> Uint8Array                                      | { error }
//
// bytes may be a Uint8Array or an ArrayBuffer. rgba is a Uint8Array of
// straight-alpha pixels (row-major, Width*Height*4). Consume it synchronously
// (e.g. new ImageData(new Uint8ClampedArray(res.rgba), w, h)); the backing
// memory is Go-managed and must not be retained across wasm calls. The index of
// webpDecodeFrame is zero based; a still image only accepts 0. webpFrameIndex
// parses container metadata without decoding pixels; a still image is an error.
func Register() {
	js.Global().Set("webpDecode", js.FuncOf(decodeFunc))
	js.Global().Set("webpDecodeFrames", js.FuncOf(decodeFramesFunc))
	js.Global().Set("webpDecodeFrame", js.FuncOf(decodeFrameFunc))
	js.Global().Set("webpFrameIndex", js.FuncOf(frameIndexFunc))
	js.Global().Set("webpInfo", js.FuncOf(infoFunc))
	js.Global().Set("webpEncodeLossless", js.FuncOf(encodeLosslessFunc))
	js.Global().Set("webpEncodeLossy", js.FuncOf(encodeLossyFunc))
}

// encodeLosslessFunc / encodeLossyFunc 把直通 alpha 的 RGBA 字节编码为 WebP；
// 参数不足或编码失败时返回 { error } 对象，成功时返回 Uint8Array。
//
// encodeLosslessFunc / encodeLossyFunc encode straight-alpha RGBA bytes into
// WebP; missing arguments or encoding failures return an { error } object,
// otherwise the WebP bytes as a Uint8Array.
func encodeLosslessFunc(_ js.Value, args []js.Value) any {
	return encodeFunc(args, false)
}

func encodeLossyFunc(_ js.Value, args []js.Value) any {
	return encodeFunc(args, true)
}

func encodeFunc(args []js.Value, lossy bool) any {
	minArgs := 3
	name := "webpEncodeLossless"
	if lossy {
		minArgs = 4
		name = "webpEncodeLossy"
	}
	if len(args) < minArgs {
		if lossy {
			return errObj(name + ": missing rgba, width, height or quality")
		}
		return errObj(name + ": missing rgba, width, height")
	}
	rgba, e := bytesFromJS(args[0])
	if e != nil {
		return errObj(e.Error())
	}
	for i := 1; i < minArgs; i++ {
		if args[i].Type() != js.TypeNumber {
			return errObj(name + ": numeric argument expected")
		}
	}
	w, h := args[1].Int(), args[2].Int()
	quality := 0
	if lossy {
		quality = args[3].Int()
	}
	out, e := EncodeRGBA(rgba, w, h, lossy, quality)
	if e != nil {
		return errObj(e.Error())
	}
	return bytesToJS(out)
}

// decodeFunc 是 webpDecode 的 JS 回调：缺少入参或解码失败时返回 { error } 对象，
// 成功时返回带尺寸、标志位与像素数据的结果对象。
//
// decodeFunc backs the webpDecode JS callback: it returns an { error } object
// on missing arguments or decode failure, and a result object carrying the
// dimensions, flags, and pixel data on success.
func decodeFunc(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return errObj("webpDecode: missing input bytes")
	}
	data, e := bytesFromJS(args[0])
	if e != nil {
		return errObj(e.Error())
	}
	res, e := Decode(data)
	if e != nil {
		return errObj(e.Error())
	}
	out := js.Global().Get("Object").New()
	out.Set("width", res.Width)
	out.Set("height", res.Height)
	out.Set("hasAlpha", res.HasAlpha)
	out.Set("hasAnimation", res.HasAnimation)
	out.Set("rgba", bytesToJS(res.RGBA))
	return out
}

// decodeFramesFunc 是 webpDecodeFrames 的 JS 回调：缺少入参或解码失败时返回
// { error } 对象，成功时返回一个帧对象数组，每帧含 width/height/duration/rgba。
//
// decodeFramesFunc backs the webpDecodeFrames JS callback: it returns an
// { error } object on missing arguments or decode failure, and an array of frame
// objects (each with width/height/duration/rgba) on success.
func decodeFramesFunc(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return errObj("webpDecodeFrames: missing input bytes")
	}
	data, e := bytesFromJS(args[0])
	if e != nil {
		return errObj(e.Error())
	}
	frames, e := DecodeFrames(data)
	if e != nil {
		return errObj(e.Error())
	}
	arr := js.Global().Get("Array").New(len(frames))
	for i, f := range frames {
		o := js.Global().Get("Object").New()
		o.Set("width", f.Width)
		o.Set("height", f.Height)
		o.Set("duration", f.Duration)
		o.Set("rgba", bytesToJS(f.RGBA))
		arr.SetIndex(i, o)
	}
	return arr
}

// decodeFrameFunc 是 webpDecodeFrame 的 JS 回调：index 从 0 起，缺少入参、
// 参数类型不对或解码失败时返回 { error } 对象。
//
// decodeFrameFunc backs the webpDecodeFrame JS callback: index is zero based;
// missing arguments, a non-numeric index or a decode failure return an
// { error } object.
func decodeFrameFunc(_ js.Value, args []js.Value) any {
	if len(args) < 2 {
		return errObj("webpDecodeFrame: missing input bytes or frame index")
	}
	data, e := bytesFromJS(args[0])
	if e != nil {
		return errObj(e.Error())
	}
	if args[1].Type() != js.TypeNumber {
		return errObj("webpDecodeFrame: frame index must be a number")
	}
	frame, e := DecodeFrame(data, args[1].Int())
	if e != nil {
		return errObj(e.Error())
	}
	out := js.Global().Get("Object").New()
	out.Set("width", frame.Width)
	out.Set("height", frame.Height)
	out.Set("duration", frame.Duration)
	out.Set("rgba", bytesToJS(frame.RGBA))
	return out
}

// frameIndexFunc 是 webpFrameIndex 的 JS 回调：返回逐帧元数据与码流偏移数组，
// 不解码像素；缺少入参、解析失败或文件不是动画时返回 { error } 对象。
//
// frameIndexFunc backs the webpFrameIndex JS callback: it returns an array of
// per-frame metadata and bitstream offsets without decoding pixels; missing
// arguments, a parse failure or a non-animated file return an { error } object.
func frameIndexFunc(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return errObj("webpFrameIndex: missing input bytes")
	}
	data, e := bytesFromJS(args[0])
	if e != nil {
		return errObj(e.Error())
	}
	infos, e := FrameIndex(data)
	if e != nil {
		return errObj(e.Error())
	}
	arr := js.Global().Get("Array").New(len(infos))
	for i, info := range infos {
		o := js.Global().Get("Object").New()
		o.Set("x", info.X)
		o.Set("y", info.Y)
		o.Set("width", info.Width)
		o.Set("height", info.Height)
		o.Set("duration", info.Duration)
		o.Set("blend", info.Blend)
		o.Set("dispose", info.Dispose)
		o.Set("lossless", info.Lossless)
		o.Set("hasAlpha", info.HasAlpha)
		o.Set("dataOffset", info.DataOffset)
		o.Set("dataLength", info.DataLength)
		o.Set("alphaOffset", info.AlphaOffset)
		o.Set("alphaLength", info.AlphaLength)
		arr.SetIndex(i, o)
	}
	return arr
}

// infoFunc 是 webpInfo 的 JS 回调：只读出容器级元数据，不解码像素；
// 缺少入参或解析失败时返回 { error } 对象。
//
// infoFunc backs the webpInfo JS callback: it reports container-level
// metadata without decoding pixels; missing arguments or parse failures
// yield an { error } object.
func infoFunc(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return errObj("webpInfo: missing input bytes")
	}
	data, e := bytesFromJS(args[0])
	if e != nil {
		return errObj(e.Error())
	}
	res, e := Info(data)
	if e != nil {
		return errObj(e.Error())
	}
	out := js.Global().Get("Object").New()
	out.Set("width", res.Width)
	out.Set("height", res.Height)
	out.Set("hasAlpha", res.HasAlpha)
	out.Set("hasAnimation", res.HasAnimation)
	out.Set("hasICC", res.HasICC)
	out.Set("hasEXIF", res.HasEXIF)
	out.Set("hasXMP", res.HasXMP)
	out.Set("frameCount", res.FrameCount)
	return out
}

// bytesFromJS 把 JS 的 Uint8Array / ArrayBuffer 拷贝进 Go 字节切片。其他
// 类型（字符串、数字、null、普通对象、ArrayBufferView 等）返回错误，而不是
// 读取 Length 导致回调内抛异常并终止整个 WASM 实例。
//
// bytesFromJS copies a JS Uint8Array / ArrayBuffer into a Go byte slice. Any
// other type (a string, number, null, plain object, ArrayBufferView, ...)
// returns an error instead of reading Length and throwing from the callback,
// which would terminate the whole WASM instance.
func bytesFromJS(v js.Value) ([]byte, error) {
	var view js.Value
	if v.Type() != js.TypeObject {
		return nil, errors.New("webp: input bytes must be a Uint8Array or ArrayBuffer")
	}
	if v.InstanceOf(js.Global().Get("Uint8Array")) {
		view = v
	} else if v.InstanceOf(js.Global().Get("ArrayBuffer")) {
		view = js.Global().Get("Uint8Array").New(v)
	} else {
		return nil, errors.New("webp: input bytes must be a Uint8Array or ArrayBuffer")
	}
	buf := make([]byte, view.Length())
	js.CopyBytesToGo(buf, view)
	return buf, nil
}

// bytesToJS 把 Go 字节切片拷贝为 JS 侧的 Uint8Array。数组在 JS 堆上分配、
// 字节逐份拷入，因此内存归调用方所有，不存在 Go GC 生命周期风险。
//
// bytesToJS exposes a Go byte slice to JS as a Uint8Array. The array is
// allocated in JS and the bytes are copied in, so the caller owns the memory
// and there is no Go-GC lifetime hazard.
func bytesToJS(b []byte) js.Value {
	arr := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(arr, b)
	return arr
}

// errObj 构造返回给 JS 的错误对象 { error: msg }。
//
// errObj builds the error object { error: msg } returned to JS.
func errObj(msg string) js.Value {
	o := js.Global().Get("Object").New()
	o.Set("error", msg)
	return o
}
