//go:build !windows

package market

import "time"

var sizeClockOrigin = time.Now()

func preciseNow() int64                        { return time.Since(sizeClockOrigin).Nanoseconds() }
func preciseElapsed(start int64) time.Duration { return time.Duration(preciseNow() - start) }

// Process CPU time is not measured on this platform.
func processCPU() time.Duration { return 0 }
