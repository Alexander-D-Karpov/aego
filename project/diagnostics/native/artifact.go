package native

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

var errInvalidReport = errors.New("incomplete or unsupported native report, executable or debug symbols")
var errIdentityMismatch = errors.New("process or build identity does not match")

type Match struct {
	Format       string `json:"format"`
	Build        string `json:"buildId"`
	Process      int    `json:"process"`
	Architecture string `json:"architecture"`
}

type artifact struct {
	*os.File
	size int64
}

func openArtifact(path string, limit int64) (*artifact, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 64 || info.Size() > limit {
		return nil, errInvalidReport
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errInvalidReport
	}
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) || st.Size() != info.Size() {
		f.Close()
		return nil, errInvalidReport
	}
	return &artifact{f, st.Size()}, nil
}

func (a *artifact) read(offset, size int64) ([]byte, error) {
	if offset < 0 || size < 0 || size > noteLimit || offset > a.size-size {
		return nil, errInvalidReport
	}
	b := make([]byte, size)
	if _, err := a.ReadAt(b, offset); err != nil {
		return nil, errInvalidReport
	}
	return b, nil
}

// Verify checks only files explicitly selected by the caller. No OS store is searched.
func Verify(pid int, report, executable, symbols string) (Match, error) {
	if pid <= 0 || uint64(pid) > 1<<32-1 {
		return Match{}, errIdentityMismatch
	}
	f, err := openArtifact(report, 16<<30)
	if err != nil {
		return Match{}, err
	}
	defer f.Close()
	head, err := f.read(0, 64)
	if err != nil {
		return Match{}, err
	}
	if bytes.HasPrefix(head, []byte("\x7fELF")) {
		return VerifyELF(pid, report, executable, symbols)
	}
	exe, err := openArtifact(executable, imageLimit)
	if err != nil {
		return Match{}, err
	}
	defer exe.Close()
	debug, err := openArtifact(symbols, imageLimit)
	if err != nil {
		return Match{}, err
	}
	defer debug.Close()
	switch {
	case bytes.HasPrefix(head, []byte("MDMP")):
		return verifyMinidump(pid, f, exe, debug)
	case bytes.HasPrefix(bytes.TrimSpace(head), []byte("{")) && f.size <= 16<<20:
		return verifyIPS(pid, io.NewSectionReader(f, 0, f.size), exe, debug)
	}
	return Match{}, errInvalidReport
}

func u32(b []byte) int64 { return int64(binary.LittleEndian.Uint32(b)) }
func u16(b []byte) int64 { return int64(binary.LittleEndian.Uint16(b)) }
