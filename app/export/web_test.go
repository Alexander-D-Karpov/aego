package export

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

var webTarget = Target{OS: "js", Arch: "wasm"}

func TestParseWeb(t *testing.T) {
	for _, s := range []string{"web", "WEB", "js/wasm", "wasm"} {
		tg, err := ParseTarget(s)
		if err != nil || !tg.Web() || tg.String() != "web" {
			t.Fatalf("%s: %+v %v", s, tg, err)
		}
	}
}

func TestWebLayout(t *testing.T) {
	p := &project.Project{Name: "My Game", Root: t.TempDir()}
	l := layoutFor(webTarget, "/out", p)
	if l.binary() != filepath.Join("/out", WebWasm) || l.data != filepath.Join("/out", bundle.DataDir) {
		t.Fatalf("layout %+v", l)
	}
	if !strings.HasSuffix(DefaultOut(p, webTarget, bundle.Release), "web-"+bundle.Release) {
		t.Fatal(DefaultOut(p, webTarget, bundle.Release))
	}
}

func TestPackWeb(t *testing.T) {
	root, err := goRoot()
	if err != nil {
		t.Skip(err)
	}
	out := t.TempDir()
	engine := t.TempDir()
	if err := os.MkdirAll(filepath.Join(engine, "platform", "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"audio_worker_host.js": []byte("host"), "audio_worker.js": []byte("worker")} {
		if err := os.WriteFile(filepath.Join(engine, "platform", "web", name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(out, "audio-mixer.wasm"), []byte("\x00asm-fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	wasm := bytes.Repeat([]byte("wasm"), 4096)
	j := &job{
		opt: Options{Engine: engine}, p: &project.Project{Name: `<Game & "Co">`, Module: "game"}, t: webTarget, out: out, goroot: root,
		rep:   &Report{Hash: strings.Repeat("ab", 32), BinarySize: int64(len(wasm))},
		files: []webFile{{Path: "artifacts/a.tex", Size: 3}}, manifestSize: 8,
	}
	j.l = layoutFor(webTarget, out, j.p)
	if err := os.MkdirAll(j.l.data, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte("manifest")
	if err := os.WriteFile(filepath.Join(j.l.data, bundle.ManifestFile), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(j.l.binary(), wasm, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Run("gzip only", func(t *testing.T) {
		t.Setenv("AEGO_WEB_BROTLI", "off")
		if err := j.packWeb(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(j.l.binary() + ".br"); !os.IsNotExist(err) {
			t.Fatal("unexpected Brotli file", err)
		}
		if st, err := os.Stat(j.l.binary() + ".gz"); err != nil || st.Size() != j.rep.BinaryGzip {
			t.Fatal("invalid gzip size", err)
		}
	})
	t.Setenv("AEGO_WEB_BROTLI", "")
	if err := j.packWeb(); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("brotli"); err == nil {
		if st, err := os.Stat(j.l.binary() + ".br"); err != nil || st.Size() == 0 {
			t.Fatal("missing Brotli file", err)
		}
	}
	page, _ := os.ReadFile(filepath.Join(out, webIndex))
	for _, text := range []string{`id="vpad"`, "globalThis.aegoVirtualPad"} {
		if !bytes.Contains(page, []byte(text)) {
			t.Fatal("missing standard pad", text)
		}
	}
	script, err := os.ReadFile(filepath.Join(out, webLoader))
	if err != nil || bytes.Contains(script, []byte("new MediaRecorder")) || bytes.Contains(page, []byte("aego-record")) {
		t.Fatal("capture shipped without explicit opt-in", err)
	}
	j.p.Window.AllowRecording = true
	j.p.Window.DirectTouch = true
	j.opt.StartMuted = true
	if err := j.packWeb(); err != nil {
		t.Fatal(err)
	}
	direct, err := os.ReadFile(filepath.Join(out, webIndex))
	if err != nil || bytes.Contains(direct, []byte("vpad")) || bytes.Contains(direct, []byte("aegoVirtualPad")) || !bytes.Contains(direct, []byte("loader.js")) {
		t.Fatal("incorrect direct touch page", err)
	}
	if bytes.Contains(page, []byte("data-sound")) || !bytes.Contains(direct, []byte(`data-sound="off"`)) {
		t.Fatal("web audio default not applied before sealing")
	}
	script, err = os.ReadFile(filepath.Join(out, webLoader))
	if err != nil || !bytes.Contains(script, []byte("new MediaRecorder")) || !bytes.Contains(direct, []byte("aego-record")) {
		t.Fatal("capture missing", err)
	}
	icons, err := recordingIcons()
	if err != nil || len(icons) != 8 {
		t.Fatal(icons, err)
	}
	for name, d := range icons {
		if !bytes.Contains(direct, []byte(`d="`+d+`"`)) || bytes.Contains(page, []byte(`d="`+d+`"`)) {
			t.Errorf("recording icon %s is missing or leaked into the default page", name)
		}
	}
	if !strings.Contains(string(page), "&lt;Game &amp;") || strings.Contains(string(page), "<Game") {
		t.Fatal("the title is not escaped")
	}
	key := regexp.MustCompile(`data-build="([0-9a-f]{12})"`).FindStringSubmatch(string(page))
	if key == nil {
		t.Fatal("the build key is missing")
	}
	if err := os.WriteFile(j.l.binary(), append(wasm, '!'), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, err := j.webBuild(); err != nil || again == key[1] {
		t.Fatalf("a new runtime kept the build key %s (%v)", again, err)
	}
	raw, err := os.ReadFile(filepath.Join(j.l.data, WebFiles))
	if err != nil {
		t.Fatal(err)
	}
	var list webList
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(manifest)
	if list.Manifest.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatal("missing manifest integrity", list.Manifest)
	}
	if list.Wasm != int64(len(wasm)) || list.Manifest.Size != 8 || len(list.Files) != 1 || list.Files[0].Path != "artifacts/a.tex" {
		t.Fatalf("files.json %+v", list)
	}
	for _, f := range []string{webExec, webLoader, WebWasm + ".gz", "audio-mixer.wasm", "audio-worker.js", "audio-worker-host.js"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("%s is missing", f)
		}
	}
	if j.rep.BinaryGzip <= 0 || j.rep.BinaryGzip >= j.rep.BinarySize {
		t.Fatalf("wasm gzip size %d of %d", j.rep.BinaryGzip, j.rep.BinarySize)
	}
}

func TestCompressWebRepeatDoesNotCompressEncodingSidecars(t *testing.T) {
	out := t.TempDir()
	j := &job{p: &project.Project{Name: "Repeat", Module: "game"}, out: out, t: webTarget}
	j.l = layoutFor(webTarget, out, j.p)
	art := filepath.Join(j.l.data, bundle.ArtifactsDir)
	if err := os.MkdirAll(art, 0755); err != nil {
		t.Fatal(err)
	}
	// A uniform atlas produces a gzip stream that can itself be compressed: this detects the actual nested .gz.gz bug, not just an extra walk.
	base := filepath.Join(art, "page.atlaspage")
	if err := os.WriteFile(base, make([]byte, 1<<20), 0644); err != nil {
		t.Fatal(err)
	}
	// An exporter with Brotli available may have left its own sidecar. Its opaque bytes must never be passed back to a compressor.
	if err := os.WriteFile(base+".br", bytes.Repeat([]byte("opaque"), 4096), 0644); err != nil {
		t.Fatal(err)
	}
	var prior map[string][32]byte
	for n := 0; n < 2; n++ {
		if err := j.compressWeb(""); err != nil {
			t.Fatal(err)
		}
		set := map[string][32]byte{}
		entries, err := os.ReadDir(art)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			b, err := os.ReadFile(filepath.Join(art, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			set[entry.Name()] = sha256.Sum256(b)
		}
		if len(set) != 3 {
			t.Fatalf("nested or missing encoding after run %d: %v", n+1, entries)
		}
		if _, ok := set["page.atlaspage.gz"]; !ok {
			t.Fatal("source artifact was not compressed")
		}
		if n > 0 && !maps.Equal(prior, set) {
			t.Fatal("second compression changed the export payload")
		}
		prior = set
	}
}
