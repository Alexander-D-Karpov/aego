//go:build aego_export_smoke && !js

package export

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/app/export/webaudio"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

// Build each release once and keep the same browser process for both transfers and both cache states.
func TestWebEpisode(t *testing.T) {
	runWebEpisode(t, "")
}

func TestWebCompatibility(t *testing.T) {
	runWebEpisode(t, "compatibility")
}

func TestWebRejectedUpdate(t *testing.T) {
	runWebEpisode(t, "reject")
}

func TestWebAirlockDelivery(t *testing.T) {
	runWebEpisode(t, "airlock")
}

func TestWebRestart(t *testing.T) {
	runWebEpisode(t, "restart")
}

func TestWebUpdate(t *testing.T) {
	runWebEpisode(t, "update")
}

func TestWebDelivery(t *testing.T) {
	runWebEpisode(t, "delivery")
}

func runWebEpisode(t *testing.T, suite string) {
	t.Helper()
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	fixture := t.TempDir()
	common := t.TempDir()
	player := job{opt: Options{Engine: root}, out: common, p: episodeProject(t, "single"), t: webTarget, profile: bundle.Release, rep: &Report{}}
	player.l = layoutFor(webTarget, common, player.p)
	if err := player.toolchain(); err != nil {
		t.Fatal(err)
	}
	if err := player.build(); err != nil {
		t.Fatal(err)
	}
	switch suite {
	case "airlock":
		for _, version := range []string{"combined", "updated", "interrupted"} {
			buildWebEpisode(t, fixture, version, &player)
		}
		full := exportEpisodeWith(t, watchProject(t), "multiple", Options{Split: true})
		for _, choice := range []string{"open", "seal"} {
			slots := save.NewMemoryStore()
			watchPlayer(t, full.dir, slots, watchResponse, false, choice == "seal")
			data, err := slots.Read("watch")
			if err != nil {
				t.Fatal(err)
			}
			putEpisodeFile(t, fixture, choice+".aesave", data)
		}
	case "delivery":
		buildWebEpisode(t, fixture, "many-scenes", &player)
	case "reject":
		for _, scenario := range []string{"combined", "updated", "foreign", "code"} {
			buildWebEpisode(t, fixture, scenario, &player)
		}
	case "compatibility":
		buildCompatibleGames(t, fixture, &player)
	default:
		scenarios := []string{"one-video", "many-scenes", "combined", "base"}
		if suite == "restart" {
			scenarios = []string{"combined", "updated"}
		} else if suite == "update" {
			scenarios = []string{"base", "combined", "updated"}
		}
		for _, scenario := range scenarios {
			buildWebEpisode(t, fixture, scenario, &player)
		}
		full := exportEpisodeWith(t, watchProject(t), "multiple", Options{Split: true})
		data, err := chapterSave(t, full).Read("night")
		if err != nil {
			t.Fatal(err)
		}
		putEpisodeFile(t, fixture, "night.aesave", data)
	}
	if suite == "restart" {
		filter := os.Getenv("AEGO_EPISODE_CASE")
		found := false
		for _, browser := range []string{"chromium", "firefox"} {
			for _, renderer := range []string{"webgl2", "canvas2d"} {
				key := browser + "/" + renderer
				if filter != "" && filter != key {
					continue
				}
				found = true
				t.Run(key, func(t *testing.T) {
					t.Setenv("AEGO_EPISODE_CASE", key)
					launchWebEpisode(t, root, fixture, suite)
				})
			}
		}
		if !found {
			t.Fatalf("unknown AEGO_EPISODE_CASE %q", filter)
		}
		return
	}
	launchWebEpisode(t, root, fixture, suite)
}

