//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/tests/storyreplay"
)

// The old CLI owns both import and packaging, including the bytecode and archive writer.
func previousGames(t *testing.T, root string, target Target, layouts ...string) map[string]string {
	t.Helper()
	old := legacyEngine(t, root)
	sdk := filepath.Join(".cache", "native", runtime.GOOS+"_"+runtime.GOARCH)
	if err := os.CopyFS(filepath.Join(old, sdk), os.DirFS(filepath.Join(root, sdk))); err != nil {
		t.Fatal(err)
	}
	cli := buildExportCLI(t, old)
	game := filepath.Join(old, "examples", "last-signal")
	p, err := project.Load(game)
	if err != nil {
		t.Fatal(err)
	}
	games := map[string]string{}
	for _, name := range layouts {
		mode := bundle.Development
		if name == "single" {
			mode = bundle.Release
		}
		out := filepath.Join(t.TempDir(), "export")
		legacyCommand(t, old, cli, "export", game, "--"+mode, "--target", target.String(), "--json", "--out", out, "--engine", old)
		games[name] = layoutFor(target, out, p).data
	}
	if err := os.Rename(old, old+".offline"); err != nil {
		t.Fatal(err)
	}
	return games
}

func TestExportCompatibility(t *testing.T) {
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	target := Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	for i, kind := range []string{"loose", "single", "multiple"} {
		t.Run(kind, func(t *testing.T) {
			var dir string
			if kind == "multiple" {
				p := watchProject(t)
				dir, _, _ = watchExport(t, p, target)
				if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
					t.Fatal(err)
				}
			} else {
				dir = previousGames(t, root, target, kind)[kind]
			}
			data, err := os.ReadFile(filepath.Join(dir, bundle.ManifestFile))
			if err != nil || !bytes.Contains(data, []byte(fmt.Sprintf("manifest version=%d", i+1))) {
				t.Fatalf("manifest %s: %v %.100s", kind, err, data)
			}
			d, err := bundle.DecodeData(data, bundle.ManifestFile)
			if err != nil || (d.Archive != "") != (kind == "single") || (len(d.Packages) > 1) != (kind == "multiple") {
				t.Fatal(kind, err)
			}
			t.Logf("%s engine=%s target=%s", kind, d.Engine, d.Target)
			for _, mode := range []string{"full", "range"} {
				t.Run(mode, func(t *testing.T) {
					srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
					defer srv.Close()
					store := t.TempDir()
					for _, cache := range []string{"cold", "warm"} {
						n, err := downloadGame(t.Context(), srv.URL, dir, store, mode == "range")
						if err != nil || (n == 0) != (cache == "warm") {
							t.Fatal(cache, n, err)
						}
						playCompatible(t, store)
						t.Logf("received %d bytes", n)
						t.Logf("compatibility %s/%s/%s checked", kind, cache, mode)
					}
				})
			}
		})
	}
}

func playCompatible(t *testing.T, dir string) {
	t.Helper()
	g, err := player.Open(player.Config{Data: dir, Headless: true, NoProfile: true, Seed: 42, FrameTime: 1.0 / 60, Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	s := storyreplay.Session{Engine: g.Engine, Scene: g.Scene, Scripts: g.Scripts, Step: g.Step}
	if _, err := s.Run(60, "en", true, nil); err != nil {
		t.Fatal(err)
	}
}

// Check the bytes delivered by both server configurations against the unmodified build.
func downloadGame(ctx context.Context, url, src, dst string, ranges bool) (int64, error) {
	var n int64
	err := filepath.WalkDir(src, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		path, err := filepath.Rel(src, file)
		if err != nil {
			return err
		}
		local := filepath.Join(dst, path)
		want, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if have, err := os.ReadFile(local); err == nil && bytes.Equal(have, want) {
			return nil
		}
		var got bytes.Buffer
		for got.Len() < len(want) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/"+filepath.ToSlash(path), nil)
			if err != nil {
				return err
			}
			req.Header.Set("Accept-Encoding", "identity")
			size := len(want)
			code := http.StatusOK
			start := got.Len()
			if ranges {
				size = min(size-start, 512<<10)
				code = http.StatusPartialContent
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+size-1))
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			m, err := io.Copy(&got, io.LimitReader(res.Body, int64(size)+1))
			res.Body.Close()
			expectedRange := fmt.Sprintf("bytes %d-%d/%d", start, start+size-1, len(want))
			if err != nil || res.StatusCode != code || m != int64(size) || ranges && res.Header.Get("Content-Range") != expectedRange {
				return fmt.Errorf("unexpected response for %s: %d, %d bytes, %v", path, res.StatusCode, m, err)
			}
			n += m
		}
		if !bytes.Equal(got.Bytes(), want) {
			return fmt.Errorf("delivered bytes changed: %s", path)
		}
		if err := os.MkdirAll(filepath.Dir(local), 0700); err != nil {
			return err
		}
		return os.WriteFile(local, got.Bytes(), 0600)
	})
	return n, err
}

// Start the previous release's original manifest and game data with this revision's player.
func buildCompatibleGames(t *testing.T, fixture string, player *job) {
	t.Helper()
	games := previousGames(t, player.opt.Engine, webTarget, "loose", "single")
	p := watchProject(t)
	out := filepath.Join(fixture, "compatibility")
	snap, release, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	current := webEpisodeJob(player, p, filepath.Join(out, "multiple"), "multiple")
	current.snap = snap
	if ds := checkInputs(p, snap, bundle.Release, false, &current); Blocking(ds) > 0 {
		t.Fatalf("current game: %+v", ds)
	}
	if err := current.data(); err != nil {
		t.Fatal(err)
	}
	attachWebPlayer(t, player, &current)
	if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"loose", "single"} {
		legacy := webEpisodeJob(player, p, filepath.Join(out, kind), kind)
		usePreviousData(t, games[kind], kind, player, &legacy)
	}
}

func usePreviousData(t *testing.T, dir, kind string, player, legacy *job) {
	t.Helper()
	var listing webList
	if err := json.Unmarshal(readEpisodeFile(t, dir, WebFiles), &listing); err != nil {
		t.Fatal(err)
	}
	raw := readEpisodeFile(t, dir, bundle.ManifestFile)
	data, err := bundle.DecodeData(raw, bundle.ManifestFile)
	if err != nil || data.Target != "web" || (kind == "single") != (data.Archive != "") || len(data.Packages) != 0 {
		t.Fatal(kind, err)
	}
	legacy.manifestSize = int64(len(raw))
	legacy.files = listing.Files
	if err := os.CopyFS(legacy.l.data, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	attachWebPlayer(t, player, legacy)
	if !bytes.Equal(raw, readEpisodeFile(t, legacy.l.data, bundle.ManifestFile)) {
		t.Fatal("rewritten manifest", kind)
	}
	t.Logf("previous game %s %s %s", previousRelease, data.Engine, kind)
}
