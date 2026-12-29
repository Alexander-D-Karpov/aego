package player

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func splitFixture(t *testing.T) (*bundle.Data, *Bundle) {
	t.Helper()
	b := &Bundle{Files: map[string][]byte{}}
	start := ids.AssetID{Lo: 1}
	d := &bundle.Data{Engine: "test", Profile: bundle.Release, Target: "web", Game: bundle.Game{Module: "game", Version: "1", MainScene: start}, Index: asset.NewIndex()}
	for i, name := range []string{"start", "chapter"} {
		id := ids.AssetID{Lo: uint64(1 + i)}
		group := "core"
		if i != 0 {
			group = "level:" + id.String()
		}
		path := "artifacts/" + name
		raw, err := pakfs.Build([]pakfs.InputFile{{Path: path, AssetID: id, Kind: asset.ArtScene, Data: []byte(name), Codec: pakfs.Codec(i)}})
		if err != nil {
			t.Fatal(err)
		}
		a, err := pakfs.OpenBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		file := hex.EncodeToString(a.TableHash[:]) + ".aepak"
		item := asset.Artifact{Path: bundle.ArtifactPath(name), Kind: asset.ArtScene, Size: int64(len(name)), Hash: hex.EncodeToString(a.Entries[0].SHA256[:8])}
		d.Index.Put(asset.Entry{ID: id, Kind: asset.ArtScene, Artifacts: []asset.Artifact{item}})
		d.Packages = append(d.Packages, bundle.Package{ID: group, Archive: file, Size: int64(len(raw)), Table: a.TableSize(), Paths: []string{path}})
		b.Files[file] = raw
	}
	d.Generation = d.PackageGeneration()
	var err error
	b.Manifest, err = bundle.EncodeData(d)
	if err != nil {
		t.Fatal(err)
	}
	return d, b
}

