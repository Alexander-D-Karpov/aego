package native

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

var errInvalidELF = errors.New("expected a complete little-endian ELF64 core, executable and debug symbols from the same build")
var errIdentityMismatch = errors.New("process or build identity does not match")

type Match struct {
	Format       string `json:"format"`
	Build        string `json:"buildId"`
	Process      int    `json:"process"`
	Architecture string `json:"architecture"`
}

const (
	imageLimit = 512 << 20
	noteLimit  = 4 << 20
)

type image struct {
	file   *os.File
	header *elf.File
}

func openImage(path string, limit int64) (*image, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 64 || info.Size() > limit {
		return nil, errInvalidELF
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errInvalidELF
	}
	success := false
	defer func() {
		if !success {
			f.Close()
		}
	}()
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) || st.Size() != info.Size() {
		return nil, errInvalidELF
	}
	var pre [64]byte
	if _, err := f.ReadAt(pre[:], 0); err != nil || !bytes.Equal(pre[:6], []byte{'\x7f', 'E', 'L', 'F', 2, 1}) {
		return nil, errInvalidELF
	}
	le := binary.LittleEndian
	if le.Uint16(pre[56:]) > 4096 || le.Uint16(pre[60:]) > 4096 || le.Uint16(pre[60:]) == 0 && le.Uint64(pre[40:]) != 0 {
		return nil, errInvalidELF
	}
	if le.Uint16(pre[56:]) > 0 && le.Uint16(pre[54:]) != 56 || le.Uint16(pre[60:]) > 0 && le.Uint16(pre[58:]) != 64 {
		return nil, errInvalidELF
	}
	// The ELF reader loads the section name table eagerly.
	if i := le.Uint16(pre[62:]); i != 0 {
		offset := le.Uint64(pre[40:])
		if i >= le.Uint16(pre[60:]) || offset > uint64(st.Size()) {
			return nil, errInvalidELF
		}
		var hdr [64]byte
		if _, err := f.ReadAt(hdr[:], int64(offset)+int64(i)*64); err != nil || le.Uint64(hdr[32:]) > 1<<16 || le.Uint64(hdr[8:])&uint64(elf.SHF_COMPRESSED) != 0 {
			return nil, errInvalidELF
		}
	}
	parsed, err := elf.NewFile(io.NewSectionReader(f, 0, st.Size()))
	if err != nil || parsed.Machine != elf.EM_X86_64 && parsed.Machine != elf.EM_AARCH64 {
		return nil, errInvalidELF
	}
	for _, p := range parsed.Progs {
		if p.Filesz != 0 && (p.Filesz > uint64(st.Size()) || p.Off > uint64(st.Size())-p.Filesz) {
			return nil, errInvalidELF
		}
	}
	for _, s := range parsed.Sections {
		if s.Type != elf.SHT_NOBITS && (s.FileSize > uint64(st.Size()) || s.Offset > uint64(st.Size())-s.FileSize) {
			return nil, errInvalidELF
		}
	}
	success = true
	return &image{f, parsed}, nil
}

func notes(data []byte, visit func(string, uint32, []byte)) error {
	le := binary.LittleEndian
	for len(data) >= 12 {
		n, d, kind := uint64(le.Uint32(data)), uint64(le.Uint32(data[4:])), le.Uint32(data[8:])
		start := 12 + (n+3)&^uint64(3)
		end := start + (d+3)&^uint64(3)
		if end > uint64(len(data)) || n > 256 {
			return errInvalidELF
		}
		visit(string(bytes.TrimRight(data[12:12+n], "\x00")), kind, data[start:start+d])
		data = data[end:]
	}
	if len(bytes.Trim(data, "\x00")) != 0 {
		return errInvalidELF
	}
	return nil
}

func (im *image) buildID() ([]byte, error) {
	sec := im.header.Section(".note.gnu.build-id")
	if sec == nil || sec.Type != elf.SHT_NOTE || sec.Flags&elf.SHF_COMPRESSED != 0 || sec.Size > 4096 {
		return nil, errInvalidELF
	}
	buf, err := sec.Data()
	if err != nil {
		return nil, errInvalidELF
	}
	var id []byte
	err = notes(buf, func(name string, k uint32, b []byte) {
		if name == "GNU" && k == 3 {
			id = b
		}
	})
	if err != nil || len(id) < 16 || len(id) > 64 {
		return nil, errInvalidELF
	}
	return id, nil
}

