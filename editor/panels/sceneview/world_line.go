package sceneview

import (
	"slices"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
)

type worldLine struct {
	doc      *document.SceneDocument
	apply    func(mathx.Vec2, mathx.Vec2) error
	preview  func(mathx.Vec2, mathx.Vec2, bool)
	start    mathx.Vec2
	dragging bool
}

// PickWorldLine lets a scene tool collect a world-space segment before applying an edit.
func (p *Panel) PickWorldLine(doc *document.SceneDocument, apply func(mathx.Vec2, mathx.Vec2) error) {
	p.line = worldLine{doc: doc, apply: apply}
}

// SetWorldLinePreview draws the active tool's footprint in the Scene View.
func (p *Panel) SetWorldLinePreview(draw func(mathx.Vec2, mathx.Vec2, bool)) { p.line.preview = draw }

func (p *Panel) inputLine(d *document.SceneDocument, id core.ID, over bool) bool {
	line := &p.line
	if line.apply == nil {
		return false
	}
	ui := p.ui()
	cancel := func() {
		if line.dragging && ui.Captured() == id {
			ui.ReleaseMouse()
		}
		p.line = worldLine{}
	}
	if d != line.doc || d.IsPlay() || ui.KeyPressed(input.KeyEscape) || line.dragging && (!p.f.Focused || ui.Captured() != id || !over || p.mode != modeIdle || ui.ZoomY() != 0) {
		cancel()
		return true
	}
	if p.mode != modeIdle {
		return false
	}
	point := p.worldAt(ui.Mouse())
	if over && !line.dragging && ui.Pressed(id, p.rect) {
		line.start = point
		line.dragging = true
		ui.CaptureMouse(id)
	}
	if over && line.preview != nil {
		start := point
		if line.dragging {
			start = line.start
		}
		line.preview(start, point, line.dragging)
	}
	if line.dragging {
		if line.preview == nil {
			ui.Line(p.ScreenAt(line.start), ui.Mouse(), 2, ui.Theme.Accent)
		}
		if ui.MouseReleased(input.MouseLeft) {
			start, apply := line.start, line.apply
			cancel()
			if err := apply(start, point); err != nil {
				p.d.Notices.Notify(context.LevelError, err.Error())
			}
		} else if !ui.MouseDown(input.MouseLeft) {
			cancel()
		}
	}
	if line.apply != nil {
		label := i18n.Tr("editor.navigation.drag_line", "Drag from start to end in the scene. Esc cancels.")
		box := mathx.Rect{X: p.rect.X + 6, Y: p.rect.Y + p.rect.H - ui.Theme.RowHeight - 6, W: min(p.rect.W-12, ui.TextSize(label).X+16), H: ui.Theme.RowHeight}
		ui.Rect(box, ui.Theme.BarBg)
		ui.TextIn(box, label, ui.Theme.Text, core.AlignCenter)
	}
	return true
}

type routePreview struct {
	doc               *document.SceneDocument
	revision, history uint64
	points            []mathx.Vec2
}

// ShowRoute displays the path returned by the current scene's navigation query.
func (p *Panel) ShowRoute(d *document.SceneDocument, waypoints []mathx.Vec2) {
	if d == nil || len(waypoints) == 0 {
		p.route = routePreview{}
		return
	}
	p.route = routePreview{d, d.Scene().Revision(), d.History.Version(), slices.Clone(waypoints)}
}

func (p *Panel) drawRoute(d *document.SceneDocument, rect mathx.Rect) {
	route := &p.route
	if route.doc == nil {
		return
	}
	if route.doc != d || d.Scene().Revision() != route.revision || d.History.Version() != route.history || p.viewMode == Mode3D {
		p.route = routePreview{}
		return
	}
	ui := p.ui()
	ui.PushClip(rect)
	defer ui.PopClip()
	for i, point := range route.points {
		screen := p.ScreenAt(point)
		if i > 0 {
			ui.Line(p.ScreenAt(route.points[i-1]), screen, 2, ui.Theme.Accent)
		}
		ui.Rect(mathx.Rect{X: screen.X - 2, Y: screen.Y - 2, W: 4, H: 4}, ui.Theme.Text)
	}
}
