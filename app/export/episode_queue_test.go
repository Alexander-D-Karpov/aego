//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

func TestEpisodeQueue(t *testing.T) {
	for _, layout := range []string{"single", "multiple"} {
		t.Run(layout, func(t *testing.T) {
			base, next, _ := episodeVersions(t, layout)
			for _, cache := range []string{"cold", "warm"} {
				for _, mode := range []string{"full", "range"} {
					t.Run(cache+"/"+mode, func(t *testing.T) {
						checkEpisodeQueue(t, layout, cache, mode, base, next)
					})
				}
			}
		})
	}
}

func checkEpisodeQueue(t *testing.T, layout, cache, mode string, base, next episode) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	path := strings.Join([]string{layout, cache, mode}, "/")
	store := t.TempDir()
	base.install(t, store)
	if cache == "warm" {
		h := episodeHost{episode: next, mode: mode, fault: "404"}
		if _, err := h.fetch(ctx, store, content.DefaultQuota); err == nil {
			t.Fatal("expected interrupted setup")
		}
	}
	d, fs, err := player.Mount(filepath.Join(store, base.Revision))
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Unmount(bundle.Scheme)
	id, err := ids.ParseAssetID(episodeVoice)
	e, ok := d.Index.Lookup(id)
	if err != nil || !ok || len(e.Artifacts) == 0 {
		t.Fatal(e, err)
	}
	name := e.Artifacts[0].Path
	want, err := fs.ReadFile(name)
	if err != nil || len(want) < 256 {
		t.Fatal("missing voice", err)
	}
	f, err := fs.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	header := make([]byte, 128)
	if _, err := io.ReadFull(f, header); err != nil || !bytes.Equal(header, want[:128]) {
		t.Fatal("wrong voice", err)
	}
	host := episodeHost{episode: next, mode: mode}
	blocked, release := make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.StripPrefix("/episode/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".aepak") {
			select {
			case blocked <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		host.ServeHTTP(w, r)
	})))
	defer srv.Close()
	q := content.NewQueue(store)
	defer q.Close()
	start := func(priority content.Priority) *content.Request {
		t.Helper()
		req, err := q.Request(srv.URL+"/episode", next.Revision, content.DefaultQuota, priority)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	first := start(content.Prefetch)
	select {
	case <-blocked:
	case <-ctx.Done():
		t.Fatal(ctx.Err(), first.Progress())
	}
	second := start(content.Foreground)
	if p := second.Progress(); p.Phase != content.Downloading || p.Verified <= 0 || p.Verified >= next.Bytes || p.Total != next.Bytes || p.Consumers != 2 {
		t.Fatal(p)
	}
	first.Cancel()
	if _, err := first.Wait(ctx); !errors.Is(err, context.Canceled) || second.Progress().Consumers != 1 {
		t.Fatal(err, second.Progress())
	}
	close(release)
	res, err := second.Wait(ctx)
	if err != nil || first.Progress().Phase != content.Cancelled || second.Progress().Phase != content.Ready || res.Current != base.Revision || res.Trial != next.Revision {
		t.Fatal(res, err)
	}
	t.Logf("queue %s/cancel-one checked", path)
	if host.catalog.Load() != 1 || host.manifests.Load() != 1 || res.Received != host.received.Load() || second.Progress().Verified != next.Bytes {
		t.Fatal("duplicate download", res, second.Progress())
	}
	next.verify(t, res.Directory)
	t.Logf("queue %s/shared checked", path)
	if _, err := content.Select(ctx, store, next.Revision, false); err != nil {
		t.Fatal(err)
	}
	fs.Unmount(bundle.Scheme)
	if _, err := fs.Open(name); err == nil {
		t.Fatal("new read from released mount")
	}
	if rest, err := io.ReadAll(f); err != nil || !bytes.Equal(rest, want[128:]) {
		t.Fatal("lost open voice", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Read(header); err == nil {
		t.Fatal("lease remained open")
	}
	t.Logf("queue %s/reader checked", path)
}
