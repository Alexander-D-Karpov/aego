//go:build !js

package content

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestContentQueuePriorityAndLimits(t *testing.T) {
	order := make(chan string, 12)
	next := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order <- r.URL.Path
		select {
		case <-next:
			w.WriteHeader(404)
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	q := NewQueue(t.TempDir())
	defer q.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	key := digest([]byte("key"))
	start := func(path string, priority Priority) *Request {
		t.Helper()
		r, err := q.Request(server.URL+"/"+path, key, DefaultQuota, priority)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	expect := func(path string) {
		t.Helper()
		select {
		case got := <-order:
			if got != "/"+path+"/"+CatalogFile {
				t.Fatal(got, path)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	a := start("a", Foreground)
	expect("a")
	b := start("b", Prefetch)
	c := start("c", Prefetch)
	urgent := start("c", Foreground)
	if p := urgent.Progress(); p.Phase != Queued || p.Consumers != 2 {
		t.Fatal(p)
	}
	c.Cancel()
	c.Cancel()
	if _, err := c.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for i := range 6 {
		start(strconv.Itoa(i), Prefetch)
	}
	if _, err := q.Request(server.URL+"/over", key, DefaultQuota, Foreground); err == nil {
		t.Fatal("unbounded pending jobs")
	}
	for range 31 {
		start("a", Foreground)
	}
	if _, err := q.Request(server.URL+"/a", key, DefaultQuota, Foreground); err == nil {
		t.Fatal("unbounded consumers")
	}
	select {
	case next <- struct{}{}:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := a.Wait(ctx); err == nil || a.Progress().Phase != Failed {
		t.Fatal("404", err, a.Progress())
	}
	expect("c")
	urgent.Cancel()
	expect("b")
	q.Close()
	if _, err := b.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := q.Request(server.URL, key, DefaultQuota, Foreground); err == nil {
		t.Fatal("reopened after close")
	}
}

func TestQueuedConsumersReceiveIndependentResults(t *testing.T) {
	store := t.TempDir()
	initial(t, store)
	dir, c := fixture(t, 2, false)
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-gate:
			http.FileServer(http.Dir(dir)).ServeHTTP(w, r)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	q := NewQueue(store)
	defer q.Close()
	a, err := q.Request(srv.URL, c.Revision, DefaultQuota, Prefetch)
	if err != nil {
		t.Fatal(err)
	}
	b, err := q.Request(srv.URL, c.Revision, DefaultQuota, Foreground)
	if err != nil {
		t.Fatal(err)
	}
	close(gate)
	one, err := a.Wait(t.Context())
	if err != nil || len(one.Plan.Changed) != 1 {
		t.Fatal(one, err)
	}
	one.Plan.Changed[0] = "changed"
	two, err := b.Wait(t.Context())
	if err != nil || two.Plan.Changed[0] == "changed" || two.Trial != c.Revision {
		t.Fatal(two, err)
	}
	if p := a.Progress(); p.Phase != Ready || p.Verified != c.Bytes || p.Total != c.Bytes {
		t.Fatal(p)
	}
}
