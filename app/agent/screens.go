package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/gameui/authoring"
	"go.akarpov.ru/aego/scene/mutate"
)

func (s *Session) uiCreate(a Args) (*Output, error) {
	name := a.Str("template")
	if name == "" {
		name = "empty"
	}
	preset := slices.Index([]string{"start", "empty", "hud", "pause", "volume", "confirm", "profile", "controls"}, name)
	src, err := authoring.Preset(preset)
	if err != nil {
		return nil, err
	}
	return s.createMaterialSource(a, ".aeui", src)
}

type screenElement struct {
	ID, Name, Kind, Events string
	Fields                 map[string]string
	Children               []string
}

func (s *Session) uiGet(a Args) (*Output, error) {
	v, err := s.interfaceSource(a.Str("file"), ".aeui")
	if err != nil {
		return nil, err
	}
	d, err := uidoc.Parse(v.data, v.Path)
	if err != nil {
		return nil, err
	}
	items := make([]screenElement, len(d.Elements))
	for i, n := range d.Source().Blocks {
		e := d.Elements[i]
		k, _ := uidoc.Describe(e.Kind)
		item := screenElement{ID: e.ID.String(), Name: e.Name, Kind: e.Kind, Events: k.Events, Fields: values(n.Fields)}
		for _, child := range e.Children {
			item.Children = append(item.Children, child.String())
		}
		items[i] = item
	}
	return &Output{Value: struct {
		interfaceSource
		Root     string
		Elements []screenElement
		Palette  []uidoc.Kind
		Source   string
	}{v, d.Root.String(), items, uidoc.Palette(), string(v.data)}}, nil
}

type screenEdit struct {
	Op, ID, Parent, Name, Kind string
	Position                   int
	Fields                     map[string]string
}

