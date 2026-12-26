package shell

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/ext"
)

type hintTestNav struct{ locations []context.Location }

func (n *hintTestNav) Goto(loc context.Location) { n.locations = append(n.locations, loc) }
func (*hintTestNav) Declaration(string, string) (context.Location, bool) {
	return context.Location{}, false
}
func (*hintTestNav) FindUsages(string, string)                       {}
func (*hintTestNav) LiveProblems() ([]context.ScriptProblem, uint64) { return nil, 0 }
func (*hintTestNav) Symbols() []context.SearchItem                   { return nil }
func (*hintTestNav) Renamed(string, string)                          {}

func TestAnimationSourceFallbackReachesCodeView(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind asset.ArtifactKind
		path string
		key  string
	}{
		{"animation", asset.ArtAnim, "assets/walk.aeanim", "editor.document.animation_source"},
		{"controller", asset.ArtCtrl, "assets/player.aectrl", "editor.document.controller_source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			docs := document.NewManager(document.Options{Root: root})
			original := []byte("unchanged source\n")
			if err := document.WriteAtomic(docs.Abs(tc.path), original); err != nil {
				t.Fatal(err)
			}
			nav := &hintTestNav{}
			ed := &context.Editor{Docs: docs, Code: nav}
			a := &App{ctx: ed, ext: ext.New(ext.Deps{Editor: ed})}
			if err := a.registerDocumentHandlers(); err != nil {
				t.Fatal(err)
			}
			req := document.AssetRequest{Asset: ids.AssetID{Lo: 11}, Kind: tc.kind, Path: tc.path}
			d, err := docs.OpenAsset(req)
			if err != nil || d.Source == nil || d.Note == "" {
				t.Fatalf("source fallback not opened: %v", err)
			}
			if d.SourceHint.Key != tc.key || d.SourceHint.String() != d.Note {
				t.Fatal("fallback explanation is not available to the code view")
			}
			if len(nav.locations) != 1 || nav.locations[0].Path != tc.path {
				t.Fatalf("wrong source navigation: %+v", nav.locations)
			}
			if d.Source.Dirty() || !bytes.Equal(d.Source.Code.Bytes(), original) {
				t.Fatal("opening the fallback changed the source")
			}
			d.Source.Note = "independent note"
			d.Source.Code.ReplaceSnapshot([]byte("unsaved source\n"), false)
			rev := d.Source.Code.Rev()
			again, err := docs.OpenAsset(req)
			if err != nil || again != d || again.Source != d.Source || d.Source.Code.Rev() != rev ||
				!d.Source.Dirty() || !d.Source.Code.CanUndo() || d.Source.Note != "independent note" ||
				d.SourceHint.Key != tc.key || len(nav.locations) != 2 {
				t.Fatalf("reopening did not preserve the shared dirty Code view: %v", err)
			}
			if disk, err := os.ReadFile(docs.Abs(tc.path)); err != nil || !bytes.Equal(disk, original) {
				t.Fatal("fallback changed the file on disk", err)
			}
			// A reclassified AssetID must not retain its stale Code hint.
			reclassified, err := docs.AcquireAsset(document.AssetRequest{Asset: req.Asset, Kind: asset.ArtScript, Path: tc.path})
			if err != nil || reclassified != d || d.SourceHint.En != "" || !d.Source.Dirty() {
				t.Fatal("asset reclassification retained the old hint or lost dirty text", err)
			}
		})
	}
}
