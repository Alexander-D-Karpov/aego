package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/document"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
)

func TestNavigationWaitsForCurrentAnalysis(t *testing.T) {
	for _, cancel := range []string{"escape", "cursor", "edit", "tab", "reload", "frame", "stop"} {
		t.Run(cancel, func(t *testing.T) {
			root := t.TempDir()
			ws, err := workspace.Open(workspace.Config{Root: root, Module: "game"})
			if err != nil {
				t.Fatal(err)
			}
			jobs := &queuedAnalysisJobs{}
			h := NewHost(langsvc.New(ws, jobs))
			h.dock = edws.New(root, nil)
			doc := &document.ScriptDocument{Path: "scripts/test.aes", Code: code.New([]byte("package test\nvar a=1\n"))}
			p := h.show(doc)
			defer p.releaseDoc()
			h.active = p
			h.dock.Focus(p.ID())
			doc.Code.SetCursor(3, false)
			if !p.waitForCode(navDefinition, 1) || !p.waitForCode(navReport, 1) || h.pendingNavigation == nil || h.pendingNavigation.action != navReport || !h.pendingNavigation.current(h) {
				t.Fatal("not queued")
			}
			jobs.completeWork(t)
			state := new(input.State)
			switch cancel {
			case "escape":
				state.ApplyKeyDown(input.KeyEscape, 0, 0, false)
			case "cursor":
				doc.Code.SetCursor(2, false)
			case "edit":
				doc.Code.Replace(0, 0, " ")
			case "tab":
				h.active = nil
			case "reload":
				p.resync()
			case "frame":
				h.pendingNavigation.frame++
			case "stop":
				h.pendingNavigation.stop++
			}
			jobs.deliver(t)
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Begin(state, mathx.Vec2{X: 420, Y: 300}, 1)
			p.finishNavigation(ui)
			ui.End()
			if h.pendingNavigation != nil || len(h.queue) > 0 {
				t.Fatal("stale command survived")
			}
		})
	}
}
