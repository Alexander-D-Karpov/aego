package sequence_test

import (
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/sequence"
	"go.akarpov.ru/aego/asset/pipeline"
)

func TestInvalidSequenceSources(t *testing.T) {
	imp := sequence.Importer{}
	if code := pipeline.ImportErrorCode(imp); code != asset.CodeSequence {
		t.Fatal(code)
	}
	for _, tc := range []struct{ name, want string }{
		{"outside", "clip \"Shot0\" exceeds its interval [0,181), duration 180"},
		{"camera", "Bridge.active, tracks \"First\"/\"Last\" clips \"Shot0\"/\"Shot1\" overlap [60,120)"},
		{"property", "Lever.angle, tracks \"First\"/\"Last\" clips \"Shot0\"/\"Shot1\" overlap [60,120)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "testdata/" + tc.name + ".aesequence"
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
