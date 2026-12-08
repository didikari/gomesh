//go:build windows

package main

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex = kernel32.NewProc("CreateMutexW")
	mutexHandle     uintptr
)

const errAlreadyExists = 183

func acquireSingleInstanceLock() (bool, func()) {
	name, _ := syscall.UTF16PtrFromString("Global\\GoMeshAgentSingleInstanceLock")
	localName, _ := syscall.UTF16PtrFromString("Local\\GoMeshAgentSingleInstanceLock")

	// Retry briefly so an agent restarted by self-update waits cleanly for the previous process to exit
	for attempt := 0; attempt < 10; attempt++ {
		ret, _, err := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
		if ret == 0 {
			ret, _, err = procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(localName)))
			if ret == 0 {
				return true, func() {}
			}
		}
		if errno, ok := err.(syscall.Errno); ok && errno == errAlreadyExists {
			syscall.CloseHandle(syscall.Handle(ret))
			if attempt < 9 {
				time.Sleep(250 * time.Millisecond)
				continue
			}
			return false, nil
		}
		mutexHandle = ret
		return true, func() {
			if mutexHandle != 0 {
				syscall.CloseHandle(syscall.Handle(mutexHandle))
				mutexHandle = 0
			}
		}
	}
	return false, nil
}
