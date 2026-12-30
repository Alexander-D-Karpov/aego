//go:build aego_export_smoke && amd64

package export

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/projects"
)

func runLifetime(t *testing.T, root, pkg, tags, name string, receipts ...string) {
	t.Helper()
	out := legacyCommand(t, root, "go", "test", "-count=1", "-v", "-tags", tags, "-run", "^"+name+"$", "./"+pkg)
	t.Logf("%s", out)
	if bytes.Contains(out, []byte("--- SKIP:")) || !bytes.Contains(out, []byte("--- PASS: "+name+" ")) {
		t.Fatal("incomplete lifetime run", name)
	}
	for _, r := range receipts {
		if !bytes.Contains(out, []byte(r)) {
			t.Fatal(name, "missing", r)
		}
	}
}

func TestEditorLifetimes(t *testing.T) {
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDL_VIDEODRIVER", "offscreen")
	t.Setenv("SDL_AUDIO_DRIVER", "dummy")
	t.Setenv("SDL_AUDIODRIVER", "dummy")
	t.Setenv("LIBGL_ALWAYS_SOFTWARE", "1")
	t.Setenv("GALLIUM_DRIVER", "llvmpipe")
	t.Setenv("LP_NUM_THREADS", "2")
	t.Setenv("GOWORK", "off")
	for _, phase := range []string{"baseline", "candidate"} {
		t.Run(phase, func(t *testing.T) {
			src := root
			if phase == "baseline" {
				src = legacyEngine(t, root)
				const libs = ".cache/native/linux_amd64"
				if err := os.CopyFS(filepath.Join(src, libs), os.DirFS(filepath.Join(root, libs))); err != nil {
					t.Fatal(err)
				}
				t.Log("Last Signal Play/Stop only, before debugger, report previews and chapter delivery", previousRelease)
			}
			runLifetime(t, src, "app/edit", "aego_editor,aego_gltest,aego_story_profile", "TestStoryPlayLifetimes", "cycles=100 voices=0 ")
			if phase == "candidate" {
				runLifetime(t, src, "app/edit", "aego_nonative", "TestScriptRepeatedPlayStop", "cycles=100 heap=", "--- PASS: TestScriptRepeatedPlayStop/en/input ", "--- PASS: TestScriptRepeatedPlayStop/en/driver ", "--- PASS: TestScriptRepeatedPlayStop/ru/input ", "--- PASS: TestScriptRepeatedPlayStop/ru/driver ")
				runLifetime(t, src, "editor/panels/crashes", "aego_nonative", "TestRepeatedReportPreview", "cycles=100 heap=")
				checkRepeatedChapter(t)
			}
			t.Logf("%s/lifecycle-100 checked", phase)
		})
	}
}
