//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/runtime/bundle"
)

func TestDesktopLaunchCache(t *testing.T) {
	checkLaunchVersions(t, "host", launchLinuxVersions)
}

func launchLinuxVersions(t *testing.T, _, game string, builds [2]*Report) {
	home := filepath.Join(t.TempDir(), "Новый профиль")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	original, updated := builds[0], builds[1]
	run := func(phase, data string, r *Report) {
		t.Helper()
		runLinuxGame(t, home, data, r, phase == "hidden")
		t.Logf("launch %s/%s/%s/%s checked", game, strings.ReplaceAll(r.Target, "/", "-"), r.Profile, phase)
	}
	if original.Profile == bundle.Development {
		// Development reads loose files. A missing manifest must never fall back to the previous game.
		before, after := filepath.Join(original.Out, bundle.DataDir), filepath.Join(updated.Out, bundle.DataDir)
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
		dir := filepath.Join(r.Out, bundle.DataDir)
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
	return []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_CACHE_HOME=" + home,
		"SDL_AUDIO_DRIVER=dummy", "SDL_AUDIODRIVER=dummy", "SDL_VIDEODRIVER=x11",
		"DISPLAY=" + os.Getenv("DISPLAY"), "XAUTHORITY=" + os.Getenv("XAUTHORITY"),
		"LIBGL_ALWAYS_SOFTWARE=1", "LP_NUM_THREADS=2"}
}

func runLinuxGame(t *testing.T, home, data string, r *Report, hide bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	logFile, trace := filepath.Join(dir, "run.log"), filepath.Join(dir, "frames.json")
	frames := "8"
	if hide {
		frames = "48"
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
	for _, text := range []string{"game started", "profile=" + r.Profile, "version=" + r.GameVersion, "renderer=\"llvmpipe", "video_driver=x11"} {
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
	t.Logf("profile=%s game=%s renderer=llvmpipe frames=%d hidden=%v", r.Profile, r.GameVersion, count, hide)
}

func hideGameWindow(ctx context.Context, pid int) error {
	search, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	out, err := exec.CommandContext(search, "xdotool", "search", "--sync", "--onlyvisible", "--pid", strconv.Itoa(pid)).Output()
	if err != nil {
		return err
	}
	id := strings.Fields(string(out))[0]
	for _, op := range []string{"windowunmap", "windowmap"} {
		time.Sleep(220 * time.Millisecond)
		if err := exec.CommandContext(search, "xdotool", op, "--sync", id).Run(); err != nil {
			return err
		}
	}
	return nil
}
