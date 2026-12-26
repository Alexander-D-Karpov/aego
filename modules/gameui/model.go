package gameui

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/scriptfields"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

type scalar struct {
	kind schema.Kind
	n    int64
	f    float64
	text string
}

func convert(v schema.Value) scalar {
	switch v.Kind {
	case schema.KindBool, schema.KindInt32, schema.KindInt64, schema.KindFloat32, schema.KindFloat64, schema.KindString, schema.KindEnum:
		if !math.IsNaN(v.F) && !math.IsInf(v.F, 0) && len(v.S) <= 65536 && utf8.ValidString(v.S) {
			return scalar{v.Kind, v.I, v.F, v.S}
		}
	}
	return scalar{}
}
func (v scalar) value() schema.Value { return schema.Value{Kind: v.kind, I: v.n, F: v.f, S: v.text} }
func (v scalar) number() bool {
	return v.kind >= schema.KindInt32 && v.kind <= schema.KindFloat64 || v.kind == schema.KindEnum
}
func (v scalar) label() string {
	switch v.kind {
	case schema.KindBool:
		return strconv.FormatBool(v.n != 0)
	case schema.KindInt32, schema.KindInt64, schema.KindEnum:
		return strconv.FormatInt(v.n, 10)
	case schema.KindFloat32:
		return strconv.FormatFloat(v.f, 'f', -1, 32)
	case schema.KindFloat64:
		return strconv.FormatFloat(v.f, 'f', -1, 64)
	}
	return v.text
}

type route struct{ source, path string }
type source struct {
	route
	owner, field     string
	component        schema.TypeID
	fd               *schema.FieldDescriptor
	readback         schema.Value
	node             scene.NodeHandle
	ref              scriptfields.Ref
	setting          settings.Key
	current          scalar
	revision         uint64
	readonly         bool
	languageRevision uint64
	localized        scalar
}

type projection struct {
	index, reader int
	spec          uidoc.Binding
	seen          uint64
	done          bool
	issue         string
}

type model struct {
	target     scene.NodeRef
	values     map[string]scalar
	readers    []source
	links      []projection
	draft      *settings.Tx
	draftOwner uidoc.ElementID
}

type viewValue struct {
	normalized                   bool
	raw                          float32
	bounds                       uidoc.Range
	write                        int
	text, payload                string
	hasText, disabled, collapsed bool
	issue                        string
}

func (s *screen) bind() {
	s.readers = nil
	s.links = nil
	var cache map[route]int
	for i, p := range s.template.Items {
		e := &p.Element
		if len(e.Bindings) == 0 {
			continue
		}
		if cache == nil {
			cache = make(map[route]int)
		}
		w := &s.state[i]
		w.bound = &viewValue{bounds: e.Control.Range, write: -1}
		for _, b := range e.Bindings {
			k := route{b.Source, b.Path}
			if k.source == "locale" && p.Domain != "" && !strings.Contains(k.path, ".") && len(k.path) != 32 {
				k.path = p.Domain + "." + k.path
			}
			j, ok := cache[k]
			if !ok {
				j = len(s.readers)
				cache[k] = j
				r := source{route: k}
				if ix := strings.LastIndexByte(k.path, '.'); ix > 0 {
					r.owner, r.field = k.path[:ix], k.path[ix+1:]
				}
				s.readers = append(s.readers, r)
			}
			if b.Editable() {
				w.bound.write = len(s.links)
			}
			s.links = append(s.links, projection{index: i, reader: j, spec: b})
		}
	}
}

func (s *screen) modelNode(sc *scene.Scene) scene.NodeHandle {
	if s.target.IsZero() {
		return s.node
	}
	n, _ := s.target.Resolve(sc)
	return n
}

type stringReader interface{ ReadString(vm.Value) (string, bool) }
type actionReader interface{ HeldP(int, string) bool }

