package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
)

func TestCodeViewReopensSharedVolatileHistory(t *testing.T) {
	root := t.TempDir()
	ws, err := workspace.Open(workspace.Config{Root: root, Module: "game"})
	if err != nil {
		t.Fatal(err)
	}
	docs := document.NewManager(document.Options{Root: root})
	const path = "assets/clip.wav.meta"
	if err := document.WriteAtomic(docs.Abs(path), []byte("saved metadata\n")); err != nil {
		t.Fatal(err)
	}
	d, err := docs.OpenScript(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Code.AttachVolatile(); err != nil {
		t.Fatal(err)
	}
	if changed, err := d.Code.ReplaceVolatile(d.Code.Rev(), []byte("private audio edit")); err != nil || !changed || !d.Code.Undo() {
		t.Fatal("cannot prepare clean Code with hidden redo", err)
	}
	ed := &context.Editor{Docs: docs, Commands: command.New()}
	h := NewHost(langsvc.New(ws, nil))
	h.Attach(Deps{Docs: ed, Notices: ed, Commands: ed.Commands}, edws.New(root, nil))
	defer h.offDocs()
	panel := h.show(d)
	journal := d.Code
	h.requestClose(panel)
	for len(h.queue) > 0 {
		queue := h.queue
		h.queue = nil
		for _, fn := range queue {
			fn()
		}
	}
	if docs.Script(path) != d || d.Code != journal || !journal.CanRedo() {
		t.Fatal("closing Code discarded the hidden structured history")
	}
	reopened := h.show(d)
	if reopened.doc != d || reopened.doc.Code != journal || !journal.Redo() || !journal.VolatileDirty() {
		t.Fatal("reopening Code did not restore the shared redo branch")
	}
	if err := docs.DiscardScript(d); err != nil {
		t.Fatal("explicit discard failed", err)
	}
	h.close(reopened)
}