func TestDeferredChapterInstallAndLease(t *testing.T) {
	t.Run("remote", func(t *testing.T) {
		d, b := splitFixture(t)
		chapter := d.Packages[1].Archive
		remote := new(deferredArchive)
		b.generation = d.Generation
		b.remote = make(map[string]remoteArchive)
		for _, pkg := range d.Packages {
			var r io.ReaderAt = bytes.NewReader(b.Files[pkg.Archive])
			if pkg.Archive == chapter {
				r = remote
			}
			b.remote[pkg.Archive] = remoteArchive{pkg.Archive, pkg.Size, r}
		}
		_, files, err := MountBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		if remote.reads != 0 {
			t.Fatal("requested chapter before first use")
		}
		checkChapterLease(t, files, b.Files[chapter], func(raw []byte) { remote.reader = bytes.NewReader(raw) })
	})
	if hostFiles {
		t.Run("disk", func(t *testing.T) {
			d, b := splitFixture(t)
			dir := t.TempDir()
			write := func(name string, raw []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(bundle.ManifestFile, b.Manifest)
			base, chapter := d.Packages[0].Archive, d.Packages[1].Archive
			write(base, b.Files[base])
			_, files, err := Mount(dir)
			if err != nil {
				t.Fatal(err)
			}
			checkChapterLease(t, files, b.Files[chapter], func(raw []byte) { write(chapter, raw) })
		})
	}
}

// A reader is registered before its chapter is available to the browser.
type deferredArchive struct {
	reader *bytes.Reader
	reads  int
}

func (a *deferredArchive) ReadAt(p []byte, off int64) (int, error) {
	a.reads++
	if a.reader == nil {
		return 0, os.ErrNotExist
	}
	return a.reader.ReadAt(p, off)
}

func checkChapterLease(t *testing.T, fs *vfs.VFS, chapter []byte, install func([]byte)) {
	t.Helper()
	defer fs.Unmount(bundle.Scheme)
	if data, err := fs.ReadFile(bundle.ArtifactPath("start")); err != nil || string(data) != "start" {
		t.Fatal(data, err)
	}
	path := bundle.ArtifactPath("chapter")
	if _, err := fs.Open(path); err == nil {
		t.Fatal("missing chapter accepted")
	}
	raw := bytes.Clone(chapter)
	raw[len(raw)-1] ^= 1
	install(raw)
	if _, err := fs.Open(path); err == nil {
		t.Fatal("damaged chapter accepted")
	}
	install(chapter)
	f, err := fs.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fs.Unmount(bundle.Scheme)
	if _, err := fs.Open(path); err == nil {
		t.Fatal("unmounted data opened")
	}
	if data, err := io.ReadAll(f); err != nil || string(data) != "chapter" {
		t.Fatal(data, err)
	}
}

type chapterReader struct {
	*bytes.Reader
	headers atomic.Int32
}

func (r *chapterReader) ReadAt(p []byte, offset int64) (int, error) {
	if offset == 0 {
		r.headers.Add(1)
	}
	return r.Reader.ReadAt(p, offset)
}

func TestConcurrentFirstChapterRead(t *testing.T) {
	d, b := splitFixture(t)
	b.remote = map[string]remoteArchive{}
	b.generation = d.Generation
	var chapter *chapterReader
	for _, p := range d.Packages {
		r := &chapterReader{Reader: bytes.NewReader(b.Files[p.Archive])}
		b.remote[p.Archive] = remoteArchive{p.Archive, p.Size, r}
		if p.ID != "core" {
			chapter = r
		}
	}
	_, fs, err := MountBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Unmount(bundle.Scheme)
	path := bundle.ArtifactPath("chapter")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fs.OpenContext(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if chapter.headers.Load() != 0 {
		t.Fatal("eager chapter request")
	}
	var g sync.WaitGroup
	for range 16 {
		g.Go(func() {
			got, err := fs.ReadFile(path)
			if err != nil || string(got) != "chapter" {
				t.Errorf("%q %v", got, err)
			}
		})
	}
	g.Wait()
	if n := chapter.headers.Load(); n != 1 {
		t.Fatalf("chapter index read %d times", n)
	}
}

func TestRejectInvalidPackageSet(t *testing.T) {
	d, b := splitFixture(t)
	for _, pair := range [][2]string{
		{"reader=3", "reader=4"}, {"version=3", "version=2"}, {d.Game.Module + "\"", "other\""},
		{"artifacts/chapter", "artifacts/start"}, {"artifacts/chapter", "artifacts/../x"},
		{"table=", "table=0 invalid="}, {"generation=\"", "generation=\"x"},
	} {
		raw := bytes.Replace(b.Manifest, []byte(pair[0]), []byte(pair[1]), 1)
		if bytes.Equal(raw, b.Manifest) {
			t.Fatal("unchanged fixture", pair)
		}
		if _, _, err := MountBytes(&Bundle{Manifest: raw, Files: b.Files}); err == nil {
			t.Fatal("accepted", pair)
		}
	}
	remote := map[string]remoteArchive{}
	for _, p := range d.Packages {
		remote[p.Archive] = remoteArchive{p.Archive, p.Size, bytes.NewReader(b.Files[p.Archive])}
	}
	if _, _, err := MountBytes(&Bundle{Manifest: b.Manifest, remote: remote, generation: "other"}); err == nil {
		t.Fatal("mixed generation")
	}
	chapter := d.Packages[1].Archive
	v := remote[chapter]
	v.size++
	remote[chapter] = v
	if _, _, err := MountBytes(&Bundle{Manifest: b.Manifest, remote: remote, generation: d.Generation}); err == nil {
		t.Fatal("wrong remote length")
	}
	e, _ := d.Index.Lookup(ids.AssetID{Lo: 2})
	e.Artifacts[0].Kind = asset.ArtScript
	var err error
	b.Manifest, err = bundle.EncodeData(d)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = MountBytes(b); err == nil {
		t.Fatal("script declared outside core")
	}
}

func TestPackageLoadMetrics(t *testing.T) {
	_, b := splitFixture(t)
	m := stats.NewDiagnostics("0.16.0", "1.0.0", nil)
	_, files, err := mountBytes(b, m)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Unmount(bundle.Scheme)
	for range 2 {
		if _, err := files.ReadFile(bundle.ArtifactPath("chapter")); err != nil {
			t.Fatal(err)
		}
	}
	r, _ := m.Snapshot()
	if len(r.Rows) != 2 || r.Rows[0].Code != "cache_hit" || r.Rows[0].Count != 1 || r.Rows[1].Code != "package_load" || r.Rows[1].Count != 2 {
		t.Fatal(r)
	}
}
