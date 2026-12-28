package export

import (
	"bytes"
	"slices"
	"testing"
)

func TestExportCompareStableID(t *testing.T) {
	const id = "7fffffffffffffff8000000000000001"
	makeReport := func() *Report {
		a := AssetRecord{ID: id, Source: "a.scene", Version: 1, Bundle: "core", Stored: 25, Charged: 25}
		b := Block{Owners: []string{id}, Path: "x", Physical: 25, Encoding: "stored"}
		return &Report{Version: 1, Published: true, Output: &Footprint{Total: 25, Data: 25}, Layout: &Composition{Version: 1, Assets: []AssetRecord{a}, Blocks: []Block{b}, Payload: 25}}
	}
	before, after := makeReport(), makeReport()
	var buf bytes.Buffer
	if err := after.JSON(&buf); err != nil || !bytes.Contains(buf.Bytes(), []byte(id)) || bytes.Contains(buf.Bytes(), []byte(`"Hi"`)) {
		t.Fatal("asset ID lost", err)
	}
	a := &after.Layout.Assets[0]
	a.Source = "b.scene"
	a.Bundle = "shared"
	a.Version++
	a.Dependencies = []string{"7fffffffffffffff8000000000000002"}
	after.Layout.Blocks[0].Encoding = "flate"
	delta, err := Compare(before, after)
	if err != nil || len(delta.Changes) != 1 || !slices.Equal(delta.Changes[0].Changes, []string{"moved", "bundle", "importer", "dependencies", "compression"}) || delta.NewPayload != 25 {
		t.Fatal(delta, err)
	}
	after.Layout.Blocks[0].Path = "y"
	delta, err = Compare(before, after)
	if err != nil || !slices.Contains(delta.Changes[0].Changes, "content") {
		t.Fatal(delta, err)
	}
	after.Version++
	if _, err := Compare(before, after); err == nil {
		t.Fatal("incompatible report accepted")
	}
}
