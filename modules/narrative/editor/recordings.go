package editor

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/dialogue/recording"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type recordingView struct {
	open   bool
	filter string
	rows   []recording.Row
	table  *locales.Prepared
	rev    uint64
	scroll float32
	bar    widgets.ScrollState
	plan   *recording.Plan
	gen    uint32
}

func (v *graphView) rebuildSheet() {
	v.readLanguages()
	s := &v.booth
	if s.table == v.lines.table && s.rev == v.rev && s.gen == v.lines.generation {
		return
	}
	s.rev, s.table, s.gen, s.plan = v.rev, v.lines.table, v.lines.generation, nil
	s.rows = nil
	if s.table == nil {
		v.editErr = v.lines.issue
		if v.editErr == nil {
			v.editErr = fmt.Errorf("%s", i18n.Tr("editor.dialogue.no_catalog", "Create a translation catalog in Assets first."))
		}
		return
	}
	s.rows, v.editErr = recording.Sheet(v.doc.Asset, v.doc.Path, v.parsed, v.graph, s.table)
}

func (v *graphView) activateRecording(row recording.Row) error {
	id, ok := v.index[row.LineID]
	if !ok {
		return fmt.Errorf("missing line %s", row.LineID)
	}
	if selected, ok := v.graph.ActiveTake(row.LineID, row.Locale); ok && selected.ID == row.Take {
		return nil
	}
	return v.change(func(root *aetext.Node) error { return dialogue.ActivateTake(root.Blocks[id], row.Locale, row.Take) })
}

func recordingPath(name string) bool {
	return fs.ValidPath(name) && !strings.HasPrefix(name, ".") && !strings.Contains(name, "/.") && !strings.ContainsAny(name, ":\\")
}

func (v *graphView) sheetExchange(ext string, read bool) {
	s := &v.booth
	if s.table == nil || len(s.rows) == 0 {
		return
	}
	title := i18n.Tr("editor.dialogue.save_sheet", "Export recording sheet")
	fields := []string{i18n.Tr("editor.gameui.exchange_path", "File in project")}
	values := []string{strings.TrimSuffix(path.Base(v.doc.Path), ".aedialogue") + "-voice" + ext}
	if read {
		title = i18n.Tr("editor.dialogue.load_sheet", "Review recording assignments")
		fields = append(fields, i18n.Tr("editor.dialogue.audio_folder", "Imported audio folder"))
		values = append(values, "assets/voice")
	}
	rev, table, docs, generation := s.rev, s.table, v.ed.Docs, s.gen
	v.ed.Ask(context.Question{Title: title, Fields: fields, Values: values, Buttons: applyButtons(), Submit: func(in []string) {
		if len(in) != len(fields) || !s.open || v.ed.Docs != docs || docs.InPlay() || !v.doc.Binding.PreviewCurrent(rev) {
			return
		}
		v.rebuildSheet()
		if s.table != table || generation != s.gen {
			return
		}
		s.plan = nil
		v.editErr = func() error {
			name := strings.TrimSpace(in[0])
			suffix := path.Ext(name)
			if !recordingPath(name) || suffix != ".csv" && suffix != ".json" {
				return fmt.Errorf("choose a project CSV or JSON file")
			}
			root, err := os.OpenRoot(docs.Abs("."))
			if err != nil {
				return err
			}
			defer root.Close()
			if !read {
				data, err := recording.Encode(s.rows, suffix)
				if err != nil {
					return err
				}
				if err = writeTitleFile(root, name, data); err != nil {
					return err
				}
				v.ed.Notify(context.LevelInfo, name)
				return nil
			}
			folder := strings.TrimSpace(in[1])
			if !recordingPath(folder) || v.ed.Loader == nil {
				return fmt.Errorf("choose an imported project folder")
			}
			data, err := readTitleFile(root, name)
			if err != nil {
				return err
			}
			rows, err := recording.Decode(data, suffix)
			if err != nil {
				return err
			}
			var files []recording.File
			v.ed.Loader.Index().Each(func(e *asset.Entry) {
				if !e.Missing && e.Error == "" && e.Kind == asset.ArtAudio && path.Dir(e.Source) == folder && len(files) <= recording.MaxRows {
					files = append(files, recording.File{Name: path.Base(e.Source), Clip: e.ID})
				}
			})
			s.plan, err = recording.Preview(v.graph, s.rows, rows, files)
			s.scroll = 0
			return err
		}()
	}})
}

func (v *graphView) applySheet() error {
	s := &v.booth
	if s.plan == nil || s.plan.Adds == 0 {
		return nil
	}
	doc, err := s.plan.Apply(v.parsed)
	if err != nil {
		return err
	}
	if err = v.doc.Binding.ApplySource(s.rev, aetext.Write(doc)); err != nil {
		return err
	}
	s.plan = nil
	return nil
}

