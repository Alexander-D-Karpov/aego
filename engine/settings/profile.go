package settings

import (
	"errors"
	"strconv"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	ProfileHead    = "profile"
	ProfileVersion = 1
	ProjectHead    = "defaults"
	versionAttr    = "version"
)

// MigrationBlock is a private copy of the owner's serialized fields, including unknown ones.
type MigrationBlock = aetext.Node

type Migration = func(*MigrationBlock, int, int) error

type OwnerVersion struct {
	Owner   string
	Version int
	Migrate Migration
}

func (s *Store) encode(e *entry, v schema.Value) aetext.Value {
	switch e.d.Kind {
	case schema.KindBool:
		return aetext.Bool(v.I != 0)
	case schema.KindInt64:
		return aetext.Int(v.I)
	case schema.KindFloat64:
		return aetext.Float64(v.F)
	case schema.KindEnum:
		if c, ok := s.choiceOf(e, v); ok && ValidPath(c.Name) {
			return aetext.Ident(c.Name)
		}
		return aetext.Int(v.I)
	case schema.KindVec2:
		return aetext.List(aetext.Float32(v.V.X), aetext.Float32(v.V.Y))
	case schema.KindColor:
		return aetext.List(aetext.Float32(v.C.R), aetext.Float32(v.C.G), aetext.Float32(v.C.B), aetext.Float32(v.C.A))
	case schema.KindList:
		out := aetext.Value{Kind: aetext.VList, List: make([]aetext.Value, len(v.List))}
		for i, x := range v.List {
			out.List[i] = aetext.String(x.S)
		}
		return out
	}
	return aetext.String(v.S)
}

func floats(a aetext.Value, n int) ([]float32, error) {
	if a.Kind != aetext.VList || len(a.List) != n {
		return nil, errors.New("expected " + strconv.Itoa(n) + " numbers")
	}
	out := make([]float32, n)
	for i, x := range a.List {
		if x.Kind != aetext.VInt && x.Kind != aetext.VFloat {
			return nil, errors.New("expected numbers")
		}
		out[i] = float32(x.AsFloat())
	}
	return out, nil
}

func (s *Store) decode(e *entry, a aetext.Value) (schema.Value, error) {
	num := a.Kind == aetext.VInt || a.Kind == aetext.VFloat
	switch e.d.Kind {
	case schema.KindBool:
		if a.Kind == aetext.VBool {
			return schema.Bool(a.Bool), nil
		}
		return schema.Value{}, errors.New("expected true or false")
	case schema.KindInt64:
		if num {
			return schema.Int64(a.AsInt()), nil
		}
		return schema.Value{}, errors.New("expected a number")
	case schema.KindFloat64:
		if num {
			return schema.Float64(a.AsFloat()), nil
		}
		return schema.Value{}, errors.New("expected a number")
	case schema.KindEnum:
		switch a.Kind {
		case aetext.VIdent:
			for _, c := range s.choices(e) {
				if c.Name == a.Ident {
					return c.Value, nil
				}
			}
			return schema.Value{}, errors.New("unknown value " + a.Ident)
		case aetext.VInt:
			return schema.Enum(a.Int), nil
		}
		return schema.Value{}, errors.New("expected a name")
	case schema.KindVec2:
		f, err := floats(a, 2)
		if err != nil {
			return schema.Value{}, err
		}
		return schema.Vec2(mathx.Vec2{X: f[0], Y: f[1]}), nil
	case schema.KindColor:
		f, err := floats(a, 4)
		if err != nil {
			return schema.Value{}, err
		}
		return schema.Color(mathx.Color{R: f[0], G: f[1], B: f[2], A: f[3]}), nil
	case schema.KindList:
		if a.Kind != aetext.VList {
			return schema.Value{}, errors.New("expected a list of strings")
		}
		out := schema.Value{Kind: schema.KindList, List: make([]schema.Value, len(a.List))}
		for i, x := range a.List {
			if x.Kind != aetext.VString {
				return schema.Value{}, errors.New("expected a list of strings")
			}
			out.List[i] = schema.String(x.Str)
		}
		return out, nil
	}
	if a.Kind != aetext.VString {
		return schema.Value{}, errors.New("expected a string")
	}
	return schema.String(a.Str), nil
}

