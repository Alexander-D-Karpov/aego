package dialogue

import (
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/locales"
)

const MaxTakes = 128

// Take identifies one recording within a line and a locale. Revision refers to the recorded translation.
type Take struct {
	ID, Language string
	Clip         ids.AssetID
	Revision     uint32
	Active       bool
}

func (g *Graph) Takes(line string) []Take {
	if i, ok := g.index[line]; ok {
		return slices.Clone(g.nodes[i].takes)
	}
	return nil
}

func (g *Graph) EachTake(visit func(line string, take Take)) {
	for i := range g.nodes {
		n := &g.nodes[i]
		for _, t := range n.takes {
			visit(n.id, t)
		}
	}
}

func (g *Graph) ActiveTake(line, language string) (Take, bool) {
	if i, ok := g.index[line]; ok {
		for _, t := range g.nodes[i].takes {
			if t.Active && t.Language == language {
				return t, true
			}
		}
	}
	return Take{}, false
}

func readTakes(line *aetext.Node) ([]Take, error) {
	v, ok := line.Field("takes")
	if !ok {
		return nil, nil
	}
	if v.Kind != aetext.VList || len(v.List) > MaxTakes {
		return nil, fmt.Errorf("expected at most %d takes per line", MaxTakes)
	}
	out := make([]Take, 0, len(v.List))
	for i, b := range v.List {
		n := &aetext.Node{Head: "take", Fields: b.Obj}
		if err := checkFields(n, false, "id", "language", "clip", "revision", "active"); err != nil {
			return nil, err
		}
		t := Take{ID: stringField(n, "id"), Language: stringField(n, "language")}
		tag, err := locales.Canonical(t.Language)
		if b.Kind != aetext.VStruct || !validID(t.ID) || err != nil || tag != t.Language {
			return nil, fmt.Errorf("take %d needs an ID and a canonical language tag", i)
		}
		clip, _ := n.Field("clip")
		t.Clip, err = ids.ParseAssetID(clip.Str)
		if err != nil || clip.Kind != aetext.VAsset || t.Clip.IsZero() {
			return nil, fmt.Errorf("take %q needs an audio asset", t.ID)
		}
		rev, _ := n.Field("revision")
		if rev.Kind != aetext.VInt || rev.Int <= 0 || rev.Int > math.MaxUint32 {
			return nil, fmt.Errorf("take %q needs a positive translation revision", t.ID)
		}
		t.Revision = uint32(rev.Int)
		if active, ok := n.Field("active"); ok {
			if active.Kind != aetext.VBool {
				return nil, fmt.Errorf("take %q active must be a boolean", t.ID)
			}
			t.Active = active.Bool
		}
		for _, old := range out {
			if old.Language != t.Language {
				continue
			}
			if old.ID == t.ID {
				return nil, fmt.Errorf("duplicate %s take %q", t.Language, t.ID)
			}
			if old.Active && t.Active {
				return nil, fmt.Errorf("multiple active takes for %s", t.Language)
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// ActivateTake changes only the selected language in an editable line.
func ActivateTake(line *aetext.Node, language, take string) error {
	list, err := readTakes(line)
	if err != nil {
		return err
	}
	found := false
	for i, t := range list {
		if t.Language == language {
			list[i].Active = t.ID == take
			found = found || list[i].Active
		}
	}
	if !found {
		return fmt.Errorf("missing %s recording %q", language, take)
	}
	return SetTakes(line, list)
}

// SetTakes validates the entire replacement before touching the editable node.
func SetTakes(line *aetext.Node, takes []Take) error {
	if line.Head != "line" || len(takes) > MaxTakes {
		return fmt.Errorf("expected a dialogue line with at most %d takes", MaxTakes)
	}
	if len(takes) == 0 {
		line.RemoveField("takes")
		return nil
	}
	list := make([]aetext.Value, len(takes))
	for i, t := range takes {
		n := &aetext.Node{}
		n.SetField("id", aetext.String(t.ID))
		n.SetField("language", aetext.String(t.Language))
		n.SetField("clip", aetext.AssetRef(t.Clip.String()))
		n.SetField("revision", aetext.Int(int64(t.Revision)))
		n.SetField("active", aetext.Bool(t.Active))
		list[i] = aetext.Struct(n.Fields...)
	}
	tmp := &aetext.Node{}
	tmp.SetField("takes", aetext.List(list...))
	if _, err := readTakes(tmp); err != nil {
		return err
	}
	line.SetField("takes", aetext.List(list...))
	return nil
}
