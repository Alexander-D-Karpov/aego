package savegame

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/format/aetext"
)

var _ persistence.SceneProgress = (*Service)(nil)

var errProgress = errors.New("cannot restore save state at scene entry")

// SceneProgress captures only progress that lives across worlds, never the slot or storage backend.
func (s *Service) SceneProgress() ([]byte, error) {
	m := s.m
	if len(m.unknown) > 0 || s.pending != nil || s.applied || len(s.readers) > 0 || len(s.reqs) > 0 {
		return nil, errProgress
	}
	data := []byte("AESG\x01")
	for _, v := range []float64{m.playtime, m.autosave} {
		if !(v >= 0) || math.IsInf(v, 0) {
			return nil, errProgress
		}
		data = binary.LittleEndian.AppendUint64(data, math.Float64bits(v))
	}
	fields := aetext.Write(&aetext.Node{Head: "global", Fields: m.global.Fields})
	data = append(data, fields...)
	if _, err := s.PrepareSceneProgress(data); err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) PrepareSceneProgress(data []byte) (func() func(), error) {
	if len(data) < 21 || len(data) > persistence.MaxSceneProgress || string(data[:5]) != "AESG\x01" {
		return nil, errProgress
	}
	playtime := math.Float64frombits(binary.LittleEndian.Uint64(data[5:]))
	autosave := math.Float64frombits(binary.LittleEndian.Uint64(data[13:]))
	if !(playtime >= 0 && autosave >= 0) || math.IsInf(playtime+autosave, 0) {
		return nil, errProgress
	}
	doc, err := aetext.ParseLimited(data[21:], "progress", aetext.Limits{MaxDepth: 4, MaxItems: 4096})
	if err != nil || doc.Head != "global" || len(doc.Blocks) > 0 || len(doc.Attrs) > 0 || doc.Label != "" || !bytes.Equal(data[21:], aetext.Write(doc)) {
		return nil, errProgress
	}
	seen := make(map[string]bool)
	for _, f := range doc.Fields {
		if seen[f.Name] {
			return nil, errProgress
		}
		seen[f.Name] = true
		switch f.Value.Kind {
		case aetext.VInt, aetext.VBool, aetext.VString, aetext.VFloat:
		default:
			return nil, errProgress
		}
	}
	m := s.m
	return func() func() {
		oldTime, oldAuto, fields, unknown := m.playtime, m.autosave, m.global.Fields, m.unknown
		m.playtime, m.autosave, m.global.Fields, m.unknown = playtime, autosave, aetext.CloneFields(doc.Fields), nil
		m.factRevision++
		return func() {
			m.playtime, m.autosave, m.global.Fields, m.unknown = oldTime, oldAuto, fields, unknown
			m.factRevision++
		}
	}, nil
}
