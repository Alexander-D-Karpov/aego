//go:build !js

package export

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/project"
)

func profileProject(t *testing.T, game string) *project.Project {
	t.Helper()
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	opt := projects.Options{Engine: root, Dir: filepath.Join(t.TempDir(), "game")}
	switch game {
	case "new":
		opt.Template = projects.TemplateEmpty
	case "template":
		opt.Template = projects.Template2D
	default:
		src, err := project.Load(projects.ExampleDir(root, game))
		if err != nil {
			t.Fatal(err)
		}
		opt.Example = game
		opt.Module = src.Module
	}
	p, err := projects.Create(opt)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var profileGames = []string{"last-signal", "platformer-stable", "ui-coop", "topdown", "new", "template"}

func TestCheckProfileMatrix(t *testing.T) {
	for _, game := range profileGames {
		t.Run(game, func(t *testing.T) {
			p := profileProject(t, game)
			var presets []project.BuildPreset
			for _, target := range []string{"linux/amd64", "darwin/arm64", "darwin/amd64", "windows/amd64", "web"} {
				for _, mode := range []string{project.BuildServer, project.BuildMobile} {
					first := project.BuildPreset{Mode: mode, Target: target, MaxBytes: 1 << 30}.Duplicate(mode + " " + strings.ReplaceAll(target, "/", " "))
					copy := first.Duplicate(first.Name + " copy")
					if first.ID == copy.ID || first.ID == "" {
						t.Fatal(first, copy)
					}
					presets = append(presets, first, copy)
				}
			}
			p.Builds = presets
			if err := p.Save(); err != nil {
				t.Fatal(err)
			}
			p, err := project.Load(p.Root)
			if err != nil || !slices.Equal(p.Builds, presets) {
				t.Fatal(err, p)
			}
			snap, done, err := Fresh(p)
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			for i := 1; i < len(presets); i += 2 {
				b := presets[i]
				target := strings.ReplaceAll(strings.ReplaceAll(b.Target, "darwin", "macos"), "/", "-")
				t.Run(target+"/"+b.Mode, func(t *testing.T) {
					checkPreflight(t, p, snap, b)
					t.Logf("profile %s/%s/%s checked", game, target, b.Mode)
				})
			}
		})
	}
}

func checkPreflight(t *testing.T, p *project.Project, snap *Snapshot, b project.BuildPreset) *Preflight {
	t.Helper()
	dir := t.TempDir()
	opt := Options{Project: p, Snapshot: snap, Target: b.Target, Profile: b.Mode, PresetID: b.ID, MaxBytes: b.MaxBytes, CheckOnly: true, Out: dir}
	r, err := Export(opt)
	if r == nil || r.Preflight == nil || r.Preflight.CanBuild || r.Preflight.PreparedBytes <= 0 || r.Published || r.Binary != "" || r.Out != "" || r.Target != b.Target || r.Profile != b.Mode || r.PresetID != b.ID || r.Inputs == "" {
		t.Fatalf("check %+v: %v", r, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	if b.Mode == project.BuildServer {
		if err == nil || !r.Blocked || !slices.Equal(r.Modules, builtin.Headless().IDs()) || !slices.ContainsFunc(r.Issues, func(x Issue) bool {
			return x.Code == CodePreflight && strings.HasSuffix(x.File, ".aescene") && x.Node != "" && strings.Contains(x.Message, "render2d")
		}) {
			t.Fatal("client scene was not diagnosed", err, r.Issues)
		}
	} else if err != nil || r.Blocked || len(r.Preflight.Screens) != 2 || r.Preflight.RenderScale <= 0 || r.Preflight.DirectTouch != p.Window.DirectTouch {
		t.Fatal(err, r.Issues, r.Preflight)
	}
	return r.Preflight
}
