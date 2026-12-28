package rng

import (
	"encoding/binary"
	"errors"
)

func (*Source) SnapshotVersion() uint16 { return 1 }

func (s *Source) SnapshotBytes() ([]byte, error) {
	b := binary.LittleEndian.AppendUint64(nil, s.seed)
	return binary.LittleEndian.AppendUint64(b, s.state), nil
}

func (s *Source) PrepareRestore(b []byte) (func(), error) {
	if len(b) != 16 {
		return nil, errors.New("invalid RNG state length")
	}
	next := Source{seed: binary.LittleEndian.Uint64(b), state: binary.LittleEndian.Uint64(b[8:])}
	return func() { *s = next }, nil
}
