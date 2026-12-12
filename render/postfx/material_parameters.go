package postfx

import (
	"encoding/binary"
	"fmt"
	"math"

	"aego/render/material"
	"aego/render/shader"
)

// A material can declare at most MaxParams std140 vectors.
const MaxMaterialBlock = shader.MaxParams * 16

func MaterialField(m *material.Material, name string) (Field, bool) {
	if m == nil || m.Shader() == nil || m.Shader().Schema == nil || m.Shader().Domain != shader.DomainPostFX {
		return Field{}, false
	}
	p, ok := m.Shader().Schema.Param(name)
	if !ok || p.Instance || p.Kind == shader.KindTexture {
		return Field{}, false
	}
	f := Field{materialUniform: true, Name: name, Kind: p.Kind, Bounded: p.HasRange, Min: p.Min, Max: p.Max}
	f.Default.Name, f.Default.Kind = name, p.Kind
	if p.Kind == shader.KindInt {
		f.Default.Integer, _ = m.GetInt(name)
	} else {
		v, _ := m.Get(name)
		f.Default.Boolean = v[0] != 0
		f.Default.Value.X, f.Default.Value.Y, f.Default.Value.Z, f.Default.Value.W = v[0], v[1], v[2], v[3]
	}
	return f, true
}

// MaterialBlock overlays this effect's settings on the shared material's
// current uniform block. Rebuilding the bytes also picks up live material edits.
func (p *Pass) MaterialBlock(dst []byte) ([]byte, error) {
	m := p.Material
	if m == nil || m.Shader() == nil || m.Shader().Schema == nil {
		return nil, fmt.Errorf("custom effect requires a prepared material")
	}
	size := m.Shader().Schema.Size
	if size < 0 || size > MaxMaterialBlock || size > len(dst) || len(p.Overrides) > shader.MaxParams {
		return nil, fmt.Errorf("invalid custom effect uniform block or parameter count")
	}
	block := dst[:size]
	if !m.CopyUniformData(block) {
		return nil, fmt.Errorf("custom effect material layout changed")
	}
	for i, v := range p.Overrides {
		f, found := MaterialField(m, v.Name)
		if !found {
			return nil, fmt.Errorf("unknown custom parameter %q", v.Name)
		}
		for _, old := range p.Overrides[:i] {
			if old.Name == v.Name {
				return nil, fmt.Errorf("duplicate custom parameter %q", v.Name)
			}
		}
		desc, _ := m.Shader().Schema.Param(v.Name)
		offset, lanes := desc.Offset, f.Kind.Lanes()
		if offset < 0 || lanes <= 0 || offset > len(block)-4*lanes || f.Kind != v.Kind {
			return nil, fmt.Errorf("invalid custom parameter layout or type: %s", v.Name)
		}
		if f.Kind == shader.KindInt {
			if err := f.Validate(v); err != nil {
				return nil, err
			}
			binary.LittleEndian.PutUint32(block[offset:], uint32(v.Integer))
			continue
		}
		values, err := f.pack(v)
		if err != nil {
			return nil, err
		}
		for j, x := range values[:lanes] {
			word := math.Float32bits(x)
			if f.Kind == shader.KindBool {
				word = uint32(x)
			}
			binary.LittleEndian.PutUint32(block[offset+4*j:], word)
		}
	}
	return block, nil
}
