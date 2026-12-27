package uidoc

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
)

type State uint8

const (
	Hover State = 1 << iota
	Pressed
	Selected
	Focus
	Disabled
	Contrast
)

var stateOrder = [...]struct {
	flag State
	name string
}{
	{Selected, "selected"}, {Hover, "hover"}, {Pressed, "pressed"}, {Disabled, "disabled"}, {Focus, "focus"},
}

type Style struct {
	Fill, Ink, Border, Focus, Tint, Indicator mathx.Color
	BorderWidth, FontSize, Leading, Duration  float32
	Inset                                     Insets
	Font, Sprite                              ids.AssetID
	Cursor                                    string
}

type Property uint16

const (
	Fill Property = 1 << iota
	Ink
	Border
	BorderWidth
	FocusColor
	Tint
	Font
	FontSize
	Leading
	Duration
	Cursor
	Inset
	Sprite
)

var Properties = map[string]Property{
	"fill": Fill, "ink": Ink, "border": Border, "borderWidth": BorderWidth, "focusColor": FocusColor,
	"tint": Tint, "font": Font, "fontSize": FontSize, "leading": Leading, "duration": Duration, "cursor": Cursor, "inset": Inset, "sprite": Sprite,
}

type styleRule struct {
	properties Property
	values     Style
}
type selector struct{ kind, variant, state string }
type ThemeSheet struct {
	rules map[selector]styleRule
	base  *ThemeSheet
}
type Appearance struct {
	CaptionRegion          string
	WorldAnchor            bool
	Portrait               string
	Variant                string
	Language               string
	RTL                    bool
	Directional            bool
	Wrap                   bool
	ScaleMode              string
	Slice                  [4]int
	FlipX, FlipY, PixelArt bool
	overrides              styleRule
}

func (s *styleRule) parse(k string, v aetext.Value) error {
	bit := Properties[k]
	if bit == 0 || s.properties&bit != 0 {
		return fmt.Errorf("unknown or repeated style property %s", k)
	}
	s.properties |= bit
	a := &s.values
	bad := func() error { return fmt.Errorf("invalid style property %s", k) }
	switch bit {
	case Fill, Ink, Border, FocusColor, Tint:
		if v.Kind != aetext.VColor {
			return bad()
		}
		c := mathx.ColorRGBA8(byte(v.Color>>24), byte(v.Color>>16), byte(v.Color>>8), byte(v.Color))
		switch bit {
		case Fill:
			a.Fill = c
		case Ink:
			a.Ink = c
		case Border:
			a.Border = c
		case FocusColor:
			a.Focus = c
		case Tint:
			a.Tint = c
		}
	case BorderWidth:
		if !scalar(v, &a.BorderWidth, 0, 512) {
			return bad()
		}
	case FontSize:
		if !scalar(v, &a.FontSize, 1, 512) {
			return bad()
		}
	case Leading:
		if !scalar(v, &a.Leading, 0, 512) {
			return bad()
		}
	case Duration:
		if !scalar(v, &a.Duration, 0, 60) {
			return bad()
		}
	case Cursor:
		if v.Kind != aetext.VIdent || !slices.Contains([]string{"arrow", "hand", "text", "crosshair"}, v.Ident) {
			return bad()
		}
		a.Cursor = v.Ident
	case Inset:
		var x [4]float32
		if !numbers(v, x[:]) || min(x[0], x[1], x[2], x[3]) < 0 {
			return bad()
		}
		a.Inset = Insets{x[0], x[1], x[2], x[3]}
	case Sprite, Font:
		if v.Kind != aetext.VAsset {
			return bad()
		}
		id, err := ids.ParseAssetID(v.Str)
		if err != nil || id.IsZero() {
			return bad()
		}
		if bit == Font {
			a.Font = id
		} else {
			a.Sprite = id
		}
	}
	return nil
}

