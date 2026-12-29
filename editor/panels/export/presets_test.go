package export

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/project"
)

func TestPresetHistoryLocalOutputAndRecovery(t *testing.T) {
	proj, err := project.Create(t.TempDir(), "Game", false)
	if err != nil {
		t.Fatal(err)
	}
	var prompt context.Question
	deps := Deps{Project: proj, Ask: func(q context.Question) { prompt = q }}
	p := New(deps)
	p.target, p.profile, p.out, p.startMuted = "web", "release", t.TempDir(), true
	p.trimPrefabs = true
	p.editPrefabFolders()
	prompt.Submit([]string{"prefabs/rooms,prefabs/props"})
	p.editPrefabFolders()
	prompt.Submit([]string{"../outside"})
	if r := p.request("out"); r.PrefabFolders != "prefabs/rooms, prefabs/props" || !r.TrimPrefabs {
		t.Fatal(r)
	}
	p.editLimit()
	prompt.Submit([]string{"72000000"})
	p.saveAs(false)
	prompt.Submit([]string{"Site"})
	b := p.current()
	if len(proj.Builds) != 1 || b.Build.ID == "" || !b.Build.StartMuted || b.Build.MaxBytes != 72000000 || p.request("out").PresetID != b.Build.ID {
		t.Fatal(b, p.msg)
	}
	p.remember(b)
	p.stored = true
	if p.request("out").PresetID != "" {
		t.Fatal("modified draft identified as saved")
	}
	p.saveAs(true)
	prompt.Submit([]string{"Archive"})
	if len(proj.Builds) != 2 || b.Build.ID == p.selected.ID || !p.request("out").Stored {
		t.Fatal(p.msg)
	}
	p.historyStep(p.presets.Undo)
	if len(proj.Builds) != 1 {
		t.Fatal(p.msg)
	}
	p.historyStep(p.presets.Redo)
	if len(proj.Builds) != 2 {
		t.Fatal(p.msg)
	}
	reloaded, err := project.Load(proj.Root)
	if err != nil || len(reloaded.Builds) != 2 || bytes.Contains(reloaded.Encode(), []byte(p.out)) {
		t.Fatal("local path leaked", err)
	}
	st := state.Default()
	p.SaveState(st)
	back, err := state.Decode(state.Encode(st), "editor")
	if err != nil {
		t.Fatal(err)
	}
	p = New(deps)
	p.LoadState(back)
	if len(p.recent) != 1 || p.recent[0] != b {
		t.Fatal(p.recent)
	}
	p.rep = &services.ExportReport{Published: true, Out: "do not run"}
	p.choose(p.recent[0])
	if p.current() != b || p.rep != nil {
		t.Fatal(p.current())
	}
	p.saveAs(false)
	if err := os.WriteFile(proj.FilePath(), append(proj.Encode(), '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	prompt.Submit([]string{"Wrong"})
	if p.msg == "" || p.presets.CanUndo() || proj.Builds[0] != b.Build {
		t.Fatal("overwrote external changes")
	}
}

func TestRecentBuildsBounded(t *testing.T) {
	p := New(Deps{})
	for i := 0; i < 10; i++ {
		v := p.current()
		v.Build.MaxBytes = int64(i)
		p.remember(v)
		p.remember(v)
	}
	if len(p.recent) != state.RecentBuildLimit || p.recent[0].Build.MaxBytes != 9 {
		t.Fatal(p.recent)
	}
	v := p.recent[0]
	v.Folder = filepath.Join("..", "bad")
	p.choose(v)
	if p.out != "" || p.limit != 0 {
		t.Fatal("unsafe recent output selected")
	}
}

func TestCodeFocusSurvivesSmallReportAndExpiresOnNewBuild(t *testing.T) {
	p := New(Deps{})
	id := ids.AssetID{Lo: 100}
	rows := make([]services.ExportAsset, 100)
	rows[99] = services.ExportAsset{ID: id, Path: "chapter.aedialogue", Stored: 220, Bundle: "level"}
	p.ShowReport("web", Release, services.ExportReport{Out: "game", Assets: rows}, "")
	p.comparing = true
	if !p.FocusAsset(id) || p.comparing || p.AssetHint(id) == "" {
		t.Fatal("missing focus or hint")
	}
	p.revealAsset(7, 20, 12)
	p.revealAsset(7, 20, 100)
	if p.scroll != 2080 {
		t.Fatalf("wrong scroll position %f", p.scroll)
	}
	p.scroll = 10
	p.revealAsset(7, 20, 100)
	if p.scroll != 10 {
		t.Fatal("dragging the report must override focus")
	}
	p.resetResult()
	if !p.SelectedAsset().IsZero() || p.FocusAsset(id) || p.AssetHint(id) != "" {
		t.Fatal("stale selection")
	}
	p.ShowReport("web", Release, services.ExportReport{Out: "game", Assets: rows, Blocked: true}, "")
	if p.FocusAsset(id) {
		t.Fatal("selected failed export")
	}
}

func TestDebugPresetAndPlayerProfile(t *testing.T) {
	proj, err := project.Create(t.TempDir(), "Signal", false)
	if err != nil {
		t.Fatal(err)
	}
	var prompt context.Question
	p := New(Deps{Project: proj, Ask: func(q context.Question) { prompt = q }})
	p.profile = Debug
	p.saveAs(false)
	prompt.Submit([]string{"Trace"})
	if len(proj.Builds) != 1 || proj.Builds[0].Mode != Debug {
		t.Fatal(p.msg)
	}
	reloaded, err := project.Load(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	next := New(Deps{Project: reloaded})
	next.choose(state.BuildResult{Build: reloaded.Builds[0]})
	req := next.request("preview")
	if req.PresetID != proj.Builds[0].ID || req.Profile != Debug || req.Split || req.Stored {
		t.Fatal(req)
	}
	next.profile = Release
	if next.request("release").PresetID != "" {
		t.Fatal("debug preset persisted after mode change")
	}
}

func TestPresetModes(t *testing.T) {
	for _, mode := range []string{Debug, Development, Release, project.BuildServer, project.BuildMobile} {
		t.Run(mode, func(t *testing.T) {
			proj, err := project.Create(t.TempDir(), "Game", false)
			if err != nil {
				t.Fatal(err)
			}
			var prompt context.Question
			panel := New(Deps{Project: proj, Ask: func(q context.Question) { prompt = q }})
			if !slices.Contains(project.BuildModes(), mode) || profileNames()[mode] == "" || profileNote(mode) == "" {
				t.Fatal(mode)
			}
			panel.profile = mode
			panel.limit = 7000000
			panel.saveAs(false)
			prompt.Submit([]string{"First"})
			first := panel.current().Build
			panel.saveAs(true)
			prompt.Submit([]string{"Second"})
			second := panel.current().Build
			if first.ID == "" || first.ID == second.ID || panel.request("").Profile != mode {
				t.Fatal(first, second, panel.msg)
			}
			restored, err := project.Load(proj.Root)
			if err != nil || !slices.Equal(restored.Builds, []project.BuildPreset{first, second}) {
				t.Fatal(err, restored)
			}
			second.ID, second.Name = first.ID, first.Name
			if second != first || first.Mode != mode || first.MaxBytes != 7000000 {
				t.Fatal(first, second)
			}
			panel.historyStep(panel.presets.Undo)
			if !slices.Equal(proj.Builds, []project.BuildPreset{first}) {
				t.Fatal(proj.Builds)
			}
			panel.historyStep(panel.presets.Redo)
			if !slices.Equal(proj.Builds, restored.Builds) {
				t.Fatal(proj.Builds)
			}
		})
	}
}

type profileExporter struct{ services.Exporter }

func (profileExporter) Profiles() []string { return project.BuildModes() }

func TestExporterProfiles(t *testing.T) {
	if !slices.Equal(availableProfiles(nil), []string{Development, Release}) {
		t.Fatal("unexpected modes for an exporter without profile support")
	}
	if !slices.Equal(availableProfiles(profileExporter{}), project.BuildModes()) {
		t.Fatal("extended export modes missing")
	}
}

func TestApplicationPresetHistory(t *testing.T) {
	proj, err := project.Create(t.TempDir(), "Game", false)
	if err != nil {
		t.Fatal(err)
	}
	var prompt context.Question
	id := ids.NewAssetID()
	scene := "scenes/old.aescene"
	p := New(Deps{Project: proj, Ask: func(q context.Question) { prompt = q }, Scenes: func() map[ids.AssetID]string { return map[ids.AssetID]string{id: scene} }})
	p.editApplication()
	if len(prompt.Choices) != 4 || len(prompt.Choices[3]) != 2 || prompt.Choices[3][1] != scene {
		t.Fatal(prompt)
	}
	prompt.Submit([]string{"1.2.3", "org.example.preview", "assets/icon.png", scene})
	want := project.BuildApplication{AppID: "org.example.preview", Icon: "assets/icon.png", GameVersion: "1.2.3", MainScene: id.String()}
	if p.request("out").Application != want {
		t.Fatal(p.msg, p.request("out"))
	}
	p.saveAs(false)
	prompt.Submit([]string{"Preview"})
	first := p.selected
	scene = "scenes/new.aescene"
	p.editApplication()
	if prompt.Values[3] != scene {
		t.Fatal("scene rename lost", prompt.Values)
	}
	prompt.Submit([]string{"bad", "org.example.preview", "", scene})
	if p.request("out").Application != want || p.request("out").PresetID != first.ID || p.msg == "" {
		t.Fatal("invalid draft applied")
	}
	p.editApplication()
	prompt.Submit([]string{"", "", "", prompt.Choices[3][0]})
	if r := p.request("out"); r.Application != (project.BuildApplication{}) || r.PresetID != "" {
		t.Fatal(r)
	}
	p.saveAs(true)
	prompt.Submit([]string{"Defaults"})
	p.historyStep(p.presets.Undo)
	if len(proj.Builds) != 1 || proj.Builds[0].Application != want {
		t.Fatal(proj.Builds)
	}
	p.historyStep(p.presets.Redo)
	doc, err := project.Load(proj.Root)
	if err != nil || len(doc.Builds) != 2 || doc.Builds[0] != first || doc.Builds[1].Application != (project.BuildApplication{}) {
		t.Fatal(doc, err)
	}
}
