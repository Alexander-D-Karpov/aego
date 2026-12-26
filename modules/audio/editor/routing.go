package editor

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/dsp"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/ui/widgets"
)

type routingPage struct{ name, blocked string }

func references(ed *context.Editor, s *audio.MixSettings, id string) []string {
	uses := editingOutputs(ed, id)
	if id == s.Voice {
		uses = append(uses, i18n.Tr("i18n.audio.mix_vo", "Dialogue output"))
	}
	for _, c := range s.Children {
		if c.Parent == id {
			uses = append(uses, c.ID)
		}
	}
	for _, r := range s.Sends {
		if r.From == id || r.To == id {
			uses = append(uses, r.From+" → "+r.To)
		}
	}
	for _, r := range s.Ducks {
		if r.Target == id || r.Source == id {
			uses = append(uses, r.Source+" ↓ "+r.Target)
		}
	}
	if ed.Pipeline != nil {
		ed.Pipeline.Index().Each(func(e *asset.Entry) {
			if e.Missing {
				return
			}
			switch e.Kind {
			case asset.ArtData, asset.ArtScene, asset.ArtPrefab:
				raw, err := ed.Pipeline.SourceBytes(e.Source)
				if err != nil || sourceUsesOutput(raw, e.Source, e.Kind, id) {
					uses = append(uses, e.Source)
				}
				return
			case asset.ArtAudio:
			default:
				return
			}
			meta, ok := ed.Pipeline.MetaOf(e.ID)
			if !ok || meta.Settings.String("bus", "") == id {
				uses = append(uses, e.Source)
				return
			}
			if ed.Docs == nil {
				return
			}
			d := ed.Docs.AssetDocument(e.ID)
			if d != nil && d.Metadata != nil && d.Metadata.Dirty() {
				draft, err := asset.ParseSourceMeta(d.Metadata.Code.Bytes(), d.Metadata.Path)
				if err != nil || draft.Settings.String("bus", "") == id {
					uses = append(uses, d.Metadata.Path)
				}
			}
		})
	}
	slices.Sort(uses)
	return slices.Compact(uses)
}

