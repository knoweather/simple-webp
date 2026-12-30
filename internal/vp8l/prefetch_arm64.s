//go:build arm64 && !purego

#include "textflag.h"

// func prefetchHead(p *int32)
TEXT ·prefetchHead(SB), NOSPLIT, $0-8
	MOVD p+0(FP), R0
	PRFM (R0), PLDL1KEEP
	RET
