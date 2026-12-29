//go:build aego_export_smoke && !js

package export

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/asset/importers/atlas"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

func TestPublicationMatrix(t *testing.T) {
	checkPublication(t, "host")
}

func TestBrowserPublication(t *testing.T) {
	checkPublication(t, "web")
}

func checkPublication(t *testing.T, target string) {
	t.Helper()
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	for _, game := range profileGames {
		t.Run(game, func(t *testing.T) {
			for _, mode := range []string{bundle.Development, bundle.Release} {
				t.Run(mode, func(t *testing.T) {
					p := profileProject(t, game)
					opt := Options{Project: p, Engine: root, Target: target, Profile: mode, Out: filepath.Join(t.TempDir(), "game")}
					const file = "assets/build-probe.png"
					restore := func() {
						materialDependencyPNG(t, p, file, color.NRGBA{A: 255, B: 81})
					}
					change := func() {
						materialDependencyPNG(t, p, file, color.NRGBA{A: 255, R: 41})
					}
					restore()
					first := standaloneBuild(t, opt)
					seal, err := Seal(first.Out)
					if err != nil {
						t.Fatal(err)
					}
					check := func(label string) {
						t.Helper()
						next, err := Seal(first.Out)
						if err != nil || seal != next {
							t.Fatal(label, err, "previous export changed")
						}
						entries, err := os.ReadDir(filepath.Dir(first.Out))
						if err != nil || len(entries) != 1 || entries[0].Name() != "game" {
							t.Fatal(label, err, entries)
						}
						t.Logf("publication %s/%s/%s checked", game, mode, label)
					}
					for _, step := range []struct {
						name string
						at   float32
					}{{"preflight", .02}, {"import", .04}, {"compile", .1}, {"pack", .85}, {"publish", .99}} {
						ctx, cancel := context.WithCancel(t.Context())
						attempt := opt
						attempt.Context = ctx
						hit := false
						attempt.Progress = func(f float32, _ string) {
							if f == step.at {
								hit = true
								cancel()
							}
						}
						report, err := Export(attempt)
						cancel()
						if !hit || !errors.Is(err, context.Canceled) || report == nil || report.Published {
							t.Fatal(step, err, report)
						}
						check(step.name)
					}
					for _, item := range []struct {
						name      string
						directory bool
					}{{"occupied", false}, {"foreign", true}} {
						dst := filepath.Join(t.TempDir(), "target")
						marker := dst
						if item.directory {
							if err := os.Mkdir(dst, 0700); err != nil {
								t.Fatal(err)
							}
							marker = filepath.Join(dst, "notes")
						}
						if err := os.WriteFile(marker, []byte("keep"), 0600); err != nil {
							t.Fatal(err)
						}
						attempt := opt
						attempt.Out = dst
						report, err := Export(attempt)
						if err == nil || report == nil || report.Published {
							t.Fatal(item, err)
						}
						if b, err := os.ReadFile(marker); err != nil || string(b) != "keep" {
							t.Fatal(item, err)
						}
						check(item.name)
					}
					stale := func() {
						snap, close, err := Fresh(p)
						if err != nil {
							t.Fatal(err)
						}
						defer close()
						attempt := opt
						attempt.Snapshot = snap
						snap.DirtySources = []string{file}
						rejectSource(t, attempt, file, CodeDirtySource)
						check("dirty")
						snap.DirtySources = nil
						change()
						rejectSource(t, attempt, file, CodeImport)
						check("imported")
						restore()
						attempt.Progress = func(f float32, _ string) {
							if f == .7 {
								change()
							}
						}
						rejectSource(t, attempt, file, CodeImport)
						check("racing")
						restore()
					}
					stale()
					t.Logf("identity %s/%s/first checked", game, mode)
					other := filepath.Join(t.TempDir(), "relocated game")
					if err := os.Rename(p.Root, other); err != nil {
						t.Fatal(err)
					}
					relocated, err := project.Load(other)
					if err != nil {
						t.Fatal(err)
					}
					opt.Project = relocated
					opt.Out = filepath.Join(t.TempDir(), "clean")
					retry := standaloneBuild(t, opt)
					if retry.Inputs != first.Inputs || retry.Hash != first.Hash {
						t.Fatal("fresh destination changed build inputs or packaged content", retry.Inputs, first.Inputs, retry.Hash, first.Hash)
					}
					checkRelocatedBuild(t, first, retry)
					t.Logf("identity %s/%s/relocated checked", game, mode)
					if target == "web" {
						checkWebPlayer(t, root, retry, relocated, game, "publication")
					} else {
						runStandalone(t, retry, other)
					}
					check("retry")
					verifyImporterChange(t, opt, retry, file)
					t.Logf("identity %s/%s/importer checked", game, mode)
					checkInvalidProject(t, game, opt, check)
				})
			}
		})
	}
}