func (p *routingPage) draw(ed *context.Editor, draft any) bool {
	s, ok := draft.(*audio.MixSettings)
	if !ok || ed == nil || ed.UI == nil {
		return false
	}
	ui := ed.UI
	changed := false
	choose := func(id, title string, value *string, options []string) {
		cur := slices.Index(options, *value)
		if widgets.Combo(ui, ui.ID(id), widgets.Field(ui, title), &cur, options, false) && cur >= 0 && cur < len(options) {
			*value = options[cur]
			changed = true
		}
	}
	button := func(id, label string) bool { return widgets.ButtonRect(ui, ui.ID(id), ui.Cursor().Next(0), label) }
	bounded := func(label string, x *float32, low, limit float64) {
		v := float64(*x)
		e := widgets.DragNumber(ui, ui.ID(label), widgets.Field(ui, label), &v, widgets.NumberOpts{Min: low, Max: limit, HasMin: true, HasMax: true, Prec: 3, Speed: .005})
		if e.Changed {
			*x = float32(v)
			changed = true
		}
	}
	number := func(label string, x *float32, limit float64) { bounded(label, x, 0, limit) }
	gain := i18n.Tr("i18n.audio.gain", "Gain")
	widgets.LabelWrapped(ui, i18n.Tr("i18n.audio.mix_apply", "Apply and reopen the project to use the new routes."), true)
	names := s.Names()
	widgets.LabelDim(ui, strings.Join(audio.Buses, " · "))
	voice := s.Voice
	if voice == "" {
		voice = "voice"
	}
	choose("voice", i18n.Tr("i18n.audio.mix_vo", "Dialogue output"), &voice, names[1:])
	if changed {
		s.Voice = voice
	}
	if len(names) < mix.MaxBuses {
		widgets.TextFieldRect(ui, ui.ID("child-id"), widgets.Field(ui, i18n.Tr("i18n.audio.mix_channel", "New bus ID")), &p.name, true)
		if button("create", i18n.Tr("i18n.audio.mix_create", "Create bus")) {
			if audio.CanAddBus(s, p.name) {
				s.Children = append(s.Children, audio.ChildBus{ID: p.name, Parent: "sfx"})
				p.name, p.blocked = "", ""
				ui.CancelFocus()
				changed = true
				names = s.Names()
			} else {
				p.blocked = i18n.Tr("i18n.audio.mix_invalid", "Choose a unique ID using letters A–Z, digits and underscores.")
			}
		}
	}
	for i := range s.Children {
		c := &s.Children[i]
		ui.PushID(c.ID)
		widgets.Separator(ui)
		widgets.HeaderIcon(ui, "mixer.bus", c.ID+" → "+c.Parent, false)
		choose("parent", i18n.Tr("i18n.audio.mix_parent", "Main output"), &c.Parent, names)
		if button("delete", i18n.Tr("i18n.audio.mix_remove", "Remove bus")) {
			if refs := references(ed, s, c.ID); len(refs) > 0 {
				p.blocked = i18n.Tr("i18n.audio.mix_unlink", "Reassign first") + " " + c.ID + " · " + strings.Join(refs, ", ")
			} else {
				s.Children = slices.Delete(s.Children, i, i+1)
				changed = true
				ui.CancelFocus()
				ui.PopID()
				names = s.Names()
				break
			}
		}
		ui.PopID()
	}
	if changed {
		p.blocked = ""
	}
	if p.blocked != "" {
		widgets.LabelWrapped(ui, p.blocked, true)
	}
	widgets.Separator(ui)
	ui.PushID("routes")
	if len(s.Sends) < mix.MaxSends && button("add", i18n.Tr("i18n.audio.mix_send", "Add send")) {
		s.Sends = append(s.Sends, audio.SendRoute{From: "sfx", To: "ambience", Gain: .15, Room: "small"})
		changed = true
	}
	for i := range s.Sends {
		ui.PushIDInt(i)
		r := &s.Sends[i]
		widgets.HeaderIcon(ui, "mixer.send", r.From+" → "+r.To, false)
		choose("from", i18n.Tr("i18n.audio.mix_from", "Send from"), &r.From, names[1:])
		choose("to", i18n.Tr("i18n.audio.mix_to", "Return to"), &r.To, names)
		number(gain, &r.Gain, 1)
		if widgets.Checkbox(ui, i18n.Tr("i18n.audio.mix_pre", "Before automation"), &r.Pre) {
			changed = true
		}
		presets := []string{"bypass", "small", "hall", "tunnel", "custom"}
		j := slices.Index(presets, r.Room)
		if widgets.Combo(ui, ui.ID("room"), widgets.Field(ui, i18n.Tr("i18n.audio.mix_room", "Room preset")), &j, []string{i18n.Tr("i18n.audio.mix_bypass", "Dry"), i18n.Tr("i18n.audio.mix_small", "Small room"), i18n.Tr("i18n.audio.mix_hall", "Hall"), i18n.Tr("i18n.audio.mix_tunnel", "Tunnel"), i18n.Tr("i18n.audio.room_custom", "Custom")}, false) && j >= 0 && j < len(presets) {
			if presets[j] == "custom" && r.Room != "custom" {
				base := r.Room
				if base == "bypass" {
					base = "small"
				}
				r.Custom, _ = dsp.RoomPreset(base)
			} else if presets[j] != "custom" {
				r.Custom = dsp.Room{}
			}
			r.Room = presets[j]
			changed = true
		}
		if r.Room == "custom" {
			widgets.HeaderIcon(ui, "mixer.room", i18n.Tr("i18n.audio.room_settings", "Room response"), false)
			bounded(i18n.Tr("i18n.audio.room_predelay", "Pre-delay (s)"), &r.Custom.PreDelay, 0, 0.25)
			bounded(i18n.Tr("i18n.audio.room_decay", "Decay (s)"), &r.Custom.Decay, 0.1, 8)
			bounded(i18n.Tr("i18n.audio.room_damping", "High-frequency damping"), &r.Custom.Damping, 0, 1)
			bounded(i18n.Tr("i18n.audio.room_size", "Room size"), &r.Custom.Size, 0, 1)
			bounded(i18n.Tr("i18n.audio.room_width", "Stereo width"), &r.Custom.Width, 0, 1)
			bounded(i18n.Tr("i18n.audio.room_wet", "Wet level"), &r.Custom.Wet, 0, 1)
		}
		if button("remove", i18n.Tr("i18n.audio.mix_delete_send", "Remove send")) {
			s.Sends = slices.Delete(s.Sends, i, i+1)
			ui.CancelFocus()
			ui.PopID()
			changed = true
			break
		}
		ui.PopID()
	}
	ui.PopID()
	widgets.Separator(ui)
	ui.PushID("duck")
	if len(s.Ducks) < len(names)-1 && button("add", i18n.Tr("i18n.audio.mix_duck", "Add ducking")) {
		s.Ducks = append(s.Ducks, audio.DuckRule{Target: "music", Ducking: mix.Ducking{Source: "voice", Gain: .4, Attack: .035, Hold: .12, Release: .4}})
		changed = true
	}
	for i := range s.Ducks {
		ui.PushIDInt(i)
		r := &s.Ducks[i]
		widgets.HeaderIcon(ui, "mixer.duck", r.Source+" → "+r.Target, false)
		choose("source", i18n.Tr("i18n.audio.mix_source", "Trigger bus"), &r.Source, names[1:])
		choose("target", i18n.Tr("i18n.audio.mix_target", "Attenuated bus"), &r.Target, names[1:])
		number(gain, &r.Gain, 1)
		number(i18n.Tr("i18n.audio.mix_attack", "Attack (s)"), &r.Attack, 5)
		number(i18n.Tr("i18n.audio.mix_hold", "Hold (s)"), &r.Hold, 5)
		number(i18n.Tr("i18n.audio.mix_release", "Release (s)"), &r.Release, 10)
		if button("remove", i18n.Tr("i18n.audio.mix_delete_duck", "Remove ducking")) {
			s.Ducks = slices.Delete(s.Ducks, i, i+1)
			ui.CancelFocus()
			ui.PopID()
			changed = true
			break
		}
		ui.PopID()
	}
	ui.PopID()
	if _, err := s.Buses(); err != nil {
		widgets.LabelWrapped(ui, err.Error(), true)
	}
	return changed
}
