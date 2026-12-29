//go:build !js

package export

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

func TestCheckRejectsInvalidProject(t *testing.T) {
	for _, mode := range []string{bundle.Development, bundle.Release} {
		t.Run(mode, func(t *testing.T) {
			p := profileProject(t, "new")
			opt := Options{Project: p, Profile: mode, Out: filepath.Join(t.TempDir(), "game")}
			checkInvalidProject(t, "new", opt, func(string) {})
			if _, err := os.Stat(opt.Out); !os.IsNotExist(err) {
				t.Fatal("unexpected output", err)
			}
		})
	}
}

func checkInvalidProject(t *testing.T, game string, opt Options, preserved func(string)) {
	t.Helper()
	opt.CheckOnly = true
	if report, err := Export(opt); err != nil || report == nil || report.Blocked || report.Published {
		t.Fatal("valid project before checks", game, err)
	}
	reject := func(label, code, file string, attempt Options) {
		t.Helper()
		report, err := Export(attempt)
		if err == nil || report == nil || report.Published || !report.Blocked || !slices.ContainsFunc(report.Issues, func(issue Issue) bool {
			return issue.File == file && issue.Code == code && issue.Message != ""
		}) {
			if report == nil {
				t.Fatal(label, err)
			}
			t.Fatal(label, "expected", code, file, err, report.Issues)
		}
		preserved(label)
	}
	bad := opt
	bad.Target = "linux/unknown"
	reject("target", CodeTarget, project.FileName, bad)
	bad = opt
	bad.MaxBytes = 1
	reject("budget", CodeBudget, project.FileName, bad)
	const missingFont = `ui version=1 {
 root=node("14900000000000000000000000000010")
 size=[400,400]
 panel "Frame" version=1 id=node("14900000000000000000000000000010") {
   children=[node("14900000000000000000000000000011")]
 }
 label "Pilot" version=1 id=node("14900000000000000000000000000011") {
   rect=[12,12,360,70] font=asset("14900000000000000000000000000052") fontSize=24 text="Hello"
 }
}`
	for _, item := range []struct{ name, file, content, code string }{
		{"metadata", "assets/broken.png.meta", "meta { invalid = [", CodeMeta},
		{"scene", "scenes/broken.aescene", "scene version=1 {", CodeImport},
		{"font", "assets/broken.aeui", missingFont, asset.CodeGameDocument},
	} {
		path := filepath.Join(opt.Project.Root, item.file)
		if item.name == "metadata" {
			materialDependencyPNG(t, opt.Project, "assets/broken.png", color.NRGBA{A: 255})
		}
		if err := os.WriteFile(path, []byte(item.content), 0600); err != nil {
			t.Fatal(err)
		}
		reject(item.name, item.code, item.file, opt)
		if data, err := os.ReadFile(path); err != nil || string(data) != item.content {
			t.Fatal("changed source", item.file, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if item.name == "metadata" {
			if err := os.Remove(filepath.Join(opt.Project.Root, "assets/broken.png")); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Remove(path + pipeline.MetaSuffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if report, err := Export(opt); err != nil || report == nil || report.Blocked || report.Published {
		t.Fatal("valid project after recovery", game, err)
	}
}
