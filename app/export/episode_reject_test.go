//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/runtime/bundle"
)

func changedEpisodeCode(t *testing.T, layout string) episode {
	t.Helper()
	code := episodeProject(t, layout)
	smallEpisode(t, code)
	const file = "scripts/radio/watch.aes"
	old := readEpisodeFile(t, code.Root, file)
	putEpisodeFile(t, code.Root, file, bytes.Replace(old, []byte("watchHeard"), []byte("alternateResult"), 1))
	return exportEpisode(t, code, layout)
}

func TestEpisodeReject(t *testing.T) {
	for _, layout := range []string{"single", "multiple"} {
		t.Run(layout, func(t *testing.T) {
			base, next, _ := episodeVersions(t, layout)
			changed := changedEpisodeCode(t, layout)
			for _, cache := range []string{"cold", "warm"} {
				for _, mode := range []string{"full", "range"} {
					for _, kind := range []string{"project", "code", "paths", "length", "corrupt"} {
						path := strings.Join([]string{layout, cache, mode, kind}, "/")
						t.Run(cache+"/"+mode+"/"+kind, func(t *testing.T) {
							checkEpisodeReject(t, base, next, changed, cache, mode, kind)
							t.Logf("rejection %s checked", path)
						})
					}
				}
			}
		})
	}
}

func checkEpisodeReject(t *testing.T, base, next, changed episode, cache, mode, kind string) {
	t.Helper()
	parent := t.TempDir()
	store := filepath.Join(parent, "versions")
	base.install(t, store)
	putEpisodeFile(t, parent, "outside", []byte("untouched"))
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(next.dir)); err != nil {
		t.Fatal(err)
	}
	next.dir = dir
	ctx := t.Context()
	if cache == "warm" {
		h := episodeHost{episode: next, mode: mode, fault: "404"}
		if _, err := h.fetch(ctx, store, content.DefaultQuota); err == nil || h.requests.Load() != 1 {
			t.Fatal("expected interrupted setup", err)
		}
	}
	message := "invalid remote catalog"
	switch kind {
	case "project":
		d, err := bundle.DecodeData(readEpisodeFile(t, dir, bundle.ManifestFile), bundle.ManifestFile)
		if err != nil {
			t.Fatal(err)
		}
		d.Game.Module = "different"
		d.Generation = d.PackageGeneration()
		raw, err := bundle.EncodeData(d)
		if err != nil {
			t.Fatal(err)
		}
		putEpisodeFile(t, dir, bundle.ManifestFile, raw)
		next.Catalog, err = content.Inspect(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		message = "different project"
	case "paths", "length":
		c, err := content.ReadCatalog(dir)
		if err != nil {
			t.Fatal(err)
		}
		if kind == "paths" {
			c.Files[1].Path = "../../outside"
		} else {
			c.Files[1].Size = 1 << 62
		}
		next.Catalog = c
	case "code":
		next = changed
		message = "executable assets"
	case "corrupt":
		path := next.Files[1].Path
		data := readEpisodeFile(t, dir, path)
		data[0] ^= 1
		putEpisodeFile(t, dir, path, data)
		message = "checksum mismatch"
		if mode == "full" {
			message = "invalid complete archive"
		}
	}
	if kind == "paths" || kind == "length" || kind == "project" {
		raw, err := json.Marshal(next.Catalog)
		if err != nil {
			t.Fatal(err)
		}
		putEpisodeFile(t, dir, content.CatalogFile, raw)
	}
	h := episodeHost{episode: next, mode: mode}
	result, err := h.fetch(ctx, store, base.Bytes+next.Bytes)
	if err == nil || !strings.Contains(err.Error(), message) || result.Trial != "" {
		t.Fatal(kind, result, err)
	}
	if kind != "corrupt" && h.requests.Load() != 0 || h.received.Load() > next.Bytes+int64(len(readEpisodeFile(t, next.dir, content.CatalogFile))) {
		t.Fatal("unexpected transfer", kind, h.requests.Load(), h.received.Load())
	}
	if status, err := content.Status(store); err != nil || status != (content.Selection{Current: base.Revision}) {
		t.Fatal(status, err)
	}
	if _, err := os.Stat(filepath.Join(store, next.Revision)); !os.IsNotExist(err) {
		t.Fatal("invalid candidate published", err)
	}
	if string(readEpisodeFile(t, parent, "outside")) != "untouched" {
		t.Fatal("file outside installation changed")
	}
	base.verify(t, filepath.Join(store, base.Revision))
}
