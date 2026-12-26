package audio

import (
	"cmp"
	"errors"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type zoneSection struct{}

const maxSavedZones = 4096

func (zoneSection) Version() int { return 1 }
func (zoneSection) Migrate(*aetext.Node, int, int) error {
	return errors.New("audio: unsupported zone save version")
}

// The sequence is relative. Oldest first preserves ties without serializing runtime handles or absolute counters.
func (zoneSection) Save(w *engine.World, out *save.Writer) error {
	s := Of(w)
	if s == nil {
		return nil
	}
	var active []zoneState
	for _, z := range s.zones {
		if z.inside && s.scene.IsAlive(z.node) {
			if len(active) == maxSavedZones {
				return errors.New("audio: active zone limit exceeded")
			}
			active = append(active, z)
		}
	}
	slices.SortFunc(active, func(a, b zoneState) int { return cmp.Compare(a.seq, b.seq) })
	for _, z := range active {
		if ref, ok := out.RefValue(z.node); ok {
			out.Block("inside", "").Set("zone", ref)
		}
	}
	return nil
}

func zoneIdentity(ref aetext.Value) (string, bool) {
	var id, path string
	switch ref.Kind {
	case aetext.VNode:
		id = ref.Str
	case aetext.VStruct:
		if len(ref.Obj) != 2 || ref.Obj[0].Name == ref.Obj[1].Name {
			return "", false
		}
		for _, f := range ref.Obj {
			if f.Value.Kind != aetext.VString {
				return "", false
			}
			switch f.Name {
			case "spawn":
				id = f.Value.Str
			case "path":
				path = f.Value.Str
			default:
				return "", false
			}
		}
	default:
		return "", false
	}
	node, err := ids.ParseNodeID(id)
	if err != nil || node.IsZero() || len(path) > 4096 {
		return "", false
	}
	return node.String() + "/" + path, true
}

func (zoneSection) ValidateSaved(n *aetext.Node) error {
	if n == nil || len(n.Fields) != 0 || len(n.Blocks) > maxSavedZones {
		return errors.New("audio: invalid zone save section")
	}
	seen := make(map[string]bool, len(n.Blocks))
	for _, b := range n.Blocks {
		if b == nil || b.Head != "inside" || b.Label != "" || len(b.Blocks)+len(b.Attrs) != 0 || len(b.Fields) != 1 || b.Fields[0].Name != "zone" {
			return errors.New("audio: invalid zone record")
		}
		id, ok := zoneIdentity(b.Fields[0].Value)
		if !ok || seen[id] {
			return errors.New("audio: missing or duplicate zone identity")
		}
		seen[id] = true
	}
	return nil
}

func (sec zoneSection) Load(w *engine.World, in *save.Reader) error {
	if err := sec.ValidateSaved(in.Node()); err != nil {
		return err
	}
	s := Of(w)
	if s == nil {
		return nil
	}
	zones := make([]zoneState, 0, len(in.Node().Blocks))
	for _, b := range in.Blocks("inside") {
		h, ok := b.Ref("zone")
		if !ok {
			continue
		}
		if _, ok := scene.Get[AudioZone2D](s.scene, h); ok {
			zones = append(zones, zoneState{node: h, inside: true, seq: uint64(len(zones) + 1)})
		}
	}
	s.restoreZones(zones)
	return nil
}

func (zoneSection) LoadAbsent(w *engine.World) {
	if s := Of(w); s != nil {
		s.restoreZones(nil)
	}
}

func (s *Service) restoreZones(zones []zoneState) {
	s.restoreRooms()
	s.zones, s.seq = zones, uint64(len(zones))
	for i := range s.worldG {
		s.worldG[i] = -1
	}
}
