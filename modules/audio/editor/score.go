package editor

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/ui/widgets"
)

type scorePanel struct {
	owner    document.ID
	source   *audio.MusicScore
	revision uint64
	preview  audio.ScorePreview
	selected string
	drawn    bool
	issue    string
}

func (p *plugin) clearScore() {
	p.score.preview.Stop()
	p.score = scorePanel{}
}

func (p *plugin) tickScore() {
	if !p.score.drawn || p.ed.Docs.InPlay() {
		p.clearScore()
	}
	p.score.drawn = false
}

func (p *plugin) drawScore(f *services.Frame, area mathx.Rect, doc *document.AssetDocument, rev uint64, score *audio.MusicScore) {
	v := &p.score
	if v.owner != doc.ID || v.source != score || v.revision != rev {
		p.clearScore()
		v.owner, v.source, v.revision, v.selected = doc.ID, score, rev, score.Entry
	}
	ui := f.UI
	if area.W < 190 || area.H < ui.Theme.RowHeight*5 {
		v.preview.Stop()
		return
	}
	v.drawn = true
	if len(score.Sections) == 0 || len(score.Sections) > 128 {
		widgets.LabelDim(ui, i18n.Tr("i18n.audio.score_sections", "Set up 1 to 128 sections to preview this score."))
		return
	}
	sections := make([]string, len(score.Sections))
	for i, s := range score.Sections {
		sections[i] = s.ID
	}
	choice := max(0, slices.Index(sections, v.selected))
	status := v.preview.Status()
	row := ui.Cursor().Next(ui.Theme.RowHeight + 8)
	bar := widgets.BeginToolbar(ui, row)
	play := bar.Button(ui.ID("score-play"), "play.start", i18n.Tr("i18n.audio.score_play", "Play this section from the start"), false, true)
	if bar.Button(ui.ID("score-stop"), "play.stop", i18n.Tr("i18n.audio.stop", "Stop"), false, v.preview.Active()) {
		v.preview.Stop()
		v.issue = ""
		status = audio.MusicStatus{}
	}
	change := bar.Button(ui.ID("score-change"), "cue.transition", i18n.Tr("i18n.audio.score_queue", "Queue the selected section using its transition"), false, status.Section != "")
	cancel := bar.Button(ui.ID("score-cancel"), "ui.close", i18n.Tr("i18n.audio.score_cancel", "Cancel pending transition"), false, status.Next != "")
	left := bar.X() + 4
	widgets.Combo(ui, ui.ID("score-section"), mathx.Rect{X: left, Y: row.Y + 3, W: max(0, row.X+row.W-left-4), H: row.H - 6}, &choice, sections, false)
	v.selected = sections[choice]
	if play || change || cancel {
		var err error
		v.issue = ""
		switch {
		case play:
			var m *audio.Module
			if m, err = previewModule(p.ed); err == nil {
				p.cancelWorkingAudio()
				v.preview, err = m.PreviewScore(p.ed.Types, p.ed.Loader, doc.Asset, score, v.selected)
			}
		case change:
			err = v.preview.Section(v.selected)
		case cancel:
			err = v.preview.Cancel()
		}
		if err != nil {
			v.issue = err.Error()
		}
		status = v.preview.Status()
	}
	state := i18n.Tr("i18n.audio.score_hint", "Choose a section and press Play. Editing the score stops playback.")
	if status.Section != "" {
		state = status.Section
	}
	if status.Next != "" {
		if status.Section == "" {
			state = i18n.Tr("i18n.audio.score_wait", "Preparing audio")
		}
		if status.Waiting {
			state += " → " + status.Next
		} else {
			state += i18n.Tr("i18n.audio.score_at", " → {section} at sample {sample}", i18n.Str("section", status.Next), i18n.Int("sample", int64(status.Boundary)))
		}
	}
	if status.Message != "" {
		state += " · " + status.Message
	}
	if v.issue != "" {
		state = v.issue
	}
	widgets.LabelWrapped(ui, state, true)
	if status.Section == "" {
		return
	}
	stems := v.preview.Stems()
	columns := max(1, int((row.W+4)/126))
	for i, x := range stems {
		if i%columns == 0 {
			row = ui.Cursor().Next(0)
		}
		r := row
		r.W = (row.W+4)/float32(min(columns, len(stems))) - 4
		r.X += float32(i%columns) * (r.W + 4)
		id := ui.ID(fmt.Sprintf("score-stem-%d", i))
		label := i18n.Tr("i18n.audio.score_muted", "Muted")
		if x.Enabled {
			label = i18n.Tr("i18n.audio.score_on", "On")
		}
		if widgets.ButtonRect(ui, id, r, widgets.Elide(ui, x.ID+" · "+label, r.W-6)) {
			if !v.preview.Stem(x.ID, !x.Enabled) {
				v.issue = i18n.Tr("i18n.audio.score_locked", "Wait for the transition to finish before changing stems.")
			} else {
				v.issue = ""
			}
		}
		bus := x.Output
		if bus == "" {
			bus = "music"
		}
		widgets.Tooltip(ui, id, strings.Join([]string{x.ID, bus, label}, " · "))
	}
}
