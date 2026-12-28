package loader

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/pakfs"
)

type slowVideoArchive struct {
	*bytes.Reader
	started chan struct{}
}

func (r *slowVideoArchive) ReadAtContext(ctx context.Context, dst []byte, off int64) (int, error) {
	if r.started != nil {
		close(r.started)
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(3 * time.Second):
			return 0, errors.New("archive request did not receive cancellation")
		}
	}
	return r.ReadAt(dst, off)
}

func TestClosingVideoCancelsArchiveTransfer(t *testing.T) {
	payload := []byte("video page")
	raw, err := pakfs.Build([]pakfs.InputFile{{Path: "clip", Kind: asset.ArtVideoPage, Data: payload}})
	if err != nil {
		t.Fatal(err)
	}
	remote := &slowVideoArchive{Reader: bytes.NewReader(raw)}
	pak, err := pakfs.Open(remote, int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	// Only the video page should block. The archive header and table are cancellable reads too.
	remote.started = make(chan struct{})
	store, err := vfs.New(vfs.Mount{Scheme: "res", Source: pak, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Unmount("res")
	source := VideoSource{files: store}
	page := asset.Artifact{Kind: asset.ArtVideoPage, Path: "res://clip", Size: int64(len(payload)), Hash: fmt.Sprintf("%x", sha256.Sum256(payload))[:16]}
	pages, err := matroska.NewPages(t.Context(), page.Size, func(ctx context.Context, i int) ([]byte, error) { return source.read(ctx, page) })
	if err != nil {
		t.Fatal(err)
	}
	defer pages.Close()
	result := make(chan error, 1)
	go func() {
		_, err := pages.ReadAt(make([]byte, 1), 0)
		result <- err
	}()
	select {
	case <-remote.started:
	case err := <-result:
		t.Fatalf("transfer bypassed cancellable reader: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("transfer did not start")
	}
	pages.Close()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("read after close: %v", err)
	}
	remote.started = nil
	if got, err := source.read(t.Context(), page); err != nil || !bytes.Equal(got, payload) {
		t.Fatal("new transfer", got, err)
	}
}
