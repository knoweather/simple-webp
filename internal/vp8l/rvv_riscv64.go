//go:build riscv64 && !purego

package vp8l

// riscv64 的向量（RVV 1.0）内核只在有 V 扩展时启用，否则全部走标量。
//
// The RISC-V vector (RVV 1.0) kernels are enabled only when the V extension is
// present; otherwise everything runs the scalar reference.

// useRVV 在包初始化时探测一次，之后热路径只读这个布尔值。
//
// useRVV is probed once at package initialisation; the hot path only reads
// this boolean.
var useRVV = cpuHasRVV()
