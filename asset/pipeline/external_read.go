package pipeline

import (
	"errors"
	"io"
	"math"
	"os"
)

// ErrExternalFileLimit indicates a special file or an input over budget.
var ErrExternalFileLimit = errors.New("external file is not regular or exceeds the size limit")

// ReadExternalFile verifies an ordinary file before and after opening and bounds the bytes read.
func ReadExternalFile(name string, limit int64) ([]byte, error) {
	if limit <= 0 || limit == math.MaxInt64 {
		return nil, errors.New("invalid external file size limit")
	}
	check := func(info os.FileInfo) error {
		if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > limit {
			return ErrExternalFileLimit
		}
		return nil
	}
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if err := check(info); err != nil {
		return nil, err
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if err := check(info); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrExternalFileLimit
	}
	return data, nil
}
