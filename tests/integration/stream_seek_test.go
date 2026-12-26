package integration

import (
	"sync/atomic"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/vfs"
)

type delayedSceneArtifact struct {
	vfs.FS
	path                       string
	started, release, returned chan struct{}
	opens                      atomic.Int32
}

func (f *delayedSceneArtifact) Open(path string) (vfs.File, error) {
	file, err := f.FS.Open(path)
	if err == nil && path == f.path && f.opens.Add(1) == 1 {
		close(f.started)
		<-f.release
		close(f.returned)
	}
	return file, err
}

func TestEditorSeekWhileRegionFileIsOpen(t *testing.T) {
	session, pc := rewindSessionAt(t, copyExample(t, "topdown"), 0)
	ed := session.App.Context()
	id, ok := ed.Pipeline.Lookup("scenes/east_cache.aescene")
	if !ok {
		t.Fatal("east cache missing")
	}
	entry, ok := ed.Pipeline.Entry(id)
	if !ok {
		t.Fatal("east cache entry missing")
	}
	part, ok := entry.Artifact(asset.ArtScene)
	if !ok {
		t.Fatal("east cache artifact missing")
	}
	fs := &delayedSceneArtifact{FS: ed.Pipeline.Artifacts(), path: part.Path, started: make(chan struct{}), release: make(chan struct{}), returned: make(chan struct{})}
	defer func() {
		select {
		case <-fs.release:
		default:
			close(fs.release)
		}
	}()
	if err := ed.Loader.Mount(ed.Pipeline.Index(), fs); err != nil {
		t.Fatal(err)
	}
	enter := func() ids.NodeID {
		sc := pc.Scene()
		owner := sc.Find(sc.Root(), "east_cache area")
		area, ok := scene.Get[tiles.StreamingArea2D](sc, owner)
		if !ok {
			t.Fatal("missing east area")
		}
		target, err := ids.ParseNodeID(area.TargetInstance)
		if err != nil {
			t.Fatal(err)
		}
		sc.SetPosition(sc.Find(sc.Root(), "Hero"), sc.WorldPosition(owner))
		return target
	}
	target := enter()
	for range 4 {
		pc.Tick(1.0 / 60)
	}
	select {
	case <-fs.started:
	case <-time.After(5 * time.Second):
		t.Fatal("region read did not start")
	}
	if !pc.World().Time.Barrier() {
		t.Fatal("missing barrier while region file is open")
	}
	if err := pc.Seek(0); err != nil {
		t.Fatal(err)
	}
	close(fs.release)
	select {
	case <-fs.returned:
	case <-time.After(5 * time.Second):
		t.Fatal("old read did not finish")
	}
	if !pc.Scene().Handle(target).IsZero() {
		t.Fatal("late read activated region during seek")
	}
	pc.Pause()
	for range 8 {
		pc.Tick(1.0 / 60)
	}
	if !pc.Scene().Handle(target).IsZero() {
		t.Fatal("late read reintroduced abandoned region")
	}
	enter()
	deadline := time.Now().Add(5 * time.Second)
	for pc.Scene().Handle(target).IsZero() && time.Now().Before(deadline) {
		pc.Tick(1.0 / 60)
		time.Sleep(time.Millisecond)
	}
	if pc.Scene().Handle(target).IsZero() || fs.opens.Load() < 2 {
		t.Fatalf("new region read did not activate: opens=%d", fs.opens.Load())
	}
}
