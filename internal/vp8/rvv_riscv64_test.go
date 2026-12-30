//go:build riscv64 && !purego

package vp8

import "os"

// init 让测试在拿不到 riscv_hwprobe 结果的环境（如 QEMU 用户态）里用
// SWB_FORCE_RVV=1 打开 RVV 派发，并重新挂上 init 阶段因 useRVV 为假而
// 保持标量的内核；普通运行不受影响。
//
// init lets tests enable RVV dispatch with SWB_FORCE_RVV=1 where riscv_hwprobe
// is unavailable (such as QEMU user mode) and re-registers the kernels that
// stayed scalar during init; ordinary runs are unaffected.
func init() {
	if os.Getenv("SWB_FORCE_RVV") == "1" {
		useRVV = true
		sadBlock4Kernel = sadBlock4RVV
		ssePlaneKernel = ssePlaneRVV
		sadBlock16 = sadBlock16RVV
		idct4x4Kernel = addIDCT4PlaneRVV
	}
}
