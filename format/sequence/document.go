package sequence

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/curve"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
)

// MarkerGroup returns the markers whose timing must be edited together on a working copy.
func MarkerGroup(root, marker *aetext.Node) []*aetext.Node {
	group, _ := marker.Field("group")
	if group.Str == "" {
		return []*aetext.Node{marker}
	}
	var members []*aetext.Node
	for _, b := range root.Blocks {
		if b.Head != "marker" {
			continue
		}
		if g, _ := b.Field("group"); g.Str == group.Str {
			members = append(members, b)
		}
	}
	return members
}

func WriteWindow(n *aetext.Node, w Window) {
	set := func(name string, value, def int64) {
		if value != def {
			n.SetField(name, aetext.Int(value))
		} else {
			n.RemoveField(name)
		}
	}
	set("start", int64(w.Start), -1)
	set("end", int64(w.End), -1)
	set("in", int64(w.In), 0)
	set("speed", int64(w.Speed.Num), 1)
	set("den", int64(w.Speed.Den), 1)
	set("phase", int64(w.Phase), 0)
	set("loop", int64(w.Loop), 0)
}

var ErrFadeCut = errors.New("sequence: cut lies inside a fade")

// SplitClip edits the left clip and returns its right half after validating both windows.
func SplitClip(b *aetext.Node, at media.Tick, id string) (*aetext.Node, error) {
	c, err := ReadClip(b)
	if err != nil {
		return nil, err
	}
	left, right, err := c.Window.Split(at)
	if err != nil {
		return nil, err
	}
	if left.End-left.Start < c.FadeIn || right.End-right.Start < c.FadeOut {
		return nil, ErrFadeCut
	}
	other := b.Clone()
	other.Attrs = []aetext.Field{{Name: "id", Value: aetext.String(id)}}
	WriteWindow(b, left)
	WriteWindow(other, right)
	b.RemoveField("fadeOut")
	other.RemoveField("fadeIn")
	return other, nil
}

type Source interface {
	Sequence(ids.AssetID) ([]byte, bool)
}

type Document struct {
	source  *aetext.Node
	program *Program
}

func (d *Document) Source() *aetext.Node { return d.source.Clone() }
func (d *Document) Text() []byte         { return aetext.Write(d.source) }
func (d *Document) Program() *Program    { return d.program }
func (d *Document) Binary() []byte       { return d.program.Binary() }