func (h *Host) readSource(s *screen, r *source) scalar {
	switch r.source {
	case "param":
		return s.values[r.path]
	case "setting":
		if h.settings != nil {
			if r.setting == 0 {
				r.setting = h.settings.Key(r.path)
			}
			if r.setting != 0 {
				if s.draft != nil && !s.draft.Done() {
					if v, ok := s.draft.Value(r.setting); ok {
						return convert(v)
					}
				}
				return convert(h.settings.Value(r.setting))
			}
		}
	case "action":
		if a, ok := engine.ServiceOf[actionReader](h.world, inputactions.ReaderID); ok {
			return convert(schema.Bool(a.HeldP(max(0, int(s.root.Player)), r.path)))
		}
	case "locale":
		if h.lang.game != nil {
			if r.languageRevision != h.lang.game.Revision() {
				r.languageRevision = h.lang.game.Revision()
				r.localized = convert(schema.String(h.Translate(r.path, nil).Text))
			}
			return r.localized
		}
	case "component", "script":
		n := s.modelNode(h.scene)
		if n != r.node {
			r.node = n
			r.ref = scriptfields.Ref{}
			r.revision++
		}
		if n.IsZero() {
			return scalar{}
		}
		if r.source == "component" {
			if r.fd == nil {
				td, ok := h.scene.Types().Schema().ByName(r.owner)
				if !ok {
					return scalar{}
				}
				r.component = td.ID
				r.fd, _ = td.Field(r.field)
				if r.fd == nil {
					return scalar{}
				}
				r.readonly = r.fd.Flags.Has(schema.FlagReadOnly) || r.fd.Set == nil
			}
			if p, ok := h.scene.GetByType(n, r.component); ok {
				r.readback = schema.Value{}
				r.fd.Get(p, &r.readback)
				return convert(r.readback)
			}
			return scalar{}
		}
		fields, ok := engine.ServiceOf[scriptfields.Fields](h.world, scriptfields.ServiceID)
		if !ok {
			return scalar{}
		}
		var v vm.Value
		ok = false
		if r.ref.Layout != nil {
			v, ok = fields.LoadField(&r.ref)
		}
		if !ok {
			r.ref, ok = fields.ResolveField(n, r.owner, r.field)
			if !ok {
				return scalar{}
			}
			r.revision++
			v, ok = fields.LoadField(&r.ref)
			if !ok {
				return scalar{}
			}
		}
		switch r.ref.Kind {
		case abi.Bool:
			return convert(schema.Bool(v.Bool()))
		case abi.Float:
			return convert(schema.Float32(v.Float()))
		case abi.Int:
			return convert(schema.Int64(v.Int()))
		case abi.String:
			if a, ok := fields.(stringReader); ok {
				if str, ok := a.ReadString(v); ok {
					return convert(schema.String(str))
				}
			}
		}
	}
	return scalar{}
}

func (h *Host) poll(s *screen, r *source) {
	next := h.readSource(s, r)
	if r.current != next || r.revision == 0 {
		r.revision++
		r.current = next
	}
}

