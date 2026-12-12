//go:build aego_editor

package docsview

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io/fs"
	"strings"
)

// EditedTryProject replaces the last stored file of a ZIP made by BuildEditablePackage.
// Other local file offsets stay valid. Only the entry descriptor, its directory record,
// and the directory offset in the end record change.
func EditedTryProject(archive []byte, digest, entry, document string) ([]byte, error) {
	if len(archive) > 64<<20 || len(archive) < 22 || len(document) == 0 || len(document) > 32<<20 || len(entry) > 65535 || !fs.ValidPath(entry) || !strings.HasSuffix(entry, ".aescene") {
		return nil, errors.New("invalid example package or scene")
	}
	sum := sha256.Sum256(archive)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("source package differs from this page")
	}
	invalid := errors.New("source package is not an editable Try project")
	le := binary.LittleEndian
	end := len(archive) - 22
	central := end - 46 - len(entry)
	if central < 0 || le.Uint32(archive[end:]) != 0x06054b50 || le.Uint16(archive[end+20:]) != 0 {
		return nil, invalid
	}
	dir := int64(le.Uint32(archive[end+16:]))
	if dir > int64(central) || dir+int64(le.Uint32(archive[end+12:])) != int64(end) {
		return nil, invalid
	}
	record := archive[central:end]
	if le.Uint32(record) != 0x02014b50 || le.Uint16(record[10:]) != 0 || le.Uint16(record[8:])&8 == 0 || le.Uint16(record[28:]) != uint16(len(entry)) || le.Uint32(record[30:]) != 0 || !bytes.Equal(record[46:], []byte(entry)) {
		return nil, invalid
	}
	local := int64(le.Uint32(record[42:]))
	size := int64(le.Uint32(record[24:]))
	start := local + 30 + int64(len(entry))
	if size != int64(le.Uint32(record[20:])) || start+size+16 != dir {
		return nil, invalid
	}
	header := archive[local:start]
	if le.Uint32(header) != 0x04034b50 || le.Uint16(header[8:]) != 0 || le.Uint16(header[26:]) != uint16(len(entry)) || le.Uint16(header[28:]) != 0 || !bytes.Equal(header[30:], []byte(entry)) {
		return nil, invalid
	}
	oldEnd := int(start + size)
	if le.Uint32(archive[oldEnd:]) != 0x08074b50 {
		return nil, invalid
	}
	delta := len(document) - int(size)
	out := make([]byte, len(archive)+delta)
	copy(out, archive[:start])
	copy(out[start:], document)
	copy(out[oldEnd+delta:], archive[oldEnd:])
	crc := crc32.ChecksumIEEE(out[start : oldEnd+delta])
	for _, off := range []int{oldEnd + delta + 4, central + delta + 16} {
		le.PutUint32(out[off:], crc)
		le.PutUint32(out[off+4:], uint32(len(document)))
		le.PutUint32(out[off+8:], uint32(len(document)))
	}
	le.PutUint32(out[end+delta+16:], uint32(int(dir)+delta))
	return out, nil
}
