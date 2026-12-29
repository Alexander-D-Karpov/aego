//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

func TestEpisodeUpdate(t *testing.T) {
	for _, layout := range []string{"single", "multiple"} {
		t.Run(layout, func(t *testing.T) {
			base, next, _ := episodeVersions(t, layout)
			removed := withoutVoice(t, layout, next)
			for _, cache := range []string{"cold", "warm"} {
				for _, mode := range []string{"full", "range"} {
					t.Run(cache+"/"+mode, func(t *testing.T) {
						checkEpisodeUpdate(t, layout, cache, mode, base, next, removed)
					})
				}
			}
		})
	}
}

func checkEpisodeUpdate(t *testing.T, layout, cache, mode string, base, next, removed episode) {
	t.Helper()
	ctx := t.Context()
	path := strings.Join([]string{layout, cache, mode}, "/")
	plan, err := content.Compare(base.Catalog, next.Catalog)
	if err != nil || len(plan.Changed) != 1 || plan.Transfer >= next.Bytes || plan.ReusedBlocks == 0 {
		t.Fatal(plan, err)
	}
	t.Logf("update %s/image checked", path)
	get := func(store, serve string) content.Result {
		t.Helper()
		if cache == "warm" {
			cut := episodeHost{episode: next, mode: serve, fault: "404"}
			if _, err := cut.fetch(ctx, store, content.DefaultQuota); err == nil || cut.requests.Load() != 1 {
				t.Fatal("expected interrupted update", err)
			}
		}
		host := episodeHost{episode: next, mode: serve}
		out, err := host.fetch(ctx, store, content.DefaultQuota)
		if err != nil || out.Received != host.received.Load() || out.Received <= 0 || out.Trial != next.Revision || (out.Resumed > 0) != (cache == "warm") {
			t.Fatal(out, host.received.Load(), err)
		}
		next.verify(t, out.Directory)
		return out
	}
	clean := get(t.TempDir(), mode)
	if clean.Reused != 0 || clean.Transferred+clean.Resumed != next.Bytes || clean.Current != "" {
		t.Fatal(clean)
	}
	t.Logf("update %s/full checked", path)
	store := t.TempDir()
	base.install(t, store)
	trial := get(store, mode)
	if trial.Reused != plan.Reuse || trial.Transferred+trial.Resumed != plan.Transfer || trial.Current != base.Revision {
		t.Fatal(trial)
	}
	if mode == "range" && trial.Received >= clean.Received {
		t.Fatal("no network saving", trial, clean)
	}
	if mode == "full" && layout == "single" && trial.Received != clean.Received {
		t.Fatal("expected complete fallback body", trial, clean)
	}
	t.Logf("%s clean=%d B update=%d B planned=%d B reused=%d B", path, clean.Received, trial.Received, plan.Transfer, trial.Reused)
	for _, f := range next.Files {
		if !bytes.Equal(readEpisodeFile(t, clean.Directory, f.Path), readEpisodeFile(t, trial.Directory, f.Path)) {
			t.Fatal(f.Path)
		}
	}
	s, err := content.Select(ctx, store, next.Revision, false)
	if err != nil || s.Current != next.Revision || s.Previous != base.Revision {
		t.Fatal(s, err)
	}
	if _, err := os.Stat(filepath.Join(store, s.Current, base.Files[1].Path)); !os.IsNotExist(err) {
		t.Fatal("old archive still visible", err)
	}
	s, err = content.Select(ctx, store, next.Revision, true)
	if err != nil || s.Current != base.Revision || s.Previous != next.Revision {
		t.Fatal(s, err)
	}
	base.verify(t, filepath.Join(store, s.Current))
	checkEpisodeRemoval(t, store, mode, cache, removed)
	t.Logf("update %s/delta checked", path)
}

const episodeVoice = "15a10000000000000000000000000005"

func withoutVoice(t *testing.T, layout string, before episode) episode {
	t.Helper()
	p := episodeProject(t, layout)
	smallEpisode(t, p)
	materialDependencyPNG(t, p, "assets/antenna.png", color.NRGBA{B: 90, A: 255})
	for _, suffix := range []string{"", ".meta"} {
		if err := os.Remove(filepath.Join(p.Root, "assets/voice/incident.en.radio.wav"+suffix)); err != nil {
			t.Fatal(err)
		}
	}
	after := exportEpisode(t, p, layout)
	plan, err := content.Compare(before.Catalog, after.Catalog)
	if err != nil || len(plan.Removed) != 1 || plan.Removed[0] != episodeVoice || len(plan.Added)+len(plan.Changed) != 0 {
		t.Fatal(plan, err)
	}
	return after
}

func checkEpisodeRemoval(t *testing.T, store, mode, cache string, removed episode) {
	t.Helper()
	ctx := t.Context()
	before, err := content.Status(store)
	if err != nil {
		t.Fatal(err)
	}
	past, old, err := player.Mount(filepath.Join(store, before.Current))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Unmount(bundle.Scheme)
	id, err := ids.ParseAssetID(episodeVoice)
	voice, ok := past.Index.Lookup(id)
	if err != nil || !ok || len(voice.Artifacts) == 0 {
		t.Fatal(voice, err)
	}
	file := voice.Artifacts[0].Path
	if cache == "warm" {
		h := episodeHost{episode: removed, mode: mode, fault: "404"}
		if _, err := h.fetch(ctx, store, content.DefaultQuota); err == nil {
			t.Fatal("expected interrupted removal")
		}
	}
	h := episodeHost{episode: removed, mode: mode}
	out, err := h.fetch(ctx, store, content.DefaultQuota)
	if err != nil || out.Trial != removed.Revision {
		t.Fatal(out, err)
	}
	removed.verify(t, out.Directory)
	if _, err := content.Select(ctx, store, out.Trial, false); err != nil {
		t.Fatal(err)
	}
	current, active, err := player.Mount(out.Directory)
	if err != nil {
		t.Fatal(err)
	}
	defer active.Unmount(bundle.Scheme)
	if _, ok := current.Index.Lookup(id); ok {
		t.Fatal("deleted ID restored")
	}
	if _, err := active.ReadFile(file); err == nil {
		t.Fatal("deleted audio remains accessible")
	}
	if b, err := old.ReadFile(file); err != nil || len(b) == 0 {
		t.Fatal("previous version no longer readable", err)
	}
}
