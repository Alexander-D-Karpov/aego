package editor

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/format/fontpack"
)

func TestFamilyDocument(t *testing.T) {
	parent, _ := screenTab(t)
	ed := parent.ed
	req := document.AssetRequest{Asset: ids.NewAssetID(), Kind: asset.ArtFont, Path: "assets/body.aefamily"}
	p := fontpack.Profile{Version: 1, Weight: 400, Size: 22, Faces: []fontpack.Member{{Asset: ids.NewAssetID().String(), Weight: 400}}}
	raw, err := familyData(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = document.WriteAtomic(ed.Docs.Abs(req.Path), raw); err != nil {
		t.Fatal(err)
	}
	d, err := ed.Docs.OpenAsset(req)
	if err != nil || d.Handler != familyHandler || d.Source == nil {
		t.Fatalf("open %v %+v", err, d)
	}
	v := familyView{ed: ed, d: d}
	p.Weight = 700
	p.Faces = append(p.Faces, fontpack.Member{Asset: ids.NewAssetID().String(), Weight: 700})
	p.Faces[1].Ranges, err = readRanges("0041-005A, 00C1")
	if err != nil || p.Ordered()[0].Weight != 700 {
		t.Fatal("priority", err)
	}
	rev := d.Source.Code.Rev()
	v.write(p, rev)
	if v.issue != nil || !d.CanUndo() {
		t.Fatal("edit", v.issue)
	}
	v.write(p, rev)
	if v.issue == nil {
		t.Fatal("stale write")
	}
	if err = d.Binding.Undo(); err != nil || d.Dirty() {
		t.Fatal("undo", err)
	}
	if err = d.Binding.Redo(); err != nil || !d.Dirty() {
		t.Fatal("redo", err)
	}
	if err = ed.Docs.SaveAsset(d); err != nil {
		t.Fatal(err)
	}
	p.Faces[1].Ranges[0].First = 0xd800
	if _, err = familyData(p); err == nil {
		t.Fatal("invalid interval")
	}
}
