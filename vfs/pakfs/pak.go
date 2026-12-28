package pakfs

import (
	"bytes"
	"cmp"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/vfs"
)

const (
	Magic                = "AEPA"
	Version              = 1
	HeaderSize           = 52
	MaxEntries           = 65536
	MaxEntryBytes        = 256 << 20
	MaxTotalUncompressed = 2 << 30
)

type Codec uint8

const (
	CodecStored Codec = 0
	CodecFlate  Codec = 1
)

type Entry struct {
	Path             string
	AssetID          ids.AssetID
	Kind             asset.ArtifactKind
	Codec            Codec
	Offset           uint64
	CompressedSize   uint64
	UncompressedSize uint64
	SHA256           [32]byte
	Deps             []ids.AssetID
}

type InputFile struct {
	Path    string
	AssetID ids.AssetID
	Kind    asset.ArtifactKind
	Codec   Codec
	Data    []byte
	Deps    []ids.AssetID
}

type Archive struct {
	tableSize int64
	Version   int
	TableHash [32]byte
	Entries   []Entry
	byPath    map[string]int
	byID      map[ids.AssetID]int
	reader    io.ReaderAt
	size      int64
}

func badPak(msg string) error {
	return errs.New(errs.AssetBadArtifact, "aepak: "+msg)
}

