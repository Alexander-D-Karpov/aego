package shell

import (
	"context"
	"errors"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/history/commands"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/modules/tiles/authoring"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
)

func (a *App) armTileBrush(sceneDoc *document.SceneDocument, h scene.NodeHandle, brush authoring.PaintTool, val tiles.CellValue, label string) {
	sc := sceneDoc.Scene()
	tm, ok := scene.Get[tiles.Tilemap2D](sc, h)
	if !ok {
		return
	}
	ui := a.ctx.UI
	var stroke []tiles.CellCoord
	a.pickNavigationLine(func(p, q mathx.Vec2) error {
		grid := tm.GridSpec()
		start, ok := grid.WorldToCell(sc.World(h), p)
		end, ok2 := grid.WorldToCell(sc.World(h), q)
		if !ok || !ok2 {
			return errors.New(i18n.Tr("editor.tiles.invalid_cell", "Cannot locate this cell in the selected layer."))
		}
		var ops []mutate.Op
		var err error
		if brush == authoring.PaintFreehand {
			ops, err = authoring.FreehandOps(context.Background(), commands.Ref(sc.ID(h)), tm, stroke, val)
		} else {
			ops, err = authoring.PaintOps(context.Background(), commands.Ref(sc.ID(h)), tm, brush, start, end, val)
		}
		if err != nil {
			return err
		}
		if len(ops) > 0 {
			if err := sceneDoc.History.Exec(commands.NewMutation(label, commands.EnvFor(sc), ops...)); err != nil {
				return err
			}
		}
		a.armTileBrush(sceneDoc, h, brush, val, label)
		return nil
	})
	grid := tm.GridSpec().WithDefaults()
	matrix := sc.World(h)
	a.sceneView.SetWorldLinePreview(func(p, q mathx.Vec2, dragging bool) {
		start, ok := grid.WorldToCell(matrix, p)
		end, ok2 := grid.WorldToCell(matrix, q)
		if !ok || !ok2 {
			return
		}
		outline := func(from, to tiles.CellCoord) { a.tileBrushOutline(grid, matrix, from, to) }
		switch brush {
		case authoring.PaintFreehand:
			if dragging && len(stroke) <= 4096 && (len(stroke) == 0 || stroke[len(stroke)-1] != end) {
				stroke = append(stroke, end)
			}
			if len(stroke) > 0 {
				prev := a.sceneView.ScreenAt(matrix.Apply(grid.CellCenterLocal(stroke[0])))
				for _, c := range stroke[1:] {
					next := a.sceneView.ScreenAt(matrix.Apply(grid.CellCenterLocal(c)))
					ui.Line(prev, next, 2, ui.Theme.Accent)
					prev = next
				}
			}
			outline(end, end)
		case authoring.PaintRectangle:
			outline(tiles.CellCoord{X: min(start.X, end.X), Y: min(start.Y, end.Y)}, tiles.CellCoord{X: max(start.X, end.X), Y: max(start.Y, end.Y)})
		case authoring.PaintLine:
			dx := int64(end.X) - int64(start.X)
			dy := int64(end.Y) - int64(start.Y)
			if dx >= -256 && dx <= 256 && dy >= -256 && dy <= 256 {
				for _, c := range tiles.BresenhamLine(start, end, nil) {
					outline(c, c)
				}
			} else {
				ui.Line(a.sceneView.ScreenAt(p), a.sceneView.ScreenAt(q), 1, ui.Theme.Accent)
			}
		default:
			outline(start, start)
		}
	})

}

func (a *App) tileBrushOutline(grid tiles.GridSpec, matrix mathx.Mat3, from, to tiles.CellCoord) {
	ui := a.ctx.UI
	origin := grid.CellToLocal(from)
	last := grid.CellToLocal(to)
	dx, dy := mathx.V2(grid.CellSize.X, 0), mathx.V2(0, grid.CellSize.Y)
	if grid.Projection == tiles.ProjDiamondIso {
		dx = grid.CellSize.Scale(.5)
		dy = mathx.V2(-dx.X, dx.Y)
	}
	points := [4]mathx.Vec2{origin, grid.CellToLocal(tiles.CellCoord{X: to.X, Y: from.Y}).Add(dx), last.Add(dx).Add(dy), grid.CellToLocal(tiles.CellCoord{X: from.X, Y: to.Y}).Add(dy)}
	for j, p := range points {
		ui.Line(a.sceneView.ScreenAt(matrix.Apply(p)), a.sceneView.ScreenAt(matrix.Apply(points[(j+1)%4])), 1, ui.Theme.Accent)
	}
}