func (v *graphView) drawRecordings(ui *core.Context, area mathx.Rect) {
	s := &v.booth
	v.rebuildSheet()
	ui.PushClip(area)
	defer ui.PopClip()
	h := ui.Theme.RowHeight
	col := column{ui, mathx.Rect{X: area.X + 5, Y: area.Y + 5, W: area.W - 10, H: h}}
	r := col.row()
	if widgets.ButtonRect(ui, ui.ID("takes.exit"), cell(r, 0, 4), i18n.Tr("editor.dialogue.close_titles", "Back to graph")) || ui.KeyPressed(input.KeyEscape) && !ui.WantsKeyboard() && !ui.ModalActive() && !ui.AnyPopup() {
		s.open = false
		s.plan = nil
		v.editErr = nil
		return
	}
	if s.plan == nil {
		if widgets.ButtonRect(ui, ui.ID("takes.csv"), cell(r, 1, 4), "↓ CSV") {
			v.sheetExchange(".csv", false)
		}
		if widgets.ButtonRect(ui, ui.ID("takes.json"), cell(r, 2, 4), "↓ JSON") {
			v.sheetExchange(".json", false)
		}
		if widgets.ButtonRect(ui, ui.ID("takes.import"), cell(r, 3, 4), i18n.Tr("editor.dialogue.review", "Import…")) {
			v.sheetExchange(".csv", true)
		}
		r = col.row()
		filter := cell(r, 0, 3)
		ui.TextIn(filter, i18n.Tr("editor.dialogue.filter_takes", "Line, role, text, status"), ui.Theme.TextDim, core.AlignLeft)
		field := cell(r, 1, 3)
		field.W = field.W*2 + 4
		if changed, _ := widgets.TextFieldRect(ui, ui.ID("takes.filter"), field, &s.filter, true); changed {
			s.scroll = 0
		}
	} else {
		if s.plan.Adds > 0 && widgets.ButtonRect(ui, ui.ID("takes.apply"), cell(r, 1, 4), fmt.Sprintf("%s (%d)", i18n.Tr("editor.dialogue.assign", "Assign"), s.plan.Adds)) {
			v.editErr = v.applySheet()
			return
		}
		if widgets.ButtonRect(ui, ui.ID("takes.cancel"), cell(r, 2, 4), i18n.Tr("editor.art.cancel", "Cancel")) {
			s.plan = nil
			return
		}
	}
	if v.editErr != nil {
		ui.TextIn(col.row(), widgets.Elide(ui, v.editErr.Error(), col.r.W), ui.Theme.Accent, core.AlignLeft)
	}
	area = mathx.Rect{X: col.r.X, Y: col.r.Y, W: col.r.W, H: area.Y + area.H - col.r.Y}
	if area.H <= 0 || area.W <= 40 {
		return
	}
	ui.PushClip(area)
	defer ui.PopClip()
	if ui.MouseOver(ui.ID("takes.list"), area) {
		s.scroll -= ui.ScrollY(h * 3)
	}
	y := area.Y - s.scroll
	row := func(lines int) (mathx.Rect, bool) {
		b := mathx.Rect{X: area.X, Y: y, W: area.W - 14, H: (h + 3) * float32(lines)}
		y += b.H + 6
		return b, y >= area.Y && b.Y < area.Y+area.H
	}
	if s.plan != nil {
		for _, change := range s.plan.Changes {
			if b, visible := row(1); visible {
				color := ui.Theme.Text
				if change.Status != "add" && change.Status != "unchanged" {
					color = ui.Theme.Accent
				}
				text := fmt.Sprintf("%s    %s  ·  %s  ·  %s     %s", takeStatus(change.Status), change.LineID, change.Locale, change.Take, change.File)
				ui.TextIn(b, widgets.Elide(ui, text, b.W), color, core.AlignLeft)
			}
		}
	} else {
		query := strings.ToLower(strings.TrimSpace(s.filter))
		for i, r := range s.rows {
			if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{r.Key, r.Text, r.LineID, r.Role, r.Locale, r.Take, r.State, r.Status, takeStatus(r.Status), r.Emotion, r.Notes}, " ")), query) {
				continue
			}
			b, visible := row(4)
			if visible {
				v.drawRecording(ui, b, i, r)
			}
		}
	}
	total := y + s.scroll - area.Y
	s.scroll = mathx.Clamp(s.scroll, 0, max(0, total-area.H))
	widgets.ScrollBar(ui, ui.ID("takes.scroll"), mathx.Rect{X: area.X + area.W - 10, Y: area.Y, W: 10, H: area.H}, &s.scroll, total, area.H, &s.bar)
}

