//go:build aego_export_smoke && (linux || windows || darwin)

package export

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/runtime/bundle"
)

func TestDesktopLaunchCache(t *testing.T) {
	if runtime.GOOS != "linux" && (os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted") {
		t.Fatal("desktop tests require an isolated hosted runner")
	}
	checkLaunchVersions(t, "host", launchDesktopVersions)
}

func launchData(r *Report) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(r.Out, filepath.Dir(r.Binary), "..", "Resources", bundle.DataDir)
	}
	return filepath.Join(r.Out, bundle.DataDir)
}

func launchDesktopVersions(t *testing.T, _, game string, builds [2]*Report) {
	home := filepath.Join(t.TempDir(), "Новый профиль")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	original, updated := builds[0], builds[1]
	run := func(phase, data string, r *Report) {
		t.Helper()
		runDesktopGame(t, home, data, r, phase == "hidden")
		t.Logf("launch %s/%s/%s/%s checked", game, strings.ReplaceAll(strings.Replace(r.Target, "darwin/", "macos/", 1), "/", "-"), r.Profile, phase)
	}
	if original.Profile == bundle.Development {
		// Development reads loose files. A missing manifest must never fall back to the previous game.
		before, after := launchData(original), launchData(updated)
		run("clean", before, original)
		run("warm", before, original)
		run("stale", after, updated)
		file := filepath.Join(after, bundle.ManifestFile)
		if err := os.Rename(file, file+".offline"); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(updated.Out, updated.Binary)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "--headless", "--data", after, "--frames", "2")
		cmd.Dir, cmd.Env = home, launchEnvironment(home)
		output, err := cmd.CombinedOutput()
		if ctx.Err() != nil || err == nil || !bytes.Contains(output, []byte(bundle.ManifestFile)) {
			t.Fatalf("incomplete development game: %v %s", err, output)
		}
		if err := os.Rename(file+".offline", file); err != nil {
			t.Fatal(err)
		}
		run("partial", after, updated)
		run("hidden", after, updated)
		return
	}

	store := t.TempDir()
	host := func(r *Report, fault string) *episodeHost {
		dir := launchData(r)
		c, err := content.Verify(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return &episodeHost{episode: episode{dir, c}, mode: "range", fault: fault}
	}
	get := func(r *Report) content.Result {
		t.Helper()
		h := host(r, "")
		res, err := h.fetch(t.Context(), store, content.DefaultQuota)
		if err != nil || res.Trial != h.Revision || res.Received != h.received.Load() || res.Received <= 0 {
			t.Fatal("delivery", res, err)
		}
		t.Logf("version %s revision %s received=%d transferred=%d resumed=%d reused=%d", r.GameVersion, h.Revision, res.Received, res.Transferred, res.Resumed, res.Reused)
		return res
	}
	first := get(original)
	if first.Current != "" || first.Transferred <= 0 {
		t.Fatal("expected clean download", first)
	}
	run("clean", first.Directory, original)
	if _, err := content.Select(t.Context(), store, first.Trial, false); err != nil {
		t.Fatal(err)
	}
	verified, err := content.Verify(t.Context(), first.Directory)
	if err != nil || verified.Revision != first.Trial {
		t.Fatal("warm version", err)
	}
	run("warm", first.Directory, original)
	cut := host(updated, "404")
	if _, err := cut.fetch(t.Context(), store, content.DefaultQuota); err == nil || cut.requests.Load() == 0 {
		t.Fatal("update should fail before publishing", err)
	}
	state, err := content.Status(store)
	if err != nil || state.Current != first.Trial || state.Trial != "" {
		t.Fatal("failed update replaced installed content", state, err)
	}
	run("stale", first.Directory, original)
	second := get(updated)
	if second.Current != first.Trial || second.Resumed == 0 || second.Transferred == 0 {
		t.Fatal("update not resumed", second)
	}
	run("partial", second.Directory, updated)
	activated, err := content.Select(t.Context(), store, second.Trial, false)
	if err != nil || activated.Current != second.Trial || activated.Previous != first.Trial {
		t.Fatal(activated, err)
	}
	run("hidden", second.Directory, updated)
}

func launchEnvironment(home string) []string {
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_CACHE_HOME=" + home, "SDL_AUDIO_DRIVER=dummy", "SDL_AUDIODRIVER=dummy"}
	switch runtime.GOOS {
	case "windows":
		env = append(env, "USERPROFILE="+home, "APPDATA="+home, "LOCALAPPDATA="+home, "TEMP="+home, "TMP="+home,
			"PATH="+os.Getenv("PATH"), "SDL_VIDEODRIVER=windows", "SDL_OPENGL_LIBRARY="+os.Getenv("AEGO_TEST_OPENGL"), "GALLIUM_DRIVER=llvmpipe", "LP_NUM_THREADS=2")
	case "darwin":
		env = append(env, "CFFIXED_USER_HOME="+home, "TMPDIR="+home, "SDL_VIDEODRIVER=cocoa")
	default:
		env = append(env, "SDL_VIDEODRIVER=x11", "DISPLAY="+os.Getenv("DISPLAY"), "XAUTHORITY="+os.Getenv("XAUTHORITY"), "LIBGL_ALWAYS_SOFTWARE=1", "LP_NUM_THREADS=2")
	}
	return env
}

func runDesktopGame(t *testing.T, home, data string, r *Report, hide bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	logFile, trace := filepath.Join(dir, "run.log"), filepath.Join(dir, "frames.json")
	frames := "8"
	if hide {
		frames = "48"
		if runtime.GOOS != "linux" {
			frames = "120"
		}
	}
	cmd := exec.CommandContext(ctx, filepath.Join(r.Out, r.Binary), "--windowed", "--profile", "launch", "--data", data,
		"--frames", frames, "--frame-limit", "30", "--trace", trace, "--log", logFile)
	cmd.Dir, cmd.Env = home, launchEnvironment(home)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if hide {
		if err := hideGameWindow(ctx, cmd.Process.Pid); err != nil {
			cancel()
			_ = cmd.Wait()
			t.Fatalf("hide game: %v %s", err, output.String())
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err, output.String())
	}
	log := string(readEpisodeFile(t, dir, "run.log"))
	driver := map[string]string{"linux": "x11", "windows": "windows", "darwin": "cocoa"}[runtime.GOOS]
	expected := []string{"game started", "profile=" + r.Profile, "version=" + r.GameVersion, "video_driver=" + driver, "renderer="}
	if runtime.GOOS != "darwin" {
		expected = append(expected, "renderer=\"llvmpipe")
	}
	if strings.Contains(log, "null gpu backend") || strings.Contains(log, "renderer=null") {
		t.Fatal("missing desktop graphics context")
	}
	for _, text := range expected {
		if !strings.Contains(log, text) {
			t.Fatalf("expected %q in %s", text, log)
		}
	}
	var result struct {
		Events []struct{ Name string } `json:"traceEvents"`
	}
	if err := json.Unmarshal(readEpisodeFile(t, dir, "frames.json"), &result); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range result.Events {
		if strings.HasPrefix(e.Name, "frame ") {
			count++
		}
	}
	if count < 7 || hide && count < 47 {
		t.Fatal("missing frames", count)
	}
	for line := range strings.Lines(log) {
		if strings.Contains(line, "renderer=") {
			t.Log(strings.TrimSpace(line))
		}
	}
	t.Logf("profile=%s game=%s driver=%s frames=%d hidden=%v", r.Profile, r.GameVersion, driver, count, hide)
}
