package editor

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

// Resolve the first occurrence in the clip without running any sequence commands.
func sourceCursor(w sequence.Window, at media.Tick) (media.Tick, bool) {
	if w.Valid() != nil || at < 0 {
		return 0, false
	}
	if w.Loop > 0 {
		if at >= w.Loop {
			return 0, false
		}
		delta := at - w.In%w.Loop
		if delta < 0 {
			delta += w.Loop
		}
		var err error
		at, err = w.In.Add(delta)
		if err != nil {
			return 0, false
		}
		w.Loop = 0
	}
	if at == w.In {
		return w.Start, true
	}
	if at < w.In {
		return 0, false
	}
	last, err := w.Sample(w.End - 1)
	if err != nil || at > last {
		return 0, false
	}
	lo, hi := w.Start, w.End
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		sample, err := w.Sample(mid)
		if err != nil {
			return 0, false
		}
		if sample < at {
			lo = mid
		} else {
			hi = mid
		}
	}
	if hi < w.End {
		if exact, _ := w.Sample(hi); exact == at {
			return hi, true
		}
	}
	return lo, true
}

func (v *videoView) captionAt(t *timeline, base ids.AssetID, at media.Tick) string {
	if t.program == nil {
		return ""
	}
	for _, l := range t.tracks {
		if stringValue(l.node, "kind") != "video" {
			continue
		}
		for _, clip := range l.clips {
			if clip.Asset != base {
				continue
			}
			tick, ok := sourceCursor(clip.Window, at)
			if !ok {
				continue
			}
			v.captionSamples = t.program.Evaluate(v.captionSamples, tick)
			var role string
			for _, s := range v.captionSamples {
				if s.Kind == "video" && s.Asset == base && s.Clip == clip.ID {
					role = s.Role
					break
				}
			}
			if role == "" {
				continue
			}
			for _, s := range v.captionSamples {
				if s.Role == role && s.Kind == "subtitle" && s.Key != "" {
					return s.Key
				}
			}
		}
	}
	return ""
}

func (v *videoView) caption(at int64) string {
	if v.locale == "" || at < v.in || at >= v.out || v.lines.table == nil {
		return ""
	}
	base := v.doc.Asset
	for _, m := range v.lines.table.Media {
		if m.Kind != "video" {
			continue
		}
		for _, id := range m.Variants {
			if id == base.String() {
				base, _ = ids.ParseAssetID(m.Base)
				break
			}
		}
	}
	tick, err := media.Rescale(at-v.in, int64(media.Second), matroska.Second)
	if err != nil {
		return ""
	}
	for _, d := range v.ed.Docs.AssetDocuments() {
		if t, ok := d.View.(*timeline); ok && d.Source != nil {
			t.refresh()
			if key := v.captionAt(t, base, media.Tick(tick)); key != "" {
				return v.lines.translated(key, v.locale)
			}
		}
	}
	return ""
}

func (v *videoView) seekFrame(value string) error {
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(value, "#")))
	if c := v.player.Clip(); err != nil || c == nil || n < 1 || n > c.Frames() {
		return errors.New(i18n.Tr("editor.video.invalid_frame", "Enter a frame number between 1 and the last frame."))
	}
	v.step(n - 1)
	return nil
}

func (v *videoView) drawPosition(col *column, screen mathx.Rect, c *matroska.Clip, at int64, index int) {
	ui, row := col.ui, col.row()
	field := row
	field.W = min(90, row.W*.22)
	value := fmt.Sprintf("#%d", index+1)
	if _, commit := widgets.TextFieldRect(ui, ui.ID("video.frame"), field, &value, false); commit {
		v.editErr = v.seekFrame(value)
	}
	row.X += field.W + 8
	row.W -= field.W + 8
	v.lines.readLanguages(v.ed)
	if table := v.lines.table; table != nil && len(table.Languages) > 0 {
		button := row
		button.W = min(94, row.W*.25)
		button.X += row.W - button.W
		row.W -= button.W + 4
		label := v.locale
		if label == "" {
			label = i18n.Tr("editor.video.captions", "Captions")
		}
		if captionButton(ui, ui.ID("video.language"), button, "cue.captions", label) {
			next := table.Languages[0].Tag
			for i, l := range table.Languages {
				if v.locale == l.Tag {
					next = ""
					if i+1 < len(table.Languages) {
						next = table.Languages[i+1].Tag
					}
					break
				}
			}
			v.locale = next
		}
		if v.locale != "" {
			ui.Outline(button, ui.Theme.Accent)
			caption := v.caption(at)
			if caption != "" {
				screen.Y += screen.H - row.H - 6
				screen.H = row.H
				ui.Rect(screen, mathx.ColorRGB8(12, 13, 16))
				ui.TextIn(screen, widgets.Elide(ui, caption, screen.W-8), ui.Theme.Text, core.AlignCenter)
			}
		}
	}
	msg := fmt.Sprintf("/ %d     %s   /   %s      ·      %s — %s", c.Frames(), movieTime(at), movieTime(c.Duration()), movieTime(v.in), movieTime(v.out))
	ui.TextIn(row, widgets.Elide(ui, msg, row.W-6), ui.Theme.TextDim, core.AlignLeft)
}
