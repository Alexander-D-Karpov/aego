package scripteditor

import (
	"encoding/json"
	"fmt"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type scenarioRecording struct {
	hash               [32]byte
	mode, mark         int
	names              []string
	count              int64
	first, last, limit int64
	sound              bool
}

func (p *Panel) scenarioRecordingButton(ui *core.Context, bar mathx.Rect, right float32, busy bool) float32 {
	id := core.IDSeq(p.fid, 853)
	b := mathx.Rect{X: right - bar.H, Y: bar.Y + 1, W: bar.H - 2, H: bar.H - 2}
	title := i18n.Tr("editor.scripteditor.record_scenario", "Record a scenario clip")
	st := &p.tests.movie
	if widgets.IconButton(ui, id, b, "anim.record", title) && !busy {
		var src struct {
			FixedHz, MaxFrames int64
			Steps              []struct{ Mark string }
			Movie              *context.RecordingRange
		}
		raw := p.doc.Code.Bytes()
		if len(raw) > 1<<20 || json.Unmarshal(raw, &src) != nil || src.FixedHz != 60 || src.MaxFrames < 1 || src.MaxFrames > 36000 {
			p.host.d.Notices.Notify(context.LevelError, i18n.Note("editor.scripteditor.movie_invalid", "Check the scenario. Recording needs 60 Hz and a valid frame limit."))
			return b.X - 2
		}
		if st.limit != src.MaxFrames || st.hash != p.documentHash() {
			*st = scenarioRecording{first: 1, last: min(60, src.MaxFrames), limit: src.MaxFrames, count: min(30, src.MaxFrames), hash: p.documentHash()}
			for _, step := range src.Steps {
				if step.Mark != "" && len(step.Mark) <= 96 {
					st.names = append(st.names, step.Mark)
				}
			}
			if m := src.Movie; m != nil {
				st.sound = m.Audio
				switch {
				case m.BeforeFailure > 0:
					st.mode, st.count = 1, int64(m.BeforeFailure)
				case m.After != "":
					for i, name := range st.names {
						if name == m.After {
							st.mode, st.mark, st.count = 2, i, int64(m.Frames)
							break
						}
					}
				default:
					st.first, st.last = int64(m.First), int64(m.Last)
				}
			}
		}
		ui.OpenPopup(id, mathx.Vec2{X: b.X, Y: bar.Y + bar.H})
	}
	if ui.BeginPopup(id, 315) {
		p.recordingMenu(ui, id, st, busy)
		ui.EndPopup()
	}
	return b.X - 2
}

func rangeField(ui *core.Context, id core.ID, i int, label string, value *int64, lo, hi int64) {
	r := ui.Cursor().Next(0)
	w := r.W / 2
	ui.TextIn(mathx.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, label, ui.Theme.TextDim, core.AlignLeft)
	r.X += w
	r.W -= w
	widgets.DragInt64(ui, core.IDSeq(id, i), r, value, widgets.NumberOpts{HasMin: true, HasMax: true, Min: float64(lo), Max: float64(hi), Speed: 1})
	*value = max(lo, min(*value, hi))
}

func (p *Panel) recordingMenu(ui *core.Context, id core.ID, st *scenarioRecording, busy bool) {
	modes := []string{i18n.Tr("editor.scripteditor.movie_range", "Frame range"), i18n.Tr("editor.scripteditor.movie_failure", "Last frames on failure")}
	if len(st.names) > 0 && st.limit > 1 {
		modes = append(modes, i18n.Tr("editor.scripteditor.movie_after", "After a mark"))
	}
	widgets.Combo(ui, core.IDSeq(id, 3), ui.Cursor().Next(0), &st.mode, modes, false)
	span := context.RecordingRange{}
	var frames int64
	if st.mode == 0 {
		rangeField(ui, id, 1, i18n.Tr("editor.scripteditor.movie_first", "First frame"), &st.first, 1, st.limit)
		rangeField(ui, id, 2, i18n.Tr("editor.scripteditor.movie_last", "Last frame"), &st.last, st.first, min(st.limit, st.first+3599))
		span.First, span.Last = int(st.first), int(st.last)
		frames = st.last - st.first + 1
	} else {
		hi := min(st.limit, int64(60))
		if st.mode == 2 {
			hi = min(st.limit-1, 3600)
			widgets.Combo(ui, core.IDSeq(id, 4), ui.Cursor().Next(0), &st.mark, st.names, false)
		}
		rangeField(ui, id, 5, i18n.Tr("editor.scripteditor.movie_count", "Frames"), &st.count, 1, hi)
		if st.mode == 1 {
			span.BeforeFailure = int(st.count)
		} else {
			span.After, span.Frames = st.names[st.mark], int(st.count)
		}
		frames = st.count
	}
	widgets.Checkbox(ui, i18n.Tr("editor.scripteditor.movie_mixer", "Include game audio"), &st.sound)
	widgets.LabelDim(ui, fmt.Sprintf("640 × 360  ·  60 FPS  ·  %.2f s", float64(frames)/60))
	if !busy && widgets.Button(ui, i18n.Tr("editor.scripteditor.movie_run", "Run and record")) {
		ui.ClosePopup(id)
		span.Audio = st.sound
		req := context.TestRequest{Render: true, Movie: span}
		if err := p.runFile(req); err != nil {
			p.host.d.Notices.Notify(context.LevelError, err.Error())
		}
	}
}