func (op screenEdit) apply(d *uidoc.Document, id ids.NodeID) (*uidoc.Document, error) {
	var err error
	var parent ids.NodeID
	if op.Op == "insert" || op.Op == "move" {
		parent, err = ids.ParseNodeID(op.Parent)
		if err != nil {
			return nil, err
		}
	} else if op.Parent != "" || op.Position != 0 {
		return nil, fmt.Errorf("unexpected parent or position")
	}
	if op.Op != "insert" && op.Kind != "" {
		return nil, fmt.Errorf("kind is only valid on insert")
	}
	if op.Op != "insert" && op.Op != "set" && (op.Name != "" || len(op.Fields) > 0) {
		return nil, fmt.Errorf("unexpected element properties")
	}
	var fields []aetext.Field
	for _, name := range slices.Sorted(maps.Keys(op.Fields)) {
		if name == "children" || name == "id" || name == "version" || name == "" || strings.IndexFunc(name, func(r rune) bool {
			return (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_'
		}) >= 0 {
			return nil, fmt.Errorf("invalid property %q", name)
		}
		x, err := aetext.ParseValue([]byte(op.Fields[name]), name)
		if err != nil {
			return nil, err
		}
		fields = append(fields, aetext.Field{Name: name, Value: x})
	}
	init := func(n *aetext.Node) {
		if op.Name != "" {
			n.Label = op.Name
		}
		for _, f := range fields {
			n.SetField(f.Name, f.Value)
		}
	}
	switch op.Op {
	case "insert":
		next, _, err := d.InsertWithID(id, parent, op.Position, op.Kind, mathx.Rect{W: 160, H: 40}, init)
		return next, err
	case "move":
		return d.Move(id, parent, op.Position)
	case "delete":
		return d.Delete(id)
	case "set":
		return d.Change(id, init)
	}
	return nil, fmt.Errorf("unknown operation %q", op.Op)
}

type screenSources struct {
	session *Session
	root    ids.AssetID
	data    []byte
	err     error
}

func (r *screenSources) UIDocument(id ids.AssetID) ([]byte, bool) {
	if r.root == id {
		return r.data, true
	}
	if r.err != nil {
		return nil, false
	}
	v, err := r.session.interfaceSource(id.String(), ".aeui")
	if err != nil {
		r.err = err
		return nil, false
	}
	d, err := uidoc.Parse(v.data, v.Path)
	if err != nil {
		r.err = err
		return nil, false
	}
	return d.Binary(), true
}

func (s *Session) expanded(v interfaceSource, d *uidoc.Document) (*uidoc.Template, error) {
	src := screenSources{session: s, root: v.id, data: d.Binary()}
	t, err := uidoc.Expand(v.id, &src)
	if src.err != nil {
		return nil, src.err
	}
	return t, err
}

func (s *Session) uiPatch(a Args) (*Output, error) {
	v, err := s.editing(a, ".aeui")
	if err != nil {
		return nil, err
	}
	d, err := uidoc.Parse(v.data, v.Path)
	if err != nil {
		return nil, err
	}
	ops, err := parseChanges[screenEdit](a.Str("edits"))
	if err != nil {
		return nil, err
	}
	out := &Output{Value: v}
	for i, op := range ops {
		id, err := ids.ParseNodeID(op.ID)
		if err != nil {
			return nil, fmt.Errorf("%s edit %d (%s): %w", v.Path, i+1, op.ID, err)
		}
		before, _ := d.Lookup(id)
		next, err := op.apply(d, id)
		if err != nil {
			return nil, fmt.Errorf("%s edit %d (%s): %w", v.Path, i+1, op.ID, err)
		}
		d = next
		after, _ := json.Marshal(op)
		out.Changes = append(out.Changes, mutate.Change{Op: op.Op, Node: op.ID, Path: v.Path, Before: before.Name, After: string(after)})
	}
	if _, err = s.expanded(v, d); err != nil {
		return nil, err
	}
	return s.publishInterface(a, v, d.Text(), out)
}

type screenProfile struct {
	Width, Height, Density, TextScale float32
	X, Y                              float32
	Safe                              [4]float32
	Reveal, Catalog, Language         string
	RTL                               bool
	Expansion                         int
}

func (s *Session) uiLayout(a Args) (*Output, error) {
	v, err := s.interfaceSource(a.Str("file"), ".aeui")
	if err != nil {
		return nil, err
	}
	d, err := uidoc.Parse(v.data, v.Path)
	if err != nil {
		return nil, err
	}
	tpl, err := s.expanded(v, d)
	if err != nil {
		return nil, err
	}
	p := screenProfile{Width: 1280, Height: 720, Density: 1, TextScale: 1}
	if a.Has("profile") {
		if len(a.Str("profile")) > 4096 {
			return nil, fmt.Errorf("profile too large")
		}
		dec := json.NewDecoder(strings.NewReader(a.Str("profile")))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&p); err != nil {
			return nil, err
		}
		if dec.Decode(new(any)) != io.EOF {
			return nil, fmt.Errorf("expected one screen profile")
		}
	}
	if p.Width < 1 || p.Height < 1 || p.Width > 8192 || p.Height > 8192 || p.Density < 1 || p.Density > 4 || p.TextScale < .25 || p.TextScale > 4 || p.Expansion < 0 || p.Expansion > 100 {
		return nil, fmt.Errorf("invalid viewport or scale")
	}
	for _, edge := range p.Safe {
		if edge < 0 || edge > 8192 {
			return nil, fmt.Errorf("invalid safe insets")
		}
	}
	if p.Safe[0]+p.Safe[2] >= p.Width || p.Safe[1]+p.Safe[3] >= p.Height {
		return nil, fmt.Errorf("insets leave no usable viewport")
	}
	o := gameui.PreviewOptions{Language: p.Language, Size: mathx.Vec2{X: p.Width, Y: p.Height}, Density: p.Density, Safe: p.Safe, TextScale: p.TextScale, Pseudo: locales.Pseudo{Expansion: p.Expansion, RTL: p.RTL}}
	if p.Reveal != "" {
		o.Reveal, err = ids.ParseNodeID(p.Reveal)
		if err != nil {
			return nil, err
		}
	}
	if p.Catalog != "" {
		table, err := s.interfaceSource(p.Catalog, ".aeloc")
		if err != nil {
			return nil, err
		}
		c, err := locales.Parse(table.data)
		if err != nil {
			return nil, err
		}
		o.Catalog = i18n.NewGameCatalog(c)
	}
	var preview gameui.Preview
	defer preview.Close()
	preview.Configure(o)
	boxes, err := preview.Draw(nil, mathx.Rect{W: p.Width, H: p.Height}, 1, nil, tpl, nil, nil, screenAssets{sources{s.Pipeline}})
	if err != nil {
		return nil, err
	}
	type computed struct {
		ID, Placement, Document, Name, Role, Issue string
		Bounds, Clip                               mathx.Rect
		Visible, Enabled, Fallback                 bool
		Next, Previous, Left, Right, Up, Down      string
	}
	rows := make([]computed, len(boxes))
	for i, info := range preview.Elements() {
		if i >= len(boxes) {
			return nil, fmt.Errorf("screen has no drawable area")
		}
		b := boxes[i]
		f := preview.Neighbors(i)
		rows[i] = computed{info.Element.String(), info.Placement.String(), info.Document.String(), info.Name, info.Role, info.Issue, b.Bounds, b.Clip, b.Visible, b.Enabled, b.PercentFallback, f.Next.String(), f.Previous.String(), f.Left.String(), f.Right.String(), f.Up.String(), f.Down.String()}
	}
	return &Output{Value: struct {
		interfaceSource
		Scale    float32
		Elements []computed
		Hits     []gameui.Hit
		Issues   []gameui.TextIssue
	}{v, preview.Scale(), rows, preview.HitStack(mathx.Vec2{X: p.X, Y: p.Y}), preview.AuditText()}}, nil
}