func cleanPakPath(p string) (string, error) {
	if p == "" || len(p) > 512 || strings.ContainsRune(p, '\\') || strings.ContainsRune(p, 0) || strings.HasPrefix(p, "/") {
		return "", badPak("invalid or unsafe path: " + p)
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned != p {
		return "", badPak("path traversal or non-normalized path: " + p)
	}
	return cleaned, nil
}

// Build encodes files into a deterministic, random-access .aepak archive.
func Build(inputs []InputFile) ([]byte, error) {
	if len(inputs) > MaxEntries {
		return nil, badPak("entry count exceeds limit")
	}
	sorted := slices.Clone(inputs)
	slices.SortFunc(sorted, func(a, b InputFile) int { return strings.Compare(a.Path, b.Path) })

	seenPath := map[string]bool{}
	seenID := map[ids.AssetID]bool{}
	var payload bytes.Buffer
	entries := make([]Entry, len(sorted))
	var totalUncompressed uint64

	tableSize := 0
	for i, in := range sorted {
		if len(in.Deps) > 4096 || len(in.Kind) > 512 {
			return nil, badPak("entry metadata exceeds limit")
		}
		tableSize += 79 + len(in.Path) + len(in.Kind) + 16*len(in.Deps)
		if tableSize > 32<<20 {
			return nil, badPak("entry table exceeds 32 MiB budget")
		}
		clean, err := cleanPakPath(in.Path)
		if err != nil {
			return nil, err
		}
		if seenPath[clean] {
			return nil, badPak("duplicate path " + clean)
		}
		seenPath[clean] = true
		if !in.AssetID.IsZero() {
			if seenID[in.AssetID] {
				return nil, badPak("duplicate AssetID " + in.AssetID.String())
			}
			seenID[in.AssetID] = true
		}
		if uint64(len(in.Data)) > MaxEntryBytes {
			return nil, badPak("entry exceeds MaxEntryBytes: " + clean)
		}
		totalUncompressed += uint64(len(in.Data))
		if totalUncompressed > MaxTotalUncompressed {
			return nil, badPak("archive exceeds MaxTotalUncompressed")
		}

		sum := sha256.Sum256(in.Data)
		var encoded []byte
		codec := in.Codec
		switch codec {
		case CodecStored:
			encoded = in.Data
		case CodecFlate:
			var cbuf bytes.Buffer
			fw, err := flate.NewWriter(&cbuf, flate.DefaultCompression)
			if err != nil {
				return nil, err
			}
			if _, err := fw.Write(in.Data); err != nil {
				fw.Close()
				return nil, err
			}
			if err := fw.Close(); err != nil {
				return nil, err
			}
			if cbuf.Len() < len(in.Data) {
				encoded = cbuf.Bytes()
			} else {
				codec = CodecStored
				encoded = in.Data
			}
		default:
			return nil, badPak("unsupported codec")
		}

		offset := uint64(HeaderSize + payload.Len())
		payload.Write(encoded)

		entries[i] = Entry{
			Path:             clean,
			AssetID:          in.AssetID,
			Kind:             in.Kind,
			Codec:            codec,
			Offset:           offset,
			CompressedSize:   uint64(len(encoded)),
			UncompressedSize: uint64(len(in.Data)),
			SHA256:           sum,
			Deps:             slices.Clone(in.Deps),
		}
	}

	var table bytes.Buffer
	le := binary.LittleEndian
	putU16 := func(v uint16) { var b [2]byte; le.PutUint16(b[:], v); table.Write(b[:]) }
	putU64 := func(v uint64) { var b [8]byte; le.PutUint64(b[:], v); table.Write(b[:]) }
	putStr := func(s string) { putU16(uint16(len(s))); table.WriteString(s) }

	for _, e := range entries {
		putStr(e.Path)
		putU64(e.AssetID.Hi)
		putU64(e.AssetID.Lo)
		putStr(string(e.Kind))
		table.WriteByte(byte(e.Codec))
		putU64(e.Offset)
		putU64(e.CompressedSize)
		putU64(e.UncompressedSize)
		table.Write(e.SHA256[:])
		putU16(uint16(len(e.Deps)))
		for _, dep := range e.Deps {
			putU64(dep.Hi)
			putU64(dep.Lo)
		}
	}

	tableOffset := uint64(HeaderSize + payload.Len())
	tableBytes := table.Bytes()
	tableHash := sha256.Sum256(tableBytes)

	out := make([]byte, HeaderSize+payload.Len()+len(tableBytes))
	copy(out[0:4], Magic)
	le.PutUint32(out[4:8], Version)
	le.PutUint32(out[8:12], uint32(len(entries)))
	le.PutUint64(out[12:20], tableOffset)
	copy(out[20:52], tableHash[:])
	copy(out[HeaderSize:HeaderSize+payload.Len()], payload.Bytes())
	copy(out[tableOffset:], tableBytes)
	return out, nil
}

// Open validates the header and entry table without allocating payload buffers upfront.
func Open(r io.ReaderAt, size int64) (*Archive, error) {
	return OpenCatalog(context.Background(), r, size, 0, 0)
}

// OpenCatalog checks a declared table budget before allocating the index. Zero selects the standalone limits.
func OpenCatalog(ctx context.Context, r io.ReaderAt, size, tableBytesExpected int64, entriesExpected int) (*Archive, error) {
	if r == nil || size < HeaderSize {
		return nil, badPak("file is too small to be an aepak archive")
	}
	var hdr [HeaderSize]byte
	if _, err := readAt(ctx, r, hdr[:], 0); err != nil {
		return nil, err
	}
	if string(hdr[0:4]) != Magic {
		return nil, badPak("bad magic")
	}
	le := binary.LittleEndian
	ver := le.Uint32(hdr[4:8])
	if ver != Version {
		return nil, badPak(fmt.Sprintf("unsupported version %d", ver))
	}
	count := le.Uint32(hdr[8:12])
	if count > MaxEntries {
		return nil, badPak("entry count exceeds MaxEntries budget")
	}
	tableOffset := le.Uint64(hdr[12:20])
	if tableOffset < HeaderSize || tableOffset > uint64(size) {
		return nil, badPak("table offset out of bounds")
	}
	tableLen := uint64(size) - tableOffset
	if tableBytesExpected != 0 && tableLen != uint64(tableBytesExpected) || entriesExpected != 0 && count != uint32(entriesExpected) {
		return nil, badPak("table differs from package catalog")
	}
	if uint64(count)*79 > tableLen {
		return nil, badPak("entry count does not fit table")
	}
	if tableLen > 32<<20 {
		return nil, badPak("entry table exceeds 32 MiB budget")
	}
	var wantTableHash [32]byte
	copy(wantTableHash[:], hdr[20:52])

	tableBytes := make([]byte, tableLen)
	if _, err := readAt(ctx, r, tableBytes, int64(tableOffset)); err != nil {
		return nil, err
	}
	if sha256.Sum256(tableBytes) != wantTableHash {
		return nil, badPak("entry table hash mismatch")
	}

	a := &Archive{
		Version:   int(ver),
		tableSize: int64(tableLen),
		TableHash: wantTableHash,
		Entries:   make([]Entry, int(count)),
		byPath:    make(map[string]int, int(count)),
		byID:      make(map[ids.AssetID]int, int(count)),
		reader:    r,
		size:      size,
	}

	at := 0
	bad := false
	take := func(n int) []byte {
		if bad || n < 0 || at+n > len(tableBytes) {
			bad = true
			return nil
		}
		b := tableBytes[at : at+n]
		at += n
		return b
	}
	readU16 := func() uint16 {
		if b := take(2); b != nil {
			return le.Uint16(b)
		}
		return 0
	}
	readU64 := func() uint64 {
		if b := take(8); b != nil {
			return le.Uint64(b)
		}
		return 0
	}
	readStr := func() string {
		n := int(readU16())
		if n > 512 {
			bad = true
			return ""
		}
		return string(take(n))
	}

	var totalUncompressed uint64
	for i := range a.Entries {
		e := &a.Entries[i]
		rawPath := readStr()
		clean, err := cleanPakPath(rawPath)
		if err != nil {
			return nil, err
		}
		e.Path = clean
		e.AssetID = ids.AssetID{Hi: readU64(), Lo: readU64()}
		e.Kind = asset.ArtifactKind(readStr())
		cb := take(1)
		if cb != nil {
			e.Codec = Codec(cb[0])
		}
		e.Offset = readU64()
		e.CompressedSize = readU64()
		e.UncompressedSize = readU64()
		if h := take(32); h != nil {
			copy(e.SHA256[:], h)
		}
		depCount := int(readU16())
		if depCount > 4096 {
			return nil, badPak("dependency count exceeds limit")
		}
		if depCount > (len(tableBytes)-at)/16 {
			return nil, badPak("truncated dependency table")
		}
		e.Deps = make([]ids.AssetID, depCount)
		for j := range depCount {
			e.Deps[j] = ids.AssetID{Hi: readU64(), Lo: readU64()}
		}
		if bad {
			return nil, badPak("truncated entry table")
		}
		if e.Codec > CodecFlate {
			return nil, badPak("unsupported entry codec")
		}
		if e.Offset < HeaderSize || e.Offset > tableOffset || e.CompressedSize > tableOffset-e.Offset {
			return nil, badPak("entry byte range overflows archive payload")
		}
		if e.CompressedSize > MaxEntryBytes || (e.Codec == CodecStored && e.CompressedSize != e.UncompressedSize) {
			return nil, badPak("invalid stored or compressed entry size")
		}
		if e.UncompressedSize > MaxEntryBytes {
			return nil, badPak("entry uncompressed size exceeds MaxEntryBytes")
		}
		totalUncompressed += e.UncompressedSize
		if totalUncompressed > MaxTotalUncompressed {
			return nil, badPak("archive total uncompressed size exceeds budget")
		}
		if _, dup := a.byPath[e.Path]; dup {
			return nil, badPak("duplicate path in table: " + e.Path)
		}
		a.byPath[e.Path] = i
		if !e.AssetID.IsZero() {
			if _, dup := a.byID[e.AssetID]; dup {
				return nil, badPak("duplicate AssetID in table: " + e.AssetID.String())
			}
			a.byID[e.AssetID] = i
		}
	}
	if at != len(tableBytes) {
		return nil, badPak("trailing bytes in entry table")
	}
	// Offsets need not follow table order. Nonempty payloads are independent.
	ranges := make([][2]uint64, 0, len(a.Entries))
	for _, e := range a.Entries {
		if e.CompressedSize > 0 {
			ranges = append(ranges, [2]uint64{e.Offset, e.Offset + e.CompressedSize})
		}
	}
	slices.SortFunc(ranges, func(x, y [2]uint64) int { return cmp.Compare(x[0], y[0]) })
	for i := 1; i < len(ranges); i++ {
		if ranges[i][0] < ranges[i-1][1] {
			return nil, badPak("entry payloads overlap")
		}
	}
	return a, nil
}

func OpenBytes(data []byte) (*Archive, error) {
	return Open(bytes.NewReader(data), int64(len(data)))
}

// ReadEntry reads, decompresses (bounded by UncompressedSize+1 to prevent zip bombs) and verifies SHA-256.
func (a *Archive) ReadEntry(name string) ([]byte, error) {
	return a.readEntry(context.Background(), name)
}

type contextReaderAt interface {
	ReadAtContext(context.Context, []byte, int64) (int, error)
}

func readAt(ctx context.Context, r io.ReaderAt, p []byte, at int64) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var n int
	var err error
	if remote, ok := r.(contextReaderAt); ok {
		n, err = remote.ReadAtContext(ctx, p, at)
	} else {
		n, err = r.ReadAt(p, at)
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if n != len(p) && err == nil {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func (a *Archive) readEntry(ctx context.Context, name string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	idx, ok := a.byPath[name]
	if !ok {
		return nil, errs.New(errs.VFSNotFound, "file not found in pak", log.F("path", name))
	}
	e := &a.Entries[idx]
	comp := make([]byte, int(e.CompressedSize))
	_, err := readAt(ctx, a.reader, comp, int64(e.Offset))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errs.Wrap(err, errs.VFSIO, "cannot read pak entry")
	}
	var out []byte
	switch e.Codec {
	case CodecStored:
		if uint64(len(comp)) != e.UncompressedSize {
			return nil, badPak("stored size mismatch")
		}
		out = comp
	case CodecFlate:
		fr := flate.NewReader(bytes.NewReader(comp))
		defer fr.Close()
		var err error
		out, err = io.ReadAll(io.LimitReader(fr, int64(e.UncompressedSize)+1))
		if err != nil {
			return nil, badPak("flate decompression failed: " + err.Error())
		}
		if uint64(len(out)) != e.UncompressedSize {
			return nil, badPak("decompressed size does not match declared size")
		}
	default:
		return nil, badPak("unknown codec")
	}
	if sha256.Sum256(out) != e.SHA256 {
		return nil, badPak("entry content hash mismatch: " + name)
	}
	return out, nil
}

func (a *Archive) VerifyAll() error {
	for i := range a.Entries {
		if _, err := a.ReadEntry(a.Entries[i].Path); err != nil {
			return err
		}
	}
	return nil
}

// vfs.Source implementation
type pakFile struct {
	*bytes.Reader
	size int64
}

func (f pakFile) Close() error { return nil }
func (f pakFile) Size() int64  { return f.size }

func (a *Archive) Open(name string) (vfs.File, error) {
	return a.OpenContext(context.Background(), name)
}

func (a *Archive) OpenContext(ctx context.Context, name string) (vfs.File, error) {
	data, err := a.readEntry(ctx, name)
	if err != nil {
		return nil, err
	}
	return pakFile{Reader: bytes.NewReader(data), size: int64(len(data))}, nil
}

func (a *Archive) TableSize() int64 { return a.tableSize }

func (a *Archive) Exists(name string) bool {
	_, ok := a.byPath[name]
	return ok
}

func (a *Archive) WriteFile(string, []byte) error {
	return errors.New("pakfs is read-only")
}

var _ vfs.Source = (*Archive)(nil)
