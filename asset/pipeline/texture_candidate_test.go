package pipeline

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
)

type previewTexture struct{ saltedImporter }

func (*previewTexture) ID() string               { return "texture" }
func (*previewTexture) SourceDependencies() bool { return true }
func (i *previewTexture) Import(ctx *ImportContext) (*Result, error) {
	res, err := i.fakeImporter.Import(ctx)
	if ctx.Path == "assets/owner.txt" {
		id, _ := ctx.Lookup("assets/sheet.txt")
		res.Deps = []ids.AssetID{id}
	}
	return res, err
}

func TestWorkingPreviewReusesOnlyCurrentTextures(t *testing.T) {
	project := newProject(t)
	const owner, sheet = "assets/owner.txt", "assets/sheet.txt"
	write(t, project, owner, "owner")
	write(t, project, sheet, "saved")
	imp := &previewTexture{}
	pl := openPipeline(t, project, imp)
	if _, _, err := pl.Scan(); err != nil {
		t.Fatal(err)
	}
	if batch, err := pl.ImportAll(); err != nil || len(batch.Failed) > 0 {
		t.Fatal(batch, err)
	}
	id, _ := pl.Lookup(owner)
	dep, _ := pl.Lookup(sheet)
	metadata, err := pl.read(owner + MetaSuffix)
	if err != nil {
		t.Fatal(err)
	}
	check := func(overlay, want string, calls int) {
		t.Helper()
		batch, files, err := pl.PreviewMetadata(id, metadata, func(name string) ([]byte, bool) {
			return []byte(overlay), name == sheet && overlay != ""
		})
		if err != nil {
			t.Fatal(err)
		}
		if imp.calls[sheet] != calls {
			t.Fatalf("sheet imported %d times, want %d", imp.calls[sheet], calls)
		}
		for _, entry := range batch.Imported {
			if entry.ID == dep {
				data, err := files.ReadFile(entry.Artifacts[0].Path)
				if err != nil || string(data) != want {
					t.Fatalf("sheet %q, want %q: %v", data, want, err)
				}
				return
			}
		}
		t.Fatal("missing sheet in working generation")
	}
	check("", "saved", 1)
	check("working", "working", 2)
	check("", "saved", 2)
	imp.salt = []byte("changed companion")
	check("", "saved", 3)
	imp.salt = nil
	entry, _ := pl.Entry(dep)
	if err := pl.Artifacts().WriteFile(entry.Artifacts[0].Path, []byte("wrong")); err != nil {
		t.Fatal(err)
	}
	check("", "saved", 4)
	write(t, project, sheet, "changed")
	check("", "changed", 5)
}
