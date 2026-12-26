package editor

import (
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/ui/widgets"
)

func drawStoryProfile(ed *context.Editor) {
	s := narrative.Of(ed.PlayWorld())
	if s == nil {
		return
	}
	ui := ed.UI
	v := s.Profile()
	widgets.LabelDim(ui, i18n.Tr("editor.story.active", "Active dialogues {a}, sequences {b}, videos {c}", i18n.Int("a", int64(len(v.Dialogues))), i18n.Int("b", int64(len(v.Sequences))), i18n.Int("c", int64(len(v.Videos)))))
	for _, d := range v.Dialogues {
		drawHeading(ui, ui.Cursor().Next(0), "file.dialogue", i18n.Tr("editor.story.player", "Player {player} · {node} · {phase} · {lang}", i18n.Int("player", int64(d.Player+1)), i18n.Str("node", d.Node), i18n.Str("phase", string(d.Phase)), i18n.Str("lang", d.VoiceLanguage)), ui.Theme.Text)
		widgets.LabelDim(ui, i18n.Tr("editor.story.step", "Step {step}, depth {depth}, answers {count}", i18n.Int("step", d.Step), i18n.Int("depth", int64(d.Depth)), i18n.Int("count", int64(d.Options))))
		if d.Command != "" || d.Wait != "" {
			widgets.Label(ui, i18n.Tr("editor.story.wait", "Waiting for {action}", i18n.Str("action", d.Command+d.Wait)))
		}
	}
	for _, x := range v.Sequences {
		p := x.Progress
		drawHeading(ui, ui.Cursor().Next(0), "file.sequence", i18n.Tr("editor.story.cursor", "Tick {at} · {phase} · {branch}", i18n.Int("at", int64(x.Position)), i18n.Str("phase", string(x.Phase)), i18n.Str("branch", x.Branch)), ui.Theme.Text)
		if x.Paused {
			widgets.LabelDim(ui, i18n.Tr("editor.story.paused", "Paused"))
		}
		if x.Skipping {
			widgets.LabelDim(ui, i18n.Tr("editor.story.skip", "Skipping"))
		}
		if x.Debt != 0 {
			widgets.LabelDim(ui, i18n.Tr("editor.story.debt", "Queued ticks {count}", i18n.Int("count", int64(x.Debt))))
		}
		if p.Next != "" {
			widgets.LabelDim(ui, i18n.Tr("editor.story.barrier", "Barrier {id} at {at} · {target}", i18n.Str("id", p.Next), i18n.Int("at", int64(p.At)), i18n.Str("target", p.Target)))
		}
		if p.LastGroup != "" {
			status := i18n.Tr("editor.story.unconfirmed", "No receipt")
			if p.Applied {
				status = i18n.Tr("editor.story.applied", "Applied")
			}
			widgets.Label(ui, p.LastGroup+" · "+status)
		}
		if p.Truncated {
			widgets.LabelDim(ui, i18n.Tr("editor.story.limit", "Showing the nearest 256 markers on each side"))
		}
		if x.Fault != "" {
			widgets.Label(ui, x.Fault)
		}
	}
	for _, x := range v.Videos {
		p := x.Player
		drawHeading(ui, ui.Cursor().Next(0), "file.video", i18n.Tr("editor.story.movie", "{name} · {phase} · {time} ms", i18n.Str("name", x.Element), i18n.Str("phase", string(p.Phase)), i18n.Int("time", p.Position/1000000)), ui.Theme.Text)
		widgets.LabelDim(ui, i18n.Tr("editor.story.drift", "Decode {time} ms, audio drift {drift} ms", i18n.Float("time", float64(p.DecodeTime)/1e6, 2), i18n.Float("drift", float64(x.Drift)/1e6, 2)))
		widgets.LabelDim(ui, i18n.Tr("editor.story.buffer", "Requested {busy}, ready {ready}, skipped {lost}", i18n.Int("busy", int64(p.InFlight)), i18n.Int("ready", int64(p.Ready)), i18n.Int("lost", p.Skipped)))
		widgets.LabelDim(ui, i18n.Tr("editor.story.bytes", "Source {bytes} B, decoded picture {frame} B", i18n.Int("bytes", p.Bytes), i18n.Int("frame", p.ImageBytes)))
		if p.Err != nil {
			widgets.Label(ui, p.Err.Error())
		}
	}
}
