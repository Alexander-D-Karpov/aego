package shell

import (
	"os"
	"sort"
	"strings"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/problems"
)

// Capture on the UI thread. A completed run cannot attach line numbers to a newer buffer or another scene.
func (a *App) captureTestInputs(req context.TestRequest) func() bool {
	docs := a.ctx.Docs
	if docs == nil {
		return nil
	}
	full := req.File == "" || context.IsTestFixture(req.File)
	scripts := map[*document.ScriptDocument]func() bool{}
	for _, d := range docs.Scripts() {
		if d.ReadOnly || !full && !strings.HasSuffix(d.Path, ".aes") {
			continue
		}
		path, c, rev := d.Path, d.Code, d.Code.Rev()
		scripts[d] = func() bool { return d.Path == path && d.Code == c && c.Rev() == rev }
	}
	scenes := map[*document.SceneDocument]func() bool{}
	var check func() bool
	if full {
		if pl := a.ctx.Pipeline; pl != nil {
			rev := pl.Revision()
			check = func() bool { return a.ctx.Pipeline == pl && pl.Revision() == rev }
		}
		for _, d := range docs.Docs() {
			if d.IsPlay() {
				continue
			}
			path, h, rev, version, sc := d.Path, d.History, d.EditRevision(), d.History.Version(), d.Scene()
			scenes[d] = func() bool {
				return d.Path == path && d.History == h && d.Scene() == sc && d.EditRevision() == rev && h.Version() == version
			}
		}
	}
	return func() bool {
		if a.ctx.Docs != docs || check != nil && !check() {
			return false
		}
		seen := 0
		for _, d := range docs.Scripts() {
			if match := scripts[d]; match != nil {
				if !match() {
					return false
				}
				seen++
			} else if !d.ReadOnly && (full || strings.HasSuffix(d.Path, ".aes")) && d.Dirty() {
				return false
			}
		}
		if seen != len(scripts) {
			return false
		}
		if !full {
			return true
		}
		seen = 0
		for _, d := range docs.Docs() {
			if d.IsPlay() {
				continue
			}
			if match := scenes[d]; match != nil {
				if !match() {
					return false
				}
				seen++
			} else if d.Dirty() {
				return false
			}
		}
		return seen == len(scenes)
	}
}

// TestInputsCurrent also guards file publication before a completed run reaches the panels.
func (a *App) TestInputsCurrent() bool {
	return a.testsCurrent == nil || a.testsCurrent()
}

func (a *App) invalidateTestResults() {
	if a.testsCurrent != nil && !a.testRun.Running && !a.testsCurrent() {
		a.testRun.Stale = true
		a.testRun.Calls = nil
		if a.profiler != nil {
			a.profiler.SetScenario("", nil)
		}
		a.testRevision++
		a.testsCurrent = nil
	}
}

// Test failures are navigable but do not block Play or change the game's compile status.
func (a *App) testChecks() problems.Source {
	return problems.Source{
		Revision: func() uint64 { return a.testRevision },
		Append: func(dst []problems.Diagnostic) []problems.Diagnostic {
			run := &a.testRun
			if run.Stale || run.Running {
				return dst
			}
			for _, d := range run.Diagnostics {
				sev := problems.Warning
				if d.Error {
					sev = problems.Error
				}
				dst = append(dst, problems.Diagnostic{Owner: "tests", Code: d.Code, Severity: sev, Message: d.Message, Subject: problems.Subject{Kind: problems.SubjectFile, File: d.Path, Line: d.Line, Col: d.Col}})
			}
			for _, item := range run.Cases {
				if item.Failure == "" || item.Target == "" {
					continue
				}
				dst = append(dst, problems.Diagnostic{Owner: "tests", Code: item.Code, Severity: problems.Error, Message: item.Name + " · " + item.Failure, Subject: problems.Subject{Kind: problems.SubjectFile, File: item.Target, Line: item.TargetLine, Col: 1, Field: item.Name}})
			}
			return dst
		},
	}
}

func (a *App) testFiles() []string {
	if a.ctx.Project == nil || a.opt.RunTests == nil {
		return nil
	}
	root, err := os.OpenRoot(a.ctx.Project.Root)
	if err != nil {
		return nil
	}
	defer root.Close()
	var paths []string
	for _, folder := range []string{"tests/scenarios", "tests/ui"} {
		dir, err := root.Open(folder)
		if err != nil {
			continue
		}
		entries, _ := dir.ReadDir(4096)
		dir.Close()
		for _, e := range entries {
			name := folder + "/" + e.Name()
			if e.Type().IsRegular() && context.IsTestFixture(name) {
				paths = append(paths, name)
			}
		}
	}
	sort.Strings(paths)
	return paths
}
