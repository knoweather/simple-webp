//go:build (!amd64 && !arm64) || purego

package vp8l

// prefetchHead 在没有预取指令的平台上什么都不做；预取只是提示，不影响结果。
//
// prefetchHead does nothing on platforms without a prefetch instruction; a
// prefetch is only a hint and never affects the result.
func prefetchHead(p *int32) {}
