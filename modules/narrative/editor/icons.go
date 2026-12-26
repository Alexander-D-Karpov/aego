package editor

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

var nodeIcons = map[string]string{
	"entry": "play.start", "end": "play.stop", "line": "cue.line",
	"choice": "cue.choice", "wait": "cue.wait", "action": "cue.command",
	"set": "cue.set", "add": "cue.add", "switch": "cue.switch",
	"branch": "cue.branch", "call": "cue.call", "return": "cue.return", "jump": "cue.jump",
}

var trackIcons = map[string]string{
	"shot": "cat.camera", "pose": "cat.transform", "property": "anim.key",
	"animClip": "animation.player", "music": "audio.score", "sound": "audio.source",
	"voice": "mixer.voice", "subtitle": "cue.captions", "overlay": "file.screen",
	"dialogue": "file.dialogue", "nested": "cue.nested", "video": "cue.video",
}

func drawHeading(ui *core.Context, r mathx.Rect, icon, label string, color mathx.Color) {
	if r.H >= 16 && r.W >= 72 && widgets.HasIcon(ui, icon) {
		widgets.IconAt(ui, mathx.Rect{X: r.X + 3, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, icon, color)
		r.X += 21
		r.W -= 21
	}
	ui.TextIn(r, widgets.Elide(ui, label, r.W-2*ui.Theme.Padding), color, core.AlignLeft)
}

func captionButton(ui *core.Context, id core.ID, r mathx.Rect, icon, label string) bool {
	if r.H < 16 || r.W < 24 || !widgets.HasIcon(ui, icon) {
		return widgets.ButtonRect(ui, id, r, widgets.Elide(ui, label, r.W-8))
	}
	width := ui.TextSize(label).X
	if r.W < width+32 {
		if r.W >= width+6 {
			return widgets.ButtonRect(ui, id, r, label)
		}
		clicked := widgets.IconButtonRect(ui, id, r, icon)
		widgets.Tooltip(ui, id, label)
		return clicked
	}
	pressed := ui.Clicked(id, r)
	ui.Box(r, ui.Theme.Radius.Button, ui.WidgetColor(id), ui.Theme.Border)
	x := r.X + (r.W-width-20)/2
	widgets.IconAt(ui, mathx.Rect{X: x, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, icon, ui.Theme.TextDim)
	ui.TextIn(mathx.Rect{X: x + 20, Y: r.Y, W: width + 1, H: r.H}, label, ui.Theme.Text, core.AlignLeft)
	return pressed
}

var transportIcons = map[string]string{
	"back": "nav.back",
	"play": "play.start", "pause": "play.pause", "stop": "play.stop",
	"fit":  "view.zoom",
	"shot": "cat.camera", "range": "tool.select",
	"newTrack": "cue.new_track", "track": "file.sequence", "clip": "anim.slice",
	"add": "edit.add", "addKey": "anim.key", "listen": "mixer.voice", "split": "edit.cut", "copy": "edit.copy",
	"paste": "edit.paste", "delete": "edit.delete", "insert": "cue.captions", "edit": "tool.pencil", "mark": "anim.event",
}

func timelineAction(ui *core.Context, id core.ID, r mathx.Rect, key, label string) bool {
	if r.W >= 20 && r.H >= 16 {
		var icon, tip string
		switch key {
		case "start":
			icon, tip = "cue.first", i18n.Tr("editor.sequence.first_frame", "First frame")
		case "end":
			icon, tip = "cue.last", i18n.Tr("editor.sequence.last_frame", "Last frame")
		case "prev":
			icon, tip = "play.step_back", i18n.Tr("editor.sequence.prev_frame", "Previous frame")
		case "next":
			icon, tip = "play.step", i18n.Tr("editor.sequence.next_frame", "Next frame")
		case "keyPrev":
			icon, tip = "cue.prev_key", i18n.Tr("editor.sequence.prev_key", "Previous key")
		case "keyNext":
			icon, tip = "cue.next_key", i18n.Tr("editor.sequence.next_key", "Next key")
		case "before":
			icon, tip = "cue.prev_marker", i18n.Tr("editor.sequence.prev_marker", "Previous marker")
		case "after":
			icon, tip = "cue.next_marker", i18n.Tr("editor.sequence.next_marker", "Next marker")
		case "less":
			icon, tip = "ui.minus", i18n.Tr("editor.sequence.zoom_out", "Zoom out")
		case "more":
			icon, tip = "ui.plus", i18n.Tr("editor.sequence.zoom_in", "Zoom in")
		case "above":
			icon, tip = "ui.move_up", i18n.Tr("editor.sequence.move_up", "Move track up")
		case "below":
			icon, tip = "ui.move_down", i18n.Tr("editor.sequence.move_down", "Move track down")
		case "locked":
			icon, tip = "ui.lock", i18n.Tr("editor.sequence.lock", "Lock track")
		case "muted":
			icon, tip = "mixer.mute", i18n.Tr("editor.sequence.mute", "Mute track")
		case "solo":
			icon, tip = "mixer.solo", i18n.Tr("editor.sequence.solo", "Solo track")
		case "newMarker":
			icon, tip = "cue.new_marker", i18n.Tr("editor.sequence.new_marker", "Add marker")
		}
		if widgets.HasIcon(ui, icon) {
			clicked := widgets.IconButtonRect(ui, id, r, icon)
			widgets.Tooltip(ui, id, tip)
			return clicked
		}
	}
	return captionButton(ui, id, r, transportIcons[key], label)
}