func (s *Store) write(root *aetext.Node, user bool, pick func(Key, *entry) (schema.Value, bool)) {
	blocks := map[string]*aetext.Node{}
	get := func(name string) *aetext.Node {
		if b := blocks[name]; b != nil {
			return b
		}
		b := &aetext.Node{Head: name}
		if o := s.owners[name]; o.version > 1 {
			b.Attrs = []aetext.Field{{Name: versionAttr, Value: aetext.Int(int64(o.version))}}
		}
		blocks[name] = b
		return b
	}
	for i := range s.list {
		e := &s.list[i]
		if v, ok := pick(Key(i+1), e); ok {
			b := get(e.d.Owner)
			b.Fields = append(b.Fields, aetext.Field{Name: e.d.Path(), Value: s.encode(e, v)})
		}
	}
	for _, name := range s.order {
		o := s.owners[name]
		locked := o.lockedProject
		if user {
			locked = o.newer
		}
		if locked != nil {
			root.Blocks = append(root.Blocks, locked.Clone())
			continue
		}
		extra := o.projExtra
		if user {
			extra = o.userExtra
		}
		if extra != nil {
			b := get(name)
			copy := extra.Clone()
			b.Label = copy.Label
			b.Attrs = append(b.Attrs, copy.Attrs...)
			b.Fields = append(b.Fields, copy.Fields...)
			b.Blocks = copy.Blocks
		}
		if b := blocks[name]; b != nil {
			root.Blocks = append(root.Blocks, b)
		}
	}
}

func (s *Store) EncodeProfile() []byte {
	root := &aetext.Node{Head: ProfileHead, Attrs: []aetext.Field{{Name: versionAttr, Value: aetext.Int(ProfileVersion)}}}
	s.write(root, true, func(_ Key, e *entry) (schema.Value, bool) {
		return e.user, e.hasUser && !e.d.Flags.Has(Transient)
	})
	root.Blocks = append(root.Blocks, s.unknownUser...)
	return aetext.Write(root)
}

func (s *Store) ProjectNode(vals map[Key]schema.Value) *aetext.Node {
	root := &aetext.Node{Head: ProjectHead}
	s.write(root, false, func(k Key, _ *entry) (schema.Value, bool) {
		v, ok := vals[k]
		return v, ok
	})
	root.Blocks = append(root.Blocks, copyBlocks(s.unknownProject)...)
	if len(root.Blocks) == 0 {
		return nil
	}
	return root
}

func (s *Store) ProjectValues() map[Key]schema.Value {
	out := map[Key]schema.Value{}
	for i := range s.list {
		if e := &s.list[i]; e.hasProject {
			out[Key(i+1)] = clone(e.project)
		}
	}
	return out
}

func (s *Store) read(root *aetext.Node, user bool, name string) (map[Key]schema.Value, []*aetext.Node) {
	vals := map[Key]schema.Value{}
	var unknown []*aetext.Node
	need := Project
	if user {
		need = User
	}
	for _, b := range root.Blocks {
		o, ok := s.owners[b.Head]
		if !ok {
			unknown = append(unknown, b.Clone())
			continue
		}
		n := s.migrateOwner(b, o, name)
		if n == nil {
			if user {
				o.newer = b.Clone()
			} else {
				o.lockedProject = b.Clone()
			}
			continue
		}
		extra := &aetext.Node{Label: n.Label, Blocks: n.Blocks}
		for _, a := range n.Attrs {
			if a.Name != versionAttr {
				extra.Attrs = append(extra.Attrs, a)
			}
		}
		for _, f := range n.Fields {
			k, ok := s.byID[b.Head+"."+f.Name]
			if !ok {
				extra.Fields = append(extra.Fields, f)
				continue
			}
			e := s.at(k)
			if !e.d.Flags.Has(need) {
				s.report("CFG002", problems.Warning, name+": "+e.d.ID+" cannot be set here", e.d.ID)
				continue
			}
			v, err := s.decode(e, f.Value)
			if err == nil {
				v, err = s.check(e, v)
			}
			if err != nil {
				s.report("CFG002", problems.Warning, name+": "+e.d.ID+": "+err.Error()+", the default is used", e.d.ID)
				continue
			}
			vals[k] = v
		}
		if extra.Label != "" || len(extra.Fields)+len(extra.Attrs)+len(extra.Blocks) > 0 {
			if user {
				o.userExtra = extra.Clone()
			} else {
				o.projExtra = extra.Clone()
			}
		}
	}
	return vals, unknown
}

func copyBlocks(in []*aetext.Node) []*aetext.Node {
	out := make([]*aetext.Node, len(in))
	for i, n := range in {
		out[i] = n.Clone()
	}
	return out
}

