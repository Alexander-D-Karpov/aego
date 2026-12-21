// Command storyreplay plays a reference recording on a sealed export.
package main

import (
	"encoding/json"
	"fmt"
	"runtime"

	"aego/core/log"
	"aego/runtime/player"
	"aego/tests/storyreplay"
)

type request struct {
	Trace    storyreplay.Trace
	FPS      int
	Language string
	Audio    bool
}

func play(cfg player.Config, r request) ([]byte, error) {
	if r.FPS != 30 && r.FPS != 60 && r.FPS != 144 || r.Language != "en" && r.Language != "ru" || len(r.Trace.Tape) == 0 {
		return nil, fmt.Errorf("expected a recording, 30, 60 or 144 FPS and en or ru")
	}
	cfg.FrameTime = 1 / float64(r.FPS)
	cfg.NoProfile, cfg.Seed, cfg.Logger = true, 42, log.Nop()
	p, err := player.Open(cfg)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	p.Engine.SetFrameLimit(0)
	var draws, instances uint64
	s := storyreplay.Session{Engine: p.Engine, Scene: p.Scene, Scripts: p.Scripts, Step: func() bool {
		ok := p.Step()
		draws += uint64(p.Engine.Stats().DrawCalls)
		instances += uint64(p.Renderer.Stats().Instances)
		yieldFrame()
		return ok
	}}
	out, err := s.Run(r.FPS, r.Language, r.Audio, &r.Trace)
	if err != nil {
		return nil, err
	}
	if out.Renderer == "" || out.Renderer == "null" || instances == 0 || draws == 0 && out.Renderer != "Canvas 2D" {
		return nil, fmt.Errorf("renderer %q, instances %d, draws %d", out.Renderer, instances, draws)
	}
	return json.Marshal(struct {
		*storyreplay.Observation
		Draws, Instances uint64
		OS, Arch         string
	}{out, draws, instances, runtime.GOOS, runtime.GOARCH})
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	run()
}
