package audio

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio/core/dsp"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

const RoutingID = ID + ".mixer"

type ChildBus struct{ ID, Parent string }
type SendRoute struct {
	From, To string
	Pre      bool
	Gain     float32
	Room     string
	Custom   dsp.Room
}
type DuckRule struct {
	Target string
	mix.Ducking
}
type MixSettings struct {
	Children []ChildBus
	Sends    []SendRoute
	Ducks    []DuckRule
	Voice    string
}

func mixerSection() module.SectionDesc[MixSettings] {
	return module.SectionDesc[MixSettings]{SettingsGroup: "group/audio", ID: RoutingID, Title: "Mixer routing", Order: 202,
		Decode: decodeMixer, Encode: encodeMixer, Validate: func(s *MixSettings) error {
			if _, err := s.Buses(); err != nil {
				return fmt.Errorf("%s: %w", CodeRouting, err)
			}
			return nil
		},
		Names: func(s *MixSettings, list string) []string {
			switch list {
			case "buses":
				return s.Names()
			case "outputs":
				return s.Names()[len(Buses):]
			case "returns":
				var ids []string
				for _, r := range s.Sends {
					ids = append(ids, r.To)
				}
				slices.Sort(ids)
				return slices.Compact(ids)
			}
			return nil
		}}
}

func (s *MixSettings) Names() []string {
	out := slices.Clone(Buses)
	if s != nil {
		for _, c := range s.Children {
			out = append(out, c.ID)
		}
		slices.Sort(out[len(Buses):])
	}
	return out
}