func launchWebEpisode(t *testing.T, root, fixture, suite string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "node", "tools/websmoke/episode.mjs", fixture, suite)
	cmd.Dir = root
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		t.Log(lines.Text())
	}
	if err := lines.Err(); err != nil {
		_ = out.Close()
		t.Error(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func webEpisodeProject(t *testing.T, scenario string) *project.Project {
	t.Helper()
	var p *project.Project
	switch scenario {
	case "one-video":
		p = watchProject(t)
		for _, name := range []string{"scenes/yard.aescene", "scenes/night-watch.aescene"} {
			for _, file := range []string{name, name + ".meta"} {
				if err := os.Remove(filepath.Join(p.Root, file)); err != nil {
					t.Fatal(err)
				}
			}
		}
		const main = "scenes/main.aescene"
		var lines [][]byte
		for _, line := range bytes.Split(readEpisodeFile(t, p.Root, main), []byte("\n")) {
			if !bytes.Contains(line, []byte("tiles.SceneInstance")) {
				lines = append(lines, bytes.Replace(line, []byte("Contact=asset("), []byte(`Lesson="video" Contact=asset(`), 1))
			}
		}
		putEpisodeFile(t, p.Root, main, bytes.Join(lines, []byte("\n")))
	case "many-scenes":
		p = episodeProject(t, "multiple")
	case "combined", "base", "updated", "interrupted", "foreign", "code":
		p = watchProject(t)
		switch scenario {
		case "base":
			removeNightWatch(t, p)
		case "code":
			const name = "scripts/radio/watch.aes"
			src := readEpisodeFile(t, p.Root, name)
			putEpisodeFile(t, p.Root, name, bytes.Replace(src, []byte("watchHeard"), []byte("alternateResult"), 1))
		case "interrupted":
			materialDependencyPNG(t, p, "assets/antenna.png", color.NRGBA{R: 142, A: 255})
		case "updated":
			materialDependencyPNG(t, p, "assets/antenna.png", color.NRGBA{B: 90, A: 255})
		}
	}

	return p
}

func buildWebEpisode(t *testing.T, fixture, scenario string, player *job) {
	t.Helper()
	p := webEpisodeProject(t, scenario)
	snap, close, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	for _, layout := range []string{"single", "multiple"} {
		j := webEpisodeJob(player, p, filepath.Join(fixture, scenario, layout), layout)
		j.snap = snap
		if scenario == "foreign" {
			j.opt.Application.AppID = "com.example.other"
		}
		if ds := checkInputs(p, snap, bundle.Release, false, &j); Blocking(ds) > 0 {
			t.Fatalf("%s/%s: %+v", scenario, layout, ds)
		}
		if err := j.data(); err != nil {
			t.Fatal(err)
		}
		attachWebPlayer(t, player, &j)

		inspectWebEpisode(t, fixture, scenario, layout, &j)
	}
	if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
		t.Fatal(err)
	}
}

func inspectWebEpisode(t *testing.T, fixture, scenario, layout string, j *job) {
	t.Helper()
	var pages [][3]uint64
	var voice [3]uint64
	scenes := 0
	for index, file := range j.files {
		raw := readEpisodeFile(t, j.l.data, file.Path)
		a, err := pakfs.OpenBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range a.Entries {
			if e.AssetID.String() == episodeVoice && e.Kind == asset.ArtAudio {
				voice = [3]uint64{uint64(index), e.Offset, e.CompressedSize}
			}
			if e.Kind == asset.ArtVideoPage {
				pages = append(pages, [3]uint64{uint64(index), e.Offset, e.CompressedSize})
			}
		}
	}
	info, err := json.Marshal(pages)
	if err != nil {
		t.Fatal(err)
	}
	putEpisodeFile(t, fixture, scenario+"-"+layout+".json", info)
	if scenario == "updated" {
		before, err := content.ReadCatalog(filepath.Join(fixture, "combined", layout, "data"))
		if err != nil {
			t.Fatal(err)
		}
		after, err := content.Verify(t.Context(), j.l.data)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := content.Compare(before, after)
		if err != nil || len(plan.Changed) != 1 || plan.Changed[0] != "15d20000000000000000000000000001" ||
			len(plan.Added)+len(plan.Removed) != 0 || plan.Transfer >= after.Bytes {
			t.Fatal("expected only the antenna image to change", plan, err)
		}
	}
	if scenario == "combined" {
		if voice[2] < 256 {
			t.Fatal("no voice recording in the episode")
		}
		span, err := json.Marshal(voice)
		if err != nil {
			t.Fatal(err)
		}
		putEpisodeFile(t, fixture, "voice-"+layout+".json", span)
	}
	for _, b := range j.rep.Layout.Blocks {
		switch b.Kind {
		case asset.ArtVideoPage:
			if b.Startup {
				t.Fatal("video page in startup ranges", b.Path)
			}
		case asset.ArtScene:
			scenes++
		}
	}
	if (len(pages) == 0) != (scenario == "many-scenes") || scenes == 0 || (scenes == 1) != (scenario == "one-video") {
		t.Fatalf("%s/%s: %d scenes, %d video pages", scenario, layout, scenes, len(pages))
	}
	t.Logf("%s/%s: %d scenes, %d video pages", scenario, layout, scenes, len(pages))
}

func webEpisodeJob(player *job, p *project.Project, out, layout string) job {
	opts := Options{
		Project: p, Engine: player.opt.Engine, Out: out, Profile: bundle.Release, Target: "web",
		Split: layout == "multiple", SinglePackage: layout == "single", StartMuted: true,
	}
	if layout == "loose" {
		opts.Profile = bundle.Development
	}
	return job{
		opt: opts, p: p, t: webTarget, goroot: player.goroot, profile: opts.Profile,
		rep: &Report{BinarySize: player.rep.BinarySize}, out: out, l: layoutFor(webTarget, out, p),
	}
}

func attachWebPlayer(t *testing.T, player, j *job) {
	t.Helper()
	for _, name := range []string{WebWasm, webaudio.Reactor} {
		if err := os.Link(filepath.Join(player.out, name), filepath.Join(j.out, name)); err != nil {
			putEpisodeFile(t, j.out, name, readEpisodeFile(t, player.out, name))
		}
	}
	if err := j.writeWebFiles(); err != nil {
		t.Fatal(err)
	}
}
