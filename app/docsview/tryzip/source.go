// Package tryzip reads the fixed stored ZIP layout emitted by BuildEditablePackage.
package tryzip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io/fs"
	"strings"
)

const MaxSize = 64 << 20

var errInvalid = errors.New("invalid editable Try archive")

type Archive struct {
	raw   []byte
	files []entry
}
type entry struct {
	name                       string
	start, size, record, local int
}

// Open accepts only contiguous stored entries with a signed data descriptor, without ZIP64, extra fields or comments.
func Open(b []byte) (*Archive, error) {
	if len(b) < 22 || len(b) > MaxSize {
		return nil, errInvalid
	}
	le := binary.LittleEndian
	end := len(b) - 22
	footer := b[end:]
	count := int(le.Uint16(footer[10:]))
	if le.Uint32(footer) != 0x06054b50 || le.Uint32(footer[4:]) != 0 || le.Uint16(footer[20:]) != 0 || count == 0 || count > 8192 || int(le.Uint16(footer[8:])) != count {
		return nil, errInvalid
	}
	first := int64(le.Uint32(footer[16:]))
	if first+int64(le.Uint32(footer[12:])) != int64(end) {
		return nil, errInvalid
	}
	a := &Archive{raw: b}
	seen := map[string]bool{}
	local, central := 0, int(first)
	for range count {
		if central+46 > end || local+30 > int(first) {
			return nil, errInvalid
		}
		r, h := b[central:end], b[local:first]
		n := int(le.Uint16(r[28:]))
		size := int64(le.Uint32(r[24:]))
		if n == 0 || n+46 > len(r) || int64(n+46)+size > int64(len(h)) {
			return nil, errInvalid
		}
		name := string(r[46 : 46+n])
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") || seen[name] {
			return nil, errInvalid
		}
		seen[name] = true
		flags := le.Uint16(r[8:])
		if le.Uint32(r) != 0x02014b50 || flags&^0x800 != 8 || le.Uint16(r[10:]) != 0 || le.Uint32(r[30:]) != 0 || le.Uint16(r[34:]) != 0 || le.Uint32(r[42:]) != uint32(local) || le.Uint32(r[20:]) != uint32(size) {
			return nil, errInvalid
		}
		if le.Uint32(h) != 0x04034b50 || le.Uint16(h[6:]) != flags || le.Uint16(h[8:]) != 0 || le.Uint32(h[14:]) != 0 || le.Uint64(h[18:]) != 0 || le.Uint16(h[28:]) != 0 || le.Uint16(h[26:]) != uint16(n) || string(h[30:30+n]) != name {
			return nil, errInvalid
		}
		start := local + 30 + n
		desc := start + int(size)
		if le.Uint32(b[desc:]) != 0x08074b50 || !bytes.Equal(b[desc+4:desc+16], r[16:28]) || crc32.ChecksumIEEE(b[start:desc]) != le.Uint32(r[16:]) {
			return nil, errInvalid
		}
		a.files = append(a.files, entry{name, start, int(size), central, local})
		local = desc + 16
		central += 46 + n
	}
	if central != end || local != int(first) {
		return nil, errInvalid
	}
	return a, nil
}

// Files borrows read-only slices from the source archive.
func (a *Archive) Files() map[string][]byte {
	files := make(map[string][]byte, len(a.files))
	for _, f := range a.files {
		files[f.name] = a.raw[f.start : f.start+f.size : f.start+f.size]
	}
	return files
}

// Replace preserves order and untouched entries, and adjusts all relocated offsets.
func (a *Archive) Replace(changed map[string][]byte) ([]byte, error) {
	if len(a.files) == 0 {
		return nil, errInvalid
	}
	total := int64(len(a.raw))
	found := 0
	for _, f := range a.files {
		if b, ok := changed[f.name]; ok {
			if len(b) > MaxSize {
				return nil, errInvalid
			}
			total += int64(len(b) - f.size)
			found++
		}
	}
	if found != len(changed) || total > MaxSize {
		return nil, errInvalid
	}
	out := make([]byte, total)
	le := binary.LittleEndian
	offset := 0
	delta := int(total) - len(a.raw)
	dir := delta + a.files[0].record
	copy(out[dir:], a.raw[a.files[0].record:])
	for _, f := range a.files {
		pos := f.record + delta
		le.PutUint32(out[pos+42:], uint32(offset))
		if b, ok := changed[f.name]; ok {
			offset += copy(out[offset:], a.raw[f.local:f.start])
			offset += copy(out[offset:], b)
			le.PutUint32(out[pos+16:], crc32.ChecksumIEEE(b))
			for _, x := range []int{20, 24} {
				le.PutUint32(out[pos+x:], uint32(len(b)))
			}
			le.PutUint32(out[offset:], 0x08074b50)
			copy(out[offset+4:], out[pos+16:pos+28])
			offset += 16
		} else {
			offset += copy(out[offset:], a.raw[f.local:f.start+f.size+16])
		}
	}
	le.PutUint32(out[total-6:], uint32(dir))
	return out, nil
}
