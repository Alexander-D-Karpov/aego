//go:build !js

package editor

import (
	"context"
	"errors"
	"fmt"
	"image"
	"maps"
	"path/filepath"
	"sync/atomic"
	"time"

	"go.akarpov.ru/aego/contracts/cinematic"
	media "go.akarpov.ru/aego/core/mediatime"
	files "go.akarpov.ru/aego/editor/core/capture"
	ed "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/recording"
	"go.akarpov.ru/aego/render/rt"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
)

// takeJob owns the private render world. Only the editor thread touches assets, scene and GPU.
type takeJob struct {
	view     *timeline
	snapshot *timeline
	preview  shotPreview
	world    *engine.World
	renderer *frame.Runner
	layers   ed.SequenceLayers
	pool     *rt.Pool
	target   *rt.Target
	worker   *takeEncoder
	cancel   context.CancelFunc
	path     string
	frame    *takePicture
	last     media.Tick
}

type takeFlag struct {
	key    string
	actor  roleBinding
	invert bool
}

type takeOptions struct {
	flags                 []takeFlag
	allViews              bool
	plan                  capture.Plan
	frames, hud, captions bool
	directory, language   string
	route                 sequence.Route
	facts                 map[string]aetext.Value
	actors                map[string]roleBinding
}

type takePicture struct {
	at       media.Tick
	dst      *image.RGBA
	images   []ed.SequenceImage
	titles   []string
	flags    []bool
	done     chan error
	rendered bool
}

type takeEncoder struct {
	options takeOptions
	cut     *sequence.Rehearsal
	media   *takeMedia
	samples []sequence.Sample
	roots   map[string]scene.NodeHandle
	frame   chan *takePicture
	finish  chan error
	count   atomic.Int32
}

func registerTakes(r *ext.Registry, e *ed.Editor) {
	r.Tick(func() {
		if job, ok := e.SequenceCapture.(*takeJob); ok {
			job.pump()
		}
	})
}

func (v *timeline) startTake(options takeOptions) (err error) {
	e := v.ed
	if e.SequenceCapture != nil || e.Engine == nil || e.Renderer == nil || e.Loader == nil || v.program == nil || v.linkErr != nil || options.plan.Frames() == 0 {
		return sequence.ErrState
	}
	cfg := options.plan.Config()
	if cfg.Out > v.program.Duration() {
		return capture.ErrRange
	}
	cut, err := v.program.Rehearse(options.facts, options.route)
	if err != nil {
		return err
	}
	// Resolve gates through the last included tick before creating a file or a render target.
	if _, err = cut.Seek(context.Background(), cfg.Out-1); err != nil {
		return err
	}
	if _, err = cut.Seek(context.Background(), cfg.In); err != nil {
		return err
	}
	v.stopSound()
	v.playing = false
	snap := &timeline{doc: v.doc, ed: e, rev: v.rev, program: v.program, actors: maps.Clone(options.actors), cursor: cfg.In}
	j := &takeJob{view: v, snapshot: snap, preview: shotPreview{ed: e}, last: cfg.In}
	if err = j.preview.open(snap); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			j.release()
		}
	}()
	sc := j.preview.scene
	j.world = engine.NewWorld("sequence export")
	j.renderer = frame.New()
	j.renderer.Bind(sc, e.Renderer, sc.Resolver())
	j.world.SetService(frame.ServiceID, j.renderer)
	j.world.SetService(scene.ServiceID, sc)
	if e.SequenceLayers == nil {
		return errors.New("sequence: Game UI preview is unavailable")
	}
	j.layers, err = e.SequenceLayers(j.world, sc, options.language, options.hud)
	if err != nil {
		return err
	}
	src, err := bindMedia(v.program, v.doc.Asset, e.Loader, j.layers.Media, cfg.Format.Channels > 0)
	if err != nil {
		return err
	}
	worker := &takeEncoder{options: options, cut: cut, media: src, frame: make(chan *takePicture), finish: make(chan error, 1), roots: map[string]scene.NodeHandle{}}
	for _, role := range v.program.Roles() {
		if role.Kind != "screen" {
			continue
		}
		b := snap.actors[role.ID]
		h := sc.Child(sc.Root(), role.ID)
		if b.doc == j.preview.source.ID && !b.node.IsZero() {
			h = sc.Handle(b.node)
		}
		worker.roots[role.ID] = h
	}
	j.pool = rt.New(e.Engine.GPU(), gpu.TexSRGBA8, "sequence.offline")
	j.target, err = j.pool.Acquire(cfg.Format.Width, cfg.Format.Height, true)
	if err != nil {
		return err
	}
	dir := options.directory
	if dir == "" {
		dir, err = files.Prepare(e.Project.Root)
		if err != nil {
			return err
		}
	}
	name := "sequence-" + time.Now().Format("20060102-150405.000000000")
	if !options.frames {
		name += ".mkv"
	}
	j.path = filepath.Join(dir, name)
	ctx, stop := context.WithCancel(context.Background())
	j.cancel = stop
	j.worker = worker
	e.SequenceCapture = j
	go worker.run(ctx, j.path)
	return nil
}

func (w *takeEncoder) run(ctx context.Context, path string) {
	publish := recording.ExportMovie
	if w.options.frames {
		publish = recording.ExportFrames
	}
	err := publish(ctx, path, w.options.plan, w, func(progress capture.Progress) { w.count.Store(int32(progress.Frames)) })
	w.finish <- errors.Join(err, w.media.close())
}

