//go:build !js

package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPinnedTransfer(t *testing.T) {
	ctx := t.Context()
	store := t.TempDir()
	current := initial(t, store)
	dir, next := fixture(t, 2, false)
	plan, err := Compare(current, next)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "/game/episode/2/"
	var bad atomic.Bool
	bad.Store(true)
	var tries, first atomic.Int32
	file := http.StripPrefix(prefix, http.FileServer(http.Dir(dir)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "identity" || !strings.HasPrefix(r.URL.Path, prefix) {
			t.Error("unexpected request", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".aepak") {
			if strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") {
				first.Add(1)
			} else if bad.Load() {
				tries.Add(1)
				w.Header().Set("Content-Length", "20")
				w.WriteHeader(503)
				return
			}
		}
		file.ServeHTTP(w, r)
	}))
	defer srv.Close()
	get := func() (Result, error) { return Fetch(ctx, srv.URL+prefix, store, next.Revision, plan.Peak) }
	if _, err := get(); err == nil || !strings.Contains(err.Error(), "503") || tries.Load() != 3 || first.Load() != 1 {
		t.Fatal(err, tries.Load(), first.Load())
	}
	s, err := Status(store)
	if err != nil || s.Current != current.Revision || s.Trial != "" {
		t.Fatal(s, err)
	}
	bad.Store(false)
	out, err := get()
	if err != nil || out.Current != current.Revision || out.Trial != next.Revision || out.Resumed <= next.Files[0].Size || first.Load() != 1 || out.Reused+out.Resumed+out.Transferred != next.Bytes || out.Transferred != plan.Transfer-next.Files[0].Size-next.Files[2].Blocks[0].Size {
		t.Fatal(out, err, first.Load())
	}
	for _, obj := range next.Files {
		a, err := os.ReadFile(filepath.Join(dir, obj.Path))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out.Directory, obj.Path))
		if err != nil || !bytes.Equal(a, b) {
			t.Fatal(obj.Path, err)
		}
	}
}

func TestRangeResponse(t *testing.T) {
	for _, mode := range []string{"prefix", "full", "too-large", "missing", "mismatch", "encoded", "truncated", "stale", "rate-limit", "redirect", "cancel", "tag", "304", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := calls.Add(1)
				if r.URL.Path != "/x/y/part" || r.Header.Get("Range") != "bytes=1-2" {
					t.Error(r.URL, r.Header)
				}
				switch mode {
				case "full", "too-large":
					fmt.Fprint(w, "abcd")
					return
				case "corrupt":
					fmt.Fprint(w, "axxd")
					return
				case "missing":
					http.NotFound(w, r)
					return
				case "encoded":
					w.Header().Set("Content-Encoding", "gzip")
				case "redirect":
					http.Redirect(w, r, "/secret", http.StatusFound)
					return
				case "rate-limit":
					w.Header().Set("Retry-After", "120")
					w.WriteHeader(429)
					return
				case "cancel":
					cancel()
					return
				case "stale":
					w.WriteHeader(416)
					return
				case "tag":
					w.Header().Set("ETag", `"second"`)
				case "304":
					if i == 1 {
						w.WriteHeader(304)
						return
					}
				}
				v := "bytes 1-2/4"
				if mode == "mismatch" {
					v = "bytes 2-3/4"
				}
				w.Header().Set("Content-Range", v)
				w.Header().Set("Content-Length", "2")
				w.WriteHeader(206)
				if mode == "truncated" {
					fmt.Fprint(w, "b")
					return
				}
				fmt.Fprint(w, "bc")
			}))
			defer srv.Close()
			r, err := newRemote(srv.URL + "/x/y")
			if err != nil {
				t.Fatal(err)
			}
			obj := Object{Path: "part", Size: 4, Hash: digest([]byte("abcd"))}
			if mode == "too-large" {
				obj.Size = rangeLimit + 1
			}
			if mode == "tag" {
				r.etag = `"first"`
				r.fullName = "part"
			}
			var out bytes.Buffer
			err = r.block(ctx, obj, Block{Offset: 1, Size: 2}, &out, nil)
			success := mode == "prefix" || mode == "full" || mode == "304"
			n := int32(1)
			if mode == "truncated" {
				n = 3
			}
			if mode == "304" {
				n = 2
			}
			if success != (err == nil) || success && out.String() != "bc" || !success && out.Len() != 0 || calls.Load() != n {
				t.Fatal(out.String(), err, calls.Load())
			}
			if (mode == "tag" || mode == "stale") && !errors.Is(err, errChanged) {
				t.Fatal(err)
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

func TestDeliveryOrigin(t *testing.T) {
	for _, s := range []string{"http://example.com", "https://example.com/?secret", "https://user:secret@example.com", "ftp://127.0.0.1", "https://example.com/#secret"} {
		if _, err := newRemote(s); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("bad diagnostic %v", err)
		}
	}
	if retryDelay("3") != 3*time.Second || retryDelay(time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)) < 55*time.Second {
		t.Fatal("retry delay")
	}
}
