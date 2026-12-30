package rewind

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/errs"
)

const (
	format     = "AERW\x01"
	maxOwners  = 4096
	maxPayload = 64 << 20
)

// Portable decodes into private state. Commit must not fail or retain the input bytes.
type Portable interface {
	SnapshotVersion() uint16
	SnapshotBytes() ([]byte, error)
	PrepareRestore([]byte) (commit func(), err error)
}

type Owners map[string]Portable

func (o Owners) names() ([]string, error) {
	if len(o) == 0 || len(o) > maxOwners {
		return nil, errors.New("snapshot: invalid owner count")
	}
	keys := make([]string, 0, len(o))
	for k, p := range o {
		if len(k) == 0 || len(k) > 255 || !utf8.ValidString(k) || p == nil || p.SnapshotVersion() == 0 {
			return nil, fmt.Errorf("snapshot: invalid owner %q", k)
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys, nil
}

// Encode binds all owner sections to the same program and content fingerprint.
func (o Owners) Encode(identity [32]byte, tick uint64) ([]byte, error) {
	keys, err := o.names()
	if err != nil {
		return nil, err
	}
	b := append([]byte(format), identity[:]...)
	b = binary.LittleEndian.AppendUint64(b, tick)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(keys)))
	for _, k := range keys {
		p := o[k]
		data, err := p.SnapshotBytes()
		if err != nil {
			return nil, fmt.Errorf("snapshot %s: %w", k, err)
		}
		if len(data) > maxPayload-len(b)-len(k)-7 {
			return nil, errors.New("snapshot: payload too large")
		}
		b = append(b, byte(len(k)))
		b = append(b, k...)
		b = binary.LittleEndian.AppendUint16(b, p.SnapshotVersion())
		b = binary.LittleEndian.AppendUint32(b, uint32(len(data)))
		b = append(b, data...)
	}
	sum := sha256.Sum256(b)
	return append(b, sum[:]...), nil
}

// Decode validates the complete owner set before changing any live state.
func (o Owners) Decode(identity [32]byte, raw []byte) (uint64, error) {
	keys, err := o.names()
	if err != nil {
		return 0, err
	}
	tick, sections, err := snapshotSections(identity, raw)
	if err != nil {
		return 0, err
	}
	if len(sections) != len(keys) {
		return 0, errors.New("snapshot: incompatible owner count")
	}
	commit := make([]func(), 0, len(keys))
	for i, k := range keys {
		section := sections[i]
		if section.name != k {
			return 0, fmt.Errorf("snapshot: missing or unexpected owner %q", k)
		}
		if section.version != o[k].SnapshotVersion() {
			return 0, fmt.Errorf("snapshot %s: unsupported version", k)
		}
		fn, err := o[k].PrepareRestore(section.data)
		if err != nil {
			return 0, fmt.Errorf("snapshot %s: %w", k, err)
		}
		if fn == nil {
			return 0, fmt.Errorf("snapshot %s: no restore operation", k)
		}
		commit = append(commit, fn)
	}
	for _, fn := range commit {
		fn()
	}
	for _, k := range keys {
		if p, ok := o[k].(AfterRestorer); ok {
			p.AfterRestore()
		}
	}
	return tick, nil
}

// ValidateSnapshot checks the envelope before any owner or backing resource needs to be allocated.
func ValidateSnapshot(identity [32]byte, raw []byte) error {
	_, _, err := snapshotSections(identity, raw)
	return err
}

type section struct {
	name    string
	version uint16
	data    []byte
}

func snapshotSections(identity [32]byte, raw []byte) (uint64, []section, error) {
	if len(raw) < len(format)+32+10+32 || len(raw) > maxPayload+32 {
		return 0, nil, errors.New("snapshot: invalid size")
	}
	if string(raw[:len(format)]) != format {
		if bytes.HasPrefix(raw, []byte("AERW")) {
			return 0, nil, errs.New(errs.FormatVersion, "snapshot: unsupported version")
		}
		return 0, nil, errs.New(errs.FormatInvalid, "snapshot: invalid header")
	}
	b := raw[:len(raw)-32]
	if sha256.Sum256(b) != [32]byte(raw[len(b):]) {
		return 0, nil, errors.New("snapshot: checksum mismatch")
	}
	b = b[len(format):]
	if !bytes.Equal(b[:32], identity[:]) {
		return 0, nil, errors.New("snapshot: incompatible program or content")
	}
	le := binary.LittleEndian
	tick, n := le.Uint64(b[32:]), le.Uint16(b[40:])
	b = b[42:]
	if n == 0 || n > maxOwners || int(n) > len(b)/8 {
		return 0, nil, errors.New("snapshot: invalid owner count")
	}
	parts := make([]section, n)
	for i := range parts {
		if len(b) < 8 || b[0] == 0 || int(b[0])+7 > len(b) {
			return 0, nil, errors.New("snapshot: malformed section header")
		}
		name := string(b[1 : 1+int(b[0])])
		b = b[1+int(b[0]):]
		version, size := le.Uint16(b), le.Uint32(b[2:])
		b = b[6:]
		if !utf8.ValidString(name) || i > 0 && parts[i-1].name >= name || version == 0 || size > uint32(len(b)) {
			return 0, nil, errors.New("snapshot: invalid owner, version or section size")
		}
		parts[i] = section{name, version, b[:size:size]}
		b = b[size:]
	}
	if len(b) != 0 {
		return 0, nil, errors.New("snapshot: unexpected trailing data")
	}
	return tick, parts, nil
}
