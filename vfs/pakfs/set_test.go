package pakfs

import (
	"io"
	"slices"
	"strings"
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
	for _, mode := range []string{"debug", "release"} {
		for _, path := range []string{"direct", "nested"} {
			for _, layout := range []string{"shared", "separate"} {
				t.Run(mode+"/"+path+"/"+layout, func(t *testing.T) {
					checkPackageGeneration(t, mode, path, layout)
				})
			}
		}
	}
}

func checkPackageGeneration(t *testing.T, mode, path, layout string) {
	codec := CodecStored
	if mode == "release" {
		codec = CodecFlate
	}
	core, level := "core", "level"
	if path == "nested" {
		core, level = "shared/artifacts/core", "maps/first/assets/level"
	}
	makePak := func(id ids.AssetID, name, data string, deps ...ids.AssetID) *Archive {
		t.Helper()
		b, err := Build([]InputFile{{Path: name, AssetID: id, Data: []byte(data), Codec: codec, Deps: deps}})
		if err != nil {
			t.Fatal(err)
		}
		a, err := OpenBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		if a.Entries[0].Codec != codec || !slices.Equal(a.Entries[0].Deps, deps) {
			t.Fatalf("unexpected package metadata: %+v", a.Entries[0])
		}
		return a
	}
	a, b := ids.NewAssetID(), ids.NewAssetID()
	var deps []ids.AssetID
	if layout == "shared" {
		deps = append(deps, a)
	}
	one, two, fresh := strings.Repeat("old", 256), strings.Repeat("two", 256), strings.Repeat("new", 256)
	first, second := makePak(a, core, one), makePak(b, level, two, deps...)
	for _, bad := range []*Archive{nil, makePak(b, "other", one), makePak(a, level, two)} {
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
	for id, want := range map[ids.AssetID]string{a: one, b: two} {
		p, ok := src.Path(id)
		got, err := fs.ReadFile("data://" + p)
		if !ok || err != nil || string(got) != want {
			t.Fatalf("read %s = %q, %v", p, got, err)
		}
	}
	old, err := fs.Open("data://" + core)
	if err != nil {
		t.Fatal(err)
	}
	other, err := fs.Open("data://" + level)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("archives %s/%s/%s checked", mode, path, layout)
	next, err := NewSet(makePak(a, core, fresh))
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
	if got, err := fs.ReadFile("data://" + core); err != nil || string(got) != fresh || fs.Exists("data://"+level) {
		t.Fatal(string(got), err)
	}
	order := "release-first"
	if layout == "separate" {
		old, other = other, old
		one, two = two, one
		order = "release-second"
	}
	for i, file := range []vfs.File{old, other} {
		if got, err := io.ReadAll(file); err != nil || string(got) != []string{one, two}[i] || src.closed != 0 {
			t.Fatalf("old reader %d after switch: %d bytes, %v, closes %d", i, len(got), err, src.closed)
		}
		if err := file.Close(); err != nil || src.closed != i {
			t.Fatalf("release reader %d: %v, closes %d", i, err, src.closed)
		}
	}
	if !fs.UnmountToken(token) || src.closed != 1 {
		t.Fatal("new mount was lost or previous source was closed twice")
	}
	t.Logf("archives %s/%s/%s checked", mode, path, order)
}
