package settings

import (
	"testing"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
)

type trialApp struct {
	check func()
}

func (a trialApp) Init(*engine.Engine) error { return nil }
func (a trialApp) Shutdown()                 {}
func (a trialApp) FixedUpdate(float64)       {}
func (a trialApp) Update(float64)            {}
func (a trialApp) Render(float64)            {}
func (a trialApp) Event(ev platform.Event) {
	if ev.Kind == platform.EvWindowFocusLost || ev.Kind == platform.EvWindowMinimized {
		a.check()
	}
}

func TestVisibilityRevertsDisplayTrialBeforeDispatch(t *testing.T) {
	hp := headless.New(headless.Options{FrameTime: 1.0 / 60})
	e, err := engine.NewBuilder(engine.Config{Headless: true, ResRoot: t.TempDir(), UserRoot: t.TempDir(), AppID: "trial"}).WithLogger(log.Nop()).WithPlatform(hp).Build()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	s := es.New()
	live := false
	k, err := s.Register(es.Desc{Owner: "screen", ID: "screen.fullscreen", Kind: schema.KindBool, Flags: es.User | es.Confirm, Apply: func(v schema.Value) error { live = v.I != 0; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	s.Freeze()
	s.Start()
	s.SetPersist(func([]byte) error { t.Fatal("persisted a trial"); return nil })
	m := New()
	if err = m.Init(&module.InitContext{Engine: e, Settings: s}); err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	e.MainWorld().Time.SetPaused(true)
	events := 0
	app := trialApp{check: func() {
		events++
		if _, ok := s.Pending(); ok || s.Bool(k) || live || s.Dirty() {
			t.Fatal("event reached app before rollback")
		}
	}}
	start := func() {
		d := s.Edit()
		if d.Set(k, schema.Bool(true)) != nil || d.Apply() != nil || !live {
			t.Fatal("trial did not apply")
		}
	}
	e.Step(app)
	for _, kind := range []platform.EventKind{platform.EvWindowFocusLost, platform.EvWindowMinimized} {
		start()
		hp.Push(platform.Event{Kind: kind})
		if !e.Step(app) {
			t.Fatal("quit")
		}
	}
	if events != 2 {
		t.Fatal(events)
	}
	start()
	m.Shutdown()
	if _, ok := s.Pending(); ok || live || s.Dirty() {
		t.Fatal("trial survived shutdown")
	}
}
