package editor

import (
	"errors"
	"fmt"
	"strings"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

type roleBinding struct {
	doc  document.ID
	node ids.NodeID
}

type shotPreview struct {
	ed          *context.Editor
	owner       *timeline
	source      *document.SceneDocument
	scene       *scene.Scene
	rev, assets uint64
	history     int
	seen        bool
	poses       map[scene.NodeHandle]scene.Transform2D
	props       []previewProperty
	samples     []sequence.Sample
	frame       narrative.FilmFrame
}

type previewProperty struct {
	node  scene.NodeHandle
	typ   schema.TypeID
	field schema.FieldID
	base  schema.Value
}

func (v *timeline) installActions() {
	v.doc.Binding.Close = func() {
		v.takes.close(v)
		v.preview.close(v)
		v.stopSound()
		v.playing = false
		v.drag = nil
		v.copies = nil
	}
	remove := func() error { return v.editClips(clipGesture{rev: v.rev, kind: "delete"}) }
	v.doc.Binding.Actions = map[document.EditAction]func() error{
		document.ActionCopy:   func() error { v.copySelection(); return nil },
		document.ActionCut:    func() error { v.copySelection(); return remove() },
		document.ActionDelete: remove,
		document.ActionPaste:  func() error { return v.paste(v.cursor) },
		document.ActionSelectAll: func() error {
			v.selected = map[string]bool{}
			for _, l := range v.tracks {
				if !enabled(l.node, "locked") {
					for _, c := range l.clips {
						v.selected[c.ID] = true
					}
				}
			}
			return nil
		},
	}
}

func (v *timeline) roleDrop(f *services.Frame, t *lane, area mathx.Rect) {
	pl, ok := f.DnD.Target(f.UI, area, context.KindNodes)
	if !ok {
		return
	}
	p, ok := pl.Data.(context.NodesPayload)
	if !ok || len(p.Nodes) != 1 || v.ed.Docs.InPlay() {
		v.editErr = sequence.ErrOutside
		return
	}
	v.editErr = v.bind(t, roleBinding{p.Doc, p.Nodes[0]})
}

func (v *timeline) bind(t *lane, b roleBinding) error {
	d := v.ed.Docs.Get(b.doc)
	kind := sequence.RoleKind(stringValue(t.node, "kind"))
	if d == nil || v.ed.Docs.InPlay() || !narrative.MatchesRole(d.Scene(), d.Scene().Handle(b.node), kind) {
		return errors.New(i18n.Tr("editor.sequence.bad_binding", "Drop one compatible scene node on the track name."))
	}
	v.preview.close(v)
	if v.actors == nil {
		v.actors = map[string]roleBinding{}
	}
	v.actors[stringValue(t.node, "role")] = b
	return nil
}

func (p *shotPreview) close(v *timeline) {
	if p.owner == v {
		*p = shotPreview{ed: p.ed}
	}
}
func (p *shotPreview) tick() {
	if p.owner == nil {
		return
	}
	if !p.seen || p.current() == nil {
		p.close(p.owner)
	}
	p.seen = false
}
func (p *shotPreview) current() *scene.Scene {
	v := p.owner
	if v == nil || p.ed.Docs == nil || p.ed.Docs.InPlay() || p.source == nil || p.ed.Docs.Get(p.source.ID) != p.source || p.ed.AssetRev != p.assets || !v.doc.Binding.PreviewCurrent(v.rev) || p.source.Scene().Revision() != p.rev || p.source.History.Cursor() != p.history {
		return nil
	}
	return p.scene
}

func (p *shotPreview) open(v *timeline) error {
	p.close(p.owner)
	if v.linkErr != nil {
		return v.linkErr
	}
	d := p.ed.Doc()
	if d == nil || p.ed.Docs.InPlay() || !v.doc.Binding.PreviewCurrent(v.rev) {
		return errors.New(i18n.Tr("editor.sequence.need_scene", "Open a scene and stop Play before previewing."))
	}
	original := d.Scene()
	for _, role := range v.program.Roles() {
		if role.Kind != "shot" && role.Kind != "actor" && role.Kind != "output" {
			continue
		}
		b := v.actors[role.ID]
		if b.node.IsZero() {
			h := original.Child(original.Root(), role.ID)
			b = roleBinding{d.ID, original.ID(h)}
		}
		if b.doc != d.ID || !narrative.MatchesRole(original, original.Handle(b.node), role.Kind) {
			if role.Optional {
				continue
			}
			return errors.New(i18n.Tr("editor.sequence.missing_role", "Drag the node for {role} onto its track name.", i18n.Str("role", role.ID)))
		}
		if v.actors == nil {
			v.actors = map[string]roleBinding{}
		}
		v.actors[role.ID] = b
	}
	sc, report, err := sceneio.Load(d.PreviewBytes(), d.Path, original.Types(), original.Resolver(), sceneio.LoadOptions{KeepIDs: true})
	if err != nil {
		return err
	}
	if len(report.Warnings) > 0 {
		return errors.New(report.Warnings[0].Msg)
	}
	*p = shotPreview{ed: p.ed, owner: v, source: d, scene: sc, rev: original.Revision(), assets: p.ed.AssetRev, history: d.History.Cursor(), seen: true, poses: map[scene.NodeHandle]scene.Transform2D{}}
	if err = p.apply(v); err != nil {
		p.close(v)
	}
	return err
}

func (p *shotPreview) update(v *timeline) {
	if p.owner != v {
		return
	}
	if p.current() == nil {
		p.close(v)
		return
	}
	p.seen = true
	if err := p.apply(v); err != nil {
		p.close(v)
		v.editErr = err
	}
}

func (p *shotPreview) set(h scene.NodeHandle, name, key string, value schema.Value) error {
	sc := p.scene
	td, ok := sc.Registry().ByName(name)
	if !ok {
		return fmt.Errorf("sequence: unknown component %q", name)
	}
	fd, ok := td.Field(key)
	if !ok {
		return fmt.Errorf("sequence: unknown field %q", key)
	}
	base, err := sc.GetProperty(h, td.ID, fd.ID)
	if err != nil {
		return err
	}
	if err = sc.SetProperty(h, td.ID, fd.ID, value); err != nil {
		return err
	}
	p.props = append(p.props, previewProperty{h, td.ID, fd.ID, base})
	return nil
}

func (p *shotPreview) apply(v *timeline) error {
	sc := p.scene
	for h, t := range p.poses {
		sc.SetLocal(h, t)
	}
	clear(p.poses)
	for i := len(p.props) - 1; i >= 0; i-- {
		b := p.props[i]
		if err := sc.SetProperty(b.node, b.typ, b.field, b.base); err != nil {
			return err
		}
	}
	p.props = p.props[:0]
	p.samples = v.program.EvaluateSolo(p.samples, v.cursor, v.solo)
	p.frame.Clear()
	resolve := func(role string) scene.NodeHandle {
		b := v.actors[role]
		if b.doc != p.source.ID || b.node.IsZero() {
			return scene.NodeHandle{}
		}
		return sc.Handle(b.node)
	}
	p.frame.Compose(sc, p.samples, resolve)
	for _, h := range sc.PreOrder() {
		if pose, ok := p.frame.Pose(h); ok {
			p.poses[h] = sc.Local(h)
			sc.SetLocal(h, pose)
		}
		if sp, ok := p.frame.Sprite(h); ok {
			if err := p.previewSprite(h, sp); err != nil {
				return err
			}
		}
	}
	for _, shot := range p.frame.Shots() {
		h := shot.Node
		name := "engine.Camera2D"
		if shot.Virtual {
			name = "camera.VirtualCamera2D"
		}
		if shot.Active != cinematic.Inherit && !shot.Virtual && shot.Weight >= .5 {
			if err := p.set(h, name, "active", schema.Bool(shot.Active == cinematic.On)); err != nil {
				return err
			}
		}
		if shot.Zoom.Coverage > 0 {
			current, err := p.read(h, name, "zoom")
			if err != nil {
				return err
			}
			if err := p.set(h, name, "zoom", schema.Float32(shot.Zoom.Apply(float32(current.F)))); err != nil {
				return err
			}
		}
		if shot.X.Coverage+shot.Y.Coverage+shot.Angle.Coverage > 0 {
			t := sc.Local(h)
			if _, ok := p.poses[h]; !ok {
				p.poses[h] = t
			}
			t.Position, t.Rotation, _ = shot.Apply(t.Position, t.Rotation, 1)
			sc.SetLocal(h, t)
		}
	}
	for _, s := range p.samples {
		if s.Kind != "property" || s.Property == "visible" || s.Property == "alpha" || strings.HasPrefix(strings.TrimPrefix(s.Property, "engine."), "SpriteRenderer.") {
			continue
		}
		h := resolve(s.Role)
		if h.IsZero() {
			continue
		}
		i := strings.LastIndexByte(s.Property, '.')
		if i <= 0 {
			return fmt.Errorf("sequence: property %q needs a component name", s.Property)
		}
		name, key := s.Property[:i], s.Property[i+1:]
		old, err := p.read(h, name, key)
		if err != nil {
			return err
		}
		if err = p.set(h, name, key, schema.Float32(float32(old.F)*(1-s.Weight)+s.Value*s.Weight)); err != nil {
			return err
		}
	}
	sc.UpdateTransforms()
	return nil
}

func (p *shotPreview) read(h scene.NodeHandle, name, key string) (schema.Value, error) {
	td, ok := p.scene.Registry().ByName(name)
	if ok {
		if fd, ok := td.Field(key); ok {
			return p.scene.GetProperty(h, td.ID, fd.ID)
		}
	}
	return schema.Value{}, fmt.Errorf("sequence: unknown channel %s.%s", name, key)
}
func (p *shotPreview) previewSprite(h scene.NodeHandle, b cinematic.Sprite) error {
	const name = "engine.SpriteRenderer"
	if !b.Frame.IsZero() {
		if err := p.set(h, name, "sprite", schema.Asset(b.Frame)); err != nil {
			return err
		}
	}
	if b.Alpha.Coverage+b.Red.Coverage+b.Green.Coverage+b.Blue.Coverage > 0 || b.Visible == cinematic.Off {
		v, err := p.read(h, name, "tint")
		if err != nil {
			return err
		}
		tint := b.Tint(v.C)
		if b.Visible == cinematic.Off {
			tint.A = 0
		}
		if err = p.set(h, name, "tint", schema.Color(tint)); err != nil {
			return err
		}
	}
	if b.Width.Coverage+b.Height.Coverage > 0 {
		v, err := p.read(h, name, "size")
		if err != nil {
			return err
		}
		if err = p.set(h, name, "size", schema.Vec2(b.Size(v.V))); err != nil {
			return err
		}
	}
	if b.FlipX != cinematic.Inherit {
		if err := p.set(h, name, "flipX", schema.Bool(b.FlipX == cinematic.On)); err != nil {
			return err
		}
	}
	if b.FlipY != cinematic.Inherit {
		return p.set(h, name, "flipY", schema.Bool(b.FlipY == cinematic.On))
	}
	return nil
}
