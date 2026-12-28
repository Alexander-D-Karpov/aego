package native

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxCollector(t *testing.T) {
	if _, ok := linuxPolicy("", os.Stat); ok {
		t.Fatal("empty policy")
	}
	if _, ok := linuxPolicy("|/gone/systemd-coredump %P", func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }); ok {
		t.Fatal("missing handler")
	}
	if name, ok := linuxPolicy("core.%p", os.Stat); !ok || name != "core-file" {
		t.Fatal(name, ok)
	}
	if _, ok := linuxPolicy("|helper", os.Stat); ok {
		t.Fatal("relative pipe")
	}
}

func TestVerifyELF(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		t.Helper()
		f := filepath.Join(dir, name)
		if err := os.WriteFile(f, b, 0600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	le := binary.LittleEndian
	header := func(kind elf.Type) []byte {
		data := make([]byte, 4096)
		copy(data, "\x7fELF\x02\x01\x01")
		le.PutUint16(data[16:], uint16(kind))
		le.PutUint16(data[18:], uint16(elf.EM_X86_64))
		le.PutUint32(data[20:], 1)
		le.PutUint16(data[52:], 64)
		return data
	}
	note := func(p []byte, owner string, k uint32, n int) []byte {
		le.PutUint32(p, uint32(len(owner)+1))
		le.PutUint32(p[4:], uint32(n))
		le.PutUint32(p[8:], k)
		copy(p[12:], owner)
		start := 12 + (len(owner)+4)&^3
		return p[start : start+n]
	}
	image := header(elf.ET_DYN)
	le.PutUint64(image[32:], 64)
	le.PutUint64(image[40:], 512)
	le.PutUint16(image[58:], 64)
	le.PutUint16(image[60:], 4)
	le.PutUint16(image[62:], 1)
	sections := "\x00.shstrtab\x00.note.gnu.build-id\x00.debug_info\x00"
	copy(image[1024:], sections)
	section := func(i int, name string, kind elf.SectionType, off, n uint64) {
		s := image[512+i*64:]
		le.PutUint32(s, uint32(bytes.Index([]byte(sections), []byte(name))))
		le.PutUint32(s[4:], uint32(kind))
		le.PutUint64(s[24:], off)
		le.PutUint64(s[32:], n)
	}
	section(1, ".shstrtab", elf.SHT_STRTAB, 1024, uint64(len(sections)))
	section(2, ".note.gnu.build-id", elf.SHT_NOTE, 2048, 36)
	copy(note(image[2048:], "GNU", 3, 20), "0123456789abcdefghij")
	exe := write("game", image)
	section(3, ".debug_info", elf.SHT_PROGBITS, 3072, 60)
	symbols := write("game.debug", image)
	dump := header(elf.ET_CORE)
	le.PutUint64(dump[32:], 64)
	le.PutUint16(dump[54:], 56)
	le.PutUint16(dump[56:], 2)
	segment := func(i int, kind elf.ProgType, off, n, base uint64) {
		p := dump[64+56*i:]
		le.PutUint32(p, uint32(kind))
		le.PutUint64(p[8:], off)
		le.PutUint64(p[16:], base)
		le.PutUint64(p[32:], n)
		le.PutUint64(p[40:], n)
	}
	segment(0, elf.PT_NOTE, 512, 208, 0)
	segment(1, elf.PT_LOAD, 4096, 4096, 0x501000)
	le.PutUint32(note(dump[512:], "CORE", 3, 136)[24:], 123)
	aux := note(dump[668:], "CORE", 6, 32)
	le.PutUint64(aux, 3)
	le.PutUint64(aux[8:], 0x501040)
	dump = append(dump, image...)
	core := write("game.core", dump)
	match, err := VerifyELF(123, core, exe, symbols)
	if err != nil || match.Process != 123 || match.Build != "303132333435363738396162636465666768696a" {
		t.Fatal(match, err)
	}
	image[2065]++
	stale := write("stale", image)
	reject := func(pid int, dump, app, debug string) {
		t.Helper()
		if _, err := VerifyELF(pid, dump, app, debug); err == nil {
			t.Fatal("accepted mismatched artifact")
		}
	}
	reject(124, core, exe, symbols)
	reject(123, core, exe, stale)
	reject(123, core, stale, stale)
	reject(123, core, exe, exe)
	reject(123, write("short", dump[:5000]), exe, symbols)
	le.PutUint32(dump[516:], ^uint32(0))
	reject(123, write("bad-note", dump), exe, symbols)
	le.PutUint64(image[512+64+32:], 1<<43)
	reject(123, core, write("bad-header", image), symbols)
}
