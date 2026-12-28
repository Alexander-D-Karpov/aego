package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/view"
	"image"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine/recorder"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/gameplay"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/sdk"
)

const maxRunLog = 200

func AgentRunner(mods ...sdk.Module) agent.Runner {
	return func(p *project.Project, r agent.RunRequest) (agent.RunReport, error) {
		var buf bytes.Buffer
		lg := log.New(log.NewTextSink(&buf))
		lg.SetLevel(log.Warn)
		frames, seed := r.Frames, r.Seed
		if frames <= 0 {
			frames = 120
		}
		if seed == 0 {
			seed = 1
		}
		if r.ClipFrames < 0 || r.ClipFrames > 180 || r.ClipFrames > frames {
			return agent.RunReport{}, errors.New("clip exceeds run budget")
		}
		capture := len(r.Shots) > 0 || r.ClipFrames > 0
		if r.Scenario != "" {
			if r.UI != "" || r.Media || capture || r.Input != "" || len(r.Asserts)+len(r.Watch) != 0 || r.Scene != "" || r.Camera != "" || r.Seed != 0 {
				return agent.RunReport{}, errors.New("scenario defines its own scene, input and assertions")
			}
			res, err := RunScenario(p, r.Scenario, frames, false, mods...)
			data, e := json.Marshal(res)
			if e != nil {
				return agent.RunReport{}, e
			}
			rep := agent.RunReport{Scenario: data, Frames: res.Frames, Hash: res.Hash}
			if err != nil {
				rep.Error = err.Error()
			}
			return rep, nil
		}
		if r.UI != "" {
			if r.Media || capture || r.Input != "" || len(r.Shots)+len(r.Asserts)+len(r.Watch) != 0 || r.Scene != "" || r.Camera != "" {
				return agent.RunReport{}, fmt.Errorf("use a standalone UI fixture with a frame budget")
			}
			res, err := runNamedUI(p, r.UI, frames, mods...)
			data, _ := json.Marshal(res)
			rep := agent.RunReport{UI: data, Frames: res.Frames}
			if err != nil {
				rep.Error = err.Error()
			}
			return rep, nil
		}
		steps, err := parseInput(r.Input)
		if err != nil {
			return agent.RunReport{}, err
		}
		checks, err := parseChecks(r.Asserts)
		if err != nil {
			return agent.RunReport{}, err
		}
		if len(r.Shots) > maxShots {
			return agent.RunReport{}, errors.New("at most " + strconv.Itoa(maxShots) + " screenshots a run")
		}
		cfg := Config{Headless: true, FrameTime: defaultDetStep, Seed: seed, ScenePath: r.Scene, Logger: lg, NoProfile: true, SharedIndex: true}
		if capture {
			cfg.Headless, cfg.Hidden = false, true
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
		}
		a, err := Open(p, cfg, mods...)
		if err != nil {
			if capture {
				err = fmt.Errorf("%w; screenshots need xvfb-run or a display; run without shot or install xvfb", err)
			}
			return agent.RunReport{Log: logLines(buf.String())}, err
		}
		rep := agent.RunReport{}
		driver := a.Driver()
		tracks := watch(a, r.Watch)
		var feed *injector
		if len(steps) > 0 {
			svc := input.Of(a.Engine.MainWorld())
			if svc == nil {
				a.Close()
				return rep, errors.New("this game has no input module to press actions with")
			}
			for _, st := range steps {
				if !svc.Has(st.action) {
					a.Close()
					return rep, errors.New("the project has no input action " + st.action)
				}
			}
			feed = &injector{steps: steps, svc: svc}
		}
		doc := mutate.Wrap(a.Scene, "run", false, mutate.Env{})
		if r.Camera != "" {
			if !capture {
				a.Close()
				return rep, errors.New("camera requires at least one requested shot")
			}
			h, err := doc.Node(r.Camera)
			if err != nil {
				a.Close()
				return rep, err
			}
			a.Runner.SelectCaptureView(a.Runner.ViewID(a.Scene.ID(h)))
		}
		sample := func() {
			for i := range tracks {
				if !tracks[i].h.IsZero() && a.Scene.IsAlive(tracks[i].h) {
					p := a.Scene.WorldPosition(tracks[i].h)
					tracks[i].Frames = append(tracks[i].Frames, rep.Frames)
					tracks[i].At = append(tracks[i].At, [2]float32{p.X, p.Y})
				}
			}
		}
		name := strings.TrimSuffix(filepath.Base(r.Scene), filepath.Ext(r.Scene))
		if name == "" || name == "." {
			name = "main"
		}
		name += "-s" + strconv.FormatUint(seed, 10)
		sample()
		for _, c := range checks {
			c.run(doc, 0)
		}
		var clip runClip
		defer clip.abort()
		for rep.Frames < frames {
			if feed != nil {
				if err := feed.frame(rep.Frames); err != nil {
					rep.Error = err.Error()
					break
				}
			}
			var img *image.RGBA
			var capErr error
			shoot := slices.Contains(r.Shots, rep.Frames+1)
			record := rep.Frames >= frames-r.ClipFrames
			if shoot || record {
				a.Engine.CaptureFrame(func(got *image.RGBA, e error) { img, capErr = got, e })
			}
			if !a.Engine.Step(driver) {
				rep.Error = "the game stopped at frame " + strconv.Itoa(rep.Frames+1)
				if err := a.Engine.Err(); err != nil {
					rep.Error += ": " + err.Error()
				}
				break
			}
			rep.Frames++
			if record {
				if capErr != nil {
					a.Close()
					return rep, capErr
				}
				if err := clip.frame(p.Root, img, rep.Frames); err != nil {
					a.Close()
					return rep, err
				}
			}
			if shoot {
				if r.Camera != "" && len(a.Runner.Views()) == 0 {
					a.Close()
					return rep, fmt.Errorf("%s did not render a view at frame %d", r.Camera, rep.Frames)
				}
				shot := takeShot(p.Root, name, rep.Frames, r.ShotWidth, img, capErr)
				shot.ViewSignature = captureViewSignature(a.Runner.Views())
				rep.Shots = append(rep.Shots, shot)
			}
			for _, c := range checks {
				c.run(doc, rep.Frames)
			}
			if rep.Frames%max(1, frames/4) == 0 || rep.Frames == frames {
				sample()
			}
		}
		for _, c := range checks {
			rep.Checks = append(rep.Checks, c.finish(rep.Frames))
		}
		for _, t := range tracks {
			rep.Tracks = append(rep.Tracks, t.Track)
		}
		sum, _, _ := WorldHash(a.Engine.MainWorld(), rewind.NewHasher())
		rep.Hash = hex.EncodeToString(sum[:])
		rep.Counters = counters(a)
		if r.Media {
			rep.Media, err = mediaReport(a)
		}
		a.Close()
		if err != nil {
			return rep, err
		}
		if r.ClipFrames > 0 && rep.Error == "" {
			rep.Clip, err = clip.finish()
			if err != nil {
				return rep, err
			}
		}
		rep.Log = logLines(buf.String())
		return rep, nil
	}
}

func logLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	if len(out) > maxRunLog {
		out = append(out[:maxRunLog], "…")
	}
	return out
}

// counters sums what the modules counted during the run, for scene run and run_headless.
func counters(a *App) map[string]uint64 {
	out := map[string]uint64{}
	w := a.Engine.MainWorld()
	if s := gameplay.Of(w); s != nil {
		st := s.Stats()
		out["gameplay.steps"], out["gameplay.casts"], out["gameplay.hits"] = st.Steps, st.Casts, st.Hits
		out["gameplay.deaths"], out["gameplay.respawns"], out["gameplay.pickups"] = st.Deaths, st.Respawns, st.Pickups
	}
	if c := camera.Of(w); c != nil {
		c.Outputs(func(camera.OutputInfo) { out["camera.outputs"]++ })
	}
	if m := audio.ModuleOf(a.Engine); m != nil {
		c, st := m.Counts(), m.Stats()
		out["audio.finished"], out["audio.stolen"], out["audio.rejected"], out["audio.starved"] = c.Finished, c.Stolen, c.Rejected, c.Starved
		out["audio.underruns"] = st.Underruns
	}
	if r := w.Recorder; r != nil {
		counts := r.Counts()
		out["events.audio"], out["events.gameplay"] = counts[recorder.Audio], counts[recorder.Gameplay]
	}
	return out
}

type track struct {
	agent.Track
	h scene.NodeHandle
}

// watch finds the watched nodes in the running scene, by path from the root or #id.
func watch(a *App, paths []string) []track {
	out := make([]track, 0, len(paths))
	for _, p := range paths {
		t := track{Track: agent.Track{Node: p}}
		s := a.Scene
		if hex, ok := strings.CutPrefix(p, "#"); ok {
			if id, err := ids.ParseNodeID(hex); err == nil {
				t.h = s.Handle(id)
			}
		} else {
			t.h = s.Find(s.Root(), strings.TrimPrefix(strings.TrimPrefix(p, "/"), "Root/"))
		}
		if t.h.IsZero() || !s.IsAlive(t.h) {
			t.Error = "no node " + p + " in the running scene"
		}
		out = append(out, t)
	}
	return out
}

// takeShot keeps a captured frame, or says why there is none.
func takeShot(root, name string, frame, width int, img *image.RGBA, err error) agent.Shot {
	switch {
	case err != nil:
		return agent.Shot{Frame: frame, Error: err.Error()}
	case img == nil:
		return agent.Shot{Frame: frame, Error: "no frame was drawn; screenshots need xvfb-run or a display; run without shot or install xvfb"}
	}
	if width <= 0 {
		width = shotWidth
	}
	s, err := shot(root, name, frame, width, img)
	if err != nil {
		s.Error = err.Error()
	}
	return s
}

func captureViewSignature(views []view.View) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, v := range views {
		v.ID.Scope = 0
		v.OutputID.Scope = 0
		v.Target = gpu.TextureHandle{}
		v.DepthTarget = gpu.TextureHandle{}
		_ = enc.Encode(v)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
