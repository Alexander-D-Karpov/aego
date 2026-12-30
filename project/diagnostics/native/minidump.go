package native

import (
	"bytes"
	"encoding/hex"
	"strconv"
)

// CodeView RSDS records bind a module to the GUID and age of its PDB.
type codeView struct {
	guid [16]byte
	age  uint32
}

func (id codeView) valid() bool { return id.guid != [16]byte{} && id.age != 0 }

func readRSDS(f *artifact, loc []byte) (codeView, error) {
	size, offset := u32(loc), u32(loc[4:])
	if size < 25 || size > 65536 || offset == 0 {
		return codeView{}, errInvalidReport
	}
	b, err := f.read(offset, size)
	if err != nil || string(b[:4]) != "RSDS" || b[len(b)-1] != 0 {
		return codeView{}, errInvalidReport
	}
	id := codeView{[16]byte(b[4:20]), uint32(u32(b[20:]))}
	if !id.valid() {
		return codeView{}, errInvalidReport
	}
	return id, nil
}

func verifyMinidump(pid int, dump, exe, pdb *artifact) (Match, error) {
	h, err := dump.read(0, 32)
	if err != nil || u16(h[4:]) != 0xa793 || u32(h[8:]) > 4096 {
		return Match{}, errInvalidReport
	}
	dirs, err := dump.read(u32(h[12:]), 12*u32(h[8:]))
	if err != nil {
		return Match{}, err
	}
	var misc, modules []byte
	for len(dirs) > 0 {
		kind, size, offset := u32(dirs), u32(dirs[4:]), u32(dirs[8:])
		dirs = dirs[12:]
		if size > dump.size-offset {
			return Match{}, errInvalidReport
		}
		switch kind {
		case 15: // MiscInfoStream
			if misc != nil || size < 12 {
				return Match{}, errInvalidReport
			}
			misc, err = dump.read(offset, 12)
			if err != nil || u32(misc) < 12 || u32(misc) > size || u32(misc[4:])&1 == 0 {
				return Match{}, errInvalidReport
			}
		case 4: // ModuleListStream, main executable first.
			if modules != nil || size < 112 {
				return Match{}, errInvalidReport
			}
			modules, err = dump.read(offset, 112)
			if err != nil || u32(modules) == 0 || 4+108*u32(modules) > size {
				return Match{}, errInvalidReport
			}
		}
	}
	if misc == nil || modules == nil {
		return Match{}, errInvalidReport
	}
	if u32(misc[8:]) != int64(pid) {
		return Match{}, errIdentityMismatch
	}
	main := modules[4:]
	id, err := readRSDS(dump, main[76:84])
	if err != nil {
		return Match{}, err
	}
	imageID, err := peCodeView(exe, u32(main[8:]), u32(main[16:]))
	if err != nil {
		return Match{}, err
	}
	debugID, err := pdbCodeView(pdb)
	if err != nil {
		return Match{}, err
	}
	if imageID != id || debugID != id {
		return Match{}, errIdentityMismatch
	}
	return Match{Format: "minidump", Process: pid, Architecture: "amd64", Build: hex.EncodeToString(id.guid[:]) + "-" + strconv.FormatUint(uint64(id.age), 10)}, nil
}

// PE32+ debug directory entries use an RVA, while each debug record also has a file offset.
func peCodeView(f *artifact, size, timestamp int64) (codeView, error) {
	dos, err := f.read(0, 64)
	if err != nil || string(dos[:2]) != "MZ" {
		return codeView{}, errInvalidReport
	}
	start := u32(dos[60:])
	h, err := f.read(start, 24)
	if err != nil || string(h[:4]) != "PE\x00\x00" || u16(h[4:]) != 0x8664 || u16(h[6:]) > 96 || u16(h[22:])&0x2000 != 0 {
		return codeView{}, errInvalidReport
	}
	optional, err := f.read(start+24, u16(h[20:]))
	if err != nil || len(optional) < 168 || u16(optional) != 0x20b || u32(optional[108:]) <= 6 {
		return codeView{}, errInvalidReport
	}
	if size == 0 || u32(optional[56:]) != size || u32(h[8:]) != timestamp {
		return codeView{}, errIdentityMismatch
	}
	rva, n := u32(optional[160:]), u32(optional[164:])
	if rva == 0 || n == 0 || n%28 != 0 || n > 28*128 {
		return codeView{}, errInvalidReport
	}
	sections, err := f.read(start+24+int64(len(optional)), 40*u16(h[6:]))
	if err != nil {
		return codeView{}, err
	}
	var directory []byte
	for ; len(sections) > 0; sections = sections[40:] {
		if u32(sections[16:]) > f.size-u32(sections[20:]) {
			return codeView{}, errInvalidReport
		}
		delta := rva - u32(sections[12:])
		if delta < 0 || delta+n > u32(sections[16:]) {
			continue
		}
		if directory != nil {
			return codeView{}, errInvalidReport
		}
		directory, err = f.read(u32(sections[20:])+delta, n)
		if err != nil {
			return codeView{}, err
		}
	}
	var id codeView
	for ; len(directory) > 0; directory = directory[28:] {
		if u32(directory[12:]) != 2 {
			continue
		}
		if id.valid() {
			return codeView{}, errInvalidReport
		}
		var loc [8]byte
		copy(loc[:4], directory[16:20])
		copy(loc[4:], directory[24:28])
		id, err = readRSDS(f, loc[:])
		if err != nil {
			return codeView{}, err
		}
	}
	if !id.valid() {
		return codeView{}, errInvalidReport
	}
	return id, nil
}

// Read the MSF 7 directory and PDB info stream, never the symbol contents.
func pdbCodeView(f *artifact) (codeView, error) {
	h, err := f.read(0, 56)
	if err != nil || !bytes.Equal(h[:32], []byte("Microsoft C/C++ MSF 7.00\r\n\x1aDS\x00\x00\x00")) {
		return codeView{}, errInvalidReport
	}
	block, count, length := u32(h[32:]), u32(h[40:]), u32(h[44:])
	if block < 512 || block > 32768 || block&(block-1) != 0 || count*block != f.size || length < 16 || length > noteLimit {
		return codeView{}, errInvalidReport
	}
	blocks := func(n int64) int64 { return (n + block - 1) / block }
	if blocks(length)*4 > block {
		return codeView{}, errInvalidReport
	}
	pageMap, err := f.read(u32(h[52:])*block, blocks(length)*4)
	if err != nil {
		return codeView{}, err
	}
	directory := make([]byte, 0, length)
	for ; len(pageMap) > 0; pageMap = pageMap[4:] {
		data, err := f.read(u32(pageMap)*block, min(length-int64(len(directory)), block))
		if err != nil {
			return codeView{}, err
		}
		directory = append(directory, data...)
	}
	streams := u32(directory)
	if streams < 4 || 4+4*streams > length || u32(directory[8:]) < 28 || u32(directory[8:]) > f.size {
		return codeView{}, errInvalidReport
	}
	offset := 4 + streams*4
	if first := u32(directory[4:]); first != 0xffffffff {
		offset += blocks(first) * 4
	}
	if offset+blocks(u32(directory[8:]))*4 > length {
		return codeView{}, errInvalidReport
	}
	info, err := f.read(u32(directory[offset:])*block, 28)
	if err != nil || u32(info) != 20000404 {
		return codeView{}, errInvalidReport
	}
	id := codeView{[16]byte(info[12:]), uint32(u32(info[8:]))}
	if !id.valid() {
		return codeView{}, errInvalidReport
	}
	return id, nil
}
