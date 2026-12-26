package editor

import (
	"bytes"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

func TestGroupCommentAndLayoutAreNotGameplay(t *testing.T) {
	base, _ := graphDocuments(t)
	v := base.doc.View.(*graphView)
	v.refresh()
	d, err := dialogue.Parse(v.doc.Source.Code.Bytes(), v.doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	annotate := func(key, text string) {
		t.Helper()
		v.annotate(key)
		q := v.ed.TakeQuestions()
		q[0].Submit([]string{text})
		v.refresh()
	}
	v.selectCard("stay", false)
	v.selectCard("answer", true)
	annotate("frame", "Reply flow")
	if v.editErr != nil || v.cards[v.index["stay"]].frame != "Reply flow" || v.cards[v.index["leave"]].frame != "" {
		t.Fatal("frame", v.editErr)
	}
	annotate("note", "Consent required")
	if v.editErr != nil || v.cards[v.index["answer"]].note != "Consent required" {
		t.Fatal("note", v.editErr)
	}
	saved := bytes.Clone(v.doc.Source.Code.Bytes())
	annotate("note", strings.Repeat("x", 1025))
	if v.editErr == nil || !bytes.Equal(saved, v.doc.Source.Code.Bytes()) {
		t.Fatal("excessive note was accepted")
	}
	changed, err := dialogue.Parse(saved, "saved")
	if err != nil || !bytes.Equal(d.Binary(), changed.Binary()) {
		t.Fatal("authoring markup changed prepared graph", err)
	}
	docs := v.ed.Docs
	req := document.AssetRequest{Asset: v.doc.Asset, Kind: asset.ArtDialogue, Path: v.doc.Path}
	if err := docs.SaveAsset(v.doc); err != nil {
		t.Fatal(err)
	}
	v.zoom = 1.125
	v.center = mathx.V2(123, 456)
	v.lines.visible = true
	v.fold()
	if v.doc.Dirty() {
		t.Fatal("fold wrote to the source")
	}
	if err := docs.CloseAsset(req.Asset, false); err != nil {
		t.Fatal(err)
	}
	tab, err := docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	restored := tab.View.(*graphView)
	restored.refresh()
	if restored.selected != "answer" || restored.center != v.center || restored.zoom != v.zoom || !restored.lines.visible || !restored.cards[restored.index["answer"]].folded || !restored.cards[restored.index["stay"]].folded {
		t.Fatal("lost local view", restored.layout)
	}
}

func TestGraphKeyFocus(t *testing.T) {
	v, _ := graphDocuments(t)
	ui := core.New(text.NewFont(14, 1, 16, 13))
	state := &input.State{}
	frame := &services.Frame{UI: ui, Focused: true}
	step := func(k input.Scancode) {
		state.BeginFrame()
		state.ApplyKeyDown(k, 0, 0, false)
		ui.Begin(state, mathx.V2(920, 640), 1)
		v.draw(frame, mathx.Rect{W: 920, H: 640})
		ui.End()
		state.ApplyKeyUp(k, 0, 0)
	}
	step(input.KeyRight)
	if v.selected != "answer" {
		t.Fatal(v.selected)
	}
	step(input.KeyL)
	if !v.lines.visible {
		t.Fatal("lines hidden")
	}
	step(input.KeySpace)
	if !v.cards[v.index["answer"]].folded {
		t.Fatal("keyboard fold")
	}
	step(input.KeySlash)
	if !ui.WantsKeyboard() {
		t.Fatal("search focus")
	}
	step(input.KeyD)
	if v.doc.Dirty() {
		t.Fatal("duplicate shortcut while typing")
	}
	frame.Focused = false
	ui.CancelFocus()
	step(input.KeyD)
	if v.doc.Dirty() {
		t.Fatal("duplicate shortcut outside tab")
	}
	frame.Focused = true
	step(input.KeyD)
	if !v.doc.Dirty() {
		t.Fatal("duplicate shortcut did not work", v.editErr)
	}
}