func (s *Store) migrateOwner(b *aetext.Node, o *owner, name string) *aetext.Node {
	version := int64(1)
	if a, ok := b.Attr(versionAttr); ok {
		if a.Kind != aetext.VInt || a.Int < 1 {
			s.report("CFG007", problems.Warning, name+": "+b.Head+" has an invalid settings version", "")
			return nil
		}
		version = a.Int
	}
	switch {
	case version > int64(o.version):
		s.report("CFG006", problems.Warning, name+": "+b.Head+" settings come from a newer version and are kept as they are", "")
		return nil
	case version == int64(o.version):
		return b
	case o.migrate == nil:
		s.report("CFG007", problems.Warning, name+": "+b.Head+" settings of version "+strconv.FormatInt(version, 10)+" have no migration, defaults are used", "")
		return nil
	}
	n := b.Clone()
	if err := o.migrate(n, int(version), o.version); err != nil {
		s.report("CFG007", problems.Warning, name+": "+b.Head+": "+err.Error(), "")
		return nil
	}
	return n
}

func (s *Store) LoadProject(n *aetext.Node, name string) {
	for _, o := range s.owners {
		o.lockedProject = nil
		o.projExtra = nil
	}
	s.unknownProject = nil
	for i := range s.list {
		e := &s.list[i]
		if e.hasProject {
			e.project = schema.Value{}
			e.hasProject = false
			e.recompute(s.started)
		}
	}
	if n == nil {
		return
	}
	vals, unknown := s.read(n, false, name)
	s.unknownProject = unknown
	for k, v := range vals {
		e := s.at(k)
		e.project, e.hasProject = v, true
		e.recompute(s.started)
	}
}

func (s *Store) LoadProfile(data []byte, name string) error {
	if len(data) == 0 {
		return nil
	}
	doc, err := aetext.Parse(data, name)
	if err == nil && doc.Head != ProfileHead {
		err = bad(name, "is not a settings profile")
	}
	if err != nil {
		s.report("CFG001", problems.Warning, name+": the settings profile is damaged, defaults are used", "")
		return err
	}
	if a, ok := doc.Attr(versionAttr); ok && int(a.AsInt()) > ProfileVersion {
		s.readOnly = true
		s.report("CFG006", problems.Warning, name+": the profile comes from a newer version, it is read-only", "")
		return nil
	}
	vals, unknown := s.read(doc, true, name)
	s.unknownUser = unknown
	for k, v := range vals {
		e := s.at(k)
		e.user, e.hasUser = v, true
		e.recompute(s.started)
	}
	return nil
}

func (s *Store) EditText(k Key, v schema.Value) string {
	e := s.at(k)
	if e == nil {
		return ""
	}
	if e.d.Kind == schema.KindString {
		return v.S
	}
	return aetext.FormatValue(s.encode(e, v))
}

func (s *Store) ParseEntry(k Key, text string) (schema.Value, error) {
	e := s.at(k)
	if e == nil || len(text) > 64<<10 {
		return schema.Value{}, bad("profile", "invalid input")
	}
	if e.d.Kind == schema.KindString {
		return s.Check(k, schema.String(text))
	}
	a, err := aetext.ParseValue([]byte(text), e.d.ID)
	if err != nil {
		return schema.Value{}, err
	}
	if e.d.Kind == schema.KindInt64 && a.Kind != aetext.VInt {
		return schema.Value{}, bad(e.d.ID, "expects an integer")
	}
	v, err := s.decode(e, a)
	if err != nil {
		return schema.Value{}, err
	}
	return s.Check(k, v)
}

// SwitchProfile stages migration and validation without mixing unknown sections or writing into the previous slot.
func (s *Store) SwitchProfile(data []byte, name string, persist func([]byte) error) error {
	if s.confirm != nil {
		return bad("profile", "is awaiting display confirmation")
	}
	if s.dirty {
		if err := s.Save(); err != nil {
			return err
		}
	}
	next := *s
	next.list = append([]entry(nil), s.list...)
	next.owners = make(map[string]*owner)
	for n, o := range s.owners {
		v := *o
		v.userExtra = nil
		v.newer = nil
		next.owners[n] = &v
	}
	next.diags = nil
	next.unknownUser = nil
	next.readOnly = false
	var keys []Key
	for i := range next.list {
		e := &next.list[i]
		if e.d.Flags.Has(User) {
			e.hasUser = false
			e.user = schema.Value{}
			e.recompute(s.started)
			keys = append(keys, Key(i+1))
		}
	}
	if err := next.LoadProfile(data, name); err != nil {
		return err
	}
	return s.publish(keys, func() {
		for _, k := range keys {
			e, n := s.at(k), next.at(k)
			e.user, e.hasUser = n.user, n.hasUser
		}
	}, func() error {
		s.owners, s.readOnly, s.unknownUser = next.owners, next.readOnly, next.unknownUser
		s.persist, s.dirty = persist, false
		s.diags = append(s.diags, next.diags...)
		s.rev = next.rev
		s.revision++
		return nil
	})
}
