package edit

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/project"
)

func TestCodeFixedTrace(t *testing.T) {
	runCodeReplay(t, traceProject, compareFixedTrace)
}

func traceProject(t *testing.T) *project.Project { return orderProject(t, []int{0}) }

func runCodeReplay(t *testing.T, prepare func(*testing.T) *project.Project, check func(*testing.T, *project.Project, int, bool)) {
	const child = "AEGO_TEST_TRACE_PROJECT"
	if root := os.Getenv(child); root != "" {
		fps, err := strconv.Atoi(os.Getenv("AEGO_TEST_TRACE_FPS"))
		if err != nil {
			t.Fatal(err)
		}
		p, err := project.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		check(t, p, fps, true)
		return
	}
	test := t.Name()
	for _, fps := range []int{30, 60, 144} {
		t.Run(strconv.Itoa(fps), func(t *testing.T) {
			p := prepare(t)
			if !t.Run("same-process", func(t *testing.T) { check(t, p, fps, false) }) {
				return
			}
			t.Run("fresh-process", func(t *testing.T) {
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(exe, "-test.run=^"+test+"$", "-test.v")
				cmd.Env = append(os.Environ(), child+"="+p.Root, "AEGO_TEST_TRACE_FPS="+strconv.Itoa(fps))
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("fresh process: %v\n%s", err, out)
				}
				t.Logf("fresh process: %s", out)
			})
		})
	}
}

func compareFixedTrace(t *testing.T, p *project.Project, fps int, fresh bool) {
	t.Helper()
	s, err := Open(p, headless())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx := s.App.Context()
	ctx.OpenScript("scripts/demo/pulse.aes", 1)
	s.Step()
	pc := s.App.Play()
	var baseline, branch [2]uint64
	readRNG := func(dst *[2]uint64) {
		w := pc.World()
		prev := w.AfterFixed
		w.AfterFixed = func() {
			if tick := w.Time.Tick(); tick == 137 || tick == 138 {
				dst[tick-137] = w.Random.State()
			}
			prev()
		}
	}
	simulate := func() {
		for range fps * 3 {
			pc.Tick(1 / float64(fps))
			s.Engine.Input().BeginFrame()
		}
		pc.Pause()
		if pc.Ticks() != 180 {
			t.Fatal("fixed ticks", pc.Ticks())
		}
	}
	if !fresh {
		if err := ctx.Commands.RunFromSearch(scripteditor.CommandTraceTicks); err != nil || !pc.TracePlayTicks() {
			t.Fatal("Code trace toggle", err)
		}
		if err := pc.StartProject(); err != nil {
			t.Fatal(err)
		}
		if ctx.Commands.Enabled(scripteditor.CommandTraceTicks) {
			t.Fatal("live trace toggle")
		}
		simulate()
		if err := ctx.Commands.RunFromSearch(scripteditor.CommandSaveTape); err != nil {
			t.Fatal(err)
		}
		pc.Stop()
	}
	entries, err := pc.PrivateTapes()
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	name := entries[0].Name
	if err := pc.OpenPrivateTape(name); err != nil {
		t.Fatal(err)
	}
	observer := pc.World().AfterFixed
	readRNG(&baseline)
	for i := 0; i < fps*3+1 && !pc.CanSaveTape(); i++ {
		pc.Tick(0)
	}
	pc.World().AfterFixed = observer
	if !pc.TracePlayTicks() || !pc.CanSaveTape() || pc.Ticks() != 180 {
		t.Fatal("restore", pc.Timeline())
	}
	if diff, err := pc.ComparePrivateTape(name, pc.PlayRevision()); err != nil || diff.CheckedTicks != 180 || diff.TickDifference != nil || !diff.FinalMatch {
		t.Fatal("restored", diff.CheckedTicks, diff.TickDifference, err)
	}
	if err := ctx.Commands.RunFromSearch(scripteditor.CommandPlayCoverage); err != nil {
		t.Fatal("inspect Play state", err)
	}
	coverage, err := pc.PlayCoverage()
	if err != nil || coverage.Frame != fps*3 || coverage.Tick != 180 || coverage.Start != 0 || !coverage.HasTrace || !coverage.CanRecord {
		t.Fatal("wrong Play state", coverage, err)
	}
	w := pc.World()
	key := rewind.NewHasher()
	sum, _, _ := run.WorldHash(w, key)
	if coverage.Hash != sum || !slices.Equal(coverage.Owners, w.SnapshotCoverage()) {
		t.Fatal("Code and CLI disagree")
	}
	original := w.Random
	w.SetService("probe.one", original)
	first, _, missing := run.WorldHash(w, key)
	w.RemoveService("probe.one")
	w.SetService("probe.two", original)
	second, _, _ := run.WorldHash(w, key)
	other, err := pc.PlayCoverage()
	if err != nil || first == second || second != other.Hash || !slices.Contains(missing, "probe.one") || !slices.Contains(other.Owners, engine.SnapshotOwner{ID: "service/probe.two", CodecVersion: 1}) {
		t.Fatal("owner substitution", err, missing, other.Owners)
	}
	w.RemoveService("probe.two")
	if coverage.Hash != pc.StateHash() {
		t.Fatal("inspector mutated Play")
	}
	if err := pc.Seek(0); err != nil {
		t.Fatal(err)
	}
	readRNG(&branch)
	w = pc.World()
	prev := w.AfterFixed
	w.AfterFixed = func() {
		if w.Time.Tick() == 137 {
			state := w.Random.State()
			w.Random.Uint64()
			defer w.Random.SetState(state)
		}
		prev()
	}
	pc.Pause()
	simulate()
	if baseline[0] == branch[0] || baseline[1] != branch[1] {
		t.Fatal("bad RNG control", baseline, branch)
	}
	diff, err := pc.ComparePrivateTape(name, pc.PlayRevision())
	if err != nil || diff.Frame >= 0 || diff.CheckedTicks != 137 || diff.TickDifference == nil || !diff.FinalMatch {
		t.Fatal("transient change", diff.Frame, diff.Reason, diff.CheckedTicks, diff.FinalMatch, err)
	}
	d := diff.TickDifference
	if d.Visit != 1 || d.Tick != 137 || d.Frame != diff.Position.Frame || d.Frame != (fps*137+59)/60 || d.Sections[1].Kind != "rng" || d.Sections[1].Before == d.Sections[1].After {
		t.Fatal("wrong tick or owner", d.Tick, d.Frame, diff.Position)
	}
	if err := pc.GoToPlay(diff.Position); err != nil || pc.Timeline().Cursor != d.Frame {
		t.Fatal("jump", pc.Timeline(), err)
	}
	t.Logf("scriptreload fps=%d matched=180 branch t%d frame=%d rng changed, equal endpoints", fps, d.Tick, d.Frame)
}

func TestDeterminismCoverageJSON(t *testing.T) {
	p := orderProject(t, []int{0})
	var out, diag bytes.Buffer
	code := run.Tool(p, []string{"test", "--determinism", "--frames", "10", "--json"}, &out, &diag)
	var r run.DeterminismReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || code != 0 || r.Diverged != 0 || len(r.Checkpoints) != 1 || len(r.SnapshotOwners) < 3 {
		t.Fatal(err, code, diag.String(), out.String())
	}
	for _, id := range []string{"clock", "rng", "service/script.runtime"} {
		if !slices.Contains(r.SnapshotOwners, engine.SnapshotOwner{ID: id, HasHash: true, CodecVersion: 1}) {
			t.Fatal(id, r.SnapshotOwners)
		}
	}
}
