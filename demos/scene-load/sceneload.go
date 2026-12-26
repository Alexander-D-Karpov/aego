package sceneload

import (
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/demos"
	"go.akarpov.ru/aego/demos/internal/app"
	"go.akarpov.ru/aego/demos/internal/pipeline"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render"
	renderhost "go.akarpov.ru/aego/render/host"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/scenedebug"
	"go.akarpov.ru/aego/ui/widgets"
)

const scenePath = "res://scenes/test.aescene"

func init() {
	demos.Register("scene-load", func() demos.Demo { return New() })
}

type Demo struct {
	app.Base
	mod   *renderhost.Module
	scene *scene.Scene
	pipe  *pipeline.Pipeline
	panel *scenedebug.Panel
	err   string
	show  bool
	time  float32
}

func New() *Demo {
	return &Demo{}
}

func (d *Demo) Name() string {
	return "scene-load"
}

func (d *Demo) Module() *renderhost.Module {
	if d.mod == nil {
		d.mod = renderhost.New(render.Options{MaxSprites: 16384})
	}
	return d.mod
}

func (d *Demo) Init(e *engine.Engine) error {
	d.Attach(e, d.Module())
	return d.reload()
}

func (d *Demo) reload() error {
	src, err := d.Engine.VFS().ReadFile(scenePath)
	if err != nil {
		d.err = err.Error()
		return nil
	}
	types, man, err := pipeline.Types()
	if err != nil {
		d.err = err.Error()
		return nil
	}
	res := &stubResolver{region: d.Renderer.White()}
	s, report, err := sceneio.Load(src, scenePath, types, res, sceneio.LoadOptions{KeepIDs: true})
	if err != nil {
		d.err = err.Error()
		return nil
	}
	d.err = ""
	for _, w := range report.Warnings {
		d.Engine.Log().With(log.Game).Warn("scene warning", log.F("msg", w.Msg))
	}
	d.scene = s
	d.pipe = pipeline.New(man)
	d.pipe.Runner.Bind(s, d.Renderer, res)
	d.panel = scenedebug.New(s, res)
	return nil
}

func (d *Demo) Update(dt float64) {
	d.ToggleOverlay()
	in := d.Engine.Input()
	if in.KeyPressed(input.KeyEscape) {
		d.Engine.Quit()
	}
	if in.KeyPressed(input.KeyF5) {
		d.reload()
	}
	if in.KeyPressed(input.KeyF2) {
		d.show = !d.show
	}
	if d.scene == nil {
		return
	}
	d.time += float32(dt)
	if spin := d.scene.Find(d.scene.Root(), "Spinner"); !spin.IsZero() {
		d.scene.SetRotation(spin, d.time)
	}
}

func (d *Demo) Render(float64) {
	if d.pipe != nil {
		d.pipe.Render(d.Engine, d.Renderer)
	}
	d.BeginUI()
	d.DrawOverlay(func(c *core.Context) {
		if d.err != "" {
			widgets.Label(c, "load failed (F5 to retry)")
			widgets.LabelDim(c, d.err)
			return
		}
		st := d.pipe.Runner.Stats()
		widgets.LabelDim(c, "F5 reload, F2 inspector")
		widgets.Labelf(c, "views %d sprites %d missing %d", st.Views, st.Sprites, st.MissingAssets)
		if d.show && d.panel != nil {
			d.panel.Draw(c)
		}
	})
	d.FlushUI()
}