func (s *ThemeSheet) parse(entries aetext.Value) error {
	if entries.Kind != aetext.VList || len(entries.List) > 256 {
		return fmt.Errorf("expected up to 256 styles")
	}
	s.rules = make(map[selector]styleRule, len(entries.List))
	for i, entry := range entries.List {
		if entry.Kind != aetext.VStruct {
			return fmt.Errorf("expected style object at %d", i)
		}
		var k selector
		var rule styleRule
		for _, f := range entry.Obj {
			v := f.Value
			switch f.Name {
			case "kind":
				if v.Kind != aetext.VIdent || k.kind != "" {
					return fmt.Errorf("invalid style kind")
				}
				k.kind = v.Ident
			case "variant":
				if v.Kind != aetext.VString || v.Str == "" || k.variant != "" {
					return fmt.Errorf("invalid style variant")
				}
				k.variant = v.Str
			case "state":
				if v.Kind != aetext.VIdent || k.state != "" || !slices.ContainsFunc(stateOrder[:], func(it struct {
					flag State
					name string
				}) bool {
					return it.name == v.Ident
				}) {
					return fmt.Errorf("invalid style state")
				}
				k.state = v.Ident
			default:
				if err := rule.parse(f.Name, v); err != nil {
					return err
				}
			}
		}
		if _, ok := s.rules[k]; ok || k.kind == "" {
			return fmt.Errorf("duplicate or missing style selector at %d", i)
		}
		if k.state != "" && rule.properties&(Inset|Font|FontSize|Leading) != 0 {
			return fmt.Errorf("state %s cannot change geometry", k.state)
		}
		s.rules[k] = rule
	}
	return nil
}