func (h *Host) flushModel(s *screen) {
	timing := &h.profile.Timing
	if timing.Enabled && len(s.readers) > 0 {
		timing.BindPasses++
		defer timing.end(timing.begin(), &timing.Bind)
	}
	for i := range s.readers {
		h.poll(s, &s.readers[i])
	}
	for i := range s.links {
		p := &s.links[i]
		r := &s.readers[p.reader]
		w := &s.state[p.index]
		if p.done || p.seen == r.revision || w.editing && p.spec.Target == "text" {
			continue
		}
		if p.spec.Target == "value" {
			held := false
			for j := range h.inputs {
				t := h.inputs[j].capture
				if t.index == p.index && h.roots[s.node] == t.slot && !t.slot.IsZero() {
					held = true
					break
				}
			}
			if held {
				continue
			}
		}
		p.seen = r.revision
		val := r.current
		b := &p.spec
		previous := p.issue
		p.issue = ""
		fallback := val.kind == schema.KindInvalid
		if fallback {
			if !b.Optional {
				p.issue = b.Path + " unavailable"
			}
			v := b.Fallback
			switch v.Kind {
			case aetext.VBool:
				val = convert(schema.Bool(v.Bool))
			case aetext.VInt:
				val = convert(schema.Int64(v.Int))
			case aetext.VFloat:
				val = convert(schema.Float64(v.Float))
			case aetext.VString:
				val = convert(schema.String(v.Str))
			default:
				val = s.initial(p)
			}
		}
		if b.Editable() && r.readonly {
			p.issue = b.Path + " is read-only"
		}
		if !s.project(p, val, fallback) {
			p.issue = fmt.Sprintf("%s (%s) cannot supply %s", b.Path, val.kind, b.Target)
		}
		h.profile.Bindings++
		h.profile.Element = s.template.Items[p.index].Element.ID
		if p.issue != "" && p.issue != previous && !fallback {
			h.report(s, h.profile.Element, p.issue)
		}
		p.done = b.Mode == "once" && !fallback && p.issue == ""
		switch b.Target {
		case "payload":
			// A release must still refer to the offer that received the press.
			for j := range h.inputs {
				t := h.inputs[j].capture
				if t.index == p.index && !t.slot.IsZero() && t.slot == h.roots[s.node] {
					h.cancelGesture(j)
				}
			}
		case "min", "max", "value", "checked":
			// Numeric fills and check marks use the existing box at paint time.
		default:
			s.layoutDirty = true
		}
	}
}

func (s *screen) initial(p *projection) scalar {
	e := &s.template.Items[p.index].Element
	switch p.spec.Target {
	case "visible":
		return convert(schema.Bool(e.Visible))
	case "enabled":
		return convert(schema.Bool(e.Enabled))
	case "payload":
		return convert(schema.String(""))
	case "text":
		return convert(schema.String(e.Text))
	case "selection":
		return convert(schema.String(e.Control.Key))
	case "checked":
		return convert(schema.Bool(e.Control.Checked))
	case "min":
		return convert(schema.Float32(e.Control.Min))
	case "max":
		return convert(schema.Float32(e.Control.Max))
	}
	return convert(schema.Float32(e.Control.Value))
}

func (s *screen) project(p *projection, v scalar, fallback bool) bool {
	i, b := p.index, &p.spec
	w := &s.state[i]
	dest := w.bound
	switch b.Target {
	case "payload":
		dest.payload = ""
		if v.kind != schema.KindString || len(v.text) > 65536 {
			return false
		}
		dest.payload = v.text
	case "text":
		if b.Editable() && v.kind != schema.KindString {
			return false
		}
		text := v.label()
		if b.Format != "" && !fallback {
			if len(text)*strings.Count(b.Format, "{value}")+len(b.Format) > 65536 {
				return false
			}
			text = strings.ReplaceAll(b.Format, "{value}", text)
		}
		if w.reading != nil && w.reading.text != text {
			w.reading = nil
			w.reveal = 0
		}
		dest.text, dest.hasText, w.committed = text, true, text
	case "checked", "visible", "enabled":
		flag := v.n != 0
		if !fallback && b.Transform == "positive" && v.number() {
			flag = v.value().AsFloat() > 0
		} else if v.kind != schema.KindBool {
			return false
		}
		if !fallback && b.Transform == "invert" {
			flag = !flag
		}
		switch b.Target {
		case "checked":
			w.checked = flag
		case "visible":
			dest.collapsed = !flag
		case "enabled":
			dest.disabled = !flag
		}
	case "selection":
		if v.kind != schema.KindString {
			return false
		}
		w.choose(v.text)
		if s.template.Items[i].Element.Kind == "tabs" {
			s.syncTabs(i)
		}
		if len(s.boxes) > i && s.template.Items[i].Element.Kind != "tabs" {
			s.revealChoice(i)
		}
		if !fallback && w.selected().Key != v.text {
			return false
		}
	case "value", "min", "max":
		if !v.number() || math.Abs(v.value().AsFloat()) > math.MaxFloat32 {
			return false
		}
		n := float32(v.value().AsFloat())
		if b.Editable() && (v.kind == schema.KindInt32 || v.kind == schema.KindInt64) && b.Round == "" {
			return false
		}
		switch b.Target {
		case "min":
			dest.bounds.Min = n
		case "max":
			dest.bounds.Max = n
		default:
			dest.normalized = b.Transform == "normalize" && !fallback
			dest.raw = n
			w.value = n
		}
		if dest.normalized {
			r := dest.bounds
			r.Reverse = false
			w.value = r.Fraction(dest.raw)
		}
	}
	return true
}

