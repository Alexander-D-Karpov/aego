package export

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/video"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
)

func TestMovieSnapshotVerifiesEveryPage(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Movie", false)
	if err != nil {
		t.Fatal(err)
	}
	const file = "assets/archive.en.mkv"
	data, err := os.ReadFile("../../examples/last-signal/" + file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(p.Root, file), data, 0644); err != nil {
		t.Fatal(err)
	}
	reg := pipeline.NewImporterRegistry()
	if err = reg.Register(video.Importer{}); err != nil {
		t.Fatal(err)
	}
	pl, err := pipeline.Open(p, reg, log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	if _, _, err = pl.Scan(); err != nil {
		t.Fatal(err)
	}
	if _, err = pl.ImportAll(); err != nil {
		t.Fatal(err)
	}
	id, ok := pl.Lookup(file)
	if !ok {
		t.Fatal("missing movie")
	}
	snap := Take(pl)
	r := resolver{s: snap}
	if err = r.verifyCurrentDependencies(id); err != nil {
		t.Fatal("unchanged movie", err)
	}
	frozen, _ := snap.idx.Lookup(id)
	parts := frozen.Artifacts
	last := len(parts) - 1
	if last < 1 || parts[last].Kind != asset.ArtVideoPage || parts[last-1].Kind != asset.ArtVideoPage {
		t.Fatal("fixture needs multiple pages")
	}
	parts[last], parts[last-1] = parts[last-1], parts[last]
	if err = r.verifyCurrentDependencies(id); err == nil {
		t.Fatal("reordered movie accepted")
	}
	parts[last], parts[last-1] = parts[last-1], parts[last]
	parts[last].Hash = parts[last-1].Hash
	if err = r.verifyCurrentDependencies(id); err == nil {
		t.Fatal("stale tail accepted")
	}
	if ds := Check(p, Take(pl), "release", false); hasExportError(ds, asset.CodeVideo, "") {
		t.Fatal("valid movie rejected", ds)
	}
	changed := bytes.Replace(data, []byte("V_MJPEG"), []byte("V_OTHER"), 1)
	if bytes.Equal(changed, data) {
		t.Fatal("codec marker missing")
	}
	if err := os.WriteFile(filepath.Join(p.Root, file), changed, 0644); err != nil {
		t.Fatal(err)
	}
	if ds := Check(p, Take(pl), "release", false); !hasExportError(ds, asset.CodeVideo, file) || !hasExportError(ds, asset.CodeVideo, "reimport") {
		t.Fatal("export accepted a stale movie before watcher import", ds)
	}
	if batch, err := pl.Import(id); err != nil || batch.Failed[id] == nil {
		t.Fatal("expected unsupported track", batch, err)
	}
	if ds := Check(p, Take(pl), "release", false); !hasExportError(ds, CodeImport, "V_OTHER") {
		t.Fatal("missing codec diagnostic", ds)
	}
}