func Parse(data []byte, name string) (*Document, error) {
	if len(data) > MaxSource || !utf8.Valid(data) {
		return nil, fmt.Errorf("%s: invalid or oversized sequence", name)
	}
	root, err := aetext.ParseLimited(data, name, aetext.Limits{MaxItems: 1 << 20, MaxDepth: 10})
	if err != nil {
		return nil, err
	}
	p, err := compileDocument(root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &Document{root, p}, nil
}

func Decode(data []byte, name string) (*Program, error) {
	if len(data) > MaxSource {
		return nil, fmt.Errorf("%s: oversized sequence", name)
	}
	root, err := aetext.DecodeAESC(data, name)
	if err != nil {
		return nil, err
	}
	return compileDocument(root)
}

func newBlock(parent *aetext.Node, head, id string) *aetext.Node {
	n := &aetext.Node{Head: head, Attrs: []aetext.Field{{Name: "id", Value: aetext.String(id)}}}
	parent.Blocks = append(parent.Blocks, n)
	return n
}

func put(n *aetext.Node, key, val string) {
	if val != "" {
		n.SetField(key, aetext.String(val))
	}
}

func (p *Program) Binary() []byte { return aetext.EncodeAESC(p.document()) }

func (p *Program) document() *aetext.Node {
	s := &p.score
	root := &aetext.Node{Head: "sequence", Attrs: []aetext.Field{{Name: "version", Value: aetext.Int(Version)}}}
	root.SetField("duration", aetext.Int(int64(s.Duration)))
	root.SetField("fps", aetext.Int(int64(s.Rate.Num)))
	root.SetField("den", aetext.Int(int64(s.Rate.Den)))
	root.SetField("iterations", aetext.Int(int64(s.Iterations)))
	if s.Unscaled {
		put(root, "clock", "unscaled")
	}
	for _, r := range s.Roles {
		n := newBlock(root, "role", r.ID)
		put(n, "kind", r.Kind)
		if r.Optional {
			n.SetField("optional", aetext.Bool(true))
		}
	}
	for _, t := range s.Tracks {
		n := newBlock(root, "track", t.ID)
		put(n, "kind", t.Kind)
		put(n, "role", t.Role)
		put(n, "property", t.Property)
		n.SetField("priority", aetext.Int(int64(t.Priority)))
		if t.Muted {
			n.SetField("muted", aetext.Bool(true))
		}
		for _, c := range t.Clips {
			b := newBlock(n, "clip", c.ID)
			w := c.Window
			b.SetField("start", aetext.Int(int64(w.Start)))
			b.SetField("end", aetext.Int(int64(w.End)))
			if w.In > 0 {
				b.SetField("in", aetext.Int(int64(w.In)))
			}
			if w.Loop > 0 {
				b.SetField("loop", aetext.Int(int64(w.Loop)))
			}
			if w.Speed.Num != 1 {
				b.SetField("speed", aetext.Int(int64(w.Speed.Num)))
			}
			if w.Speed.Den != 1 {
				b.SetField("den", aetext.Int(int64(w.Speed.Den)))
			}
			if w.Phase != 0 {
				b.SetField("phase", aetext.Int(int64(w.Phase)))
			}
			if !c.Asset.IsZero() {
				b.SetField("asset", aetext.AssetRef(c.Asset.String()))
			}
			put(b, "text", c.Key)
			put(b, "events", c.Events)
			put(b, "bus", c.Mix.Bus)
			if c.MuteVideo {
				b.SetField("muteVideo", aetext.Bool(true))
			}
			if c.Mix.Spatial {
				b.SetField("spatial", aetext.Bool(true))
			}
			if c.Mix.Pan != 0 {
				b.SetField("pan", aetext.Float32(c.Mix.Pan))
			}
			if len(c.Bindings) > 0 {
				fields := make([]aetext.Value, len(c.Bindings))
				for j, m := range c.Bindings {
					fields[j] = aetext.Struct(aetext.Field{Name: "child", Value: aetext.String(m.Child)}, aetext.Field{Name: "parent", Value: aetext.String(m.Parent)})
				}
				b.SetField("roles", aetext.List(fields...))
			}
			if c.FadeIn != 0 {
				b.SetField("fadeIn", aetext.Int(int64(c.FadeIn)))
			}
			if c.FadeOut != 0 {
				b.SetField("fadeOut", aetext.Int(int64(c.FadeOut)))
			}
			for _, k := range c.Keys {
				b.Blocks = append(b.Blocks, KeyNode(k))
			}
		}
	}
	for _, m := range s.Markers {
		b := newBlock(root, "marker", m.ID)
		put(b, "kind", m.Kind)
		put(b, "target", m.Target)
		if !m.Dialogue.IsZero() {
			b.SetField("dialogue", aetext.AssetRef(m.Dialogue.String()))
		}
		put(b, "group", m.Group)
		put(b, "scope", m.Scope)
		put(b, "branch", m.Branch)
		put(b, "when", m.When)
		if m.When != "" {
			b.SetField("equals", m.Equals)
		}
		b.SetField("at", aetext.Int(int64(m.At)))
		b.SetField("order", aetext.Int(int64(m.Order)))
		if m.Value.Kind != aetext.VInvalid {
			b.SetField("value", m.Value)
		}
		if len(m.Choices) > 0 {
			choices := make([]aetext.Value, len(m.Choices))
			for i, v := range m.Choices {
				choices[i] = aetext.String(v)
			}
			b.SetField("choices", aetext.List(choices...))
		}
	}
	return root
}

type reader struct {
	n   *aetext.Node
	err error
}

func check(n *aetext.Node, fields ...string) *reader {
	r := &reader{n: n}
	if len(n.Fields) > len(fields) {
		r.err = fmt.Errorf("%s: unexpected fields", n.Head)
		return r
	}
	for i, f := range n.Fields {
		if !slices.Contains(fields, f.Name) {
			r.err = fmt.Errorf("unknown %s field %q", n.Head, f.Name)
			break
		}
		for _, p := range n.Fields[:i] {
			if f.Name == p.Name {
				r.err = fmt.Errorf("duplicate field %q", f.Name)
			}
		}
	}
	return r
}
func (r *reader) id() string {
	v, ok := r.n.Attr("id")
	if len(r.n.Attrs) != 1 || !ok || v.Kind != aetext.VString {
		r.bad("id")
	}
	return v.Str
}
func (r *reader) bad(key string) {
	if r.err == nil {
		r.err = fmt.Errorf("invalid %s.%s at line %d", r.n.Head, key, r.n.Pos.Line)
	}
}
func (r *reader) str(key string) string {
	v, ok := r.n.Field(key)
	if ok && (v.Kind != aetext.VString || v.Str == "") {
		r.bad(key)
	}
	return v.Str
}
func (r *reader) flag(key string) bool {
	v, ok := r.n.Field(key)
	if ok && v.Kind != aetext.VBool {
		r.bad(key)
	}
	return v.Bool
}
func (r *reader) number(key string, def int64) int64 {
	v, ok := r.n.Field(key)
	if !ok {
		return def
	}
	if v.Kind != aetext.VInt {
		r.bad(key)
	}
	return v.Int
}
func (r *reader) u32(key string, def int64) uint32 {
	v := r.number(key, def)
	if v < 0 || v > math.MaxUint32 {
		r.bad(key)
	}
	return uint32(v)
}
func (r *reader) tick(key string) media.Tick { return media.Tick(r.number(key, 0)) }
func (r *reader) requiredTick(key string) media.Tick {
	v := r.number(key, -1)
	if v < 0 {
		r.bad(key)
	}
	return media.Tick(v)
}

func compileDocument(root *aetext.Node) (*Program, error) {
	v, _ := root.Attr("version")
	if root.Head != "sequence" || len(root.Attrs) != 1 || v.Kind != aetext.VInt || v.Int != Version {
		return nil, fmt.Errorf("expected sequence version=%d", Version)
	}
	r := check(root, "duration", "fps", "den", "iterations", "clock")
	s := Score{Duration: r.requiredTick("duration"), Rate: media.Rate{Num: r.u32("fps", 0), Den: r.u32("den", 1)}, Iterations: int(r.u32("iterations", 1))}
	switch r.str("clock") {
	case "", "game":
	case "unscaled":
		s.Unscaled = true
	default:
		r.bad("clock")
	}
	if r.err != nil {
		return nil, r.err
	}
	clips, keys := 0, 0
	for _, n := range root.Blocks {
		if n.Head != "track" && len(n.Blocks) > 0 {
			return nil, fmt.Errorf("unexpected child of %s", n.Head)
		}
		switch n.Head {
		case "role":
			if len(s.Roles) >= MaxRoles {
				return nil, fmt.Errorf("role limit exceeded")
			}
			r := check(n, "kind", "optional")
			role := Role{ID: r.id(), Kind: r.str("kind"), Optional: r.flag("optional")}
			if r.err != nil {
				return nil, r.err
			}
			s.Roles = append(s.Roles, role)
		case "track":
			if len(s.Tracks) >= MaxTracks || len(n.Blocks) > MaxClips-clips {
				return nil, fmt.Errorf("track or clip limit exceeded")
			}
			clips += len(n.Blocks)
			r := check(n, "kind", "role", "property", "priority", "muted", "locked", "group")
			r.flag("locked")
			if len(r.str("group")) > 128 {
				r.bad("group")
			}
			priority := r.number("priority", 0)
			if priority < math.MinInt16 || priority > math.MaxInt16 {
				r.bad("priority")
			}
			t := Track{ID: r.id(), Kind: r.str("kind"), Role: r.str("role"), Property: r.str("property"), Priority: int(priority), Muted: r.flag("muted")}
			if r.err != nil {
				return nil, r.err
			}
			for _, b := range n.Blocks {
				if b.Head != "clip" || len(b.Blocks) > MaxKeys-keys {
					return nil, fmt.Errorf("track %q: expected clips with bounded keys", t.ID)
				}
				keys += len(b.Blocks)
				clip, err := ReadClip(b)
				if err != nil {
					return nil, err
				}
				t.Clips = append(t.Clips, clip)
			}
			s.Tracks = append(s.Tracks, t)
		case "marker":
			if len(s.Markers) >= MaxEvents {
				return nil, fmt.Errorf("marker limit exceeded")
			}
			r := check(n, "kind", "target", "group", "scope", "branch", "when", "equals", "at", "order", "value", "choices", "dialogue")
			m := Marker{ID: r.id(), Kind: r.str("kind"), Target: r.str("target"), Group: r.str("group"), Scope: r.str("scope"), Branch: r.str("branch"), When: r.str("when"), At: r.requiredTick("at"), Order: int(r.u32("order", 0))}
			if v, ok := n.Field("dialogue"); ok {
				id, err := ids.ParseAssetID(v.Str)
				if err != nil || v.Kind != aetext.VAsset || id.IsZero() {
					r.bad("dialogue")
				}
				m.Dialogue = id
			}
			m.Value, _ = n.Field("value")
			m.Equals, _ = n.Field("equals")
			if v, ok := n.Field("choices"); ok {
				if v.Kind != aetext.VList || len(v.List) == 0 || len(v.List) > 64 {
					r.bad("choices")
				} else {
					for _, answer := range v.List {
						if answer.Kind != aetext.VString {
							r.bad("choices")
							break
						}
						m.Choices = append(m.Choices, answer.Str)
					}
				}
			}
			if r.err != nil {
				return nil, r.err
			}
			s.Markers = append(s.Markers, m)
		default:
			return nil, fmt.Errorf("unknown sequence block %q", n.Head)
		}
	}
	return Compile(s)
}

// ReadClip decodes a single source clip for non-destructive timeline editing.
func ReadClip(b *aetext.Node) (Clip, error) {
	if b == nil || b.Head != "clip" || len(b.Blocks) > MaxKeys {
		return Clip{}, fmt.Errorf("expected a clip with bounded keys")
	}
	r := check(b, "start", "end", "in", "loop", "speed", "den", "phase", "text", "asset", "fadeIn", "fadeOut", "roles", "events", "pan", "bus", "spatial", "muteVideo")
	w := Window{Start: r.requiredTick("start"), End: r.requiredTick("end"), In: r.tick("in"), Loop: r.tick("loop"), Speed: media.Rate{Num: r.u32("speed", 1), Den: r.u32("den", 1)}, Phase: r.u32("phase", 0)}
	c := Clip{MuteVideo: r.flag("muteVideo"), Mix: AudioMix{Bus: r.str("bus"), Pan: r.decimal("pan"), Spatial: r.flag("spatial")}, ID: r.id(), Window: w, Key: r.str("text"), Events: r.str("events"), FadeIn: r.tick("fadeIn"), FadeOut: r.tick("fadeOut")}
	if v, ok := b.Field("roles"); ok {
		if v.Kind != aetext.VList || len(v.List) > MaxRoles {
			return c, fmt.Errorf("clip %q: expected a role map list", c.ID)
		}
		for _, item := range v.List {
			if item.Kind != aetext.VStruct || len(item.Obj) != 2 {
				return c, fmt.Errorf("clip %q: expected child and parent roles", c.ID)
			}
			b := check(&aetext.Node{Head: "roles", Fields: item.Obj}, "child", "parent")
			m := RoleMap{Child: b.str("child"), Parent: b.str("parent")}
			if b.err != nil || m.Child == "" || m.Parent == "" {
				return c, fmt.Errorf("clip %q: invalid role entry", c.ID)
			}
			c.Bindings = append(c.Bindings, m)
		}
	}
	if v, ok := b.Field("asset"); ok {
		id, err := ids.ParseAssetID(v.Str)
		if err != nil || v.Kind != aetext.VAsset || id.IsZero() {
			r.bad("asset")
		}
		c.Asset = id
	}
	if r.err != nil {
		return c, r.err
	}
	for _, k := range b.Blocks {
		if k.Head != "key" || len(k.Blocks) != 0 || len(k.Attrs) != 0 {
			return c, fmt.Errorf("clip %q: expected key", c.ID)
		}
		r := check(k, "at", "value", "ease", "inSlope", "outSlope", "tangent")
		v, _ := k.Field("value")
		if v.Kind != aetext.VInt && v.Kind != aetext.VFloat {
			r.bad("value")
		}
		key := Key{At: r.requiredTick("at"), Value: float32(v.AsFloat()), Ease: curve.Linear}
		if name := r.str("ease"); name == "bezier" {
			key.Bezier = true
		} else if name != "" {
			var ok bool
			key.Ease, ok = curve.ParseEasing(name)
			if !ok {
				r.bad("ease")
			}
		}
		if name := r.str("tangent"); name != "" {
			var ok bool
			key.Tangent, ok = curve.ParseTangent(name)
			if !ok {
				r.bad("tangent")
			}
		}
		key.In = r.decimal("inSlope")
		key.Out = r.decimal("outSlope")
		c.Keys = append(c.Keys, key)
		if r.err != nil {
			return c, r.err
		}
	}
	return c, nil
}

func (r *reader) decimal(field string) float32 {
	v, ok := r.n.Field(field)
	if !ok {
		return 0
	}
	if v.Kind != aetext.VInt && v.Kind != aetext.VFloat {
		r.bad(field)
	}
	return float32(v.AsFloat())
}

func writeInterpolation(b *aetext.Node, k Key) {
	if k.Bezier {
		put(b, "ease", "bezier")
	} else {
		put(b, "ease", k.Ease.String())
	}
	if k.In != 0 {
		b.SetField("inSlope", aetext.Float32(k.In))
	}
	if k.Out != 0 {
		b.SetField("outSlope", aetext.Float32(k.Out))
	}
	if k.Tangent != curve.TangentAuto {
		put(b, "tangent", k.Tangent.String())
	}
}

// KeyNode is the editable representation of one source-time key.
func KeyNode(k Key) *aetext.Node {
	n := &aetext.Node{Head: "key"}
	n.SetField("at", aetext.Int(int64(k.At)))
	n.SetField("value", aetext.Float32(k.Value))
	writeInterpolation(n, k)
	return n
}

func (p *Program) Dependencies() []ids.AssetID {
	var deps []ids.AssetID
	seen := map[ids.AssetID]bool{}
	for i := range p.score.Tracks {
		for _, c := range p.score.Tracks[i].Clips {
			if !c.Asset.IsZero() && !seen[c.Asset] {
				deps = append(deps, c.Asset)
				seen[c.Asset] = true
			}
		}
	}
	for i := range p.score.Markers {
		if id := p.score.Markers[i].Dialogue; !id.IsZero() && !seen[id] {
			deps = append(deps, id)
			seen[id] = true
		}
	}
	return deps
}
