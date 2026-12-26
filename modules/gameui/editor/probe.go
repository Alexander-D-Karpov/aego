package editor

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type inspectorProbe struct {
	host                 *gameui.Host
	source               func(gameui.Inspection)
	picked               gameui.Address
	hits                 []gameui.Hit
	player, page, offset int
	left                 bool
	scroll, height       float32
	bar                  widgets.ScrollState
}

func installProbe(ed *context.Editor, views map[*document.AssetDocument]*screenView) {
	installSequenceLayers(ed)
	ed.GameProbe = func(w *engine.World) context.GameProbe {
		host := gameui.Of(w)
		if host == nil {
			return nil
		}
		host.Trace(true)
		return &inspectorProbe{host: host, source: func(x gameui.Inspection) {
			d, err := ed.OpenAsset(x.Info.Document)
			if err != nil {
				ed.Notify(context.LevelError, err.Error())
				return
			}
			if v := views[d]; v != nil {
				v.choose(x.Info.Element, false)
				v.tab = 2
				if x.Info.Issue != "" {
					v.section = 3
				}
			}
		}}
	}
}
func (p *inspectorProbe) Close() { p.host.Trace(false) }
func (p *inspectorProbe) Draw(ui *core.Context, area mathx.Rect) {
	if area.W < 100 || area.H < 110 {
		return
	}
	ui.PushID("screen.probe")
	defer ui.PopID()
	h := p.host
	side := area
	side.W = min(410, area.W*.52)
	if !p.left {
		side.X += area.W - side.W
	}
	side.Y += ui.Theme.BarHeight + 10
	side.H -= ui.Theme.BarHeight*2 + 14
	size := h.InputSize()
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	cursor := ui.Mouse()
	if area.Contains(cursor) && !side.Contains(cursor) && cursor.Y >= side.Y && cursor.Y < side.Y+side.H {
		ui.SetCursorShape(core.CursorCrosshair)
		if ui.Pressed(ui.ID("pick"), area) {
			point := mathx.Vec2{X: (cursor.X - area.X) * size.X / area.W, Y: (cursor.Y - area.Y) * size.Y / area.H}
			p.hits = h.HitStack(p.player, point)
			p.picked = gameui.Address{}
			for _, item := range p.hits {
				if p.picked.Placement == "" || item.Winner {
					p.picked = item.Address
				}
			}
			p.scroll = 0
			p.page = 0
		}
	}
	p.picked.Player = &p.player
	var info gameui.Inspection
	var err error
	if p.picked.Placement != "" {
		info, err = h.InspectAddress(p.picked)
		if err == nil {
			r := info.InputRect
			r.X = area.X + r.X*area.W/size.X
			r.Y = area.Y + r.Y*area.H/size.Y
			r.W *= area.W / size.X
			r.H *= area.H / size.Y
			ui.List().RectOutline(r, ui.Theme.Accent, 2)
		}
	}
	ui.Rect(side, ui.Theme.Background)
	ui.Outline(side, ui.Theme.Border)
	head := side
	head.H = ui.Theme.RowHeight
	switch bar(ui, head, i18n.Tr("editor.gameui.hit", "Hit test"), i18n.Tr("editor.gameui.tree", "Tree"), i18n.Tr("editor.gameui.events", "Events"), fmt.Sprintf("P%d", p.player), i18n.Tr("editor.gameui.flip_panel", "Side")) {
	case 0:
		p.page = 0
		p.scroll = 0
	case 1:
		p.page = 1
		p.scroll = 0
	case 2:
		p.page = 2
		p.scroll = 0
	case 3:
		p.player = (p.player + 1) % 4
		p.hits = nil
		p.picked = gameui.Address{}
	case 4:
		p.left = !p.left
	}
	side.Y += head.H
	side.H -= head.H
	if side.H <= 0 {
		return
	}
	if ui.MouseOver(ui.ID("probe.scroll"), side) {
		p.scroll -= ui.ScrollY(head.H * 3)
	}
	p.scroll = mathx.Clamp(p.scroll, 0, max(0, p.height-side.H))
	if p.height > side.H {
		track := side
		track.X += track.W - 8
		track.W = 8
		side.W -= 10
		widgets.ScrollBar(ui, ui.ID("vbar"), track, &p.scroll, p.height, side.H, &p.bar)
	}
	ui.PushClip(side)
	defer ui.PopClip()
	side.Y -= p.scroll
	ui.Region(side)
	defer ui.PopCursor()
	ui.PushID("details")
	defer ui.PopID()
	line := func(pattern string, args ...any) { widgets.LabelWrapped(ui, fmt.Sprintf(pattern, args...), false) }
	switch p.page {
	case 0:
		if err != nil {
			widgets.LabelWrapped(ui, err.Error(), true)
		}
		if p.picked.Placement == "" {
			widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.pick", "Pick an element in Game View. Escape returns control to the game."), false)
		}
		for j, x := range p.hits {
			label := fmt.Sprintf("%d   %s  ·  %s  ·  %.8s", j, x.Role, x.Reason, x.Address.Element)
			if widgets.Button(ui, label) {
				p.picked = x.Address
			}
		}
		if err == nil && info.Address.Element != "" {
			if widgets.Button(ui, i18n.Tr("editor.gameui.source", "Open source element")) {
				p.source(info)
			}
			e := info.Info
			if e.Issue != "" {
				widgets.LabelWrapped(ui, e.Issue, true)
			}
			line("%s · %s", e.Role, e.Element.String())
			if e.ScriptEvent != "" {
				line("%s → %s", e.Action, e.ScriptEvent)
			}
			line("Screen %s · %d/%d", info.Address.Screen, info.Layer, info.Order)
			line("Output %v · ×%.3g", info.Viewport.Output, info.Viewport.Scale)
			line("Rect %v → %v", info.Authored, e.Bounds)
			line("Clip %v", e.Clip)
			for _, clip := range info.Ancestors {
				line("  • %.8s %v", clip.Placement, clip.Clip)
			}
			l := info.Layout
			line("Padding %v · X %v Y %v", l.Padding, l.X, l.Y)
			line("Style %s", strings.Join(info.Sources, " → "))
			line("#%08x · #%08x · %.1f px", e.Style.Fill.SRGBA32(), e.Style.Ink.SRGBA32(), e.Style.FontSize)
			line("Font %s · %s · %d missing", info.Font, info.Language, info.Missing)
			line("Focus %v · Capture %v", e.Focus, e.Capture)
			line("  • %s", strings.Join(info.FocusPath, " → "))
			n := info.Neighbors
			line("← %s  → %s  ↑ %s  ↓ %s  Tab %s", n.Left.Short(), n.Right.Short(), n.Up.Short(), n.Down.Short(), n.Next.Short())
			line("P%d · Keyboard %t · Pads %04b · %v", p.player, info.Keyboard, info.Pads, info.Contexts)
			for _, s := range info.Bindings {
				widgets.LabelWrapped(ui, s, false)
			}
		}
	case 1:
		items := h.Outline(p.offset, 65)
		switch bar(ui, ui.Cursor().Next(0), "‹", fmt.Sprint(1+p.offset/64), "›") {
		case 0:
			p.offset = max(0, p.offset-64)
		case 2:
			if len(items) > 64 {
				p.offset += 64
			}
		}
		for i, it := range items[:min(64, len(items))] {
			name := fmt.Sprintf("%s%s · %.8s", strings.Repeat("  ", min(it.Depth, 12)), it.Role, it.Address.Element)
			if widgets.ButtonRect(ui, core.IDSeq(ui.ID("row"), i), ui.Cursor().Next(0), name) {
				p.page = 0
				p.picked = it.Address
				if p.picked.Player != nil {
					p.player = *p.picked.Player
				}
				p.hits = nil
				p.scroll = 0
			}
		}
	case 2:
		log := h.Receipts()
		for i := len(log) - 1; i >= 0; i-- {
			x := log[i]
			line("%d · P%d · %s %s → %s · %v  #%d", x.Tick, x.Player, x.Kind, x.Sender.Short(), x.Receiver.Short(), x.Phase, x.Sequence)
			if x.Command {
				widgets.LabelDim(ui, i18n.Tr("editor.gameui.dispatched", "Command dispatched"))
			}
			if x.Consumed {
				widgets.LabelDim(ui, i18n.Tr("editor.gameui.consumed", "Handled by UI"))
			}
		}
	}
	p.height = ui.Cursor().Y - side.Y + ui.Theme.Padding
}
