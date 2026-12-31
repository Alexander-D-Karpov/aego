package editor

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
)

func TestNewDialoguePresets(t *testing.T) {
	labels, sources := presets()
	if len(labels) != 6 || len(sources) != len(labels) {
		t.Fatal(labels)
	}
	for i, src := range sources {
		t.Run(labels[i], func(t *testing.T) {
			doc, err := dialogue.Parse([]byte(src), labels[i])
			if err != nil {
				t.Fatal(err)
			}
			trials := []dialogue.Trial{{Entry: "start"}}
			if src == gated {
				trials = append(trials, dialogue.Trial{Entry: "start", Globals: []aetext.Field{{Name: "station.power", Value: aetext.Bool(true)}}})
			}
			report, err := doc.Graph().Explore(trials, 3, 60)
			if err != nil || len(report.Finals) == 0 || report.Truncated || report.DeadEnd != nil {
				t.Fatal(report, err)
			}
			for _, path := range report.Finals {
				r, n, err := doc.Graph().Replay(trials[path.Trial], path.Steps)
				if err != nil || n != len(path.Steps) || r.Result() != path.Result {
					t.Fatal(r, n, err)
				}
			}
		})
	}
}

func TestReplayStopsAtFirstChangedAnswer(t *testing.T) {
	v, _ := graphDocuments(t)
	v.panel.scenario = dialogue.Trial{Entry: "start"}
	v.recordTrial(nil)
	v.recordTrial(v.preview.Routes()[:1])
	if v.preview.Result() != "accept" {
		t.Fatal(v.preview)
	}
	v.panel.scenario.Entry = "other"
	if err := v.edit("answer", func(n *aetext.Node) { n.Blocks = n.Blocks[1:] }); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	v.replayTrial(v.panel.path)
	if v.selected != "answer" || v.panel.at != 0 || v.editErr == nil || !strings.Contains(v.editErr.Error(), "accepted") {
		t.Fatalf("%s %d %v", v.selected, v.panel.at, v.editErr)
	}
	if err := v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	v.replayTrial(v.panel.path)
	if v.editErr != nil || v.preview.Result() != "accept" || v.panel.at != 1 {
		t.Fatalf("%s %d %v", v.selected, v.panel.at, v.editErr)
	}
}

func TestDuplicateActionWarning(t *testing.T) {
	v, _ := graphDocuments(t)
	var next port
	ports(v.parsed.Blocks[0], func(_ *aetext.Node, p port) { next = p })
	if err := v.insert(next, "action", "reward"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if _, err := v.paste(v.copySelection(), ""); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if !strings.Contains(strings.Join(v.graph.Warnings(), " "), "duplicate effects") {
		t.Fatal(v.graph.Warnings())
	}
	if err := v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if len(v.graph.Warnings()) != 0 {
		t.Fatal(v.graph.Warnings())
	}
}

func TestOptionConditionsAndTrialFacts(t *testing.T) {
	v, _ := graphDocuments(t)
	if err := v.doc.Binding.ApplySource(v.rev, []byte(questOffer)); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if err := v.addOption("answer"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	last := v.parsed.Blocks[v.index["answer"]].Blocks[2]
	if err := v.setGuard(attr(last), "enabled", comparison("quest.accepted", "eq", aetext.Bool(true)), false); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	v.panel.scenario.Entry = "start"
	v.recordTrial(nil)
	v.recordTrial(v.preview.Routes())
	option, ok := v.preview.Offer(2)
	if !ok || option.Enabled || option.Reason != "dialogue.locked" {
		t.Fatal(option, v.editErr)
	}
	v.panel.scenario.Globals = []aetext.Field{{Name: "quest.accepted", Value: aetext.Bool(true)}}
	v.replayTrial(v.panel.path)
	if v.preview.Node() != "answer" {
		t.Fatal("recorded initial condition changed")
	}
	v.recordTrial(nil)
	if v.preview.Node() != "resume" {
		t.Fatal("expected the accepted quest")
	}
	if err := v.setGuard(attr(last), "enabled", aetext.Value{}, true); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if _, ok := v.parsed.Blocks[v.index["answer"]].Blocks[2].Field("reason"); ok {
		t.Fatal("orphan reason")
	}
}
