package scripteditor

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
)

func TestRecoveredSourceConflictButtons(t *testing.T) {
	for _, choice := range []string{"keep", "reload"} {
		t.Run(choice, func(t *testing.T) {
			root := t.TempDir()
			previous := document.NewManager(document.Options{Root: root})
			const path = "assets/radio.aedialogue"
			disk := []byte("disk")
			draft := []byte("draft")
			if err := document.WriteAtomic(previous.Abs(path), disk); err != nil {
				t.Fatal(err)
			}
			original, err := previous.OpenScript(path)
			if err != nil {
				t.Fatal(err)
			}
			original.Code.ReplaceSnapshot(draft, false)
			if n, err := previous.WriteRecovery(); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			docs := document.NewManager(document.Options{Root: root})
			ws, err := workspace.Open(workspace.Config{Root: root, Module: "game"})
			if err != nil {
				t.Fatal(err)
			}
			host := NewHost(langsvc.New(ws, nil))
			host.Autosave = true
			ed := &context.Editor{Docs: docs, Commands: command.New()}
			host.Attach(Deps{Docs: ed, Notices: ed, Commands: ed.Commands}, edws.New(root, nil))
			defer host.offDocs()
			p := host.panels[path]
			if p == nil || !p.conflict || !p.doc.Conflict {
				t.Fatal("no recovery decision in Code")
			}
			defer p.releaseDoc()
			clone := newPanel(host, p.doc)
			defer clone.releaseDoc()
			clone.clone = true
			host.clones["second"] = clone
			host.autosave(0)
			host.autosave(AutosaveDelay + 1)
			if got, err := docs.ReadSource(path); err != nil || !bytes.Equal(got, disk) {
				t.Fatal("autosave lost disk version", err)
			}
			if !p.doc.Dirty() || !clone.conflict {
				t.Fatal("lost pending recovery")
			}
			ui, state := core.New(nil), &input.State{}
			rect := mathx.Rect{W: 164, H: 26}
			hit := mathx.Vec2{X: 146, Y: 12}
			if choice == "reload" {
				hit.X -= 30
			}
			draw := func() { ui.Begin(state, mathx.Vec2{X: rect.W, Y: rect.H}, 1); p.drawConflict(ui, rect); ui.End() }
			state.BeginFrame()
			state.ApplyMouseMove(hit, mathx.Vec2{})
			state.ApplyMouseDown(hit, input.MouseLeft)
			draw()
			state.BeginFrame()
			state.ApplyMouseUp(hit, input.MouseLeft)
			draw()
			if p.doc.Conflict || p.conflict || clone.conflict || p.doc != clone.doc {
				t.Fatal("selection did not apply to both views")
			}
			if choice == "keep" {
				if !p.doc.Dirty() || !bytes.Equal(p.doc.Code.Bytes(), draft) {
					t.Fatal("lost recovered edits")
				}
			} else if p.doc.Dirty() || !bytes.Equal(p.doc.Code.Bytes(), disk) {
				t.Fatal("failed to reload disk copy")
			}
		})
	}
}