func (im *image) process() (uint32, uint64, error) {
	var pid uint32
	var phdr uint64
	left := uint64(noteLimit)
	for _, p := range im.header.Progs {
		if p.Type != elf.PT_NOTE {
			continue
		}
		if p.Filesz > left {
			return 0, 0, errInvalidELF
		}
		left -= p.Filesz
		data := make([]byte, p.Filesz)
		if _, err := im.file.ReadAt(data, int64(p.Off)); err != nil {
			return 0, 0, errInvalidELF
		}
		err := notes(data, func(name string, k uint32, b []byte) {
			if name != "CORE" {
				return
			}
			switch k {
			case 3:
				if len(b) >= 28 {
					pid = binary.LittleEndian.Uint32(b[24:])
				}
			case 6:
				for len(b) >= 16 {
					if binary.LittleEndian.Uint64(b) == 3 {
						phdr = binary.LittleEndian.Uint64(b[8:])
						break
					}
					b = b[16:]
				}
			}
		})
		if err != nil {
			return 0, 0, err
		}
	}
	if pid == 0 || phdr == 0 {
		return 0, 0, errInvalidELF
	}
	return pid, phdr, nil
}

// AT_PHDR locates the main executable even when the process also mapped shared libraries.
func (im *image) matches(exe *image, phdr uint64) bool {
	var off [8]byte
	if _, err := exe.file.ReadAt(off[:], 32); err != nil {
		return false
	}
	header := binary.LittleEndian.Uint64(off[:])
	sec := exe.header.Section(".note.gnu.build-id")
	if sec == nil || header > 4096 || sec.Offset > 1<<20 || phdr < header {
		return false
	}
	for _, p := range im.header.Progs {
		if p.Type != elf.PT_LOAD || phdr < p.Vaddr || phdr-p.Vaddr != header || p.Filesz < sec.Offset+sec.Size {
			continue
		}
		a := make([]byte, sec.Size)
		b, err := sec.Data()
		if err != nil {
			return false
		}
		_, err = im.file.ReadAt(a, int64(p.Off+sec.Offset))
		return err == nil && bytes.Equal(a, b)
	}
	return false
}

// VerifyELF reads note metadata only. The supplied files stay with their owner.
func VerifyELF(pid int, core, binaryPath, symbols string) (Match, error) {
	var empty Match
	dump, err := openImage(core, 16<<30)
	if err != nil {
		return empty, err
	}
	defer dump.file.Close()
	exe, err := openImage(binaryPath, imageLimit)
	if err != nil {
		return empty, err
	}
	defer exe.file.Close()
	dbg, err := openImage(symbols, imageLimit)
	if err != nil {
		return empty, err
	}
	defer dbg.file.Close()
	if dump.header.Type != elf.ET_CORE || exe.header.Type != elf.ET_EXEC && exe.header.Type != elf.ET_DYN || dbg.header.Type != exe.header.Type || dbg.header.Machine != exe.header.Machine || dump.header.Machine != exe.header.Machine {
		return empty, errInvalidELF
	}
	section := dbg.header.Section(".debug_info")
	if section == nil || section.Type != elf.SHT_PROGBITS || section.Size == 0 {
		return empty, errInvalidELF
	}
	id, err := exe.buildID()
	if err != nil {
		return empty, err
	}
	sym, err := dbg.buildID()
	if err != nil {
		return empty, err
	}
	actual, phdr, err := dump.process()
	if err != nil {
		return empty, err
	}
	if pid <= 0 || uint64(pid) != uint64(actual) || !bytes.Equal(id, sym) || !dump.matches(exe, phdr) {
		return empty, errIdentityMismatch
	}
	return Match{"elf64", hex.EncodeToString(id), pid, exe.header.Machine.String()}, nil
}
