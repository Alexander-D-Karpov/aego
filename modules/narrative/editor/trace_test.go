package editor

import (
	"testing"

	"go.akarpov.ru/aego/format/dialogue"
)

func TestBreakpointsKeepPreviewAndDocument(t *testing.T) {
	v, _ := graphDocuments(t)
	if err := v.doc.Binding.ApplySource(v.rev, []byte(questOffer)); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	rev := v.rev
	v.panel.scenario = dialogue.Trial{Entry: "start"}
	v.recordTrial(nil)
	d := &v.panel.debug
	d.conditions = true
	if !v.stopAtBreak(0) || v.selected != "status" || !d.inside || v.preview.Node() != "offer" {
		t.Fatal(v.selected, v.editErr)
	}
	if v.stopAtBreak(d.at + 1) {
		t.Fatal("unexpected condition")
	}
	v.finishTrace()
	if d.inside || v.selected != "offer" {
		t.Fatal(v.selected)
	}
	path := v.preview.Routes()
	v.recordTrial(path)
	path = append(path, v.preview.Routes()[0])
	d.breaks = map[string]bool{"record": true}
	v.recordTrial(path)
	if !v.stopAtBreak(2) || v.selected != "record" {
		t.Fatal(v.selected, v.editErr)
	}
	x := d.log.Visits[d.at].Changes
	if len(x) != 1 || x[0].Name != "quest.accepted" || x[0].Before.Bool || !x[0].After.Bool {
		t.Fatal(x)
	}
	v.showVisit(d.at - 1)
	if v.selected != "answer" {
		t.Fatal(v.selected)
	}
	v.finishTrace()
	v.replayTrial(path[:1])
	if a, err := v.preview.Value("quest.accepted"); err != nil || a.Bool {
		t.Fatal(a, err)
	}
	if v.doc.Source.Code.Rev() != rev {
		t.Fatal("debug changed graph")
	}
}