func (s *screen) numeric(i int) uidoc.Range {
	if v := s.state[i].bound; v != nil {
		r := v.bounds
		if v.normalized {
			r.Min, r.Max = 0, 1
		}
		return r
	}
	return s.template.Items[i].Element.Control.Range
}

func (h *Host) commitValue(s *screen, i int, ev UIEvent, expected uint64) error {
	w := &s.state[i]
	if w.bound == nil || w.bound.write < 0 {
		return nil
	}
	p := &s.links[w.bound.write]
	b := &p.spec
	r := &s.readers[p.reader]
	h.poll(s, r)
	if expected != 0 && expected != r.revision || r.revision != p.seen || r.current.kind == schema.KindInvalid || p.issue != "" {
		return fmt.Errorf("%s has changed or is unavailable", b.Path)
	}
	v := r.current
	switch b.Target {
	case "checked":
		v = convert(schema.Bool(ev.Checked != (b.Transform == "invert")))
	case "value":
		x := float64(ev.Value)
		if v.kind == schema.KindInt32 || v.kind == schema.KindInt64 {
			switch b.Round {
			case "nearest":
				x = math.Round(x)
			case "floor":
				x = math.Floor(x)
			case "ceil":
				x = math.Ceil(x)
			case "truncate":
				x = math.Trunc(x)
			default:
				return errors.New("integer destination requires explicit rounding")
			}
			if x < math.MinInt64 || x >= float64(math.MaxInt64) || v.kind == schema.KindInt32 && (x < math.MinInt32 || x > math.MaxInt32) {
				return errors.New("value outside integer range")
			}
			v.n = int64(x)
		} else {
			v.f = x
		}
	case "text":
		v.text = ev.Text
	case "selection":
		v.text = ev.Key
	}
	if v == r.current {
		return nil
	}
	if r.readonly {
		return fmt.Errorf("%s is read-only", b.Path)
	}
	switch r.source {
	case "param":
		s.values[r.path] = v
	case "component":
		if err := h.scene.SetProperty(r.node, r.component, r.fd.ID, v.value()); err != nil {
			return err
		}
	case "setting":
		if s.draft == nil || s.draft.Done() {
			s.draft = h.settings.Begin()
			s.draftOwner = uidoc.ElementID{}
			if modal := s.modal(); modal >= 0 {
				s.draftOwner = s.template.Items[modal].Key
			}
		}
		if err := s.draft.Set(r.setting, v.value()); err != nil {
			return err
		}
	case "script":
		fields, ok := engine.ServiceOf[scriptfields.Fields](h.world, scriptfields.ServiceID)
		if !ok {
			return errors.New("script is unloaded")
		}
		var arg vm.Value
		switch v.kind {
		case schema.KindString:
			strings, ok := fields.(stringFactory)
			if !ok {
				return errors.New("script strings unavailable")
			}
			arg = strings.NewString(v.text)
		case schema.KindBool:
			arg = vm.Bool(v.n != 0)
		case schema.KindInt64:
			arg = vm.Int(v.n)
		case schema.KindFloat32:
			arg = vm.Float(float32(v.f))
		default:
			return errors.New("unsupported script destination")
		}
		if !fields.StoreField(&r.ref, arg) {
			return errors.New("script layout changed")
		}
	default:
		return errors.New("invalid commit")
	}
	r.revision++
	r.current = v
	p.seen = 0
	return nil
}
