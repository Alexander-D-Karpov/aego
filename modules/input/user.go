package input

import (
	"errors"
	"slices"
	"strconv"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	raw "go.akarpov.ru/aego/platform/input"
)

const (
	UserFile       = "user://input.aetext"
	KeySensitivity = ID + ".sensitivity"
	KeyInvertX     = ID + ".invertX"
	KeyInvertY     = ID + ".invertY"
	KeyDeadzone    = ID + ".deadzone"
	BindPrefix     = ID + ".bind."
)

type UserKeys struct {
	Store       *settings.Store
	Sensitivity settings.Key
	InvertX     settings.Key
	InvertY     settings.Key
	Deadzone    settings.Key
	Bind        map[string]settings.Key
	cueGain     [MaxPlayers]settings.Key
	seats       [MaxPlayers]map[string]settings.Key
}

type look struct {
	sens       float32
	invX, invY bool
}

type rebind struct {
	on         bool
	action     int
	slot       int
	conflict   string
	captured   Control
	pad        int
	generation uint64
}

func bindingList(bs []Binding) schema.Value {
	out := schema.Value{Kind: schema.KindList, List: make([]schema.Value, len(bs))}
	for i := range bs {
		out.List[i] = schema.String(bs[i].String())
	}
	return out
}

func (m *Module) registerSettings(ctx *module.InitContext) error {
	var all []error
	add := func(d settings.Desc) settings.Key {
		k, err := ctx.Setting(d)
		if err != nil {
			all = append(all, err)
		}
		return k
	}
	both := settings.User | settings.Project
	cat := settings.CategoryInput
	m.keys.Sensitivity = add(settings.Desc{ID: KeySensitivity, Kind: schema.KindFloat64, Default: schema.Float64(1), Title: "Look Sensitivity",
		Category: cat, Order: 10, Flags: both, Min: 0.1, Max: 10, HasMin: true, HasMax: true, Step: 0.05})
	m.keys.InvertX = add(settings.Desc{ID: KeyInvertX, Kind: schema.KindBool, Title: "Invert Look X", Category: cat, Order: 20, Flags: both})
	m.keys.InvertY = add(settings.Desc{ID: KeyInvertY, Kind: schema.KindBool, Title: "Invert Look Y", Category: cat, Order: 21, Flags: both})
	m.keys.Deadzone = add(settings.Desc{ID: KeyDeadzone, Kind: schema.KindFloat64, Default: schema.Float64(float64(m.cfg.Deadzone)), Title: "Stick Dead Zone",
		Category: cat, Order: 30, Flags: both, Min: 0, Max: 0.95, HasMin: true, HasMax: true, Step: 0.01})
	m.keys.Bind = map[string]settings.Key{}
	if m.cfg.Players > 1 {
		for i := range m.cfg.Players {
			m.keys.cueGain[i] = add(settings.Desc{ID: ID + ".seat" + strconv.Itoa(i) + ".notifications", Kind: schema.KindFloat64, Default: schema.Float64(1), Title: "Notification volume", Category: cat, Order: 50 + i, Flags: settings.User, Min: 0, Max: 1, HasMin: true, HasMax: true, Step: .05})
		}
	}
	for p := 1; p < m.cfg.Players; p++ {
		m.keys.seats[p] = map[string]settings.Key{}
	}
	for i := range m.cfg.Actions {
		a := &m.cfg.Actions[i]
		if a.Kind == Pointer || a.Kind == PointerDelta || !settings.ValidPath(a.Name) {
			continue
		}
		if k := add(settings.Desc{ID: BindPrefix + a.Name, Kind: schema.KindList, Default: bindingList(a.Bindings), Title: a.Name,
			Category: cat, Order: 100 + i, Flags: settings.User | settings.Controls, Validate: validateBindings(a.Kind)}); k != 0 {
			m.keys.Bind[a.Name] = k
			for p := 1; p < m.cfg.Players; p++ {
				key := add(settings.Desc{ID: seatID(p, a.Name), Kind: schema.KindList, Default: bindingList(a.Bindings), Title: "P" + strconv.Itoa(p+1) + " · " + a.Name, Category: cat, Order: 100 + p*len(m.cfg.Actions) + i, Flags: settings.User | settings.Controls, Validate: validateBindings(a.Kind)})
				if key != 0 {
					m.keys.seats[p][a.Name] = key
				}
			}
		}
	}
	return errors.Join(all...)
}

