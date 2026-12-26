package editor

import (
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/particles"
	"go.akarpov.ru/aego/modules/particles/editor/controls"
	"go.akarpov.ru/aego/scene"
)

type previewControls interface {
	controls(*context.Editor, ids.NodeID)
}

func desktopInspector(td *schema.TypeDescriptor, picker *drawingPicker) *controls.Inspector {
	ins := controls.NewInspector(td)
	ins.Drawing = func(ctx *context.Editor, node ids.NodeID) {
		d := ctx.Doc()
		picker.draw(ctx, func(source *document.AssetDocument) error { return assignSceneDrawing(ctx, d, node, td, source) })
	}
	return ins
}

func registerInspector(r *ext.Registry, p previewControls) error {
	td, ok := r.Schema().ByName(particles.NameSystem)
	if !ok {
		return fmt.Errorf("%s is not registered", particles.NameSystem)
	}
	ins := desktopInspector(td, &drawingPicker{})
	ins.Preview = p.controls
	if err := r.Inspector(particles.NameSystem, ins); err != nil {
		return err
	}
	return r.Gizmo(particles.NameSystem, &shapeGizmo{td: td})
}
func assignSceneDrawing(ed *context.Editor, d *document.SceneDocument, node ids.NodeID, td *schema.TypeDescriptor, source *document.AssetDocument) error {
	if ed == nil || ed.Docs == nil || ed.Selection == nil || d == nil || td == nil || ed.Doc() != d || d.IsPlay() {
		return fmt.Errorf("%s", i18n.Tr("editor.particles.scene_changed", "The selected particle system is no longer editable."))
	}
	selection := ed.Selected()
	if len(selection) != 1 || selection[0] != node {
		return fmt.Errorf("%s", i18n.Tr("editor.particles.scene_changed", "The selected particle system is no longer editable."))
	}
	sc := d.Scene()
	h := sc.Handle(node)
	component, ok := scene.Get[particles.ParticleSystem2D](sc, h)
	if !ok || !sc.IsAlive(h) {
		return fmt.Errorf("%s", i18n.Tr("editor.particles.scene_changed", "The selected particle system is no longer editable."))
	}
	revision, selectionRevision := sc.Revision(), ed.Selection.Revision()
	frames, err := prepareDrawingFrames(ed, source)
	if err != nil {
		return err
	}
	candidate := *component
	candidate.Frames = make([]asset.Ref[asset.Texture], len(frames.ids))
	values := make([]schema.Value, len(frames.ids))
	for i, id := range frames.ids {
		candidate.Frames[i] = asset.NewRef[asset.Texture](id)
		values[i] = schema.Asset(id)
	}
	if len(values) > 1 && candidate.FrameFPS == 0 {
		candidate.FrameFPS = 12
	}
	if err := candidate.Validate(); err != nil {
		return err
	}
	if err := particles.CheckResources(&candidate, resolver(ed)); err != nil {
		return err
	}
	framesField, ok := td.Field("frames")
	if !ok {
		return fmt.Errorf("particle frames field is unavailable")
	}
	fpsField, ok := td.Field("frameFPS")
	if !ok {
		return fmt.Errorf("particle frame FPS field is unavailable")
	}
	if ed.Doc() != d || d.IsPlay() || d.Scene() != sc || sc.Revision() != revision || ed.Selection.Revision() != selectionRevision || !frames.current() {
		return fmt.Errorf("%s", i18n.Tr("editor.particles.scene_changed", "The selected particle system is no longer editable."))
	}
	tx := d.History.Begin(i18n.Tr("editor.particles.drawing_assign", "Use drawing frames"))
	if candidate.FrameFPS != component.FrameFPS {
		if err := d.Props.Set(tx, []ids.NodeID{node}, td.ID, fpsField.ID, schema.Float32(candidate.FrameFPS)); err != nil {
			tx.Abort()
			return err
		}
	}
	if err := d.Props.Set(tx, []ids.NodeID{node}, td.ID, framesField.ID, schema.List(values...)); err != nil {
		tx.Abort()
		return err
	}
	tx.Commit()
	return nil
}
