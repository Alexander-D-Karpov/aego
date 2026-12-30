package fixture

import (
	"os"
	"runtime"
	"testing"
)

// SampleLifetime records process resources between batches of repeated operations.
func SampleLifetime(t *testing.T, cycles int) {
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