func (m *Module) migrateUserFile() {
	st := m.keys.Store
	if st == nil || m.files == nil {
		return
	}
	for _, k := range m.keys.Bind {
		if _, ok := st.UserValue(k); ok {
			return
		}
	}
	data, err := m.files.ReadFile(UserFile)
	if err != nil {
		return
	}
	doc, err := aetext.Parse(data, "input.aetext")
	if err != nil {
		return
	}
	lists := map[string][]schema.Value{}
	doc.EachBlock("bind", func(n *aetext.Node) {
		action, _ := n.Field("action")
		slot, _ := n.Field("slot")
		to, _ := n.Field("to")
		ai := slices.IndexFunc(m.cfg.Actions, func(a Action) bool { return a.Name == action.Str })
		if ai < 0 || to.Str == "" {
			return
		}
		l, ok := lists[action.Str]
		if !ok {
			l = bindingList(m.cfg.Actions[ai].Bindings).List
		}
		switch i := int(slot.AsInt()); {
		case i >= 0 && i < len(l):
			l[i] = schema.String(to.Str)
		case i == len(l):
			l = append(l, schema.String(to.Str))
		}
		lists[action.Str] = l
	})
	if len(lists) == 0 {
		return
	}
	tx := st.Begin()
	for name, l := range lists {
		if k, ok := m.keys.Bind[name]; ok {
			_ = tx.Set(k, schema.Value{Kind: schema.KindList, List: l})
		}
	}
	if tx.Apply() == nil {
		_ = st.Save()
	}
}

func (s *Service) settingChanged(k settings.Key) {
	if d := s.keys.Store.Desc(k); d != nil && d.Owner == ID {
		s.build()
	}
}

func (s *Service) Close() {
	if s.unsub != nil {
		s.unsub()
		s.unsub = nil
	}
}

func (s *Service) userBindings(p int, a *Action) {
	st := s.keys.Store
	keys := s.keys.Bind
	if p > 0 && len(s.keys.seats[p]) > 0 {
		keys = s.keys.seats[p]
	}
	k, ok := keys[a.Name]
	if st == nil || !ok || st.Source(k) == settings.LayerDefault {
		return
	}
	var out []Binding
	for _, x := range st.Value(k).List {
		if b, err := ParseBinding(x.S); err == nil && b.fits(a.Kind) {
			out = append(out, b)
		}
	}
	a.Bindings = out
}

func (s *Service) BeginRebind(name string, slot int) bool {
	ai, ok := s.acts[name]
	if !ok || !s.rebind.captured.IsZero() || slot < 0 || slot > len(s.cfg.Actions[ai].Bindings) {
		return false
	}
	s.rebind = rebind{on: true, action: ai, slot: slot}
	return true
}

func (s *Service) Rebinding() bool {
	return s.rebind.on
}

func (s *Service) RebindConflict() string {
	return s.rebind.conflict
}

func (s *Service) CancelRebind() {
	s.rebind.on = false
}

func FirstPressed(in *raw.State, pads uint8) (Control, bool) {
	c, _ := firstControl(in, pads)
	return c, !c.IsZero()
}

func firstControl(in *raw.State, pads uint8) (Control, int) {
	for k := raw.Scancode(1); k < raw.ScancodeCount; k++ {
		if k != raw.KeyEscape && in.KeyPressed(k) {
			return Control{DevKey, uint16(k)}, -1
		}
	}
	for b := 0; b < int(raw.ButtonCount); b++ {
		if in.ButtonPressed(raw.Button(b)) {
			return Control{DevMouse, uint16(b)}, -1
		}
	}
	for i := 0; i < raw.MaxPads; i++ {
		if pads&(1<<i) == 0 {
			continue
		}
		for b := raw.PadButton(0); b < raw.PadButtonCount; b++ {
			if in.PadPressed(i, b) {
				return Control{DevPadButton, uint16(b)}, i
			}
		}
		for a := raw.PadAxis(0); a < raw.PadAxisCount; a++ {
			if mathx.Abs(in.PadAxisValue(i, a)) > 0.6 {
				return Control{DevPadAxis, uint16(a)}, i
			}
		}
	}
	return Control{}, -1
}

