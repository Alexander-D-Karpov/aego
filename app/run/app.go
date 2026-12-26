package run

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
)

type sceneApp struct {
	app      *App
	unsub    func()
	reloads  int
	lastKind asset.ArtifactKind
}

func (s *sceneApp) Init(*engine.Engine) error {
	s.unsub = s.app.Loader.Subscribe(func(r asset.Reloaded) {
		s.reloads++
		s.lastKind = r.Kind
		switch {
		case r.Kind == asset.ArtScene && r.ID == s.app.sceneID:
			if err := s.app.LoadScene(r.ID); err != nil {
				s.app.log.Error("scene reload failed", log.F("err", err.Error()))
			}
		case r.Kind == asset.ArtScript:
			s.app.hotReload()
		}
	})
	return nil
}

func (s *sceneApp) Event(platform.Event) {}

func (s *sceneApp) FixedUpdate(float64) {}

func (s *sceneApp) Update(float64) {}

func (s *sceneApp) Render(float64) {}

func (s *sceneApp) Shutdown() {
	if s.unsub != nil {
		s.unsub()
		s.unsub = nil
	}
}

func (s *sceneApp) Reloads() int {
	return s.reloads
}

func (a *App) SceneID() ids.AssetID {
	return a.sceneID
}

func (a *App) LoadScene(id ids.AssetID) error {
	if id.IsZero() {
		return errs.New(errs.AssetNotFound, "the save names no scene")
	}
	if err := a.loadScene(a.Types, id, ""); err != nil {
		return err
	}
	a.sceneID = id
	next := a.Scene
	if a.unrec != nil {
		a.unrec()
	}
	a.unrec = frame.Record(next, a.Engine.MainWorld().Recorder)
	a.Runner.Bind(next, a.Renderer, a.Loader)
	a.Engine.SetService(scene.ServiceID, next)
	if err := a.Scripts.Instantiate(next); err != nil {
		a.log.Error("scripts could not start on the reloaded scene", log.F("err", err.Error()))
	}
	if err := a.attach(); err != nil {
		return err
	}
	a.log.Info("scene reloaded")
	return nil
}
