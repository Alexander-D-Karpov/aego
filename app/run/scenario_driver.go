package run

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"runtime"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine/recorder"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/sdk"
)

func RunScenario(p *project.Project, id string, budget int, render bool, mods ...sdk.Module) (ScenarioResult, error) {
	return runScenario(p, id, budget, render, "", mods...)
}

func runScenario(p *project.Project, id string, budget int, render bool, accept string, mods ...sdk.Module) (ScenarioResult, error) {
	return playScenario(p, id, budget, scenarioOptions{render: render, accept: accept}, mods...)
}

type scenarioOptions struct {
	render    bool
	accept    string
	capture   *profileCapture
	movie     *MovieRange
	debug     *scenarioDebug
	replay    *summary.Scenario
	recording []byte
	review    bool
}

func playScenario(p *project.Project, id string, budget int, opt scenarioOptions, mods ...sdk.Module) (ScenarioResult, error) {
	capture, movie := opt.capture, opt.movie
	report := ScenarioResult{ID: id, Line: 1}
	raw, err := readFixture(p, "scenarios", id, ".scenario.json")
	if err == nil {
		var plan Scenario
		plan, err = parsePlan(raw, &report)
		if err == nil && opt.replay != nil && (plan.Input == nil || opt.replay.Fixture != fmt.Sprintf("%x", sha256.Sum256(raw))) {
			err = errors.New("scenario has changed since this report")
		}
		if err == nil && plan.Input != nil {
			opt.recording, err = plan.readRecording(p, opt.recording)
		}
		if err == nil && movie != nil {
			plan.Movie = movie
			err = plan.validateMovie()
		}
		if err == nil {
			plan.accept = opt.accept
			if capture != nil {
				capture.fixture = fmt.Sprintf("%x", sha256.Sum256(raw))
				capture.scene = plan.Scene
			}
			err = plan.play(p, &report, budget, opt, mods...)
			if opt.review && len(opt.recording) > 0 && report.Frames > 0 {
				report.review = reviewScenario(raw, opt.recording, report, err != nil)
			}
		}
	}
	if err != nil {
		report.Error = err.Error()
	}
	return report, err
}

