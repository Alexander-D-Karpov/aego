//go:build aego_export_smoke && !js && !aego_nonative

package integration

import (
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

func TestMusicEditorReleaseExports(t *testing.T) {
	root := exportEngine(t)
	exportReady(t, root)
	p, fixture := editedStation(t)
	dirs := map[string]string{}
	for _, target := range []string{"host", "web"} {
		out := filepath.Join(t.TempDir(), target)
		report, err := export.Export(export.Options{Project: p, Engine: root, Target: target, Profile: bundle.Release, Out: out})
		if err != nil {
			t.Fatalf("%s: %v, %+v", target, err, report)
		}
		dirs[target] = filepath.Join(out, bundle.DataDir)
		if target == "host" {
			dirs[target] = dataOf(filepath.Join(out, filepath.FromSlash(report.Binary)))
		}
	}
	// The player must be able to run from the sealed data alone.
	if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Rename(p.Root+".offline", p.Root); err != nil {
			t.Error(err)
		}
	})
	for _, target := range []string{"host", "web"} {
		t.Run(target, func(t *testing.T) {
			dir := dirs[target]
			if _, err := os.Stat(filepath.Join(dir, bundle.ArtifactsDir)); !os.IsNotExist(err) {
				t.Fatal("loose artifacts", err)
			}
			pl, err := player.Open(player.Config{Headless: true, NoProfile: true, Data: dir, FrameTime: 1.0 / 60, Seed: 42, Logger: log.Nop()})
			if err != nil {
				t.Fatal(err)
			}
			defer pl.Close()
			if pl.Data.Archive == "" {
				t.Fatal("unpacked release")
			}
			if got := fixture.render(t, pl.Engine, pl.Loader, nopApp{}); got != fixture.pcm {
				t.Fatalf("release PCM %x, editor PCM %x", got, fixture.pcm)
			}
		})
	}
}