func (a *Appearance) parse(n *aetext.Node) error {
	for _, f := range n.Fields {
		v := f.Value
		bad := func() error { return fmt.Errorf("invalid appearance property %s", f.Name) }
		switch f.Name {
		case "variant", "language":
			if v.Kind != aetext.VString || len(v.Str) > 128 {
				return bad()
			}
			if f.Name == "variant" {
				a.Variant = v.Str
			} else {
				a.Language = v.Str
			}
		case "rtl", "directional", "wrapText", "flipX", "flipY", "pixelArt":
			if v.Kind != aetext.VBool {
				return bad()
			}
			switch f.Name {
			case "rtl":
				a.RTL = v.Bool
			case "directional":
				a.Directional = v.Bool
			case "wrapText":
				a.Wrap = v.Bool
			case "flipX":
				a.FlipX = v.Bool
			case "flipY":
				a.FlipY = v.Bool
			case "pixelArt":
				a.PixelArt = v.Bool
			}
		case "captionRegion":
			if n.Head != "label" || v.Kind != aetext.VIdent || !slices.Contains([]string{"none", "top", "bottom"}, v.Ident) {
				return bad()
			}
			if v.Ident != "none" {
				a.CaptionRegion = v.Ident
			}
		case "worldAnchor":
			if n.Head != "notice" || v.Kind != aetext.VBool {
				return bad()
			}
			a.WorldAnchor = v.Bool
		case "portrait":
			if n.Head != "image" || v.Kind != aetext.VIdent || !slices.Contains([]string{"none", "left", "center", "right", "active"}, v.Ident) {
				return bad()
			}
			if v.Ident != "none" {
				a.Portrait = v.Ident
			}
		case "imageMode":
			if v.Kind != aetext.VIdent || !slices.Contains([]string{"native", "contain", "cover", "stretch", "nine"}, v.Ident) {
				return bad()
			}
			a.ScaleMode = v.Ident
		case "slice":
			if v.Kind != aetext.VList || len(v.List) != 4 {
				return bad()
			}
			for i, x := range v.List {
				if x.Kind != aetext.VInt || x.Int < 0 || x.Int > 65535 {
					return bad()
				}
				a.Slice[i] = int(x.Int)
			}
		default:
			if Properties[f.Name] != 0 {
				if err := a.overrides.parse(f.Name, v); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *styleRule) apply(a *Style) {
	b, m := &r.values, r.properties
	if m&Fill != 0 {
		a.Fill = b.Fill
	}
	if m&Ink != 0 {
		a.Ink = b.Ink
	}
	if m&Border != 0 {
		a.Border = b.Border
	}
	if m&FocusColor != 0 {
		a.Focus, a.Indicator = b.Focus, b.Focus
	}
	if m&Tint != 0 {
		a.Tint = b.Tint
	}
	if m&BorderWidth != 0 {
		a.BorderWidth = b.BorderWidth
	}
	if m&Font != 0 {
		a.Font = b.Font
	}
	if m&FontSize != 0 {
		a.FontSize = b.FontSize
	}
	if m&Leading != 0 {
		a.Leading = b.Leading
	}
	if m&Duration != 0 {
		a.Duration = b.Duration
	}
	if m&Cursor != 0 {
		a.Cursor = b.Cursor
	}
	if m&Inset != 0 {
		a.Inset = b.Inset
	}
	if m&Sprite != 0 {
		a.Sprite = b.Sprite
	}
}

var defaults = Style{Indicator: mathx.ColorRGB8(52, 201, 179), Ink: mathx.White, Tint: mathx.White, Focus: mathx.ColorRGB8(255, 199, 88), FontSize: 16, Cursor: "arrow"}
var buttonColors = [...]mathx.Color{mathx.ColorRGB8(35, 66, 99), mathx.ColorRGB8(25, 95, 120), mathx.ColorRGB8(17, 41, 65), mathx.ColorRGB8(69, 77, 86)}

type Trace func(layer string, fields Property)

func (p *Placement) Style(state State, trace Trace) Style {
	a := defaults
	if state&Disabled != 0 {
		state &^= Hover | Pressed | Focus
	}
	switch p.Element.Kind {
	case "separator":
		a.Fill = buttonColors[3]
	case "progress":
		a.Fill = a.Indicator
	case "dialog", "popup", "notice":
		a.Fill = buttonColors[2]
	}
	if p.Element.Control.Focusable || p.Element.Kind == "button" {
		a.Cursor = "hand"
		a.Fill = buttonColors[0]
		switch {
		case state&Disabled != 0:
			a.Fill = buttonColors[3]
			a.Cursor = "arrow"
		case state&Pressed != 0:
			a.Fill = buttonColors[2]
		case state&Hover != 0:
			a.Fill = buttonColors[1]
		}
	}
	if trace != nil {
		trace("base", ^Property(0))
	}
	apply := func(layer string, r styleRule) {
		if r.properties != 0 {
			r.apply(&a)
			if trace != nil {
				trace(layer, r.properties)
			}
		}
	}
	for i := -1; i < len(stateOrder); i++ {
		name := ""
		if i >= 0 {
			if state&stateOrder[i].flag == 0 {
				continue
			}
			name = stateOrder[i].name
		}
		for j := 0; j < 2; j++ {
			key := selector{kind: p.Element.Kind, state: name}
			layer := name
			if j == 0 {
				if name == "" {
					layer = "theme"
				}
			} else {
				key.variant = p.Element.Appearance.Variant
				if key.variant == "" {
					continue
				}
				if name == "" {
					layer = "variant"
				}
			}
			var chain [MaxDepth]*ThemeSheet
			n := 0
			for s := p.theme; s != nil && n < len(chain); s = s.base {
				if len(s.rules) > 0 {
					chain[n] = s
					n++
				}
			}
			for k := n - 1; k >= 0; k-- {
				apply(layer, chain[k].rules[key])
			}
		}
	}
	apply("local", p.Element.Appearance.overrides)
	if p.Element.Kind == "progress" {
		a.Indicator = a.Fill
	}
	if state&Contrast != 0 {
		a.Ink, a.Fill, a.Border, a.Focus = mathx.White, mathx.Gray(0), mathx.White, defaults.Focus
		if state&Disabled != 0 {
			a.Ink = mathx.Gray(.55)
		}
		if state&Pressed != 0 {
			a.Ink, a.Fill, a.Focus = mathx.Gray(0), mathx.White, mathx.Gray(0)
		}
		a.Indicator = a.Focus
		a.BorderWidth = max(a.BorderWidth, 2)
		if trace != nil {
			trace("contrast", Ink|Fill|Border|FocusColor|BorderWidth)
		}
	}
	return a
}
