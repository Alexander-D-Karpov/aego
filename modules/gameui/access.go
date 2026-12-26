package gameui

import (
	"strconv"

	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

type accessState struct {
	accessKeys access.Preferences
	scaleKey   string
	provider   access.Speech
	said       [4]target
	last       access.Announcement
	quiet      float32
	scale      float32
	noFlash    bool
	version    uint64
	loaded     bool
}

func (h *Host) setupAccess() {
	if speaker, ok := engine.ServiceOf[access.Speech](h.world, access.SpeechService); ok {
		h.SetSpeech(speaker)
	}
	h.syncAccess()
}
func (h *Host) syncAccess() {
	st := h.settings
	a := &h.accessState
	if st == nil || a.loaded && st.Revision() == a.version {
		return
	}
	a.loaded, a.version = true, st.Revision()
	if k := st.Key(h.scaleKey); k != 0 {
		a.scale = float32(st.Float(k))
	}
	if k := st.Key(h.accessKeys.TextScale); k != 0 {
		h.textScale = float32(st.Float(k))
	}
	if k := st.Key(h.accessKeys.HighContrast); k != 0 {
		h.contrast = st.Bool(k)
	}
	if k := st.Key(h.accessKeys.Motion); k != 0 {
		h.reduced = st.Bool(k)
	}
	if k := st.Key(h.accessKeys.Flash); k != 0 {
		h.noFlash = st.Bool(k)
	}
	h.readCaptionStyle()
}
func (h *Host) interfaceScale() float32 {
	if h.scale > 0 {
		return h.scale
	}
	return 1
}
func (h *Host) SetSpeech(speaker access.Speech) {
	h.StopSpeech()
	h.provider = speaker
}
func (h *Host) StopSpeech() {
	if h.provider != nil {
		h.provider.Stop()
	}
	h.last = access.Announcement{}
	h.said = [4]target{}
	h.quiet = 0
}

// All seats share one speech provider and one mix.
func (h *Host) recordedSpeech() bool {
	if h.world != nil {
		if speech, ok := engine.ServiceOf[access.DialogueVoice](h.world, access.DialogueCaptions); ok {
			for player := range h.inputs {
				if speech.Voiced(player) {
					return true
				}
			}
		}
	}
	return false
}

func (h *Host) ReadLine(player int, language, text string) bool {
	if h.provider == nil || h.restoring != nil || text == "" || h.recordedSpeech() {
		return false
	}
	h.StopSpeech()
	h.last = access.Announcement{Language: language, Player: player, Text: text, Reason: "dialogue"}
	h.provider.Speak(h.last)
	return true
}

func (h *Host) EndLine(player int) {
	if h.last.Reason == "dialogue" && h.last.Player == player {
		h.StopSpeech()
	}
}

func (h *Host) announce(text string, player int, reason string) {
	if h.provider == nil || h.restoring != nil || text == "" || h.last.Reason == "dialogue" || h.recordedSpeech() {
		return
	}
	a := access.Announcement{Language: h.Language(), Player: player, Text: text, Reason: reason}
	if h.quiet > 0 && a == h.last {
		return
	}
	h.last, h.quiet = a, .35
	h.provider.Speak(a)
}
func (h *Host) speakFocus() {
	if h.provider == nil {
		return
	}
	for i := range h.inputs {
		t := h.inputs[i].focus
		if t == h.said[i] {
			continue
		}
		h.said[i] = t
		h.announceControl(t, i, "focus")
	}
}
func (h *Host) announceControl(t target, player int, reason string) {
	if h.provider == nil || !h.usable(player, t, true) {
		return
	}
	s, _ := h.resolve(t)
	node, ok := h.semantic(t.slot, s, t.index, player)
	if !ok {
		return
	}
	line := node.Name
	if node.Value != "" && node.Value != line {
		line += " · " + node.Value
	}
	if reason == "confirm" {
		line = i18n.T("settings.confirmed", "Confirmed").In(locales.Base(h.Language())) + " · " + line
	}
	h.announce(line, player, reason)
}

// SemanticNode contains no input buffer, password, composition text or selection contents.
type SemanticNode struct {
	Document                                  ids.AssetID
	Root                                      scene.NodeHandle
	ID, Parent                                uidoc.ElementID
	Owner, Order                              int
	Role, Name, Value                         string
	Actions                                   []string
	Enabled, Checked, Focused, Open, Selected bool
	Bounds                                    mathx.Rect
}

func (h *Host) semantic(key slot, s *screen, i, player int) (SemanticNode, bool) {
	p := &s.template.Items[i]
	e := &p.Element
	c := &e.Control
	w := &s.state[i]
	b := &s.boxes[i]
	if !b.Visible || b.Clip.W <= 0 || b.Clip.H <= 0 || !s.scoped(i) || c.Decorative {
		return SemanticNode{}, false
	}
	for j := i; j >= 0; j = s.template.Items[j].Parent {
		if s.template.Items[j].Element.Control.Hidden {
			return SemanticNode{}, false
		}
	}
	node := SemanticNode{Document: p.Document, Root: s.node, ID: p.Key, Owner: int(s.root.Player), Role: e.Kind, Bounds: b.Clip, Enabled: b.Enabled, Checked: w.checked, Open: w.open, Focused: h.inputs[player].focus == s.at(key, i), Name: w.accessible}
	if p.Parent >= 0 {
		node.Parent = s.template.Items[p.Parent].Key
	}
	if region := e.Appearance.CaptionRegion; h.scene != nil && region != "" {
		cue, active := h.captionIn(node.Owner, region == "top")
		if !active {
			return SemanticNode{}, false
		}
		if node.Name == "" {
			node.Name = cue.Text
		} else {
			node.Value = cue.Text
		}
	} else if node.Name == "" {
		node.Name = s.accessibleName(i)
	}
	switch e.Kind {
	case "textInput":
		node.Actions = []string{"edit", "commit", "cancel"}
	case "list", "dropdown", "tabs":
		node.Value = w.selected().Label
		node.Selected = w.chosen >= 0
		node.Actions = []string{"select"}
	case "slider", "stepper", "progress":
		node.Value = strconv.FormatFloat(float64(w.value), 'f', -1, 32)
		if !c.ReadOnly {
			node.Actions = []string{"decrease", "increase"}
		}
	case "checkbox", "toggle", "radio":
		lang := locales.Base(h.Language())
		node.Value = i18n.T("settings.unchecked", "Off").In(lang)
		if w.checked {
			node.Value = i18n.T("settings.checked", "On").In(lang)
		}
		node.Actions = []string{"toggle"}
	default:
		if c.Focusable {
			node.Actions = []string{"activate"}
		}
	}
	if !b.Enabled || c.ReadOnly {
		node.Actions = nil
	}
	return node, true
}
func (h *Host) Semantics(player int) []SemanticNode {
	if uint(player) >= uint(len(h.inputs)) {
		return nil
	}
	top := h.modal(player)
	var out []SemanticNode
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.scale <= 0 || (!top.slot.IsZero() && key != top.slot) || (s.root.Player >= 0 && int(s.root.Player) != player) {
			continue
		}
		for i := range s.state {
			if node, ok := h.semantic(key, s, i, player); ok {
				node.Order = len(out)
				if top.slot == key && top.index == i {
					node.Parent = uidoc.ElementID{}
				}
				out = append(out, node)
			}
		}
	}
	return out
}

func (s *screen) accessibleName(i int) string {
	e := &s.template.Items[i].Element
	if e.Kind != "textInput" {
		if text := s.text(i); text != "" {
			return text
		}
	}
	return e.Name
}
