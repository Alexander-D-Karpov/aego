//go:build !linux && !darwin && !windows

package osfs

import "errors"

func AvailableBytes(string) (uint64, error) {
	return 0, errors.ErrUnsupported
}
