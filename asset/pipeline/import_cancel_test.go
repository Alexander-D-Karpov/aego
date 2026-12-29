package pipeline

import (
	"context"
	"errors"
	"testing"
)

type cancelAfterOne struct {
	fakeImporter
	stop context.CancelFunc
}

func (i *cancelAfterOne) Import(c *ImportContext) (*Result, error) {
	r, err := i.fakeImporter.Import(c)
	i.stop()
	return r, err
}

func TestImportCancellationKeepsCompletedArtifacts(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	imp := &cancelAfterOne{fakeImporter: fakeImporter{version: 1}, stop: cancel}
	reg := NewImporterRegistry()
	if err := reg.Register(imp); err != nil {
		t.Fatal(err)
	}
	p := newProject(t)
	write(t, p, "assets/b.txt", "two")
	write(t, p, "assets/a.txt", "one")
	pl := open(t, p, reg)
	batch, err := pl.ImportAllContext(ctx)
	if !errors.Is(err, context.Canceled) || batch == nil || len(batch.Imported) != 1 || len(batch.Failed) != 0 || len(batch.Retry) != 0 || imp.calls["assets/a.txt"] != 1 || imp.calls["assets/b.txt"] != 0 {
		t.Fatal(batch, imp.calls, err)
	}
	if b, err := pl.ImportAllContext(ctx); b != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(b, err)
	}
	batch, err = pl.ImportAll()
	if err != nil || len(batch.Failed) != 0 || len(batch.Retry) != 0 || imp.calls["assets/a.txt"] != 1 || imp.calls["assets/b.txt"] != 1 {
		t.Fatal(batch, imp.calls, err)
	}
}
