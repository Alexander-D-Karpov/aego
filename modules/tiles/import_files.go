package tiles

import (
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
)

// Each import bounds the combined map and tileset/level documents it decodes.
const maxLevelImportSourceBytes = 256 << 20

type levelImportReader struct {
	files     fs.FS
	remaining int64
}

func newLevelImportReader(files fs.FS) *levelImportReader {
	return &levelImportReader{files: files, remaining: maxLevelImportSourceBytes}
}

func (r *levelImportReader) read(name string) ([]byte, error) {
	info, err := fs.Stat(r.files, name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > r.remaining {
		return nil, fmt.Errorf("invalid level import source or byte budget exceeded: %q", name)
	}
	file, err := r.files.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, r.remaining+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > r.remaining {
		return nil, fmt.Errorf("level import byte budget exceeded while reading %q", name)
	}
	r.remaining -= int64(len(data))
	return data, nil
}

func levelRelativePath(source, ref string) (string, error) {
	name := path.Join(path.Dir(source), ref)
	if ref == "" || path.IsAbs(ref) || strings.ContainsAny(ref, "\\:") || !fs.ValidPath(name) || name == "." {
		return "", fmt.Errorf("TIL004: invalid project reference %q in %q", ref, source)
	}
	return name, nil
}