func (plan Scenario) play(p *project.Project, r *ScenarioResult, budget int, opt scenarioOptions, mods ...sdk.Module) error {
	render, capture := opt.render, opt.capture
	seed, err := plan.identity(p.Module, r.ID)
	if err != nil {
		return err
	}
	if budget < 1 || budget > maxScenarioFrames {
		return errors.New("invalid scenario frame limit")
	}
	r.Seed = plan.Seed
	scene, err := fixtureScene(p, plan.Scene)
	if err != nil {
		return err
	}
	if plan.Movie != nil && (!render || plan.Movie.Last > budget) {
		return errors.New("movie needs --render and a frame budget covering the selected range")
	}
	ui := false
	if render && (p.Window.Width <= 0 || p.Window.Height <= 0 || p.Window.Width > 8192 || p.Window.Height > 8192 || p.Window.Width*p.Window.Height > 1<<24) {
		return errors.New("scenario frame exceeds renderer budget")
	}
	for i, s := range plan.Steps {
		if s.UI != nil {
			ui = true
		}
		if s.Capture != "" && !render {
			r.Line, r.Step, r.Phase = plan.lines[i], i+1, s.Phase
			return errors.New("scenario requires rendering for capture")
		}
	}
	if render {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
	}
	a, err := Open(p, Config{offlineAudio: plan.Movie != nil, scriptSymbols: capture != nil || opt.debug != nil, Headless: !render, Hidden: render, frameJobs: true, Logger: log.Nop(), NoProfile: true, Seed: seed, ScenePath: scene, FrameTime: 1 / float64(plan.FixedHz), SharedIndex: true}, mods...)
	if err != nil {
		return err
	}
	defer a.Close()
	if capture != nil {
		if err := capture.attach(a); err != nil {
			return err
		}
		defer capture.detach()
	}
	if render {
		m := a.Engine.Metrics()
		if m.PixelW <= 0 || m.PixelH <= 0 || m.PixelW > 8192 || m.PixelH > 8192 || m.PixelW*m.PixelH > 1<<24 {
			return errors.New("actual backbuffer exceeds scenario budget")
		}
		for i, s := range plan.Steps {
			if s.Golden != nil {
				if _, _, _, err := s.Golden.validate(image.Rect(0, 0, m.PixelW, m.PixelH)); err != nil {
					r.Line, r.Step, r.Phase = plan.lines[i], i+1, s.Phase
					return err
				}
			}
		}
	}
	w := a.Engine.MainWorld()
	if w.Time.FixedDelta() != 1/float64(plan.FixedHz) {
		return errors.New("fixedHz differs from project physics step")
	}
	for _, name := range plan.Modules {
		found := false
		for _, m := range a.Modules.Modules {
			if m.ID == name {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("missing module %q", name)
		}
	}
	svc := input.Of(w)
	if tape := plan.Input; tape != nil {
		if svc == nil {
			return errors.New("expected input service")
		}
		meta, err := svc.Replay(opt.recording)
		if err != nil {
			return err
		}
		defer svc.StopReplay()
		if meta.Project != tape.Project || meta.Seed != seed || meta.FixedHz != float64(plan.FixedHz) {
			return errors.New("scenario recording identity, seed or tick rate mismatch")
		}
	}
	for i, s := range plan.Steps {
		if s.Action != "" && (svc == nil || !svc.Has(s.Action) || s.Player > svc.Players()) {
			r.Line, r.Step, r.Phase = plan.lines[i], i+1, s.Phase
			return fmt.Errorf("step %d: unknown action %q or player %d", i+1, s.Action, s.Player)
		}
	}
	a.Engine.SetService(persistence.StoreID, save.NewMemoryStore())
	a.Engine.SetLockstep(true)
	d := scenarioDriver{a: a, budget: min(budget, plan.MaxFrames), accept: plan.accept, r: r, steps: plan.Steps, lines: plan.lines, signals: map[string]int{}}
	if plan.Movie != nil {
		rec, err := newScenarioMovie(a, plan.Movie)
		if err != nil {
			return err
		}
		d.movie = rec
		defer rec.clip.abort()
	}
	if ui {
		d.ui, err = NewUIDriver(a, seed, budget)
		if err != nil {
			return err
		}
		defer d.ui.Close()
	}
	if opt.debug != nil {
		if err := opt.debug.attach(a); err != nil {
			return err
		}
		defer opt.debug.close()
	}
	err = d.play(d.budget, opt.debug)
	if err != nil && d.movie != nil && len(d.movie.ring) > 0 {
		if failed := d.movie.failure(p.Root, r); failed != nil {
			return errors.Join(err, fmt.Errorf("capture failure: %w", failed))
		}
	}
	return err
}

type scenarioDriver struct {
	budget        int
	movie         *scenarioMovie
	accept        string
	a             *App
	ui            *UIDriver
	r             *ScenarioResult
	steps         []ScenarioStep
	lines         []int
	next, waiting int
	events        []recorder.Record
	revision      uint64
	signals       map[string]int
	image         *image.RGBA
	captureErr    error
}

func (d *scenarioDriver) frame() error {
	if d.ui != nil {
		return d.ui.Frame()
	}
	if !d.a.Engine.Step(d.a.Driver()) {
		return fmt.Errorf("game stopped at frame %d: %v", d.r.Frames, d.a.Engine.Err())
	}
	return nil
}

func (d *scenarioDriver) play(budget int, debug *scenarioDebug) error {
	a, w, r := d.a, d.a.Engine.MainWorld(), d.r
	prev := w.AfterFixed
	defer func() { w.AfterFixed = prev }()
	var afterErr error
	w.AfterFixed = func() {
		if prev != nil {
			prev()
		}
		r.Tick = w.Time.Tick()
		if afterErr == nil {
			afterErr = d.dispatch(false, "after", int(r.Tick))
		}
	}
	for r.Frames < budget && (d.next < len(d.steps) || d.movie != nil && r.Frames < d.movie.span.Last) {
		r.Frames++
		if err := d.dispatch(true, "before", r.Frames); err != nil {
			return err
		}
		before := w.Time.Tick()
		priorStep := d.next
		if !w.Time.Paused() && !w.Time.Barrier() && w.Time.Scale() != 0 {
			if err := d.dispatch(false, "before", int(before)+1); err != nil {
				return err
			}
		}
		ranBefore := priorStep != d.next
		d.image, d.captureErr = nil, nil
		picture := d.movie != nil && d.movie.includes(r.Frames)
		for _, s := range d.steps[d.next:] {
			if s.Frame == r.Frames && s.Capture != "" {
				picture = true
				break
			}
		}
		if picture {
			a.Engine.CaptureFrame(func(img *image.RGBA, err error) { d.image, d.captureErr = img, err })
		}
		if debug != nil {
			if !debug.yield() {
				return errors.New("scenario stopped")
			}
			if err := debug.frame(a, d.frame); err != nil {
				return err
			}
		} else if err := d.frame(); err != nil {
			return err
		}
		if host := gameui.Of(w); host != nil && host.ReplayError() != nil {
			return fmt.Errorf("frame %d: %w", r.Frames, host.ReplayError())
		}
		if d.movie != nil {
			if err := d.movie.frame(a.Project.Root, r, d.image, d.captureErr); err != nil {
				return err
			}
		}
		if afterErr != nil {
			return afterErr
		}
		if ranBefore && w.Time.Tick() == before {
			return errors.New("tick did not execute after before-step")
		}
		if w.Time.Tick() > before+1 {
			return errors.New("multiple fixed ticks in a lockstep frame")
		}
		if a.Scripts != nil && len(a.Scripts.Faults()) != 0 {
			return fmt.Errorf("script fault at frame %d: %w", r.Frames, a.Scripts.Faults()[0].Fault)
		}
		if err := d.dispatch(true, "after", r.Frames); err != nil {
			return err
		}
	}
	if d.next < len(d.steps) {
		r.Step, r.Line, r.Phase = d.next+1, d.lines[d.next], d.steps[d.next].Phase
		r.Expected, r.Actual = "", ""
		r.Code = scenario.FrameLimit
		return fmt.Errorf("scenario exceeded %d frames before step %d (tick %d, paused %t)", budget, r.Step, r.Tick, w.Time.Paused())
	}
	if d.accept != "" {
		return errors.New("no captured frame matches the reviewed digest")
	}
	sum, _, _ := WorldHash(w, rewind.NewHasher())
	r.Hash = hex.EncodeToString(sum[:])
	return nil
}

func (d *scenarioDriver) dispatch(frame bool, phase string, at int) error {
	r := d.r
	for d.next < len(d.steps) {
		s := d.steps[d.next]
		if (s.Frame > 0) != frame {
			return nil
		}
		target := s.Tick
		if frame {
			target = s.Frame
		}
		if d.waiting == 0 && target < at {
			r.Step, r.Line, r.Phase = d.next+1, d.lines[d.next], s.Phase
			return fmt.Errorf("missed step %d at %s %d", d.next+1, s.Phase, target)
		}
		if target > at || s.Phase != phase {
			return nil
		}
		r.Step, r.Line, r.Phase = d.next+1, d.lines[d.next], s.Phase
		r.Expected, r.Actual = "", ""
		err := d.observe()
		if err == nil {
			err = d.perform(s)
			if err != nil && s.Assert != nil && s.Assert.WithinFrames > 0 {
				if d.waiting < s.Assert.WithinFrames {
					d.waiting++
					return nil
				}
				r.Code = scenario.WaitTimeout
				err = fmt.Errorf("wait expired after %d additional frames: %w", d.waiting, err)
			}
		}
		op := s.describe(r.Line)
		r.Steps = append(r.Steps, StepResult{
			Target: op.Target, Value: op.Value,
			Step: r.Step, Line: r.Line, TargetTick: s.Tick, TargetFrame: s.Frame,
			Frame: r.Frames, Tick: r.Tick, Phase: phase, Kind: op.Kind,
			Expected: r.Expected, Actual: r.Actual, Failed: err != nil, LastEvent: r.LastEvent,
		})
		if err != nil {
			return fmt.Errorf("step %d (%s, frame %d, tick %d): %w", r.Step, phase, r.Frames, r.Tick, err)
		}
		d.next++
		d.waiting = 0
	}
	return nil
}

func (s ScenarioStep) kind() string {
	switch {
	case s.Assert != nil:
		return "assert"
	case s.Action != "":
		return "action"
	case s.Pause != nil:
		return "pause"
	case s.UI != nil:
		return "ui"
	case s.Mark != "":
		return "mark"
	default:
		return "capture"
	}
}

func (d *scenarioDriver) observe() error {
	rec := d.a.Engine.MainWorld().Recorder
	if rec == nil {
		return errors.New("scenario requires an event recorder")
	}
	rev := rec.Revision()
	if rev == d.revision {
		return nil
	}
	d.events = rec.Snapshot(d.events)
	if rev < d.revision || rev-d.revision > uint64(len(d.events)) {
		return errors.New("scenario event history incomplete")
	}
	for _, ev := range d.events[len(d.events)-int(rev-d.revision):] {
		if ev.Kind == recorder.Signal {
			d.signals[ev.Name]++
		}
		d.r.LastEvent = ev.Kind.String() + " " + ev.Name
	}
	d.revision = rev
	return nil
}

func (d *scenarioDriver) perform(s ScenarioStep) error {
	r, w := d.r, d.a.Engine.MainWorld()
	switch {
	case s.Action != "":
		var v mathx.Vec2
		if *s.Down {
			v.X = 1
		}
		svc := input.Of(w)
		if svc == nil {
			return errors.New("input unavailable")
		}
		return svc.InjectP(s.Player-1, w.Time.Tick()+1, s.Action, v)
	case s.Pause != nil:
		w.Time.SetPaused(*s.Pause)
	case s.Mark != "":
		r.Marks = append(r.Marks, ScenarioMark{s.Mark, r.Frames, r.Tick})
		if m := d.movie; m != nil && m.span.After == s.Mark {
			m.span.First = r.Frames + 1
			m.span.Last = r.Frames + m.span.Frames
			if m.span.Last > d.budget {
				return errors.New("movie after mark exceeds scenario frame budget")
			}
		}
	case s.UI != nil:
		return d.ui.Perform(*s.UI)
	case s.Capture != "":
		shot := takeShot(d.a.Project.Root, r.ID+"-"+s.Capture, r.Frames, 0, d.image, d.captureErr)
		if shot.Error != "" {
			return errors.New(shot.Error)
		}
		r.Captures = append(r.Captures, shot.Path)
		if s.Golden != nil {
			return d.checkGolden(s, shot.Path)
		}
	case s.Assert != nil:
		return d.expect(*s.Assert)
	}
	return nil
}

func (d *scenarioDriver) expect(e Expectation) error {
	r := d.r
	switch {
	case e.Signal != "":
		r.Actual, r.Expected = strconv.Itoa(d.signals[e.Signal]), strconv.Itoa(*e.Count)
	case e.Global != "":
		game := savegame.Of(d.a.Engine.MainWorld())
		r.Expected = e.Equals
		if game == nil {
			return errors.New("savegame service unavailable")
		}
		v, ok := game.Global(e.Global)
		if !ok {
			return fmt.Errorf("missing save global %q", e.Global)
		}
		switch v.Kind {
		case aetext.VInt:
			r.Actual = strconv.FormatInt(v.Int, 10)
		case aetext.VBool:
			r.Actual = strconv.FormatBool(v.Bool)
		case aetext.VString:
			r.Actual = v.Str
		default:
			return fmt.Errorf("unsupported save global type for %q", e.Global)
		}
	case e.Scene != "":
		r.Actual, r.Expected = d.a.SceneID().String(), e.Scene
	case e.Model != "":
		checks, err := parseChecks([]string{e.Model})
		if err != nil {
			return err
		}
		ok, actual, err := checks[0].eval(mutate.Wrap(d.a.Scene, "test", false, mutate.Env{}))
		r.Expected, r.Actual = e.Model, actual
		if err != nil || ok {
			return err
		}
		return fmt.Errorf("expected %s, observed %s", e.Model, actual)
	case e.Script != "":
		node, rest, _ := strings.Cut(e.Script, ".")
		split := strings.LastIndexByte(rest, '.')
		r.Expected = e.Equals
		h, err := mutate.Wrap(d.a.Scene, "test", false, mutate.Env{}).Node(node)
		if err != nil {
			return err
		}
		actual, _, _, ok := d.a.Scripts.WatchField(h, rest[:split], rest[split+1:], -1)
		if !ok {
			return fmt.Errorf("unknown script field %s", e.Script)
		}
		r.Actual = actual
	}
	if r.Expected != r.Actual {
		return fmt.Errorf("%s: expected %s, observed %s", e.Script+e.Signal+e.Scene+e.Global, r.Expected, r.Actual)
	}
	return nil
}
