//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/runtime/bundle"
)

type episodeHost struct {
	episode
	mode, fault                  string
	catalog, manifests, requests atomic.Int32
	conditional, resumed         atomic.Int32
	received                     atomic.Int64
}

func (h *episodeHost) fetch(ctx context.Context, store string, quota int64) (content.Result, error) {
	const prefix = "/games/signal/v1/"
	server := httptest.NewServer(http.StripPrefix(prefix, h))
	defer server.Close()
	if h.fault == "offline" {
		server.Close()
	}
	return content.Fetch(ctx, server.URL+prefix, store, h.Revision, quota)
}

func (h *episodeHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.serve(&countResponse{ResponseWriter: w, count: &h.received}, r)
}

type countResponse struct {
	http.ResponseWriter
	count *atomic.Int64
}

func (w *countResponse) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.count.Add(int64(n))
	return n, err
}

func (h *episodeHost) serve(w *countResponse, r *http.Request) {
	path := r.URL.Path
	if r.Header.Get("Accept-Encoding") != "identity" || r.Method != "GET" || filepath.Base(path) != path {
		w.WriteHeader(400)
		return
	}
	if path == content.CatalogFile {
		h.catalog.Add(1)
		http.ServeFile(w, r, filepath.Join(h.dir, path))
		return
	}
	if path == bundle.ManifestFile {
		n := h.manifests.Add(1)
		tag := strconv.Quote(h.Files[0].Hash)
		if r.Header.Get("If-None-Match") == tag {
			h.conditional.Add(1)
		}
		if strings.HasPrefix(h.fault, "304") && n == 1 {
			if h.fault == "304-wrong-id" {
				tag = `"other"`
			}
			w.Header().Set("ETag", tag)
			w.WriteHeader(304)
			return
		}
		if n > 1 && r.Header.Get("If-None-Match") != "" {
			w.WriteHeader(412)
			return
		}
		http.ServeFile(w, r, filepath.Join(h.dir, path))
		return
	}
	if path != h.Files[1].Path {
		if h.mode == "full" {
			r.Header.Del("Range")
		}
		http.ServeFile(w, r, filepath.Join(h.dir, path))
		return
	}
	n := h.requests.Add(1)
	var start, end int64
	if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end < start || end >= h.Files[1].Size {
		w.WriteHeader(400)
		return
	}
	switch h.fault {
	case "404", "416", "429", "503":
		code, _ := strconv.Atoi(h.fault)
		if code == 429 {
			w.Header().Set("Retry-After", "0")
		}
		w.WriteHeader(code)
		return
	case "timeout":
		<-r.Context().Done()
		return
	case "redirect":
		http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		return
	case "disconnect":
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, h.Files[1].Size))
		w.WriteHeader(206)
		w.ResponseWriter.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	case "encoding":
		w.Header().Set("Content-Encoding", "gzip")
	}
	data, err := os.ReadFile(filepath.Join(h.dir, path))
	if err != nil {
		w.WriteHeader(500)
		return
	}
	tag := `"first"`
	if h.fault == "etag" && n > 1 {
		if r.Header.Get("If-Range") == tag {
			h.resumed.Add(1)
		}
		tag = `"other"`
	}
	w.Header().Set("ETag", tag)
	code := http.StatusPartialContent
	full := h.mode == "full" && !strings.HasPrefix(h.fault, "206") && h.fault != "etag"
	if full || strings.HasPrefix(h.fault, "200") {
		code = http.StatusOK
	} else {
		cr := fmt.Sprintf("bytes %d-%d/%d", start, end, len(data))
		if h.fault == "206-wrong-range" {
			cr = fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)+1)
		}
		w.Header().Set("Content-Range", cr)
		data = data[start : end+1]
	}
	size := len(data)
	switch h.fault {
	case "206-wrong-length":
		size++
	case "206-truncated":
		data = data[:len(data)-1]
	case "corrupt":
		data[0] ^= 1
	}
	w.Header().Set("Content-Length", strconv.Itoa(size))
	w.WriteHeader(code)
	_, _ = w.Write(data)
}

type episodeFault struct {
	name, message string
	requests      int32
}

var episodeFaults = []episodeFault{
	{"200", "", 1}, {"200-over-limit", "must support ranges", 1},
	{"206", "", 0}, {"206-wrong-range", "Content-Range", 1},
	{"206-wrong-length", "length mismatch", 1}, {"206-truncated", "interrupted", 3},
	{"304", "", 0}, {"304-absent", "", 0}, {"304-wrong-id", "", 0},
	{"416", "representation changed", 1}, {"etag", "representation changed", 2},
	{"disconnect", "interrupted", 3},
	{"404", "HTTP 404", 1}, {"429", "HTTP 429", 3}, {"503", "HTTP 503", 3},
	{"timeout", "deadline exceeded", 1}, {"redirect", "HTTP 307", 1},
	{"offline", "content request failed", 0}, {"quota", "quota", 0},
	{"encoding", "identity encoding", 1}, {"corrupt", "checksum", 1},
}

