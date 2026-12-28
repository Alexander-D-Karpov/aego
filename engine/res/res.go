package res

import (
	"bytes"
	_ "embed"
	"io"
	"io/fs"
	"strings"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/vfs"
)

//go:embed icons/ids.txt
var iconIDs string

// IconIDs keeps module validation independent of the editor's texture atlases.
func IconIDs() []string { return strings.Fields(iconIDs) }

type source struct{}

type file struct {
	*bytes.Reader
	size int64
}

func (f *file) Close() error {
	return nil
}

func (f *file) Size() int64 {
	return f.size
}

func Source() vfs.Source {
	return source{}
}

func FS() fs.FS {
	return files
}

func (source) Open(name string) (vfs.File, error) {
	data, err := files.ReadFile(name)
	if err != nil {
		return nil, errs.Wrap(err, errs.VFSNotFound, "embedded file not found").With(log.F("path", name))
	}
	return &file{Reader: bytes.NewReader(data), size: int64(len(data))}, nil
}

func (source) Exists(name string) bool {
	f, err := files.Open(name)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func (source) WriteFile(name string, data []byte) error {
	return errs.New(errs.VFSReadOnly, "engine resources are read-only", log.F("path", name))
}

var _ io.ReadSeekCloser = (*file)(nil)