func (v *graphView) drawRecording(ui *core.Context, b mathx.Rect, i int, r recording.Row) {
	ui.Rect(b, ui.Theme.Panel)
	b.X += 4
	b.W -= 8
	b.H = ui.Theme.RowHeight
	id := fmt.Sprintf("take%d.", i)
	btn := func(key, label string, n int) bool {
		c := cell(b, n, 4)
		return widgets.ButtonRect(ui, ui.ID(id+key), c, widgets.Elide(ui, label, c.W-6))
	}
	if btn("line", r.LineID+" · "+r.Locale, 0) {
		v.booth.open = false
		v.reveal(r.LineID)
		return
	}
	if btn("text", r.Key, 1) {
		v.openKey(r.Key)
	}
	label := r.Take
	if r.Active {
		label = "✓ " + label
	}
	if r.Status != "missing" && btn("activate", label, 2) {
		v.editErr = v.activateRecording(r)
	}
	if btn("subtitles", i18n.Tr("editor.dialogue.titles", "Subtitles"), 3) {
		v.openTitles(r.LineID)
		v.titles.language = max(0, slices.IndexFunc(v.lines.table.Languages, func(l locales.Language) bool { return l.Tag == r.Locale }))
	}
	b.Y += b.H + 3
	strip := r.Role + " · " + r.Emotion + "    " + r.Text
	if r.Notes != "" {
		strip += "    /    " + r.Notes
	}
	ui.TextIn(b, widgets.Elide(ui, strip, b.W), ui.Theme.Text, core.AlignLeft)
	b.Y += b.H + 3
	desc := fmt.Sprintf("%s  ·  %s  ·  %s    %s", takeStatus(r.Status), takeStatus(r.State), r.File, r.Scene)
	ui.TextIn(b, widgets.Elide(ui, desc, b.W), ui.Theme.TextDim, core.AlignLeft)
	b.Y += b.H + 3
	var selected dialogue.Take
	for _, t := range v.graph.Takes(r.LineID) {
		if t.Language == r.Locale && t.ID == r.Take {
			selected = t
			break
		}
	}
	if selected.Clip.IsZero() {
		return
	}
	take := v.takeData(selected)
	if take.length == 0 {
		ui.TextIn(b, i18n.Tr("editor.dialogue.missing_take", "The active recording is missing or invalid."), ui.Theme.Accent, core.AlignLeft)
		return
	}
	var target media.Tick
	var cues int
	if track := v.graph.Captions(r.LineID); track != nil {
		for _, cue := range track.Cues() {
			if cue.Clip == "" || cue.Clip == r.Take {
				target = max(target, cue.End)
				cues++
			}
		}
	}
	name := i18n.Tr("editor.dialogue.hear_line", "Listen")
	playing := v.audio != nil && v.audio.view == v && v.audio.source.clip == selected.Clip
	action := "listen"
	if playing {
		action = "stop"
		name = i18n.Tr("editor.dialogue.stop_audio", "Stop audio")
	}
	if btn(action, name, 0) {
		if playing {
			v.audio.stop()
		} else {
			v.editErr = v.auditionRange(selected.Clip, take.raw, take.rate, 0, take.length)
		}
	}
	if btn("audio", i18n.Tr("editor.dialogue.open_audio", "Audio Editor"), 1) {
		v.audio.stop()
		_, v.editErr = v.ed.OpenAsset(selected.Clip)
	}
	length := stamp(take.length)
	color := ui.Theme.TextDim
	if cues > 0 {
		length += fmt.Sprintf(" / %s  ·  %d", stamp(target), cues)
		if target > take.length {
			color = ui.Theme.Accent
			length = "! " + length
		}
	} else {
		length += "  ·  " + i18n.Tr("editor.dialogue.no_cues", "No subtitles")
	}
	right := cell(b, 2, 4)
	right.W = right.W*2 + 4
	ui.TextIn(right, widgets.Elide(ui, length, right.W), color, core.AlignLeft)
}

func takeStatus(status string) string {
	switch status {
	case "recorded":
		return i18n.Tr("editor.dialogue.recorded", "Recorded")
	case "missing":
		return i18n.Tr("editor.dialogue.missing_audio", "Missing")
	case "review":
		return i18n.Tr("editor.dialogue.review_audio", "Review")
	case "ambiguous":
		return i18n.Tr("editor.dialogue.two_takes", "Duplicate assignment")
	case "unknown":
		return i18n.Tr("editor.dialogue.orphan", "Unknown line")
	case "extra":
		return i18n.Tr("editor.dialogue.extra_file", "Extra file")
	case "stale":
		return i18n.Tr("editor.dialogue.changed", "Outdated")
	case "protected":
		return i18n.Tr("editor.dialogue.keep_take", "Keep assigned clip")
	case "unchanged":
		return i18n.Tr("editor.dialogue.same_take", "Unchanged")
	case "add":
		return i18n.Tr("editor.dialogue.add_take", "New take")
	case "ready":
		return i18n.Tr("editor.dialogue.ready_text", "Ready")
	case "draft":
		return i18n.Tr("editor.dialogue.draft_text", "Draft")
	case "fuzzy":
		return i18n.Tr("editor.dialogue.fuzzy_text", "Check translation")
	}
	return status
}