func (s *Service) conflictWith(ai int, c Control) string {
	for _, acts := range s.ctxActs {
		if !slices.Contains(acts, ai) {
			continue
		}
		for _, o := range acts {
			if o == ai {
				continue
			}
			for i := range s.cfg.Actions[o].Bindings {
				if s.cfg.Actions[o].Bindings[i].Uses(c) {
					return s.cfg.Actions[o].Name
				}
			}
		}
	}
	return ""
}

func (s *Service) pollRebind(in *raw.State) {
	rb := &s.rebind
	c, pad := firstControl(in, s.devs[0]>>1)
	if in.KeyPressed(raw.KeyEscape) {
		c, pad = Control{DevKey, uint16(raw.KeyEscape)}, -1
	}
	if c.IsZero() {
		return
	}
	rb.on, rb.captured, rb.pad = false, c, pad
	if pad >= 0 {
		rb.generation = in.PadGeneration(pad)
	}
	if c.Device == DevKey && raw.Scancode(c.Code) == raw.KeyEscape {
		return
	}
	a := &s.cfg.Actions[rb.action]
	b := Binding{Parts: [4]Control{c}}
	b.finish()
	if !b.fits(a.Kind) {
		rb.conflict = b.text + " cannot drive " + a.Name
		return
	}
	rb.conflict = s.conflictWith(rb.action, c)
	s.setBinding(rb.action, rb.slot, b)
}

func (s *Service) setBinding(ai, slot int, b Binding) {
	a := &s.cfg.Actions[ai]
	k, ok := s.keys.Bind[a.Name]
	if s.keys.Store == nil || !ok {
		if slot < len(a.Bindings) {
			a.Bindings[slot] = b
		} else {
			a.Bindings = append(a.Bindings, b)
		}
		return
	}
	list := bindingList(a.Bindings)
	if slot < len(list.List) {
		list.List[slot] = schema.String(b.String())
	} else {
		list.List = append(list.List, schema.String(b.String()))
	}
	tx := s.keys.Store.Begin()
	if tx.Set(k, list) == nil {
		_ = tx.Apply()
	}
}

func (s *Service) ResetBinding(name string) {
	k, ok := s.keys.Bind[name]
	if s.keys.Store == nil || !ok {
		s.build()
		return
	}
	tx := s.keys.Store.Begin()
	tx.Reset(k)
	_ = tx.Apply()
}

func (s *Service) ResetBindings() {
	if s.keys.Store == nil {
		s.build()
		return
	}
	tx := s.keys.Store.Begin()
	for _, k := range s.keys.Bind {
		tx.Reset(k)
	}
	_ = tx.Apply()
}

func (s *Service) SaveBindings() error {
	if s.keys.Store == nil {
		return nil
	}
	return s.keys.Store.Save()
}

func (s *Service) PreferenceSeat(k settings.Key) int {
	if k != 0 {
		for p := range s.players {
			if s.keys.cueGain[p] == k {
				return p
			}
		}
	}
	return -1
}
func (s *Service) CueGain(p int) float32 {
	if p < 0 || p >= s.players {
		return 0
	}
	if k := s.keys.cueGain[p]; k != 0 {
		return float32(s.keys.Store.Float(k))
	}
	return 1
}

// The gesture that selects a binding must not also activate it.
func (s *Service) filterCapture(in *raw.State) (*raw.State, Control) {
	rb := &s.rebind
	c := rb.captured
	if c.Pad() && rb.generation != in.PadGeneration(rb.pad) {
		rb.captured = Control{}
		return in, Control{}
	}
	if s.filtered == nil {
		s.filtered = new(raw.State)
	}
	dst := s.filtered
	*dst = *in
	held := false
	switch c.Device {
	case DevKey:
		k := raw.Scancode(c.Code)
		held = in.KeyDown(k)
		dst.SuppressKey(k)
	case DevMouse:
		held = in.ButtonDown(raw.Button(c.Code))
		f := in.Snapshot()
		f.Buttons[c.Code] = 0
		dst.Restore(f)
	case DevPadButton:
		b := raw.PadButton(c.Code)
		held = in.PadDown(rb.pad, b)
		dst.SuppressPadButton(rb.pad, b)
	case DevPadAxis:
		a := raw.PadAxis(c.Code)
		held = mathx.Abs(in.PadAxisValue(rb.pad, a)) > .25
		dst.ApplyPadAxis(in.PadIdentity(rb.pad), a, 0)
	}
	if !held {
		rb.captured = Control{}
	}
	return dst, c
}
