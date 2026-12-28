package pakfs

import (
	"io"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/vfs"
)

type monitoredSet struct {
	*Set
	closed int
}

func (s *monitoredSet) Close() error { s.closed++; return nil }

func TestPackageGeneration(t *testing.T) {
	makePak := func(id ids.AssetID, name, data string) *Archive {
		t.Helper()
		b, err := Build([]InputFile{{Path: name, AssetID: id, Data: []byte(data), Codec: CodecFlate}})
		if err != nil {
			t.Fatal(err)
		}
		a, err := OpenBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a, b := ids.NewAssetID(), ids.NewAssetID()
	first, second := makePak(a, "core", "old"), makePak(b, "level", "two")
	for _, bad := range []*Archive{nil, makePak(b, "other", "x"), makePak(a, "level", "x")} {
		if _, err := NewSet(second, bad); err == nil {
			t.Fatal("accepted conflict or nil archive")
		}
	}
	both, err := NewSet(first, second)
	if err != nil {
		t.Fatal(err)
	}
	src := &monitoredSet{Set: both}
	fs, err := vfs.New()
	if err != nil {
		t.Fatal(err)
	}
	tok, err := fs.MountWithToken(vfs.Mount{Scheme: "data", Source: src, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[ids.AssetID]string{a: "old", b: "two"} {
		p, ok := src.Path(id)
		got, err := fs.ReadFile("data://" + p)
		if !ok || err != nil || string(got) != want {
			t.Fatalf("read %s = %q, %v", p, got, err)
		}
	}
	old, err := fs.Open("data://core")
	if err != nil {
		t.Fatal(err)
	}
	next, err := NewSet(makePak(a, "core", "new"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := fs.ReplaceSource(tok, next)
	if err != nil || token == tok {
		t.Fatal(token, err)
	}
	if _, err := fs.ReplaceSource(tok, both); err == nil {
		t.Fatal("accepted stale replacement")
	}
	if got, err := fs.ReadFile("data://core"); err != nil || string(got) != "new" || fs.Exists("data://level") {
		t.Fatal(string(got), err)
	}
	if got, err := io.ReadAll(old); err != nil || string(got) != "old" || src.closed != 0 {
		t.Fatal(string(got), err, src.closed)
	}
	if err := old.Close(); err != nil || src.closed != 1 {
		t.Fatal(err, src.closed)
	}
}
