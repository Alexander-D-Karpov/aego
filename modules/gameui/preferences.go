package gameui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	nav "go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
	raw "go.akarpov.ru/aego/platform/input"
)

type preferences struct {
	dialog                                     target
	generation                                 uint64
	fields                                     map[string]int
	draft                                      *es.Draft
	player                                     int
	editor                                     nav.BindingEditor
	personal                                   interface{ PreferenceSeat(es.Key) int }
	controls                                   map[es.Key]nav.ControlInfo
	onlyBindings                               bool
	capture                                    nav.CaptureSession
	proposal                                   nav.Proposal
	key                                        es.Key
	slot                                       int
	lang, query, category, mode, note, confirm string
	seconds                                    int
}

func (h *Host) OpenPreferences() bool {
	player := -1
	if h.session != nil {
		player = h.session.SessionOwner()
		if player < 0 {
			return false
		}
	}
	return h.openPreferences(target{}, player, slot{})
}
func (h *Host) openPreferences(restored target, player int, owner slot) bool {
	if h.PreferencesOpen() {
		return true
	}
	if h.settings == nil {
		return false
	}
	for j := len(h.order) - 1; j >= 0; j-- {
		k := h.order[j]
		s, _ := h.arena.Get(k)
		if s.scale <= 0 || s.template == nil || !owner.IsZero() && k != owner || player >= 0 && s.root.Player >= 0 && int(s.root.Player) != player {
			continue
		}
		for i, item := range s.template.Items {
			e := &item.Element
			if e.Kind != "dialog" || e.Action != "pref.settings" && e.Action != "pref.controls" {
				continue
			}
			if !restored.slot.IsZero() && restored != s.at(k, i) {
				continue
			}
			p := &preferences{dialog: s.at(k, i), generation: s.generation, player: max(0, player, int(s.root.Player)), fields: map[string]int{}, draft: h.settings.Edit(), onlyBindings: e.Action == "pref.controls", mode: "single"}
			for ix, x := range s.template.Items {
				if ix != i && s.descendant(ix, i) && strings.HasPrefix(x.Element.Action, "pref.") {
					name := strings.TrimPrefix(x.Element.Action, "pref.")
					p.fields[name] = ix
					w := &s.state[ix]
					if w.bound == nil {
						w.bound = &viewValue{write: -1, bounds: x.Element.Control.Range}
					}
				}
			}
			if _, ok := p.fields["list"]; !ok {
				continue
			}
			if _, ok := p.fields["close"]; !ok {
				continue
			}
			p.editor, _ = engine.ServiceOf[nav.BindingEditor](h.world, nav.BindingEditorID)
			p.personal, _ = h.session.(interface{ PreferenceSeat(es.Key) int })
			p.controls = map[es.Key]nav.ControlInfo{}
			if p.editor != nil {
				for _, x := range p.editor.Controls(p.player) {
					if k := h.settings.Key(x.Setting); k != 0 {
						p.controls[k] = x
					}
				}
			}
			p.render(h, s)
			if restored.slot.IsZero() {
				origin := h.inputs[p.player].focus
				if !h.show(s.at(k, i), p.player, e.ID) {
					continue
				}
				if origin.slot == k {
					s.state[i].returnTo = origin
				}
			}
			h.preferences = p
			return true
		}
	}
	return false
}
func (h *Host) PreferencesOpen() bool {
	p := h.preferences
	if p == nil {
		return false
	}
	s, ok := h.resolve(p.dialog)
	return ok && s.generation == p.generation && s.state[p.dialog.index].open
}
func (h *Host) ClosePreferences() {
	if h.PreferencesOpen() {
		p := h.preferences
		h.finishDismiss(p.dialog, p.player)
	}
	h.releasePreferences()
}
func (h *Host) releasePreferences() {
	if p := h.preferences; p != nil {
		if p.capture != nil {
			p.capture.Cancel()
		}
		if _, ok := h.settings.Pending(); ok {
			_ = h.settings.RevertPending()
		}
		h.preferences = nil
	}
	h.profileInput = nil
}
func (h *Host) refreshPreferences() {
	p := h.preferences
	if p == nil {
		return
	}
	if !h.PreferencesOpen() {
		h.releasePreferences()
		return
	}
	seconds, waiting := h.settings.Pending()
	if p.seconds != 0 && !waiting {
		p.draft.Revert()
	}
	if p.lang != locales.Base(h.Language()) || p.seconds != int(seconds+.9999) {
		s, _ := h.resolve(p.dialog)
		p.render(h, s)
	}
}
func (h *Host) routePreferences(player int, in *raw.State, c nav.Claims) bool {
	p := h.preferences
	if p == nil {
		return false
	}
	if p.player != player {
		if s, ok := h.resolve(p.dialog); ok && s.root.Player >= 0 {
			return false
		}
		c.BlockGameplay()
		return true
	}
	h.profileInput = in
	if p.capture == nil {
		return false
	}
	c.BlockGameplay()
	candidate, err := p.capture.Poll(in, h.surface.Seconds)
	s, ok := h.resolve(p.dialog)
	if !ok {
		h.releasePreferences()
		return true
	}
	if candidate != "" && err == nil {
		p.proposal, err = p.editor.Plan(player, p.controls[p.key].Action, p.slot, candidate, p.readBindings(h))
		if err == nil && len(p.proposal.Conflicts) == 0 {
			err = p.accept(h, p.proposal.Replace)
		}
	}
	if err != nil || candidate != "" {
		p.capture = nil
	}
	if err != nil {
		p.note = err.Error()
	}
	p.render(h, s)
	return true
}
func (p *preferences) readBindings(h *Host) func(string) []string {
	return func(id string) []string {
		var parts []string
		for _, v := range p.draft.Value(h.settings.Key(id)).List {
			parts = append(parts, v.S)
		}
		return parts
	}
}
func (p *preferences) accept(h *Host, changes []nav.Replacement) error {
	for _, ed := range changes {
		if _, err := h.settings.Check(h.settings.Key(ed.Setting), es.Strings(ed.Slots...)); err != nil {
			return err
		}
	}
	for _, ed := range changes {
		if err := p.draft.Set(h.settings.Key(ed.Setting), es.Strings(ed.Slots...)); err != nil {
			return err
		}
	}
	p.proposal = nav.Proposal{}
	return nil
}
func (p *preferences) allowed(d *es.Desc, k es.Key) bool {
	if p.personal != nil && p.personal.PreferenceSeat(k) != -1 && p.personal.PreferenceSeat(k) != p.player {
		return false
	}
	if !d.Flags.Has(es.User) {
		return false
	}
	if d.Flags.Has(es.Controls) {
		_, ok := p.controls[k]
		return ok
	}
	return !p.onlyBindings
}
func (h *Host) preferenceAction(t target, ev UIEvent) bool {
	if ev.Action == "pref.open" {
		return h.openPreferences(target{}, ev.Player, t.slot)
	}
	p := h.preferences
	if p == nil || p.dialog.slot != t.slot || ev.Player != p.player {
		return false
	}
	name := strings.TrimPrefix(ev.Action, "pref.")
	if i, ok := p.fields[name]; !ok || i != t.index {
		return false
	}
	s, _ := h.resolve(t)
	if name == "close" {
		h.ClosePreferences()
		return true
	}
	st := h.settings
	d := st.Desc(p.key)
	w := &s.state[t.index]
	p.note = ""
	if name != "replace" && name != "swap" {
		p.proposal = nav.Proposal{}
	}
	if p.confirm != name {
		p.confirm = ""
	}
	var err error
	switch name {
	case "search":
		p.query = ev.Text
		p.slot = 0
	case "category":
		p.category = ev.Key
		p.slot = 0
	case "list":
		p.key = st.Key(ev.Key)
		p.slot = 0
	case "toggle":
		err = p.draft.Set(p.key, schema.Bool(ev.Checked))
	case "choice":
		if i, e := strconv.Atoi(ev.Key); e == nil {
			choices := st.Choices(p.key)
			if i >= 0 && i < len(choices) {
				err = p.draft.Set(p.key, choices[i].Value)
			}
		}
	case "range":
		if d.Kind == schema.KindInt64 {
			err = p.draft.Set(p.key, schema.Int64(int64(ev.Value)))
		} else {
			v := float64(ev.Value)
			if ev.Value == float32(d.Max) {
				v = d.Max
			} else if ev.Value == float32(d.Min) {
				v = d.Min
			}
			err = p.draft.Set(p.key, schema.Float64(v))
		}
	case "value":
		err = p.draft.SetText(p.key, w.committed)
	case "mode":
		p.mode = ev.Key
	case "slot":
		p.slot = w.chosen
	case "record":
		if p.editor != nil {
			p.capture, err = p.editor.BeginCapture(p.player, p.controls[p.key].Action, p.mode, h.profileInput)
		}
	case "replace":
		err = p.accept(h, p.proposal.Replace)
	case "swap":
		err = p.accept(h, p.proposal.Swap)
	case "reset", "section", "defaults":
		if p.confirm != name {
			p.confirm = name
			break
		}
		p.confirm = ""
		st.Each(func(k es.Key, desc *es.Desc) {
			if p.allowed(desc, k) && p.disabled(h, k) == "" && (name == "defaults" || name == "section" && d != nil && d.Category == desc.Category || name == "reset" && p.key == k) {
				p.draft.Reset(k)
			}
		})
	case "revert":
		err = st.RevertPending()
		p.draft.Revert()
	case "apply":
		if _, waiting := st.Pending(); waiting {
			err = st.Keep()
			p.draft.Revert()
		} else {
			err = p.draft.Apply()
		}
	}
	if err != nil {
		p.note = err.Error()
	} else if name == "apply" {
		h.announce(s.text(t.index), ev.Player, "confirm")
	}
	p.render(h, s)
	return true
}

