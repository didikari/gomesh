//go:build windows

package sysmetrics

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")

	winMu       sync.Mutex
	prevIdleW   uint64
	prevKernelW uint64
	prevUserW   uint64
	hasPrevWin  bool
)

type fileTime struct {
	LowDateTime  uint32
	HighDateTime uint32
}

func fileTimeToUint64(ft fileTime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func samplePlatform() (float64, float64) {
	return sampleWindowsCPU(), sampleWindowsRAM()
}

func sampleWindowsCPU() float64 {
	var idle, kernel, user fileTime
	ret, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if ret == 0 {
		return 0
	}

	idleT := fileTimeToUint64(idle)
	kernelT := fileTimeToUint64(kernel)
	userT := fileTimeToUint64(user)

	winMu.Lock()
	defer winMu.Unlock()
	if !hasPrevWin {
		prevIdleW = idleT
		prevKernelW = kernelT
		prevUserW = userT
		hasPrevWin = true
		return 0
	}

	dIdle := idleT - prevIdleW
	dKernel := kernelT - prevKernelW
	dUser := userT - prevUserW
	prevIdleW = idleT
	prevKernelW = kernelT
	prevUserW = userT

	// Note: GetSystemTimes kernel time includes idle time.
	dTotal := dKernel + dUser
	if dTotal == 0 {
		return 0
	}
	return float64(dTotal-dIdle) * 100.0 / float64(dTotal)
}

func sampleWindowsRAM() float64 {
	var mem memoryStatusEx
	mem.Length = uint32(unsafe.Sizeof(mem))
	ret, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&mem)))
	if ret == 0 {
		return 0
	}
	return float64(mem.MemoryLoad)
}
