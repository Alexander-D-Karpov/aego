//go:build aego_editor

package docsession

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"aego/core/ids"
	"aego/core/mathx"
	"aego/editor/core/context"
	"aego/editor/core/props"
	"aego/schema"
)

// CompoundField reports whether a JSON collection uses the nested schema editor.
// String lists retain their tag validation and their existing editing limits.
func (s *Session) CompoundField(component, field string) bool {
	td, ok := s.component(component)
	if !ok {
		return false
	}
	for _, f := range td.Fields {
		if strings.EqualFold(f.Name, field) {
			return f.Kind == schema.KindCurve || f.Kind == schema.KindStruct || f.Kind == schema.KindList && f.Elem != schema.KindString
		}
	}
	return false
}

// SetCompound replaces one structured property in a single document transaction.
// Omitted members take the registered struct defaults, as in a source scene.
func (s *Session) SetCompound(component, field string, raw json.RawMessage) error {
	if len(raw) > MaxStringListBytes*8 {
		return fmt.Errorf("structured property exceeds its encoded byte budget")
	}
	return s.set(component, field, func(fd *schema.FieldDescriptor) (schema.Value, error) {
		if fd.Kind != schema.KindCurve && fd.Kind != schema.KindStruct && fd.Kind != schema.KindList {
			return schema.Value{}, fmt.Errorf("%s is not a structured property", fd.Name)
		}
		return s.compoundValue(fd, raw, 0)
	})
}

func (s *Session) compoundValue(fd *schema.FieldDescriptor, raw json.RawMessage, depth int) (schema.Value, error) {
	var val schema.Value
	raw = bytes.TrimSpace(raw)
	if depth > 16 || len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return val, fmt.Errorf("invalid nested value for %s", fd.Name)
	}
	bad := func() (schema.Value, error) {
		return schema.Value{}, fmt.Errorf("%s requires a value of type %s", fd.Name, fd.Kind)
	}
	switch fd.Kind {
	case schema.KindCurve:
		return curveProperty(raw)
	case schema.KindStruct:
		if raw[0] != '{' {
			return bad()
		}
		td, ok := s.opt.Types.Schema().ByID(fd.Struct)
		if !ok {
			return bad()
		}
		obj := &schema.Object{Type: td.ID, Fields: make([]schema.Value, len(td.Fields))}
		defaults := td.New()
		if td.Default != nil {
			defaults = td.Default()
		}
		for i := range td.Fields {
			td.Fields[i].Get(defaults, &obj.Fields[i])
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		if _, err := dec.Token(); err != nil {
			return val, err
		}
		seen := make(map[string]bool)
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return val, err
			}
			name, ok := key.(string)
			if !ok || seen[name] {
				return val, fmt.Errorf("invalid or duplicate member in %s", fd.Name)
			}
			seen[name] = true
			var item json.RawMessage
			if err := dec.Decode(&item); err != nil {
				return val, err
			}
			member, ok := td.Field(name)
			if !ok {
				return val, fmt.Errorf("%s has no member %q", fd.Name, name)
			}
			value, err := s.compoundValue(member, item, depth+1)
			if err != nil {
				return val, err
			}
			for i := range td.Fields {
				if &td.Fields[i] == member {
					obj.Fields[i] = value
					break
				}
			}
		}
		if _, err := dec.Token(); err != nil {
			return val, err
		}
		val = schema.Value{Kind: schema.KindStruct, Obj: obj}
	case schema.KindList:
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return val, err
		}
		if len(items) > 1024 {
			return val, fmt.Errorf("%s exceeds 1024 list items", fd.Name)
		}
		el := *fd
		el.Kind = fd.Elem
		values := make([]schema.Value, len(items))
		for i, item := range items {
			v, err := s.compoundValue(&el, item, depth+1)
			if err != nil {
				return val, fmt.Errorf("%s[%d]: %w", fd.Name, i, err)
			}
			values[i] = v
		}
		val = schema.List(values...)
	case schema.KindVec2, schema.KindVec3, schema.KindVec4, schema.KindRect, schema.KindColor:
		var a []json.RawMessage
		if err := json.Unmarshal(raw, &a); err != nil {
			return val, err
		}
		n := 4
		if fd.Kind == schema.KindVec2 {
			n = 2
		} else if fd.Kind == schema.KindVec3 {
			n = 3
		}
		if len(a) != n {
			return bad()
		}
		var c [4]float32
		for i, x := range a {
			if bytes.Equal(x, []byte("null")) || json.Unmarshal(x, &c[i]) != nil {
				return bad()
			}
		}
		switch fd.Kind {
		case schema.KindVec2:
			val = schema.Vec2(mathx.V2(c[0], c[1]))
		case schema.KindVec3:
			val = schema.Vec3(mathx.V3(c[0], c[1], c[2]))
		case schema.KindVec4:
			val = schema.Vec4(mathx.V4(c[0], c[1], c[2], c[3]))
		case schema.KindRect:
			val = schema.Rect(mathx.Rect{X: c[0], Y: c[1], W: c[2], H: c[3]})
		case schema.KindColor:
			val = schema.Color(mathx.Color{R: c[0], G: c[1], B: c[2], A: c[3]})
		}
	case schema.KindInt32, schema.KindInt64, schema.KindEnum:
		n := string(raw)
		if raw[0] == '"' {
			if json.Unmarshal(raw, &n) != nil {
				return bad()
			}
			if fd.Kind == schema.KindEnum {
				v, ok := fd.EnumValueOf(n)
				if !ok {
					return bad()
				}
				return props.Normalize(fd, schema.Enum(v))
			}
			if fd.Kind != schema.KindInt64 {
				return bad()
			}
		}
		bits := 32
		if fd.Kind == schema.KindInt64 {
			bits = 64
		}
		i, err := strconv.ParseInt(n, 10, bits)
		if err != nil {
			return bad()
		}
		val = schema.Value{Kind: fd.Kind, I: i}
	case schema.KindFloat32, schema.KindFloat64:
		bits := 64
		if fd.Kind == schema.KindFloat32 {
			bits = 32
		}
		v, err := strconv.ParseFloat(string(raw), bits)
		if err != nil {
			return bad()
		}
		val = schema.Value{Kind: fd.Kind, F: v}
	case schema.KindBool:
		var v bool
		if json.Unmarshal(raw, &v) != nil {
			return bad()
		}
		val = schema.Bool(v)
	case schema.KindString, schema.KindAssetRef, schema.KindNodeRef:
		var v string
		if json.Unmarshal(raw, &v) != nil || len(v) > MaxStringBytes {
			return bad()
		}
		val = schema.String(v)
		if fd.Kind == schema.KindAssetRef {
			id := ids.AssetID{}
			if v != "" {
				var err error
				id, err = ids.ParseAssetID(v)
				if err != nil || (!id.IsZero() && !context.PreparedAssetMatches(s.opt.Loader, fd.AssetKind, id)) {
					return bad()
				}
			}
			val = schema.Asset(id)
		}
		if fd.Kind == schema.KindNodeRef {
			id := ids.NodeID{}
			if v != "" {
				var err error
				id, err = ids.ParseNodeID(v)
				if err != nil || (!id.IsZero() && s.doc.Scene().Handle(id).IsZero()) {
					return bad()
				}
			}
			val = schema.Node(id)
		}
	default:
		return bad()
	}
	return props.Normalize(fd, val)
}
