package export

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestExportCompareStableID(t *testing.T) {
	const id = "7fffffffffffffff8000000000000001"
	makeReport := func() *Report {
		a := AssetRecord{ID: id, Source: "a.scene", Version: 1, Bundle: "core", Stored: 25, Charged: 25}
		b := Block{Owners: []string{id}, Path: "x", Physical: 25, Encoding: "stored"}
		return &Report{Version: 1, DataSize: 25, Published: true, Output: &Footprint{Total: 25, Data: 25}, Layout: &Composition{Version: 1, Assets: []AssetRecord{a}, Blocks: []Block{b}, Payload: 25}}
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

func TestExportComparePhysicalBlocks(t *testing.T) {
	const a = "7fffffffffffffff8000000000000001"
	const b = "7fffffffffffffff8000000000000002"
	fixture := func() *Report {
		digest := strings.Repeat("1", 64)
		asset := AssetRecord{ID: a, Source: "a", Prepared: 21, Stored: 21, Charged: 21}
		entry := Block{Owners: []string{a}, Path: "artifacts/" + digest[:24] + ".scene", Kind: "scene", Package: "core", Physical: 21, Prepared: 21, Encoding: "stored", Hash: digest[:16], SHA256: digest}
		return &Report{Version: 1, Published: true, DataSize: 25, Output: &Footprint{Data: 25, Total: 25}, Layout: &Composition{Version: 1, ManifestBytes: 3, ArchiveBytes: 22, Overhead: 1, Prepared: 21, Assets: []AssetRecord{asset}, Blocks: []Block{entry}, Payload: 21}}
	}
	before, after := fixture(), fixture()
	entry := &after.Layout.Blocks[0]
	entry.Package = "level-b"
	after.PresetID = b
	before.DefaultsHash = "first"
	after.DefaultsHash = "second"
	delta, err := Compare(before, after)
	if err != nil || len(delta.Changes) != 1 || !slices.Equal(delta.Changes[0].Changes, []string{"package"}) || !slices.Equal(delta.Settings, []string{"preset", "defaults"}) || delta.NewPayload != 0 {
		t.Fatal(delta, err)
	}
	entry.Package = "core"
	entry.Owners = append(entry.Owners, b)
	after.Layout.Assets = append(after.Layout.Assets, AssetRecord{ID: b, Source: "b", Prepared: 21, Stored: 21})
	delta, err = Compare(before, after)
	if err != nil || len(delta.Changes) != 2 || !slices.Equal(delta.Changes[0].Changes, []string{"sharing"}) || delta.NewPayload != 0 {
		t.Fatal(delta, err)
	}
	after = fixture()
	after.Layout.Blocks[0].SHA256 = strings.Repeat("1", 63) + "a"
	delta, err = Compare(before, after)
	if err != nil || len(delta.Changes) != 1 || !slices.Equal(delta.Changes[0].Changes, []string{"content"}) || delta.NewPayload != 21 {
		t.Fatal(delta, err)
	}
	before.Layout.Blocks[0].SHA256 = ""
	delta, err = Compare(before, after)
	if err != nil || len(delta.Changes) != 0 || delta.NewPayload != 0 {
		t.Fatal("old v1 report", delta, err)
	}
	for name, breakReport := range map[string]func(*Report){
		"bad digest":   func(r *Report) { r.Layout.Blocks[0].SHA256 = "broken" },
		"extra data":   func(r *Report) { r.Output.Total++ },
		"negative":     func(r *Report) { r.Output.Other = -1 },
		"overflow":     func(r *Report) { r.Output.Data = 1<<63 - 1 },
		"alias":        func(r *Report) { r.Layout.Blocks[0].Owners = []string{a, a} },
		"charge":       func(r *Report) { r.Layout.Assets[0].Charged++ },
		"initial":      func(r *Report) { r.Layout.Assets[0].Startup = 21 },
		"manifest":     func(r *Report) { r.Layout.ManifestBytes++ },
		"uncompressed": func(r *Report) { r.Layout.Prepared++ },
		"archive":      func(r *Report) { r.Layout.ArchiveBytes++ },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := fixture()
			breakReport(invalid)
			if _, err := Compare(invalid, fixture()); err == nil {
				t.Fatal("accepted inconsistent report")
			}
		})
	}
}
