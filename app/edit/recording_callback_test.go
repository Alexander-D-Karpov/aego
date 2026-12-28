package edit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/sdk"
)

const pulseFile = "scripts/demo/pulse.aes"

type boundaryHost struct {
	probe func()
}

func (*boundaryHost) Info() sdk.ModuleInfo {
	return sdk.ModuleInfo{ID: "test.boundary", Version: "1"}
}

func (h *boundaryHost) Register(r *sdk.Registry) error {
	sdk.Proc0(r.ScriptModule("test/boundary"), "Capture", func(*sdk.ScriptCtx) {
		if h.probe != nil {
			h.probe()
		}
	}, sdk.ScriptDoc("Capture requests a recording in a host call."))
	return nil
}

func TestCodeReplayBoundary(t *testing.T) {
	runCodeReplay(t, func(t *testing.T) *project.Project {
		p := traceProject(t)
		name := filepath.Join(p.Root, pulseFile)
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		src = bytes.Replace(src, []byte("import ("), []byte("import (\n\t\"test/boundary\""), 1)
		src = bytes.Replace(src, []byte("peaks++"), []byte("boundary.Capture()\n\t\tpeaks++"), 1)
		if err := os.WriteFile(name, src, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}, checkReplayBoundary)
}

type callProbe struct {
	position                     context.PlayCoverage
	inspect, save, capture, seek error
}

func checkReplayBoundary(t *testing.T, p *project.Project, fps int, fresh bool) {
	host := new(boundaryHost)
	s, err := Open(p, headless(), host)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx := s.App.Context()
	ctx.OpenScript(pulseFile, 1)
	s.Step()
	pc, dbg := s.App.Play(), s.Scripts.Debugger()
	dt := 1 / float64(fps)
	var saved context.PlayCoverage
	if fresh {
		entries, err := pc.PrivateTapes()
		if err != nil || len(entries) != 1 {
			t.Fatal("expected recorded callback", entries, err)
		}
		if err := pc.OpenPrivateTape(entries[0].Name); err != nil {
			t.Fatal(err)
		}
		for range 3 * fps {
			if pc.CanSaveTape() {
				break
			}
			pc.Tick(0)
		}
		saved, err = pc.PlayCoverage()
		if err != nil || !saved.CanRecord {
			t.Fatal("restore completed frame", err, saved)
		}
		// Rewind the verified tape to preserve its seed and original input history.
		if err := pc.Seek(0); err != nil {
			t.Fatal(err)
		}
	}
	g := s.Workspace.Committed()
	id, ok := g.Sources.Lookup(pulseFile)
	if !ok {
		t.Fatal("missing script")
	}
	src := g.Sources.Source(id)
	at := bytes.Index(src, []byte("peaks++"))
	if at < 0 {
		t.Fatal("missing callback")
	}
	line := bytes.Count(src[:at], []byte("\n")) + 1
	pos := debugger.Position{File: pulseFile, Line: line}
	if dbg.PointIndex(pos) < 0 {
		dbg.Toggle(pos)
	}
	if fresh {
		pc.Pause()
	} else if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	var results []callProbe
	probe := func() {
		var r callProbe
		r.position, r.inspect = pc.PlayCoverage()
		_, r.save = pc.SaveTape()
		_, r.capture = pc.World().CaptureWorld([32]byte{1})
		r.seek = pc.Seek(0)
		results = append(results, r)
	}
	host.probe = probe
	var frame int
	var tick uint64
	for range 3 * fps {
		frame, tick = pc.Timeline().Cursor, pc.Ticks()
		pc.Tick(dt)
		if pc.ScriptStopped() {
			break
		}
	}
	stop := dbg.Stopped()
	if stop == nil || stop.Stack[0].File != pulseFile || stop.Stack[0].Line != line || len(results) != 1 || frame < 1 {
		t.Fatal("missing host or callback stop", stop, len(results), frame, dbg.Points)
	}
	probe()
	for i, result := range results {
		got := result.position
		if result.inspect != nil || !got.Previous || got.CanRecord || got.Tick != tick || got.Frame != frame || got.Start != 0 || got.Hash != [32]byte{} || result.save == nil || result.seek == nil || !errors.Is(result.capture, engine.ErrSnapshotBusy) {
			t.Fatal(i, result)
		}
	}
	if err := ctx.Commands.Run(scripteditor.CommandPlayCoverage); err != nil || ctx.Commands.Enabled(scripteditor.CommandSaveTape) {
		t.Fatal("invalid Code commands at stop", err)
	}
	if err := dbg.Resume(stop.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
		t.Fatal(err)
	}
	pc.Tick(dt)
	pc.Pause()
	finished, err := pc.PlayCoverage()
	if err != nil || finished.Previous || !finished.CanRecord || finished.Frame != frame+1 || finished.Tick != pc.Ticks() || len(results) != 2 {
		t.Fatal("failed to finish", finished, err)
	}
	if fresh {
		if saved.Tick != finished.Tick || saved.Frame != finished.Frame || saved.Hash != finished.Hash {
			t.Fatal("replayed a different frame", saved, finished)
		}
	} else if err := pc.SavePrivateTape(); err != nil {
		t.Fatal(err)
	}
	t.Logf("host and OnPeak stopped after frame %d tick %d, resumed at frame %d tick %d", frame, tick, finished.Frame, finished.Tick)
}
