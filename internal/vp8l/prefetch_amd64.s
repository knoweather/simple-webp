//go:build amd64 && !purego

#include "textflag.h"

// prefetchHead 对哈希桶头所在缓存行发出预取提示。
//
// prefetchHead issues a prefetch hint for the cache line of a hash bucket head.
//
// func prefetchHead(p *int32)
TEXT ·prefetchHead(SB), NOSPLIT, $0-8
	MOVQ p+0(FP), AX
	PREFETCHT0 (AX)
	RET