// Render waits for the owner to finish readback before returning the buffers to the encoder.
func (w *takeEncoder) Render(ctx context.Context, row capture.Frame, dst *image.RGBA, pcm []int16) error {
	if _, err := w.cut.Seek(ctx, row.At); err != nil {
		return err
	}
	if len(pcm) > 0 {
		if err := w.media.mix(ctx, w.options.plan.Config().Format.Rate, row.FirstSample, pcm); err != nil {
			return err
		}
	}
	f := &takePicture{at: row.At, dst: dst, done: make(chan error, 1)}
	for _, flag := range w.options.flags {
		val, ok := w.cut.Global(flag.key)
		if ok && val.Kind != aetext.VBool {
			return fmt.Errorf("sequence: expected boolean %s", flag.key)
		}
		f.flags = append(f.flags, val.Bool != flag.invert)
	}
	w.samples = w.media.program.Evaluate(w.samples, row.At)
	for _, v := range w.samples {
		switch v.Kind {
		case "subtitle":
			if w.options.captions {
				f.titles = append(f.titles, v.Key)
			}
		case "video":
			root := w.roots[v.Role]
			if root.IsZero() {
				return fmt.Errorf("sequence: missing screen binding %q", v.Role)
			}
			if len(f.images) >= 4 {
				return errors.New("sequence: too many active movies")
			}
			img, err := w.media.picture(ctx, v)
			if err != nil {
				return err
			}
			f.images = append(f.images, ed.SequenceImage{Root: root, Element: v.Property, Frame: img, Weight: v.Weight})
		}
	}
	for _, s := range w.media.sources {
		if s.picture == nil {
			continue
		}
		active := false
		for _, v := range f.images {
			if v.Frame == s.picture {
				active = true
				break
			}
		}
		if !active {
			s.picture = nil
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case w.frame <- f:
	}
	return <-f.done
}

func (j *takeJob) pump() {
	if j.frame != nil {
		return
	}
	select {
	case err := <-j.worker.finish:
		j.cancel()
		j.release()
		if err == nil {
			j.view.takes.saved = j.path
			j.view.ed.Notify(ed.LevelInfo, i18n.Note("editor.shell.saved_rel", "Saved {rel}", i18n.Str("rel", j.path)))
		} else if !errors.Is(err, context.Canceled) {
			j.view.editErr = err
			j.view.ed.Notify(ed.LevelError, err.Error())
		}
	case f := <-j.worker.frame:
		j.frame = f
		j.view.ed.OnRenderAfterViews(func() {
			if j.frame != f {
				return
			}
			defer func() {
				if p := recover(); p != nil {
					j.respond(fmt.Errorf("sequence: render failed: %v", p))
				}
			}()
			if err := j.render(f); err != nil {
				j.respond(err)
				return
			}
			f.rendered = true
		})
	default:
	}
}

func (j *takeJob) render(f *takePicture) error {
	if j.preview.current() == nil {
		return sequence.ErrStale
	}
	sc := j.preview.scene
	for i, b := range j.worker.options.flags {
		sc.SetEnabled(sc.Handle(b.actor.node), f.flags[i])
	}
	j.snapshot.cursor = f.at
	if err := j.preview.apply(j.snapshot); err != nil {
		return err
	}
	if !j.worker.options.allViews {
		if err := j.isolateShots(); err != nil {
			return err
		}
	}
	j.renderer.SetPooledTarget(j.target)
	e := j.view.ed.Engine
	e.RunPhase(j.world, engine.PhaseRenderPrepare, engine.ScopeEditor, 0, 0)
	e.RunPhase(j.world, engine.PhaseRender, engine.ScopeEditor, 0, 0)
	if len(j.renderer.Views()) == 0 {
		return errors.New("sequence: missing active camera")
	}
	dt := float32(float64(f.at-j.last) / float64(media.Second))
	j.last = f.at
	return j.layers.Draw(f.images, f.titles, dt)
}
func (j *takeJob) isolateShots() error {
	var chosen []scene.NodeHandle
	for _, shot := range j.preview.frame.Shots() {
		if !shot.Virtual && shot.Active == cinematic.On && shot.Weight >= .5 {
			chosen = append(chosen, shot.Node)
		}
	}
	if len(chosen) == 0 {
		return nil
	}
	sc := j.preview.scene
	td, ok := sc.Registry().ByName("engine.Camera2D")
	if !ok {
		return sequence.ErrState
	}
	for _, h := range sc.PreOrder() {
		if _, ok := sc.GetByType(h, td.ID); !ok {
			continue
		}
		include := false
		for _, cam := range chosen {
			if h == cam {
				include = true
				break
			}
		}
		if !include {
			if err := j.preview.set(h, "engine.Camera2D", "active", schema.Bool(false)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (j *takeJob) FrameFinished() {
	if f := j.frame; f != nil {
		if !f.rendered {
			j.respond(errors.New("sequence: frame was not submitted"))
			return
		}
		j.respond(j.view.ed.Engine.GPU().ReadPixels(j.target.Texture, 0, 0, j.target.W, j.target.H, f.dst.Pix))
	}
}

func (j *takeJob) respond(err error) {
	if f := j.frame; f != nil {
		j.frame = nil
		f.done <- err
	}
}

func (j *takeJob) Close() {
	if j.worker == nil {
		return
	}
	j.cancel()
	j.respond(context.Canceled)
	<-j.worker.finish
	j.release()
}

func (j *takeJob) release() {
	e := j.view.ed
	if e.SequenceCapture == j {
		e.SequenceCapture = nil
	}
	if j.layers != nil {
		j.layers.Close()
	}
	if j.renderer != nil {
		for _, v := range j.renderer.Views() {
			_ = e.Renderer.ReleaseLightingView(v.ID, v.OutputID)
		}
		j.renderer.Close()
	}
	if j.pool != nil {
		if j.target != nil {
			j.pool.Release(j.target)
		}
		j.pool.Close()
	}
	j.preview.close(j.snapshot)
	j.worker = nil
}
