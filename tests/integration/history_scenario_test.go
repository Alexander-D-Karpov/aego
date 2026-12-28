package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/sdk"
)

func TestCodeHistoryScenario(t *testing.T) {
	for _, tc := range []struct {
		project, scene, script, field, expected string
		key                                     input.Scancode
	}{
		{"scriptreload", "scenes/reward.aescene", "scripts/demo/reward.aes", "Player.Reward.Coins", "12", input.KeyD},
		{"platformer-stable", "scenes/main.aescene", "scripts/player/player.aes", "Player.PlayerController.facing", "-1", input.KeyA},
	} {
		t.Run(tc.project, func(t *testing.T) {
			var mods []sdk.Module
			if tc.project == "platformer-stable" {
				mods = []sdk.Module{combatModule{}}
			}
			s, _, issue, _ := setupCodeFixture(t, tc.project, tc.script, tc.script, mods...)
			pc := s.App.Play()
			ctx := s.App.Context()
			d, err := ctx.Docs.Open(tc.scene)
			if err != nil {
				t.Fatal(err)
			}
			if err = pc.Start(d); err != nil {
				t.Fatal(err)
			}
			pc.SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 800, Y: 600})
			in := s.Host.Engine.Input()
			for i := 0; i < 20; i++ {
				in.BeginFrame()
				if i == 4 || i == 5 {
					kind := platform.EvKeyDown
					if i == 5 {
						kind = platform.EvKeyUp
					}
					platform.ApplyInput(in, platform.Event{Kind: kind, Key: input.KeyEvent{Scan: tc.key}})
				}
				pc.Tick(2.0 / 60)
			}
			if pc.TestRange().Ticks != 0 {
				t.Fatal("live test capture allowed")
			}
			pc.Pause()
			src := pc.TestRange()
			if src.Ticks != 40 || src.Seed == 0 {
				t.Fatal(src, pc.Timeline())
			}
			spec := context.PlayTest{ID: "earned", Seed: src.Seed, Revision: src.Revision, First: 15, Last: 34, Field: tc.field, Expected: tc.expected}
			old := pc.Timeline()
			file, err := pc.CreateTest(spec)
			if err != nil || pc.Timeline().Cursor != old.Cursor {
				t.Fatal(file, err, pc.Timeline())
			}
			if _, err = pc.CreateTest(spec); err == nil {
				t.Fatal("overwrote an existing test")
			}
			if err = pc.Seek(6); err != nil {
				t.Fatal(err)
			}
			if _, err = pc.CreateTest(context.PlayTest{ID: "stale", Seed: src.Seed, Revision: src.Revision, First: 15, Last: 34, Field: spec.Field, Expected: spec.Expected}); err == nil {
				t.Fatal("saved outside timeline")
			}
			pc.Pause()
			for i := 0; i < 14; i++ {
				in.BeginFrame()
				pc.Tick(2.0 / 60)
			}
			pc.Pause()
			if now := pc.TestRange(); now.Ticks != src.Ticks || now.Seed != src.Seed || now.Revision == src.Revision {
				t.Fatalf("branch not distinguished: %+v -> %+v", src, now)
			}
			stale := spec
			stale.ID = "obsolete"
			if _, err = pc.CreateTest(stale); err == nil {
				t.Fatal("accepted test from previous branch")
			}
			pc.Stop()
			ctx.Open(context.At(file, 1, 1))
			s.Step()
			if ctx.Docs.Script(file) == nil {
				t.Fatal(file)
			}
			issue(scripteditor.CommandTestFile)
			check := func(want int) run.ScenarioResult {
				t.Helper()
				var buf, stderr bytes.Buffer
				var suite run.TestSuite
				code := run.Tool(s.Project, []string{"test", "--json", "--scenario", spec.ID}, &buf, &stderr, mods...)
				if code != want || json.Unmarshal(buf.Bytes(), &suite) != nil || len(suite.Scenarios) != 1 {
					t.Fatal(code, buf.String(), stderr.String())
				}
				return suite.Scenarios[0]
			}
			if rs := check(0); rs.Step != 2 || rs.Actual != tc.expected || rs.Tick != 34 || len(rs.Marks) != 1 || rs.Marks[0].Tick != 15 {
				t.Fatal(rs)
			}
			doc := ctx.Docs.Script(file)
			body := doc.Code.Bytes()
			oldValue := `"equals": "` + tc.expected + `"`
			i := bytes.Index(body, []byte(oldValue))
			if i < 0 {
				t.Fatal(string(body))
			}
			doc.Code.Replace(i, len(oldValue), `"equals": "99"`)
			issue(scripteditor.CommandTestFile)
			if err = os.WriteFile(filepath.Join(s.Project.Root, file), doc.Code.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			rs := check(1)
			if rs.Step != 2 || rs.Tick != 34 || rs.Expected != "99" || rs.Actual != tc.expected {
				t.Fatalf("CLI: %+v", rs)
			}
			issues, _ := ctx.ScriptProblems(nil)
			for _, x := range issues {
				if x.Path == file && x.Line == rs.Line && strings.Contains(x.Message, "expected 99, observed "+tc.expected) {
					return
				}
			}
			t.Fatal("missing Code link to same assertion", issues, s.App.ConsoleMessages())
		})
	}
}
