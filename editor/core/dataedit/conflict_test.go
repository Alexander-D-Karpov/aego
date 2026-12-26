package dataedit

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/project"
)

func TestStructuredAssetSaveRequiresExplicitExternalConflictResolution(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Data", false)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := pipeline.Open(p, pipeline.NewImporterRegistry(), log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	ed := &context.Editor{Pipeline: pl}
	s := New(ed)
	const path = "assets/settings.aedata"
	expected, external := []byte("original"), []byte("external edit")
	if err := os.WriteFile(pl.Abs(path), external, 0644); err != nil {
		t.Fatal(err)
	}
	reloaded := 0
	unchanged := func() bool { return true }
	keep := func(raw []byte) { expected = raw }
	reload := func() { reloaded++ }
	if err := s.guardSave(path, expected, unchanged, keep, reload); err == nil {
		t.Fatal("structured save silently overwrote an external edit")
	}
	questions := ed.TakeQuestions()
	if len(questions) != 1 || questions[0].Then == nil {
		t.Fatal("source conflict has no explicit resolution")
	}
	questions[0].Then(1) // Keep mine acknowledges the current disk baseline only.
	if !bytes.Equal(expected, external) || reloaded != 0 {
		t.Fatal("Keep mine discarded local edits instead of updating the baseline")
	}
	questions[0].Then(0)
	if reloaded != 0 {
		t.Fatal("an already answered conflict decision was applied again")
	}
	if actual, _ := os.ReadFile(pl.Abs(path)); !bytes.Equal(actual, external) {
		t.Fatal("conflict resolution silently saved a document")
	}
	if err := s.guardSave(path, expected, unchanged, keep, reload); err != nil {
		t.Fatal("acknowledged baseline could not be saved", err)
	}
	if err := os.WriteFile(pl.Abs(path), []byte("newer external edit"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := s.guardSave(path, expected, unchanged, keep, reload); err == nil {
		t.Fatal("a second disk change bypassed optimistic concurrency")
	}
	question := ed.TakeQuestions()[0]
	question.Then(0)
	if reloaded != 1 {
		t.Fatal("Reload did not route to the existing data model")
	}
	question.Then(1)
	if !bytes.Equal(expected, external) {
		t.Fatal("an answered Reload accepted a later Keep decision")
	}
}

func TestStructuredConflictDecisionRejectsStaleOwnerOrPipeline(t *testing.T) {
	for _, test := range []string{"owner", "pipeline"} {
		t.Run(test, func(t *testing.T) {
			p, err := project.Create(t.TempDir(), "Data", false)
			if err != nil {
				t.Fatal(err)
			}
			pl, err := pipeline.Open(p, pipeline.NewImporterRegistry(), log.Nop())
			if err != nil {
				t.Fatal(err)
			}
			defer pl.Close()
			ed := &context.Editor{Pipeline: pl}
			s := New(ed)
			const path = "assets/settings.aedata"
			if err := os.WriteFile(pl.Abs(path), []byte("external"), 0o644); err != nil {
				t.Fatal(err)
			}
			valid, applied := true, false
			if err := s.guardSave(path, []byte("old"), func() bool { return valid },
				func([]byte) { applied = true }, func() { applied = true }); err == nil {
				t.Fatal("external conflict was not detected")
			}
			questions := ed.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("conflict decision missing")
			}
			if test == "owner" {
				valid = false
			} else {
				ed.Pipeline = nil
			}
			questions[0].Then(1)
			questions[0].Then(0)
			if applied {
				t.Fatal("stale conflict decision changed the document")
			}
			if notice, ok := ed.LastNotice(); !ok || notice.Level != context.LevelWarn {
				t.Fatal("stale conflict decision was not reported")
			}
		})
	}
}