func (p *preferences) render(h *Host, s *screen) {
	st := h.settings
	lang := locales.Base(h.Language())
	p.lang = lang
	all := "*"
	if p.category == "" {
		p.category = all
	}
	cats := []uidoc.Choice{{Key: all, Label: i18n.T("settings.all", "All categories").In(lang)}}
	found := map[string]bool{}
	var rows []uidoc.Choice
	st.Each(func(k es.Key, d *es.Desc) {
		if !p.allowed(d, k) {
			return
		}
		if d.Category != "" && !found[d.Category] {
			found[d.Category] = true
			cats = append(cats, uidoc.Choice{Key: d.Category, Label: es.CategoryIn(d.Category, lang)})
		}
		if (p.category == all || d.Category == p.category) && d.Matches(p.query, lang) {
			rows = append(rows, uidoc.Choice{Key: d.ID, Label: d.TextIn(lang) + "   ·   " + st.FormatValue(k, p.draft.Value(k))})
		}
	})
	field := func(name string) *widget {
		if i, ok := p.fields[name]; ok {
			return &s.state[i]
		}
		return &widget{bound: &viewValue{write: -1}}
	}
	show := func(name string, on bool) { field(name).bound.collapsed = !on }
	label := func(name, text string) {
		w := field(name)
		w.bound.hasText = true
		w.bound.text = text
		w.accessible = text
	}
	choose := func(name, key string, opts []uidoc.Choice) {
		w := field(name)
		w.options = opts
		w.choose(key)
		if ix, ok := p.fields[name]; ok && len(s.boxes) > ix {
			s.revealChoice(ix)
		}
	}
	choose("category", p.category, cats)
	list := field("list")
	current := ""
	if d := st.Desc(p.key); d != nil {
		current = d.ID
	}
	choose("list", current, rows)
	p.key = st.Key(list.selected().Key)
	field("search").placeholder = i18n.T("settings.search", "Search settings").In(lang)
	field("search").accessible = field("search").placeholder
	field("search").committed = p.query
	label("close", i18n.T("settings.close", "Close").In(lang))
	label("apply", i18n.T("settings.apply", "Apply").In(lang))
	label("revert", i18n.T("settings.revert", "Revert").In(lang))
	label("reset", i18n.T("settings.field", "Reset field").In(lang))
	label("section", i18n.T("settings.section", "Reset section").In(lang))
	label("defaults", i18n.T("settings.reset_all", "Reset all").In(lang))
	if p.confirm != "" {
		label(p.confirm, i18n.T("settings.confirm_reset", "Reset?").In(lang))
	}
	for _, name := range []string{"choice", "range", "value", "toggle", "slot", "mode", "record", "replace", "cancel", "swap"} {
		show(name, false)
	}
	show("reset", p.key != 0)
	show("section", p.key != 0)
	detail := i18n.T("editor.projectsettings.no_setting_matches", "No setting matches").In(lang)
	if d := st.Desc(p.key); d != nil {
		v := p.draft.Value(p.key)
		detail = d.TextIn(lang) + " · " + d.ID + "\n" + st.Source(p.key).String() + "  " + st.Format(p.key) + "    " + i18n.T("settings.defaults", "Defaults").In(lang) + "  " + st.FormatValue(p.key, d.Default)
		if d.Doc != "" {
			detail += "\n" + d.HelpIn(lang)
		}
		if hint := st.RestartHint(p.key, lang); hint != "" {
			detail += "\n" + hint
		} else if d.Flags.Has(es.Restart) {
			detail += "\n" + i18n.T("settings.restart", "Some changes apply after a restart").In(lang)
		}
		controls, rebind := p.controls[p.key]
		if why := p.disabled(h, p.key); why != "" {
			detail += "\n" + why
		} else if rebind {
			detail += "\n" + controls.Kind + "   " + strings.Join(controls.Contexts, " / ") + "   " + strings.Join(controls.Glyphs, "  ")
			p.renderControls(s, controls, v)
		} else {
			opts := st.Choices(p.key)
			if len(opts) > 0 {
				show("choice", true)
				var items []uidoc.Choice
				initial := ""
				for i, c := range opts {
					key := strconv.Itoa(i)
					if es.Equal(c.Value, v) {
						initial = key
					}
					items = append(items, uidoc.Choice{Key: key, Label: d.ChoiceIn(c, lang), Disabled: d.Supports != nil && !d.Supports(c.Value)})
				}
				choose("choice", initial, items)
			}
			if d.Kind == schema.KindBool {
				show("toggle", true)
				field("toggle").checked = v.I != 0
				label("toggle", d.TextIn(lang))
			} else if len(opts) == 0 || d.Suggestions != nil {
				if (d.Kind == schema.KindInt64 || d.Kind == schema.KindFloat64) && d.HasMin && d.HasMax && d.Min < d.Max {
					show("range", true)
					w := field("range")
					w.accessible = d.TextIn(lang)
					w.bound.bounds = uidoc.Range{Min: float32(d.Min), Max: float32(d.Max), Step: float32(d.Step)}
					if w.bound.bounds.Step <= 0 {
						w.bound.bounds.Step = (w.bound.bounds.Max - w.bound.bounds.Min) / 100
					}
					if d.Kind == schema.KindInt64 {
						w.value = float32(v.I)
						w.bound.bounds.Step = max(1, w.bound.bounds.Step)
					} else {
						w.value = float32(v.F)
					}
				}
				show("value", true)
				w := field("value")
				w.committed = p.draft.EditText(p.key)
				w.accessible = d.TextIn(lang)
			}
		}
	}
	label("detail", detail)
	status := p.note
	if status == "" && p.draft.Dirty() {
		status = i18n.T("settings.unsaved", "Changes pending").In(lang)
	}
	if status == "" && p.draft.Stale() {
		status = i18n.T("settings.stale", "The profile changed. Revert to reload.").In(lang)
	}
	if p.capture != nil {
		n, count := p.capture.Step()
		status = i18n.T("settings.capture", "Release, then press a control. Esc or Pad Back cancels.").In(lang) + fmt.Sprintf("  %d / %d", n, count)
	}
	if len(p.proposal.Conflicts) > 0 {
		status = i18n.T("settings.conflict", "Already used by").In(lang) + " " + strings.Join(p.proposal.Conflicts, ", ")
		show("replace", len(p.proposal.Replace) > 0)
		show("swap", len(p.proposal.Swap) > 0)
		show("cancel", true)
		label("swap", i18n.T("settings.swap", "Swap").In(lang))
		label("replace", i18n.T("settings.replace", "Replace").In(lang))
		label("cancel", i18n.T("settings.cancel", "Cancel").In(lang))
	}
	left, waiting := st.Pending()
	p.seconds = 0
	if waiting {
		p.seconds = int(left + .9999)
		label("apply", i18n.T("settings.keep", "Keep").In(lang))
		status = i18n.T("settings.keep_display", "Keep these display settings? Reverting in {n} s").In(lang, i18n.Int("n", int64(p.seconds)))
	}
	label("status", status)
	show("status", status != "")
	s.layoutDirty = true
}

