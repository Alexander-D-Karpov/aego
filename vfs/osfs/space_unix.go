//go:build linux || darwin

package osfs

import (
	"math"
	"syscall"
)

// AvailableBytes reports the space the caller can use, excluding reserved blocks.
func AvailableBytes(dir string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	size := uint64(stat.Bsize)
	if size == 0 {
		return 0, syscall.EINVAL
	}
	blocks := uint64(stat.Bavail)
	if blocks > math.MaxUint64/size {
		return 0, syscall.EOVERFLOW
	}
	return blocks * size, nil
}
