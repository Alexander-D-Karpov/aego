package uidoc

import (
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

// Kind describes the same palette in the document validator and the editor.
type Kind struct {
	Name                             string
	Container, Focusable, Decorative bool
	Events                           string
}

var catalog = [...]Kind{
	{Name: "panel", Container: true}, {Name: "scroll", Container: true, Events: "scroll"},
	{Name: "separator", Decorative: true}, {Name: "spacer", Decorative: true},
	{Name: "label"}, {Name: "image", Decorative: true}, {Name: "hint"},
	{Name: "button", Focusable: true, Events: "press submit cancel"},
	{Name: "checkbox", Focusable: true, Events: "change commit"},
	{Name: "toggle", Focusable: true, Events: "change commit"},
	{Name: "radio", Focusable: true, Events: "select commit"},
	{Name: "slider", Focusable: true, Events: "change commit cancel"},
	{Name: "stepper", Focusable: true, Events: "change commit"},
	{Name: "progress"},
	{Name: "textInput", Focusable: true, Events: "change commit cancel"},
	{Name: "dropdown", Focusable: true, Events: "select commit cancel"},
	{Name: "list", Focusable: true, Events: "select commit scroll"},
	{Name: "tabs", Focusable: true, Events: "select commit"},
	{Name: "dialog", Container: true, Events: "open close cancel"},
	{Name: "popup", Container: true, Events: "open close cancel"},
	{Name: "notice", Events: "open close"},
	{Name: "slot", Focusable: true, Events: "pick drop cancel"},
	{Name: "include"},
}

func Palette() []Kind { return slices.Clone(catalog[:]) }

func Describe(name string) (Kind, bool) {
	for _, k := range catalog {
		if k.Name == name {
			return k, true
		}
	}
	return Kind{}, false
}

type Choice struct {
	Key, Label string
	Disabled   bool
	Panel      ElementID
}

const MaxChoices = 100000

func CheckChoices(options []Choice) error {
	if len(options) > MaxChoices {
		return fmt.Errorf("too many options (maximum %d)", MaxChoices)
	}
	keys := make(map[string]struct{}, len(options))
	total := 0
	for i, it := range options {
		total += len(it.Key) + len(it.Label)
		if it.Key == "" || len(it.Key) > 256 || len(it.Label) > 4096 || total > 4<<20 {
			return fmt.Errorf("invalid key or label at option %d", i)
		}
		if _, ok := keys[it.Key]; ok {
			return fmt.Errorf("duplicate option key %q", it.Key)
		}
		keys[it.Key] = struct{}{}
	}
	return nil
}

type Range struct {
	Min, Max, Step    float32
	Reverse, Vertical bool
}

func (r Range) Snap(v float32) float32 {
	if !(v > r.Min) || r.Max <= r.Min {
		return r.Min
	}
	if v >= r.Max {
		return r.Max
	}
	if r.Step <= 0 {
		return v
	}
	return min(r.Max, r.Min+float32(math.Round((float64(v)-float64(r.Min))/float64(r.Step)))*r.Step)
}

func (r Range) Fraction(v float32) float32 {
	if r.Max <= r.Min {
		return 0
	}
	return min(1, max(0, (v-r.Min)/(r.Max-r.Min)))
}

type Navigation struct {
	Order                           int
	Initial, NoWrap                 bool
	Left, Right, Up, Down, Previous ElementID
}

// An omitted scriptEvent keeps both script callbacks available.
const (
	ScriptAction  = "OnUIAction"
	ScriptCommand = "OnUICommand"
)

type Control struct {
	ScriptEvent           string
	Settings              string
	Pause, Menu, GameTime bool
	Navigation
	Range
	Focusable, Decorative, Hidden, Checked, Multiline, Repeat, Close, Open, ReadOnly bool
	NameKey, TooltipKey, PlaceholderKey                                              string
	Name, Hit, Tooltip, Placeholder, Validator, TextAlign                            string
	Item, ItemType, Accept, Group, Key                                               string
	Target                                                                           ElementID
	Options                                                                          []Choice
	Value, RowHeight, Delay, Gap                                                     float32
	MaxLength, MaxLines                                                              int
}

func (e *Element) parseControl(n *aetext.Node, k Kind) error {
	a := &e.Control
	a.Focusable = k.Focusable
	a.Decorative = k.Decorative
	a.RowHeight, a.Delay, a.Gap = 36, .5, 8
	a.MaxLength = 4096
	a.Max, a.Step = 1, .1
	if e.Kind == "stepper" {
		a.Step, a.Max = 1, 100
	}
	if e.Kind == "progress" {
		a.ReadOnly = true
		a.Step = 0
	}
	for _, f := range n.Fields {
		v := f.Value
		bad := func() error { return fmt.Errorf("invalid %s", f.Name) }
		var str *string
		var flag *bool
		var ref *ElementID
		var enum *string
		var names []string
		switch f.Name {
		case "scriptEvent":
			if !k.Focusable {
				return bad()
			}
			enum, names = &a.ScriptEvent, []string{ScriptAction, ScriptCommand}
		case "settingsAction":
			if e.Kind != "button" {
				return bad()
			}
			enum, names = &a.Settings, []string{"apply", "cancel"}
		case "pause":
			flag = &a.Pause
		case "menu":
			flag = &a.Menu
		case "gameTime":
			flag = &a.GameTime
		case "bindings":
			if err := e.parseBindings(v); err != nil {
				return err
			}
		case "accessibleKey":
			str = &a.NameKey
		case "placeholderKey":
			str = &a.PlaceholderKey
		case "tooltipKey":
			str = &a.TooltipKey
		case "accessibleName":
			str = &a.Name
		case "placeholder":
			str = &a.Placeholder
		case "tooltip":
			str = &a.Tooltip
		case "item":
			str = &a.Item
		case "itemType":
			str = &a.ItemType
		case "accept":
			str = &a.Accept
		case "group":
			str = &a.Group
		case "key":
			str = &a.Key
		case "textAlign":
			enum, names = &a.TextAlign, []string{"start", "center", "end"}
		case "hit":
			enum, names = &a.Hit, []string{"pass", "block", "auto"}
		case "validator":
			enum, names = &a.Validator, []string{"none", "required", "integer"}
		case "decorative":
			flag = &a.Decorative
		case "hidden":
			flag = &a.Hidden
		case "checked":
			flag = &a.Checked
		case "multiline":
			flag = &a.Multiline
		case "repeat":
			flag = &a.Repeat
		case "close":
			flag = &a.Close
		case "open":
			flag = &a.Open
		case "readOnly":
			flag = &a.ReadOnly
		case "initialFocus":
			flag = &a.Initial
		case "noWrap":
			flag = &a.NoWrap
		case "focusLeft":
			ref = &a.Left
		case "focusRight":
			ref = &a.Right
		case "focusUp":
			ref = &a.Up
		case "focusDown":
			ref = &a.Down
		case "focusPrevious":
			ref = &a.Previous
		case "target":
			ref = &a.Target
		case "tabOrder", "maxLength", "maxLines":
			if v.Kind != aetext.VInt || v.Int < 0 || v.Int > 65536 {
				return bad()
			}
			switch f.Name {
			case "tabOrder":
				a.Order = int(v.Int)
			case "maxLength":
				a.MaxLength = int(v.Int)
			default:
				a.MaxLines = int(v.Int)
			}
		case "direction":
			if v.Kind != aetext.VIdent || !slices.Contains([]string{"right", "down", "left", "up"}, v.Ident) {
				return bad()
			}
			a.Vertical = v.Ident == "up" || v.Ident == "down"
			a.Reverse = v.Ident == "up" || v.Ident == "left"
		case "range":
			var r [2]float32
			if !numbers(v, r[:]) || r[0] > r[1] {
				return bad()
			}
			a.Min, a.Max = r[0], r[1]
		case "value":
			if !scalar(v, &a.Value, -1e9, 1e9) {
				return bad()
			}
		case "step":
			if !scalar(v, &a.Step, 1e-6, 1e9) {
				return bad()
			}
		case "tooltipDelay":
			if !scalar(v, &a.Delay, 0, 60) {
				return bad()
			}
		case "tooltipGap":
			if !scalar(v, &a.Gap, 0, 4096) {
				return bad()
			}
		case "rowHeight":
			if !scalar(v, &a.RowHeight, 8, 4096) {
				return bad()
			}
		case "options":
			if v.Kind != aetext.VList || len(v.List) > MaxChoices {
				return bad()
			}
			for i, x := range v.List {
				var item Choice
				if x.Kind != aetext.VStruct {
					return bad()
				}
				for _, p := range x.Obj {
					switch p.Name {
					case "id", "label":
						if p.Value.Kind != aetext.VString {
							return bad()
						}
						if p.Name == "id" {
							item.Key = p.Value.Str
						} else {
							item.Label = p.Value.Str
						}
					case "disabled":
						if p.Value.Kind != aetext.VBool {
							return bad()
						}
						item.Disabled = p.Value.Bool
					case "panel":
						id, err := reference(p.Value)
						if err != nil {
							return bad()
						}
						item.Panel = id
					default:
						return fmt.Errorf("options[%d].%s is unknown", i, p.Name)
					}
				}
				if item.Label == "" {
					item.Label = item.Key
				}
				a.Options = append(a.Options, item)
			}
			if err := CheckChoices(a.Options); err != nil {
				return err
			}
		}
		switch {
		case enum != nil:
			if v.Kind != aetext.VIdent || !slices.Contains(names, v.Ident) {
				return bad()
			}
			*enum = v.Ident
		case flag != nil:
			if v.Kind != aetext.VBool {
				return bad()
			}
			*flag = v.Bool
		case str != nil:
			if v.Kind != aetext.VString || len(v.Str) > 4096 {
				return bad()
			}
			*str = v.Str
		case ref != nil:
			id, err := reference(v)
			if err != nil {
				return bad()
			}
			*ref = id
		}
	}
	// Resolve dynamic labels from the current cue or binding, after localization.
	if a.Name == "" && e.Kind != "button" && e.Appearance.CaptionRegion == "" {
		a.Name = e.Name
		if a.Name == "" && e.Kind != "textInput" {
			a.Name = e.Text
		}
	}
	if a.Decorative || a.ReadOnly || a.Hit == "pass" {
		a.Focusable = false
	}
	if a.Pause && e.Kind != "dialog" && e.Kind != "popup" {
		return fmt.Errorf("pause requires dialog or popup")
	}
	if a.Menu && e.Kind != "dialog" && (e.Kind != "button" || a.Target.IsZero()) {
		return fmt.Errorf("menu requires a dialog or a button with a target")
	}
	if a.Pause && a.GameTime {
		return fmt.Errorf("pause transition requires unscaled time")
	}
	if e.Kind == "progress" && !a.ReadOnly {
		return fmt.Errorf("progress is read-only")
	}
	if e.Kind == "radio" && (a.Group == "" || a.Key == "") {
		return fmt.Errorf("radio requires group and key")
	}
	if e.Kind == "slot" && a.Item != "" && a.ItemType == "" {
		return fmt.Errorf("slot item requires itemType")
	}
	if e.Kind == "scroll" {
		e.Layout.Flow = "scroll"
	}
	if n.Head == "tabs" && len(a.Options) > 128 {
		return fmt.Errorf("too many tabs")
	}
	if n.Head == "textInput" && len(e.Text) > 4<<16 {
		return fmt.Errorf("initial text too large")
	}
	if len(a.Options) > 0 && a.Key != "" && !slices.ContainsFunc(a.Options, func(it Choice) bool { return it.Key == a.Key && !it.Disabled }) {
		return fmt.Errorf("invalid initial option %q", a.Key)
	}
	a.Value = a.Snap(a.Value)
	return nil
}