func TestEpisodeHTTP(t *testing.T) {
	for _, layout := range []string{"single", "multiple"} {
		t.Run(layout, func(t *testing.T) {
			base, next, large := episodeVersions(t, layout)
			for _, cache := range []string{"cold", "warm"} {
				for _, mode := range []string{"full", "range"} {
					for _, fault := range episodeFaults {
						path := strings.Join([]string{layout, cache, mode, fault.name}, "/")
						t.Run(cache+"/"+mode+"/"+fault.name, func(t *testing.T) {
							target := next
							if fault.name == "200-over-limit" {
								target = large
							}
							checkEpisodeFault(t, base, target, cache, mode, fault)
							t.Logf("delivery %s checked", path)
						})
					}
				}
			}
		})
	}
}

func checkEpisodeFault(t *testing.T, base, next episode, cache, mode string, fault episodeFault) {
	t.Helper()
	ctx, store := t.Context(), t.TempDir()
	base.install(t, store)
	if cache == "warm" || fault.name == "304" || fault.name == "304-wrong-id" {
		h := episodeHost{episode: next, mode: mode, fault: "404"}
		if _, err := h.fetch(ctx, store, content.DefaultQuota); err == nil || h.requests.Load() != 1 {
			t.Fatal("expected interrupted setup", err)
		}
		if fault.name == "304-absent" {
			putEpisodeFile(t, filepath.Join(store, next.Revision+".part"), bundle.ManifestFile, []byte("broken"))
		}
	}
	host := episodeHost{episode: next, mode: mode, fault: fault.name}
	quota := content.DefaultQuota
	request := ctx
	if fault.name == "timeout" {
		var cancel context.CancelFunc
		request, cancel = context.WithTimeout(ctx, 750*time.Millisecond)
		defer cancel()
	}
	if fault.name == "quota" {
		quota = next.Bytes + base.Bytes - 1
	}
	out, err := host.fetch(request, store, quota)
	calls := host.requests.Load()
	if fault.name == "corrupt" && mode == "full" {
		fault.message = "invalid complete archive"
	}
	if fault.name == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timeout", err)
	}
	if fault.message == "" && fault.name != "200" {
		fault.requests = 1
		if fault.name == "206" || mode == "range" {
			fault.requests = 0
			for _, b := range next.Files[1].Blocks {
				found := false
				for _, old := range base.Files[1].Blocks {
					if b.Hash == old.Hash {
						found = true
						break
					}
				}
				if !found {
					fault.requests++
				}
			}
		}
	}
	if calls != fault.requests {
		t.Fatalf("%d archive requests, want %d: %v", calls, fault.requests, err)
	}
	if fault.name == "etag" && host.resumed.Load() != 1 {
		t.Fatal("missing If-Range")
	}
	if (fault.name == "416" || fault.name == "etag") && host.catalog.Load() != 2 {
		t.Fatal("catalog was not revalidated")
	}
	if strings.HasPrefix(fault.name, "304") {
		wantConditional, wantRequests := int32(1), int32(2)
		if fault.name == "304" {
			wantRequests = 1
		}
		if fault.name == "304-absent" {
			wantConditional = 0
		}
		if host.conditional.Load() != wantConditional || host.manifests.Load() != wantRequests {
			t.Fatal("conditional requests", host.conditional.Load(), host.manifests.Load(), err)
		}
	}
	if fault.message != "" {
		if err == nil || !strings.Contains(err.Error(), fault.message) {
			t.Fatalf("want %s, got %v", fault.message, err)
		}
		status, e := content.Status(store)
		if e != nil || status != (content.Selection{Current: base.Revision}) {
			t.Fatal(status, e)
		}
		base.verify(t, filepath.Join(store, base.Revision))
		retry := episodeHost{episode: next, mode: mode}
		if fault.name == "200-over-limit" {
			retry.mode = "range"
		}
		out, err = retry.fetch(ctx, store, content.DefaultQuota)
	}
	if err != nil || out.Trial != next.Revision || out.Current != base.Revision || out.Reused+out.Transferred+out.Resumed != next.Bytes {
		t.Fatal(out, err)
	}
	next.verify(t, out.Directory)
}

func (e episode) verify(t *testing.T, dir string) {
	t.Helper()
	for _, f := range e.Files {
		if !bytes.Equal(readEpisodeFile(t, e.dir, f.Path), readEpisodeFile(t, dir, f.Path)) {
			t.Fatal("content mismatch", f.Path)
		}
	}
	playEpisode(t, dir)
}
