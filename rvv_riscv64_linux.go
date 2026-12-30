//go:build riscv64 && linux

package simple_webp

import (
	"syscall"
	"unsafe"
)

// cpuHasRVV 用 riscv_hwprobe 判断向量扩展是否在所有核心上可用。
// __NR_riscv_hwprobe 在 riscv64 上固定为 258；内核不支持该调用时保守返回
// false，走标量回退。
//
// cpuHasRVV asks riscv_hwprobe whether the vector extension is available on
// all cores. __NR_riscv_hwprobe is 258 on riscv64; if the kernel rejects the
// call the probe conservatively returns false and the scalar path is used.
func cpuHasRVV() bool {
	type hwprobePair struct {
		key   int64
		value int64
	}
	const (
		nrRiscvHwprobe  = 258
		keyImaExt0      = 4
		imaExtVectorBit = 1 << 2
	)
	pairs := [1]hwprobePair{{key: keyImaExt0}}
	_, _, errno := syscall.Syscall6(nrRiscvHwprobe, uintptr(unsafe.Pointer(&pairs[0])), 1, 0, 0, 0, 0)
	if errno != 0 {
		return false
	}
	return pairs[0].key != -1 && pairs[0].value&imaExtVectorBit != 0
}
