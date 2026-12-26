// Package uidoc validates authored screen trees and their prepared representation.
package uidoc

import (
	"fmt"
	"math"
	"slices"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	Version      = 1
	MaxSource    = 2 << 20
	MaxArtifact  = 4 << 20
	MaxElements  = 4096
	MaxDepth     = 64
	MaxDocuments = 128
	MaxExpanded  = 16384
	MaxBytes     = 16 << 20
)

type ElementID = ids.NodeID

type Element struct {
	Bindings         []Binding
	ID               ElementID
	Name, Kind       string
	Children         []ElementID
	Bounds           mathx.Rect
	Layout           Layout
	Appearance       Appearance
	Control          Control
	Text, Action     string
	Visible, Enabled bool
	FocusNext        ElementID
	Include          ids.AssetID
}

type Document struct {
	Root         ElementID
	Size         mathx.Vec2
	Scaling      Scaling
	Styles       ThemeSheet
	Theme        ids.AssetID
	Domain       string
	Elements     []Element
	Dependencies []ids.AssetID
	index        map[ElementID]int
	source       *aetext.Node
}

// Source returns a copy for a single authoring transaction, including extension fields.
func (d *Document) Source() *aetext.Node { return d.source.Clone() }

func (d *Document) Text() []byte   { return aetext.Write(d.source) }
func (d *Document) Binary() []byte { return aetext.EncodeAESC(d.source) }

func (d *Document) Lookup(id ElementID) (Element, bool) {
	i, ok := d.index[id]
	if !ok {
		return Element{}, false
	}
	return d.Elements[i], true
}

func Parse(src []byte, name string) (*Document, error) {
	if len(src) > MaxSource || !utf8.Valid(src) {
		return nil, fmt.Errorf("%s: invalid UTF-8 or UI source exceeds %d bytes", name, MaxSource)
	}
	n, err := aetext.ParseLimited(src, name, aetext.Limits{MaxDepth: 24, MaxItems: 65536})
	if err != nil {
		return nil, err
	}
	return compile(n, name)
}

func Decode(data []byte, name string) (*Document, error) {
	if len(data) > MaxArtifact {
		return nil, fmt.Errorf("%s: UI artifact exceeds %d bytes", name, MaxArtifact)
	}
	n, err := aetext.DecodeAESC(data, name)
	if err != nil {
		return nil, err
	}
	return compile(n, name)
}

func compile(n *aetext.Node, name string) (*Document, error) {
	d, err := build(n)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return d, nil
}

