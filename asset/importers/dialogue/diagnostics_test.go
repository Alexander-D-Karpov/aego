package dialogue_test

import (
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/dialogue"
	"go.akarpov.ru/aego/asset/pipeline"
	graph "go.akarpov.ru/aego/format/dialogue"
)

func TestInvalidDialogueSources(t *testing.T) {
	imp := dialogue.Importer{}
	if code := pipeline.ImportErrorCode(imp); code != asset.CodeDialogue {
		t.Fatal(code)
	}
	for _, tc := range []struct{ name, want string }{
		{"no-exit", "no path to an end"},
		{"unknown-node", "unknown node type"},
		{"unknown-speaker", "unknown speaker \"Mira\""},
		{"broken-branch", "missing"},
		{"stale-signature", "incompatible result at call \"grant\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "testdata/" + tc.name + ".aedialogue"
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			r, err := imp.Import(&pipeline.ImportContext{Path: path, Source: data})
			if r != nil || err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), path) {
				t.Fatalf("want %s in diagnostic for %s, got %v", tc.want, path, err)
			}
		})
	}
}

func TestDuplicateRewardAndStaleSave(t *testing.T) {
	const path = "testdata/reward-twice.aedialogue"
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := (dialogue.Importer{}).Import(&pipeline.ImportContext{Path: path, Source: src})
	if err != nil {
		t.Fatal(err)
	}
	g, err := graph.Decode(imp.Artifacts[0].Data, path)
	if err != nil {
		t.Fatal(err)
	}
	warnings := g.Warnings()
	if len(warnings) != 1 || !strings.Contains(warnings[0], `"first" and "second" call reward(coins) again`) {
		t.Fatal(warnings)
	}
	run, err := g.Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	state := run.Snapshot()
	old, err := os.ReadFile("testdata/stale.node")
	if err != nil {
		t.Fatal(err)
	}
	state.Node = strings.TrimSpace(string(old))
	if next, err := g.Restore(state, 2); err != graph.ErrStale || next != nil || run.Node() != "first" {
		t.Fatal(next, err)
	}
}
