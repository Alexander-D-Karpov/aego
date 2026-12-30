// Package lifetime records process resources between batches of repeated operations.
package lifetime

import (
	"os"
	"runtime"
	"testing"
)

func Sample(t *testing.T, cycles int) {
	t.Helper()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	descriptors := -1
	if runtime.GOOS == "linux" {
		if files, err := os.ReadDir("/proc/self/fd"); err == nil {
			descriptors = len(files)
		}
	}
	t.Logf("cycles=%d heap=%d objects=%d goroutines=%d descriptors=%d", cycles, m.HeapAlloc, m.HeapObjects, runtime.NumGoroutine(), descriptors)
}