func rejectSource(t *testing.T, opt Options, file, code string) {
	t.Helper()
	r, err := Export(opt)
	if err == nil || r == nil || r.Published || !r.Blocked || !slices.ContainsFunc(r.Issues, func(is Issue) bool { return is.File == file && is.Code == code }) {
		t.Fatalf("expected %s at %s, got %v %+v", code, file, err, r)
	}
}

func checkRelocatedBuild(t *testing.T, first, relocated *Report) {
	t.Helper()
	diff, err := Compare(first, relocated)
	if err != nil || len(diff.Settings) != 0 || len(diff.Changes) != 0 || diff.NewPayload != 0 || first.Layout.Prepared != relocated.Layout.Prepared {
		t.Fatalf("different data after project move: %v, %+v", err, diff)
	}
	if first.Payload != relocated.Payload {
		if first.Profile == bundle.Release {
			t.Fatal("Release payload changed despite -trimpath")
		}
		t.Log("Development executable retains source locations. Prepared game data matched.")
	}
}

type nextImporter struct{ *atlas.Importer }

func (n nextImporter) Version() int { return n.Importer.Version() + 1 }

func verifyImporterChange(t *testing.T, opt Options, old *Report, marker string) {
	t.Helper()
	ws, err := projects.OpenWorkspace(opt.Project, "", false)
	if err != nil {
		t.Fatal(err)
	}
	imps, err := run.Importers(ws)
	if err != nil {
		t.Fatal(err)
	}
	next := pipeline.NewImporterRegistry()
	imps.Each(func(imp pipeline.Importer) {
		if imp.ID() == "texture" {
			base, ok := imp.(*atlas.Importer)
			if !ok {
				t.Fatalf("texture importer %T", imp)
			}
			imp = nextImporter{base}
		}
		if err := next.Register(imp); err != nil {
			t.Fatal(err)
		}
	})
	pl, err := pipeline.Open(opt.Project, next, log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	if _, _, err := pl.Scan(); err != nil {
		t.Fatal(err)
	}
	batch, err := pl.ImportAllContext(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Failed) > 0 || len(batch.Retry) > 0 {
		t.Fatal("reimport", batch.Failed, batch.Retry)
	}
	i := slices.IndexFunc(old.Layout.Assets, func(r AssetRecord) bool { return r.Source == marker })
	if i < 0 {
		t.Fatal("missing marker")
	}
	from := old.Layout.Assets[i]
	found := false
	for _, entry := range batch.Imported {
		if entry.ID.String() == from.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("importer version did not invalidate the texture cache")
	}
	opt.Snapshot = Take(pl)
	opt.Compare = old
	opt.Out = filepath.Join(t.TempDir(), "reimported")
	rep := standaloneBuild(t, opt)
	if rep.ProjectInputs == old.ProjectInputs || rep.Inputs == old.Inputs || rep.RuntimeInputs != old.RuntimeInputs || rep.Hash != old.Hash || rep.Comparison == nil || !slices.ContainsFunc(rep.Comparison.Changes, func(c Change) bool {
		return c.ID == from.ID && slices.Contains(c.Changes, "importer") && !slices.Contains(c.Changes, "content")
	}) {
		t.Fatal("version-only importer change", rep.ProjectInputs, old.ProjectInputs, rep.Hash, old.Hash)
	}
}
