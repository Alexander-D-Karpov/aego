package editor

import (
	"aego/core/mathx"
	"aego/ui/core"
	"aego/ui/widgets"
)

var nodeIcons = map[string]string{
	"entry": "play.start", "end": "play.stop", "line": "cat.narrative",
	"choice": "control.list", "wait": "play.pause", "action": "anim.event",
	"set": "tool.pencil", "add": "ui.plus", "switch": "control.dropdown",
	"branch": "anim.graph", "call": "file.dialogue", "return": "nav.back", "jump": "nav.forward",
}

var trackIcons = map[string]string{
	"shot": "cat.camera", "pose": "cat.transform", "property": "anim.key",
	"animClip": "animation.player", "music": "file.audio", "sound": "audio.source",
	"voice": "cat.audio", "subtitle": "control.label", "overlay": "file.screen",
	"dialogue": "file.dialogue", "nested": "file.sequence", "video": "anim.preview",
}

func drawHeading(ui *core.Context, r mathx.Rect, icon, label string, color mathx.Color) {
	if r.H >= 16 && r.W >= 72 && widgets.HasIcon(ui, icon) {
		widgets.IconAt(ui, mathx.Rect{X: r.X + 3, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, icon, color)
		r.X += 21
		r.W -= 21
	}
	ui.TextIn(r, widgets.Elide(ui, label, r.W-2*ui.Theme.Padding), color, core.AlignLeft)
}
