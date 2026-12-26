// Command storyreplay plays a reference recording on a sealed export.
package main

import (
	"encoding/json"
	"fmt"
	"runtime"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/sdk"
	"go.akarpov.ru/aego/tests/storyreplay"
)

type playerStats struct {
	Draws, Instances uint64
	OS, Arch         string
}
type request struct {
	Trace    storyreplay.Trace
	FPS      int
	Language string
	Audio    bool
	Route    string
	Movie    bool
}

func play(cfg player.Config, r request) ([]byte, error) {
	if r.Language != "en" && r.Language != "ru" {
		return nil, fmt.Errorf("expected en or ru")
	}
	if r.Movie {
		if r.FPS != 30 || !r.Audio {
			return nil, fmt.Errorf("recording needs stereo and 30 fps")
		}
	} else if r.Route == "" {
		if len(r.Trace.Tape) == 0 || r.FPS != 30 && r.FPS != 60 && r.FPS != 144 {
			return nil, fmt.Errorf("expected a recording at 30, 60 or 144 FPS")
		}
	} else if r.FPS != 60 || !r.Audio {
		return nil, fmt.Errorf("crew routes require 60 FPS and sound")
	}
	cfg.FrameTime = 1 / float64(r.FPS)
	cfg.NoProfile, cfg.Seed, cfg.Logger = true, 42, log.Nop()
	var mods []module.Module
	input := new(storyreplay.CrewInput)
	if r.Route != "" {
		mods = append(mods, sdk.Adapt(input))
	}
	p, err := player.Open(cfg, mods...)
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
	if r.Movie {
		for range 3 {
			if !s.Step() {
				return nil, fmt.Errorf("closed before movie recording")
			}
		}
		return recordClock(p.Engine.GPU(), playerStats{draws, instances, runtime.GOOS, runtime.GOARCH})
	}
	var observation *storyreplay.Observation
	var crew *storyreplay.CrewResult
	var renderer string
	if r.Route != "" {
		out, err := s.Crew(input, p.Loader, r.Language, r.Route)
		if err != nil {
			return nil, err
		}
		renderer = out.Renderer
		crew = &out
	} else {
		out, err := s.Run(r.FPS, r.Language, r.Audio, &r.Trace)
		if err != nil {
			return nil, err
		}
		renderer = out.Renderer
		observation = out
	}
	if renderer == "" || renderer == "null" || instances == 0 || draws == 0 && renderer != "Canvas 2D" {
		return nil, fmt.Errorf("renderer %q, instances %d, draws %d", renderer, instances, draws)
	}
	stats := playerStats{draws, instances, runtime.GOOS, runtime.GOARCH}
	if crew != nil {
		return json.Marshal(struct {
			*storyreplay.CrewResult
			playerStats
		}{crew, stats})
	}
	return json.Marshal(struct {
		*storyreplay.Observation
		playerStats
	}{observation, stats})
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	run()
}
