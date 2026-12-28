package settings

import (
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
)

const MaxPreferences = 64 << 10

// ExportPreferences excludes inherited values, session overrides and all unrecognized profile data.
func (s *Store) ExportPreferences() ([]byte, error) {
	if _, pending := s.Pending(); pending || s.readOnly {
		return nil, bad("profile", "cannot export pending or read-only settings")
	}
	n := &aetext.Node{Head: "preferences", Attrs: []aetext.Field{{Name: "version", Value: aetext.Int(1)}}}
	for i := range s.list {
		e := &s.list[i]
		if e.hasUser && e.d.Flags.Has(Portable) && s.owners[e.d.Owner].newer == nil {
			n.Fields = append(n.Fields, aetext.Field{Name: e.d.ID, Value: s.encode(e, e.user)})
		}
	}
	if len(n.Fields) == 0 {
		return nil, bad("profile", "has no explicit portable settings")
	}
	data := aetext.Write(n)
	if len(data) > MaxPreferences || len(n.Fields) > 512 {
		return nil, bad("profile", "too many portable settings")
	}
	return data, nil
}

// ImportPreferences prepares an explicit merge. No device or file is touched until Draft.Apply.
func (s *Store) ImportPreferences(data []byte) (*Draft, error) {
	if len(data) > MaxPreferences {
		return nil, bad("profile", "import exceeds 64 KiB")
	}
	doc, err := aetext.ParseLimited(data, "preferences", aetext.Limits{MaxDepth: 4, MaxItems: 4096})
	if err != nil {
		return nil, bad("profile", "invalid preferences document")
	}
	v, _ := doc.Attr("version")
	if doc.Head != "preferences" || doc.Label != "" || len(doc.Blocks) != 0 || len(doc.Attrs) != 1 || v.Kind != aetext.VInt || v.Int != 1 || len(doc.Fields) == 0 || len(doc.Fields) > 512 {
		return nil, bad("profile", "unsupported preferences format")
	}
	d := s.Edit()
	seen := map[Key]bool{}
	for _, f := range doc.Fields {
		k := s.Key(f.Name)
		e := s.at(k)
		if e == nil || !e.d.Flags.Has(Portable) || seen[k] || s.readOnly || s.owners[e.d.Owner].newer != nil {
			return nil, bad("profile", "unknown, repeated or non-portable preference")
		}
		seen[k] = true
		if e.d.Kind == schema.KindInt64 && f.Value.Kind != aetext.VInt {
			return nil, bad(e.d.ID, "requires an integer")
		}
		value, err := s.decode(e, f.Value)
		if err != nil {
			return nil, bad(e.d.ID, "invalid preference value")
		}
		value, err = s.check(e, value)
		if err != nil {
			return nil, err
		}
		if !e.hasUser || !Equal(e.user, value) {
			d.edits[k] = change{k: k, v: value}
		}
	}
	return d, nil
}

func (d *Draft) Changed(k Key) bool { _, ok := d.edits[k]; return ok }
