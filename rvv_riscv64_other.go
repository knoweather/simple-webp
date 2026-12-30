//go:build riscv64 && !linux

package simple_webp

// cpuHasRVV 在非 Linux 的 riscv64 平台上保守返回 false，走标量回退。
//
// cpuHasRVV conservatively returns false on non-Linux riscv64 platforms so the
// scalar fallback is used.
func cpuHasRVV() bool { return false }
