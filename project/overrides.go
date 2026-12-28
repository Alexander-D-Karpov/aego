package project

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

const overrideBlock = "settingOverrides"

// An override is keyed by platform or immutable build ID. Absence means inherit.
func (p *Project) OverrideBlock(id string) *aetext.Node {
	for _, n := range p.Overrides {
		if n.Label == id {
			return n
		}
	}
	return nil
}

func (p *Project) Override(id, key string, value aetext.Value) {
	b := p.OverrideBlock(id)
	if b == nil {
		b = &aetext.Node{Head: overrideBlock, Label: id, Attrs: []aetext.Field{{Name: "version", Value: aetext.Int(1)}}}
		p.Overrides = append(p.Overrides, b)
	}
	b.SetField(key, value.Clone())
}

func (p *Project) Inherit(id, key string) {
	if b := p.OverrideBlock(id); b != nil && b.RemoveField(key) && len(b.Fields) == 0 {
		p.DropOverrides(id)
	}
}

func (p *Project) DropOverrides(id string) {
	p.Overrides = slices.DeleteFunc(p.Overrides, func(n *aetext.Node) bool { return n.Label == id })
}
func (p *Project) CopyOverrides(from, to string) {
	if n := p.OverrideBlock(from); n != nil {
		b := n.Clone()
		b.Label = to
		p.Overrides = append(p.Overrides, b)
	}
}

func (p *Project) CheckOverrides() error {
	if len(p.Overrides) > MaxBuilds+2 {
		return fmt.Errorf("too many settings layers")
	}
	seen := map[string]bool{}
	for _, n := range p.Overrides {
		if n == nil || n.Head != overrideBlock || len(n.Blocks) > 0 || len(n.Attrs) != 1 || len(n.Fields) > 4096 {
			return fmt.Errorf("invalid settings layer")
		}
		v, _ := n.Attr("version")
		if v.Kind != aetext.VInt || v.Int != 1 || seen[n.Label] {
			return fmt.Errorf("unknown version or duplicate layer %q", n.Label)
		}
		seen[n.Label] = true
		if n.Label != "desktop" && n.Label != "web" {
			if b, ok := p.BuildPreset(n.Label); !ok || b.ID != n.Label {
				return fmt.Errorf("unknown build ID %q", n.Label)
			}
		}
		keys := map[string]bool{}
		for _, f := range n.Fields {
			if f.Name == "" || keys[f.Name] {
				return fmt.Errorf("duplicate or empty setting %q", f.Name)
			}
			keys[f.Name] = true
		}
	}
	return nil
}
