//go:build aego_editor

package docsession

import (
	"bytes"
	"encoding/json"
	"fmt"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/scene/sceneio"
)

// Curve JSON uses the source document's ease, wrap and six-value key tuples.
func curveProperty(raw json.RawMessage) (schema.Value, error) {
	var desc struct {
		Ease *string             `json:"ease"`
		Pre  *string             `json:"pre"`
		Post *string             `json:"post"`
		Keys [][]json.RawMessage `json:"keys"`
	}
	if len(raw) == 0 || raw[0] != '{' {
		return schema.Value{}, fmt.Errorf("curve requires an object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&desc); err != nil {
		return schema.Value{}, err
	}
	fields := make([]aetext.Field, 0, 4)
	for _, f := range []struct {
		name string
		v    *string
	}{{"ease", desc.Ease}, {"pre", desc.Pre}, {"post", desc.Post}} {
		if f.v != nil {
			fields = append(fields, aetext.Field{Name: f.name, Value: aetext.Ident(*f.v)})
		}
	}
	if len(desc.Keys) > 1024 {
		return schema.Value{}, fmt.Errorf("curve exceeds the 1024 key edit budget")
	}
	if desc.Keys != nil {
		keys := make([]aetext.Value, len(desc.Keys))
		for i, row := range desc.Keys {
			if len(row) != 6 {
				return schema.Value{}, fmt.Errorf("curve key %d requires time, value, two slopes, interpolation and tangent", i)
			}
			var values [6]aetext.Value
			for j, item := range row {
				if bytes.Equal(item, []byte("null")) {
					return schema.Value{}, fmt.Errorf("null in curve key %d", i)
				}
				if j < 4 {
					var num float32
					if err := json.Unmarshal(item, &num); err != nil {
						return schema.Value{}, err
					}
					values[j] = aetext.Float32(num)
				} else {
					var name string
					if err := json.Unmarshal(item, &name); err != nil {
						return schema.Value{}, err
					}
					values[j] = aetext.Ident(name)
				}
			}
			keys[i] = aetext.List(values[:]...)
		}
		fields = append(fields, aetext.Field{Name: "keys", Value: aetext.List(keys...)})
	}
	c, err := sceneio.ReadCurve(aetext.Struct(fields...))
	if err != nil {
		return schema.Value{}, err
	}
	return schema.Curve(c), nil
}