func (p *preferences) renderControls(s *screen, x nav.ControlInfo, v schema.Value) {
	lang := p.lang
	var slots []uidoc.Choice
	for i, item := range v.List {
		slots = append(slots, uidoc.Choice{Key: strconv.Itoa(i), Label: item.S})
	}
	slots = append(slots, uidoc.Choice{Key: strconv.Itoa(len(slots)), Label: i18n.T("settings.add_binding", "Add binding").In(lang)})
	p.slot = min(max(p.slot, 0), len(slots)-1)
	modes := []uidoc.Choice{{Key: "single", Label: i18n.T("settings.single", "Button, axis or stick").In(lang)}}
	if x.Kind != "button" {
		modes = append(modes, uidoc.Choice{Key: "directions", Label: i18n.T("settings.directions", "Directions").In(lang)})
	}
	if x.Kind != "axis2" {
		modes = append(modes, uidoc.Choice{Key: "chord", Label: i18n.T("settings.chord", "Chord").In(lang)})
	}
	if !slices.ContainsFunc(modes, func(c uidoc.Choice) bool { return c.Key == p.mode }) {
		p.mode = "single"
	}
	for _, n := range []string{"slot", "mode", "record"} {
		if i, ok := p.fields[n]; ok {
			w := &s.state[i]
			w.bound.collapsed = false
			switch n {
			case "slot":
				w.options = slots
				w.choose(strconv.Itoa(p.slot))
			case "mode":
				w.options = modes
				w.choose(p.mode)
			case "record":
				w.bound.hasText = true
				w.bound.text = i18n.T("settings.rebind", "Rebind").In(lang)
			}
		}
	}
}
