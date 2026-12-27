package market

import (
	"syscall"
	"time"
	"unsafe"
)

var sizeKernel = syscall.NewLazyDLL("kernel32.dll")
var sizeCounter = sizeKernel.NewProc("QueryPerformanceCounter")
var sizeFrequency = sizeKernel.NewProc("QueryPerformanceFrequency")
var sizeProcessTimes = sizeKernel.NewProc("GetProcessTimes")

func preciseNow() int64 {
	var x int64
	ok, _, _ := sizeCounter.Call(uintptr(unsafe.Pointer(&x)))
	if ok == 0 {
		panic("QueryPerformanceCounter unavailable")
	}
	return x
}
func preciseElapsed(start int64) time.Duration {
	var frequency int64
	ok, _, _ := sizeFrequency.Call(uintptr(unsafe.Pointer(&frequency)))
	if ok == 0 || frequency <= 0 {
		panic("QueryPerformanceFrequency unavailable")
	}
	delta := preciseNow() - start
	return time.Duration(delta/frequency)*time.Second + time.Duration(delta%frequency)*time.Second/time.Duration(frequency)
}
func processCPU() time.Duration {
	var creation, exit, kernel, user syscall.Filetime
	ok, _, _ := sizeProcessTimes.Call(^uintptr(0), uintptr(unsafe.Pointer(&creation)), uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return 0
	}
	convert := func(t syscall.Filetime) time.Duration {
		return time.Duration(uint64(t.HighDateTime)<<32|uint64(t.LowDateTime)) * 100
	}
	return convert(kernel) + convert(user)
}
