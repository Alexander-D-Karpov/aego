//go:build aego_export_smoke && !js

package export

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/export/content"
)

const interruptionExit = 79

func TestEpisodeRestart(t *testing.T) {
	if os.Getenv("AEGO_EPISODE_CHILD") != "" {
		episodeChild(t)
		return
	}
	for _, layout := range []string{"single", "multiple"} {
		t.Run(layout, func(t *testing.T) {
			base, next, _ := episodeVersions(t, layout)
			for _, cache := range []string{"cold", "warm"} {
				for _, mode := range []string{"full", "range"} {
					for _, point := range []string{"download", "verify", "trial", "switch"} {
						path := strings.Join([]string{layout, cache, mode, point}, "/")
						t.Run(cache+"/"+mode+"/"+point, func(t *testing.T) {
							checkEpisodeRestart(t, base, next, cache, mode, point)
							t.Logf("restart %s checked", path)
						})
					}
				}
			}
		})
	}
}

// os.Exit bypasses deferred file closes and lock release in the worker.
func episodeChild(t *testing.T) {
	store, url := os.Getenv("AEGO_EPISODE_STORE"), os.Getenv("AEGO_EPISODE_URL")
	old, id := os.Getenv("AEGO_EPISODE_OLD"), os.Getenv("AEGO_EPISODE_NEXT")
	point := os.Getenv("AEGO_EPISODE_CHILD")
	if point == "reopen" {
		s, err := content.Status(store)
		if err != nil || s.Current != old || s.Trial != "" && s.Trial != id {
			t.Fatal(s, err)
		}
		playEpisode(t, filepath.Join(store, s.Current))
		return
	}
	manifestSize, err := strconv.ParseInt(os.Getenv("AEGO_EPISODE_MANIFEST"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	ctx := content.WithTrace(t.Context(), func(e content.Checkpoint) {
		if e.Revision != id {
			return
		}
		if point == "download" && e.Step == content.BlockVerified && e.Verified < e.Total && e.Verified > manifestSize ||
			point == "verify" && e.Step == content.CheckingFiles {
			os.Exit(interruptionExit)
		}
	})
	out, err := content.Fetch(ctx, url, store, id, content.DefaultQuota)
	if err != nil || out.Trial != id {
		t.Fatal(out, err)
	}
	if point == "trial" {
		runEpisode(t, out.Directory, func() { os.Exit(interruptionExit) })
	}
	if point == "switch" {
		ctx = content.WithTrace(t.Context(), func(e content.Checkpoint) {
			if e.Revision == id && e.Step == content.Committing {
				os.Exit(interruptionExit)
			}
		})
		if _, err := content.Select(ctx, store, id, false); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("interruption was not reached", point)
}

func checkEpisodeRestart(t *testing.T, base, next episode, cache, mode, point string) {
	t.Helper()
	store := t.TempDir()
	base.install(t, store)
	if cache == "warm" {
		h := episodeHost{episode: next, mode: mode, fault: "404"}
		if _, err := h.fetch(t.Context(), store, content.DefaultQuota); err == nil {
			t.Fatal("expected interrupted warm-up")
		}
	}
	host := episodeHost{episode: next, mode: mode}
	srv := httptest.NewServer(http.StripPrefix("/", &host))
	defer srv.Close()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := func(step string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-test.run=^TestEpisodeRestart$", "-test.count=1")
		cmd.Env = append(os.Environ(),
			"AEGO_EPISODE_CHILD="+step, "AEGO_EPISODE_STORE="+store,
			"AEGO_EPISODE_URL="+srv.URL, "AEGO_EPISODE_MANIFEST="+strconv.FormatInt(next.Files[0].Size, 10),
			"AEGO_EPISODE_OLD="+base.Revision, "AEGO_EPISODE_NEXT="+next.Revision)
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if step == "reopen" && err == nil {
			return
		}
		if step != "reopen" && errors.As(err, &exit) && exit.ExitCode() == interruptionExit {
			return
		}
		t.Fatalf("%s: %v %s", step, err, out)
	}
	child(point)
	srv.Close()
	child("reopen")
	status, err := content.Status(store)
	if err != nil || status.Current != base.Revision || (status.Trial == next.Revision) != (point == "trial" || point == "switch") {
		t.Fatal(status, err)
	}
	if point == "verify" {
		dir := filepath.Join(store, next.Revision+".part")
		data := readEpisodeFile(t, dir, next.Files[1].Path)
		data[0] ^= 1
		putEpisodeFile(t, dir, next.Files[1].Path, data)
	}
	retry := episodeHost{episode: next, mode: mode}
	res, err := retry.fetch(t.Context(), store, content.DefaultQuota)
	if err != nil || res.Resumed == 0 || res.Current != base.Revision || res.Trial != next.Revision {
		t.Fatal(res, err)
	}
	if point == "verify" && retry.requests.Load() == 0 {
		t.Fatal("corrupt bytes reused")
	}
	if status.Trial != "" && (retry.requests.Load() != 0 || res.Resumed != next.Bytes) {
		t.Fatal("re-downloaded verified files", res)
	}
	next.verify(t, res.Directory)
	if s, err := content.Select(t.Context(), store, next.Revision, false); err != nil || s.Current != next.Revision || s.Previous != base.Revision {
		t.Fatal(s, err)
	}
	if s, err := content.Select(t.Context(), store, next.Revision, true); err != nil || s.Current != base.Revision {
		t.Fatal(s, err)
	}
	child("reopen")
}
