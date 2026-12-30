//go:build riscv64 && !purego

package simple_webp

import "os"

// init 让测试在拿不到 riscv_hwprobe 结果的环境（如 QEMU 用户态）里用
// SWB_FORCE_RVV=1 打开 RVV 派发，不影响普通运行时的探测结果。
//
// init lets tests enable RVV dispatch with SWB_FORCE_RVV=1 where riscv_hwprobe
// is unavailable (such as QEMU user mode) without affecting the probe result of
// ordinary runs.
func init() {
	if os.Getenv("SWB_FORCE_RVV") == "1" {
		useRVV = true
	}
}
