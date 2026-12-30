//go:build amd64 && !purego

package vp8l

// prefetchHead 对哈希桶头所在缓存行发出预取提示，实现在 prefetch_amd64.s。
//
// prefetchHead issues a prefetch hint for the cache line of a hash bucket head;
// the implementation lives in prefetch_amd64.s.
//
//go:noescape
func prefetchHead(p *int32)