func build(n *aetext.Node) (*Document, error) {
	v, _ := n.Attr("version")
	if n.Head != "ui" || v.Kind != aetext.VInt || v.Int != Version {
		return nil, fmt.Errorf("expected ui version=%d, incompatible document is read-only", Version)
	}
	if len(n.Blocks) == 0 || len(n.Blocks) > MaxElements {
		return nil, fmt.Errorf("expected 1..%d elements", MaxElements)
	}
	d := &Document{source: n, index: make(map[ElementID]int, len(n.Blocks))}
	assets := make(map[ids.AssetID]bool)
	if err := d.checkFields(n, assets); err != nil {
		return nil, err
	}
	root, _ := n.Field("root")
	var err error
	if d.Root, err = reference(root); err != nil {
		return nil, fmt.Errorf("root: %w", err)
	}
	size, _ := n.Field("size")
	var sz [2]float32
	if !numbers(size, sz[:]) || sz[0] < 1 || sz[1] < 1 {
		return nil, fmt.Errorf("size must contain two positive logical dimensions")
	}
	if err := d.Scaling.parse(n); err != nil {
		return nil, err
	}
	d.Size = mathx.Vec2{X: sz[0], Y: sz[1]}
	if t, ok := n.Field("theme"); ok {
		if t.Kind != aetext.VAsset {
			return nil, fmt.Errorf("theme requires an asset reference")
		}
		d.Theme, _ = ids.ParseAssetID(t.Str)
	}
	if styles, ok := n.Field("styles"); ok {
		if err := d.Styles.parse(styles); err != nil {
			return nil, err
		}
	}
	if dom, ok := n.Field("domain"); ok {
		if dom.Kind != aetext.VString {
			return nil, fmt.Errorf("domain requires a string")
		}
		d.Domain = dom.Str
	}
	for _, b := range n.Blocks {
		if err := d.checkFields(b, assets); err != nil {
			return nil, err
		}
		e, err := parseElement(b)
		if err != nil {
			return nil, fmt.Errorf("%s %q at line %d: %w", b.Head, b.Label, b.Pos.Line, err)
		}
		if _, dup := d.index[e.ID]; dup {
			return nil, fmt.Errorf("duplicate element %s", e.ID)
		}
		d.index[e.ID] = len(d.Elements)
		d.Elements = append(d.Elements, e)
	}
	if err := d.validateTree(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Document) checkFields(n *aetext.Node, assets map[ids.AssetID]bool) error {
	var visit func(aetext.Value) error
	visit = func(v aetext.Value) error {
		switch v.Kind {
		case aetext.VAsset:
			id, err := ids.ParseAssetID(v.Str)
			if err != nil || id.IsZero() {
				return fmt.Errorf("invalid asset reference %q", v.Str)
			}
			if !assets[id] {
				d.Dependencies = append(d.Dependencies, id)
				assets[id] = true
			}
		case aetext.VFloat:
			if math.IsNaN(v.Float) || math.IsInf(v.Float, 0) {
				return fmt.Errorf("non-finite value")
			}
		case aetext.VList:
			for _, item := range v.List {
				if err := visit(item); err != nil {
					return err
				}
			}
		case aetext.VStruct:
			for _, field := range v.Obj {
				if err := visit(field.Value); err != nil {
					return err
				}
			}
		}
		return nil
	}
	seen := map[string]bool{}
	for _, fields := range [][]aetext.Field{n.Attrs, n.Fields} {
		for _, f := range fields {
			if seen[f.Name] {
				return fmt.Errorf("%s: duplicate field %q", n.Label, f.Name)
			}
			seen[f.Name] = true
			if err := visit(f.Value); err != nil {
				return fmt.Errorf("%s.%s: %w", n.Label, f.Name, err)
			}
		}
	}
	return nil
}

func reference(v aetext.Value) (ElementID, error) {
	id, err := ids.ParseNodeID(v.Str)
	if v.Kind != aetext.VNode || err != nil || id.IsZero() {
		return ElementID{}, fmt.Errorf("invalid element reference %q", v.Str)
	}
	return id, nil
}

func numbers(v aetext.Value, out []float32) bool {
	if v.Kind != aetext.VList || len(v.List) != len(out) {
		return false
	}
	for i, x := range v.List {
		if (x.Kind != aetext.VFloat && x.Kind != aetext.VInt) || !(math.Abs(x.AsFloat()) <= 1<<20) {
			return false
		}
		out[i] = float32(x.AsFloat())
	}
	return true
}

func parseElement(n *aetext.Node) (Element, error) {
	e := Element{Kind: n.Head, Name: n.Label, Visible: true, Enabled: true}
	if len(n.Blocks) != 0 {
		return e, fmt.Errorf("use children to reference elements")
	}
	v, _ := n.Attr("version")
	if v.Kind != aetext.VInt || v.Int != 1 {
		return e, fmt.Errorf("unsupported element version")
	}
	id, _ := n.Attr("id")
	var err error
	if e.ID, err = reference(id); err != nil {
		return e, err
	}
	kind, ok := Describe(e.Kind)
	if !ok {
		return e, fmt.Errorf("unknown required element type %q", n.Head)
	}
	if e.Kind == "include" {
		ref, _ := n.Field("document")
		if ref.Kind != aetext.VAsset {
			return e, fmt.Errorf("include needs a document")
		}
		e.Include, _ = ids.ParseAssetID(ref.Str)
	}
	for _, f := range n.Fields {
		v := f.Value
		switch f.Name {
		case "children":
			if v.Kind != aetext.VList || !kind.Container || len(v.List) > MaxElements {
				return e, fmt.Errorf("invalid children")
			}
			for _, r := range v.List {
				child, err := reference(r)
				if err != nil {
					return e, err
				}
				e.Children = append(e.Children, child)
			}
		case "rect":
			var r [4]float32
			if !numbers(v, r[:]) || r[2] < 0 || r[3] < 0 {
				return e, fmt.Errorf("invalid rect")
			}
			e.Bounds = mathx.Rect{X: r[0], Y: r[1], W: r[2], H: r[3]}
		case "text", "action":
			if v.Kind != aetext.VString {
				return e, fmt.Errorf("%s requires a string", f.Name)
			}
			if f.Name == "text" {
				e.Text = v.Str
			} else {
				e.Action = v.Str
			}
		case "visible", "enabled":
			if v.Kind != aetext.VBool {
				return e, fmt.Errorf("%s requires a boolean", f.Name)
			}
			if f.Name == "visible" {
				e.Visible = v.Bool
			} else {
				e.Enabled = v.Bool
			}
		case "focusNext":
			if e.FocusNext, err = reference(v); err != nil {
				return e, err
			}
		}
	}
	if err := e.Appearance.parse(n); err != nil {
		return e, err
	}
	if err := e.Layout.parse(n); err != nil {
		return e, err
	}
	if err := e.parseControl(n, kind); err != nil {
		return e, err
	}
	if e.Appearance.CaptionRegion != "" {
		if e.Control.Focusable || e.Control.Hit == "block" || len(e.Bindings) > 0 {
			return e, fmt.Errorf("captionRegion needs a passive label without bindings")
		}
		e.Control.Hit = "pass"
	}
	if e.Appearance.WorldAnchor {
		if e.Control.Focusable || e.Control.Hit == "block" || len(e.Children) != 0 {
			return e, fmt.Errorf("worldAnchor requires a passive notice without children")
		}
		e.Control.Hit = "pass"
	}
	return e, nil
}

func (d *Document) validateTree() error {
	root, ok := d.index[d.Root]
	if !ok {
		return fmt.Errorf("missing root %s", d.Root)
	}
	seen := make([]bool, len(d.Elements))
	panels := map[ElementID]bool{}
	radios := map[[2]string]bool{}
	active := map[string]bool{}
	items := map[string]bool{}
	var walk func(int, int) error
	walk = func(i, depth int) error {
		e := d.Elements[i]
		if depth > MaxDepth {
			return fmt.Errorf("element %s exceeds depth %d", e.ID, MaxDepth)
		}
		if seen[i] {
			return fmt.Errorf("element %s has a cycle or multiple parents", e.ID)
		}
		seen[i] = true
		c := &e.Control
		for _, id := range [...]ElementID{e.FocusNext, c.Left, c.Right, c.Up, c.Down, c.Previous} {
			if _, ok := d.index[id]; !ok && !id.IsZero() {
				return fmt.Errorf("element %s has missing focus target %s", e.ID, id)
			}
		}
		if !c.Target.IsZero() {
			t, ok := d.index[c.Target]
			if !ok || !slices.Contains([]string{"popup", "dialog", "notice"}, d.Elements[t].Kind) {
				return fmt.Errorf("element %s has invalid popup target %s", e.ID, c.Target)
			}
		}
		if e.Kind == "radio" {
			key := [2]string{c.Group, c.Key}
			if radios[key] || c.Checked && active[c.Group] {
				return fmt.Errorf("ambiguous radio %q in group %q", c.Key, c.Group)
			}
			radios[key] = true
			active[c.Group] = active[c.Group] || c.Checked
		}
		if e.Kind == "slot" && c.Item != "" {
			if items[c.Item] {
				return fmt.Errorf("duplicate item %q", c.Item)
			}
			items[c.Item] = true
		}
		for _, choice := range c.Options {
			if choice.Panel.IsZero() {
				continue
			}
			t, ok := d.index[choice.Panel]
			if e.Kind != "tabs" || !ok || d.Elements[t].Kind != "panel" || panels[choice.Panel] || choice.Panel == d.Root {
				return fmt.Errorf("element %s has invalid or shared tab panel %s", e.ID, choice.Panel)
			}
			panels[choice.Panel] = true
		}
		for _, child := range e.Children {
			j, ok := d.index[child]
			if !ok {
				return fmt.Errorf("element %s has missing child %s", e.ID, child)
			}
			if err := walk(j, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, 1); err != nil {
		return err
	}
	for i, ok := range seen {
		if !ok {
			return fmt.Errorf("element %s is unreachable from root", d.Elements[i].ID)
		}
	}
	return nil
}