func busID(name string) bool {
	if len(name) == 0 || len(name) > 48 || name == "true" || name == "false" {
		return false
	}
	for i, c := range name {
		if c != '_' && !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// Buses keeps the six built-in indices stable and resolves project references by ID.
func (s *MixSettings) Buses() ([]mix.BusDesc, error) {
	out := BusDescs()
	if s == nil {
		return out, nil
	}
	if len(s.Children) > mix.MaxBuses-len(out) || len(s.Sends) > mix.MaxSends || len(s.Ducks) > mix.MaxBuses {
		return nil, errors.New("audio: routing budget exceeded")
	}
	for _, b := range s.Children {
		if !busID(b.ID) || b.Parent == "" {
			return nil, fmt.Errorf("audio: invalid bus ID or missing parent for %q", b.ID)
		}
		out = append(out, mix.BusDesc{ID: b.ID, Parent: b.Parent})
	}
	slices.SortFunc(out[len(Buses):], func(a, b mix.BusDesc) int { return strings.Compare(a.ID, b.ID) })
	index := make(map[string]int, len(out))
	for i, b := range out {
		index[b.ID] = i
	}
	for _, r := range s.Sends {
		i, ok := index[r.From]
		if !ok {
			return nil, fmt.Errorf("audio: unknown send source %q", r.From)
		}
		room, ok := dsp.RoomPreset(r.Room)
		if r.Room == "custom" {
			room, ok = r.Custom, r.Custom.Decay > 0 && r.Custom.Valid()
		} else if r.Custom != (dsp.Room{}) {
			return nil, fmt.Errorf("audio: room parameters require custom preset on %s", r.From)
		}
		if !ok {
			return nil, fmt.Errorf("audio: unknown or invalid room %q", r.Room)
		}
		out[i].Sends = append(out[i].Sends, mix.Send{To: r.To, Gain: r.Gain, Room: room, Pre: r.Pre})
	}
	for _, d := range s.Ducks {
		i, ok := index[d.Target]
		if !ok || out[i].Duck != nil {
			return nil, fmt.Errorf("audio: unknown or duplicate ducking target %q", d.Target)
		}
		effect := d.Ducking
		out[i].Duck = &effect
	}
	if err := mix.ValidateBuses(out); err != nil {
		return nil, err
	}
	if s.Voice != "" {
		i, ok := index[s.Voice]
		for ok && i >= len(Buses) {
			i = index[out[i].Parent]
		}
		if !ok || i != int(BusVoice) {
			return nil, fmt.Errorf("audio: voice output %q must feed voice", s.Voice)
		}
	}
	return out, nil
}

func decodeMixer(n *aetext.Node, s *MixSettings) error {
	if len(n.Blocks) > mix.MaxBuses*2+mix.MaxSends || len(n.Fields) > 1 || len(n.Attrs) > 1 || len(n.Attrs) == 1 && n.Attrs[0].Name != module.VersionAttr || n.Label != "" {
		return errors.New("audio: invalid mixer section")
	}
	var v MixSettings
	if len(n.Fields) != 0 {
		f := n.Fields[0]
		if f.Name != "voice" || f.Value.Kind != aetext.VIdent {
			return errors.New("audio: expected voice bus ID")
		}
		v.Voice = f.Value.Ident
	}
	for _, b := range n.Blocks {
		if b == nil || len(b.Attrs)+len(b.Blocks) != 0 || b.Label != "" || len(b.Fields) > 11 {
			return errors.New("audio: invalid mixer entry")
		}
		var child ChildBus
		send := SendRoute{Room: "bypass"}
		var duck DuckRule
		var fields map[string]any
		switch b.Head {
		case "bus":
			fields = map[string]any{"id": &child.ID, "parent": &child.Parent}
		case "send":
			fields = map[string]any{"from": &send.From, "to": &send.To, "gain": &send.Gain, "pre": &send.Pre, "room": &send.Room,
				"preDelay": &send.Custom.PreDelay, "decay": &send.Custom.Decay, "damping": &send.Custom.Damping, "size": &send.Custom.Size, "width": &send.Custom.Width, "wet": &send.Custom.Wet,
			}
		case "duck":
			fields = map[string]any{"target": &duck.Target, "source": &duck.Source, "gain": &duck.Gain, "attack": &duck.Attack, "hold": &duck.Hold, "release": &duck.Release}
		default:
			return fmt.Errorf("audio: unknown mixer entry %q", b.Head)
		}
		for _, f := range b.Fields {
			x := f.Value
			p := fields[f.Name]
			delete(fields, f.Name)
			switch dst := p.(type) {
			case *string:
				if x.Kind == aetext.VIdent {
					*dst = x.Ident
					continue
				}
			case *float32:
				if x.Kind == aetext.VFloat || x.Kind == aetext.VInt {
					*dst = float32(x.AsFloat())
					continue
				}
			case *bool:
				if x.Kind == aetext.VBool {
					*dst = x.Bool
					continue
				}
			}
			return fmt.Errorf("audio: invalid or duplicate %s.%s", b.Head, f.Name)
		}
		if b.Head == "send" {
			delete(fields, "pre")
			delete(fields, "room")
			if send.Room != "custom" {
				for _, key := range [...]string{"preDelay", "decay", "damping", "size", "width", "wet"} {
					if _, ok := fields[key]; !ok {
						return fmt.Errorf("audio: %s requires custom room", key)
					}
					delete(fields, key)
				}
			}
		}
		if len(fields) > 0 {
			return fmt.Errorf("audio: missing required field in %s", b.Head)
		}
		switch b.Head {
		case "bus":
			v.Children = append(v.Children, child)
		case "send":
			v.Sends = append(v.Sends, send)
		case "duck":
			v.Ducks = append(v.Ducks, duck)
		}
	}
	*s = v
	return nil
}

func encodeMixer(s *MixSettings, n *aetext.Node) {
	if s.Voice != "" {
		n.SetField("voice", aetext.Ident(s.Voice))
	}
	add := func(head string) *aetext.Node {
		b := &aetext.Node{Head: head}
		n.Blocks = append(n.Blocks, b)
		return b
	}
	for _, c := range s.Children {
		b := add("bus")
		b.SetField("id", aetext.Ident(c.ID))
		b.SetField("parent", aetext.Ident(c.Parent))
	}
	for _, r := range s.Sends {
		b := add("send")
		b.SetField("from", aetext.Ident(r.From))
		b.SetField("to", aetext.Ident(r.To))
		b.SetField("pre", aetext.Bool(r.Pre))
		b.SetField("gain", aetext.Float32(r.Gain))
		b.SetField("room", aetext.Ident(r.Room))
		if r.Room == "custom" {
			b.SetField("preDelay", aetext.Float32(r.Custom.PreDelay))
			b.SetField("decay", aetext.Float32(r.Custom.Decay))
			b.SetField("damping", aetext.Float32(r.Custom.Damping))
			b.SetField("size", aetext.Float32(r.Custom.Size))
			b.SetField("width", aetext.Float32(r.Custom.Width))
			b.SetField("wet", aetext.Float32(r.Custom.Wet))
		}
	}
	for _, r := range s.Ducks {
		b := add("duck")
		b.SetField("target", aetext.Ident(r.Target))
		b.SetField("source", aetext.Ident(r.Source))
		b.SetField("gain", aetext.Float32(r.Gain))
		b.SetField("attack", aetext.Float32(r.Attack))
		b.SetField("hold", aetext.Float32(r.Hold))
		b.SetField("release", aetext.Float32(r.Release))
	}
}

func (m *Module) BusName(i int) string {
	if i >= 0 && i < len(m.routes) {
		return m.routes[i].ID
	}
	if i >= 0 && i < len(Buses) {
		return Buses[i]
	}
	return ""
}

func (m *Module) RouteLabel(i int) string {
	if i < 0 || i >= len(m.routes) {
		return m.BusName(i)
	}
	var lines []string
	for j := i; j >= 0; {
		b := m.routes[j]
		lines = append(lines, b.ID)
		if b.Parent == "" {
			break
		}
		j = slices.IndexFunc(m.routes, func(p mix.BusDesc) bool { return p.ID == b.Parent })
	}
	path := strings.Join(lines, " → ")
	for _, s := range m.routes[i].Sends {
		path += fmt.Sprintf("\n↗ %s × %.2f", s.To, s.Gain)
	}
	return path
}

func CanAddBus(s *MixSettings, name string) bool {
	return s != nil && len(Buses)+len(s.Children) < mix.MaxBuses && busID(name) && !slices.Contains(s.Names(), name)
}
