package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

type profileKey struct {
	Function string `json:"function"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Host     bool   `json:"host"`
}

type profileRow struct {
	profileKey
	Calls        int    `json:"calls"`
	Instructions uint64 `json:"instructions"`
	Self         int64  `json:"selfNs"`
	Total        int64  `json:"totalNs"`
	Delta        *int64 `json:"deltaSelfNs,omitempty"`
}
type scriptReport struct {
	Version   int          `json:"version"`
	Project   string       `json:"project"`
	Scene     string       `json:"scene"`
	Scenario  string       `json:"scenario,omitempty"`
	Fixture   string       `json:"fixture,omitempty"`
	Seed      uint64       `json:"seed,string"`
	Frames    int          `json:"frames"`
	Dropped   uint64       `json:"dropped"`
	Truncated uint64       `json:"truncated"`
	Rows      []profileRow `json:"rows"`
}

func reportCalls(c *trace.Calls, p *project.Project, seed uint64, n int) scriptReport {
	report := scriptReport{Version: 1, Project: p.Module, Seed: seed, Frames: n, Dropped: c.Dropped, Truncated: c.Truncated, Rows: []profileRow{}}
	index := map[profileKey]int{}
	c.Each(func(call trace.Call) {
		if call.Truncated {
			return
		}
		k := profileKey{call.Name, call.File, call.Line, call.Host}
		i, ok := index[k]
		if !ok {
			i = len(report.Rows)
			index[k] = i
			report.Rows = append(report.Rows, profileRow{profileKey: k})
		}
		row := &report.Rows[i]
		row.Calls++
		row.Self += int64(call.Self)
		row.Total += int64(call.Total)
		row.Instructions += call.Instructions
	})
	slices.SortStableFunc(report.Rows, func(a, b profileRow) int {
		if a.Self > b.Self {
			return -1
		}
		if a.Self < b.Self {
			return 1
		}
		return strings.Compare(a.Function, b.Function)
	})
	return report
}

func (r *scriptReport) compare(reader io.Reader) error {
	var old scriptReport
	raw, err := io.ReadAll(io.LimitReader(reader, (16<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return errors.New("profile exceeds 16 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&old); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF || old.Version != r.Version || old.Project != r.Project || old.Scene != r.Scene || old.Scenario != r.Scenario || old.Fixture != r.Fixture || old.Seed != r.Seed || old.Frames != r.Frames || old.Rows == nil || old.Dropped != 0 || r.Dropped != 0 || old.Truncated != 0 || r.Truncated != 0 {
		return errors.New("comparison needs two complete profiles of the same project, scene, scenario, seed and frame count")
	}
	before := map[profileKey]int64{}
	for _, row := range old.Rows {
		if _, dup := before[row.profileKey]; dup || row.Calls <= 0 || row.Self < 0 || row.Total < row.Self {
			return errors.New("invalid or duplicate profile row")
		}
		before[row.profileKey] = row.Self
	}
	for i := range r.Rows {
		row := &r.Rows[i]
		diff := row.Self - before[row.profileKey]
		row.Delta = &diff
		delete(before, row.profileKey)
	}
	for _, row := range old.Rows {
		if _, ok := before[row.profileKey]; ok {
			diff := -row.Self
			r.Rows = append(r.Rows, profileRow{profileKey: row.profileKey, Delta: &diff})
		}
	}
	return nil
}

type profileCapture struct {
	calls          *trace.Calls
	scene, fixture string
	game           *App
}

func (c *profileCapture) attach(a *App) error {
	if a.Scripts == nil {
		return errors.New("script module is unavailable")
	}
	c.game = a
	c.calls.Context.Generation = a.prog.ID
	a.Scripts.SetProfile(true)
	a.Scripts.Machine().Profile = c.calls
	return nil
}

func (c *profileCapture) detach() {
	c.game.Scripts.Machine().Profile = nil
	c.game.Scripts.SetProfile(false)
	c.game = nil
}

func (c *profileCapture) record(p *project.Project, n int, seed uint64, mods []sdk.Module) error {
	path, err := fixtureScene(p, c.scene)
	if err != nil {
		return err
	}
	game, err := Open(p, Config{ScenePath: path, Headless: true, NoProfile: true, FrameTime: 1.0 / 60, Seed: seed, Logger: log.Nop(), scriptSymbols: true}, mods...)
	if err != nil {
		return err
	}
	defer game.Close()
	if err := c.attach(game); err != nil {
		return err
	}
	defer c.detach()
	for i := range n {
		if !game.Engine.Step(game.Driver()) || game.Engine.Err() != nil {
			return fmt.Errorf("profile stopped after %d frames: %v", i, game.Engine.Err())
		}
		if len(game.Scripts.Faults()) != 0 {
			return fmt.Errorf("script fault at frame %d: %w", i+1, game.Scripts.Faults()[0].Fault)
		}
	}
	return nil
}

func profileTool(p *project.Project, args []string, out, diagnostics io.Writer, mods []sdk.Module) int {
	fs := flag.NewFlagSet("profile script", flag.ContinueOnError)
	fs.SetOutput(diagnostics)
	scene := fs.String("scene", "", "project-relative scene file")
	scenario := fs.String("scenario", "", "scenario ID, uses its own scene and seed")
	frames := fs.Int("frames", 60, "frames to record, from 1 to 3600")
	seed := fs.Uint64("seed", 1, "game seed")
	chrome := fs.Bool("trace", false, "write a Chrome trace instead of the table")
	previous := fs.String("compare", "", "previous JSON table")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *frames < 1 || *frames > 3600 || *chrome && *previous != "" {
		if err == flag.ErrHelp {
			return 0
		}
		fs.Usage()
		return 2
	}
	calls := trace.NewCalls(65536, nil)
	capture := profileCapture{calls: calls, scene: *scene}
	var err error
	if *scenario != "" {
		overrides, explicitFrames := false, false
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "seed", "scene":
				overrides = true
			case "frames":
				explicitFrames = true
			}
		})
		if overrides {
			fmt.Fprintln(diagnostics, "scenario supplies its own scene and seed")
			return 2
		}
		if !explicitFrames {
			*frames = 3600
		}
		var result ScenarioResult
		result, err = playScenario(p, *scenario, *frames, scenarioOptions{capture: &capture}, mods...)
		if err == nil {
			*seed, err = strconv.ParseUint(result.Seed, 10, 64)
			*frames = result.Frames
		}
	} else {
		err = capture.record(p, *frames, *seed, mods)
	}
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	if *chrome {
		err = trace.WriteCallTrace(out, calls.Snapshot(nil), calls.Dropped)
	} else {
		report := reportCalls(calls, p, *seed, *frames)
		report.Scene = p.MainScene.String()
		if capture.scene != "" {
			report.Scene = filepath.ToSlash(filepath.Clean(capture.scene))
		}
		report.Scenario, report.Fixture = *scenario, capture.fixture
		if *previous != "" {
			f, e := os.Open(*previous)
			if e != nil {
				fmt.Fprintln(diagnostics, e)
				return 1
			}
			err = report.compare(f)
			f.Close()
		}
		if err == nil {
			err = json.NewEncoder(out).Encode(report)
		}
	}
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}
