//go:build aego_gltest

package integration

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/project"
)

func TestRewardCaptureGL(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(p.Root, "tests/scenarios/single-reward.scenario.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`{"tick": 12, "phase": "after", "mark": "granted"}`), []byte(`{"frame": 12, "phase": "after", "capture":"granted"}`), 1)
	raw = bytes.Replace(raw, []byte(`{"tick": 12, "phase": "before"`), []byte(`{"frame": 11, "phase": "after", "capture":"before"},
    {"tick": 12, "phase": "before"`), 1)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := run.RunScenario(p, "single-reward", 100, true)
	if err != nil || r.Tick != 60 || len(r.Captures) != 2 {
		t.Fatal(err, r)
	}
	var before []byte
	for i, rel := range r.Captures {
		data, err := os.ReadFile(filepath.Join(p.Root, rel))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != p.Window.Width || img.Bounds().Dy() != p.Window.Height {
			t.Fatal("wrong frame size", err)
		}
		if i > 0 && bytes.Equal(before, data) {
			t.Fatal("same picture before and after teleport")
		}
		before = data
	}
}

func TestRewardGoldenGL(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(p.Root, "tests/scenarios/single-reward.scenario.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`{"tick": 12, "phase": "after", "mark": "granted"}`), []byte(`{"frame": 12, "phase": "after", "capture":"granted","golden":{}}`), 1)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(want int, args ...string) run.GoldenResult {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := run.Tool(p, append([]string{"test", "--scenario", "single-reward", "--render", "--json"}, args...), &stdout, &stderr)
		var suite run.TestSuite
		if code != want || json.Unmarshal(stdout.Bytes(), &suite) != nil || len(suite.Scenarios) != 1 || len(suite.Scenarios[0].Goldens) != 1 {
			t.Fatal(code, stdout.String(), stderr.String())
		}
		return suite.Scenarios[0].Goldens[0]
	}
	missing := check(1)
	expected := filepath.Join(p.Root, missing.Expected)
	if _, err := os.Stat(expected); !os.IsNotExist(err) || len(missing.Review) != 64 {
		t.Fatal(err, missing)
	}
	actual, err := os.ReadFile(filepath.Join(p.Root, missing.Actual))
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("CI") == "" && os.Getenv("GITHUB_ACTIONS") == "" && os.Getenv("GITEA_ACTIONS") == "" {
		if accepted := check(0, "--accept-golden", missing.Review); !accepted.Accepted {
			t.Fatal(accepted)
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(expected), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(expected, actual, 0600); err != nil {
			t.Fatal(err)
		}
	}
	match := check(0)
	if match.Changed != 0 || match.Compared != p.Window.Width*p.Window.Height || match.Frame.Frame != 12 || match.Frame.Tick != 12 || match.Frame.Backend == "/" || match.Frame.Scene != "476afe4ca71d41169c2ee58f0bd50802" {
		t.Fatal(match)
	}
	original, err := png.Decode(bytes.NewReader(actual))
	if err != nil {
		t.Fatal(err)
	}
	bad := image.NewRGBA(original.Bounds())
	draw.Draw(bad, bad.Rect, original, image.Point{}, draw.Src)
	bad.SetRGBA(4, 3, color.RGBA{255, 0, 0, 255})
	var modified bytes.Buffer
	if err := png.Encode(&modified, bad); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(expected, modified.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	diff := check(1)
	if diff.Changed != 1 || diff.Diff == "" || diff.Review != missing.Review {
		t.Fatal(diff)
	}
	if _, err := os.Stat(filepath.Join(p.Root, diff.Diff)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CI", "true")
	if check(1, "--accept-golden", diff.Review).Accepted {
		t.Fatal("CI replaced golden")
	}
	if data, err := os.ReadFile(expected); err != nil || !bytes.Equal(data, modified.Bytes()) {
		t.Fatal("golden was overwritten", err)
	}
}

func TestScenarioMovieGL(t *testing.T) {
	root := copyExample(t, "scriptreload")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"jump_a.wav", "jump_a.wav.meta"} {
		b, err := os.ReadFile(filepath.Join("../../examples/platformer-stable/assets/audio", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "assets", name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	scene := filepath.Join(root, "scenes/reward.aescene")
	src, err := os.ReadFile(scene)
	if err != nil {
		t.Fatal(err)
	}
	src = bytes.Replace(src, []byte(`component "engine.SpriteRenderer"`), []byte(`component "audio.AudioSource2D" version=1 {
      clip=asset("a0d10000000000000000000000000001")
      volume=0.5
      pitch=1
      loop=true
      playOnStart=true
    }
    component "engine.SpriteRenderer"`), 1)
	if err = os.WriteFile(scene, src, 0600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "tests/scenarios/single-reward.scenario.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	runMovie := func(sound string) *matroska.Movie {
		t.Helper()
		data := bytes.Replace(raw, []byte(`"steps":`), []byte(`"movie":{"first":5,"last":22,"audio":`+sound+`},"steps":`), 1)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := run.RunScenario(p, "single-reward", 100, false); err == nil {
			t.Fatal("movie succeeded without renderer")
		}
		r, err := run.RunScenario(p, "single-reward", 100, true)
		if err != nil || r.Movie == nil {
			t.Fatal(err, r.Error)
		}
		m := r.Movie
		if m.First != 5 || m.Last != 22 || m.Frames != 18 || m.Dropped != 0 || m.FPS != 60 || m.DurationNS != 300000000 {
			t.Fatal(m)
		}
		f, err := os.Open(filepath.Join(root, m.Path))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		st, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		movie, err := matroska.Open(f, st.Size())
		if err != nil {
			t.Fatal(err)
		}
		if movie.Frames() != 18 || movie.Duration() != m.DurationNS || movie.Samples() != int64(m.Samples) || movie.Format().Channels != m.Channels || movie.Format().Rate != m.Rate || movie.PTS(17) != 17*matroska.Second/60 {
			t.Fatal(movie.Format(), movie.Frames(), movie.Samples(), m)
		}
		for _, n := range []int{0, 17} {
			if im, err := movie.Decode(n); err != nil || im.Bounds().Dx() != 640 || im.Bounds().Dy() != 360 {
				t.Fatal(n, err)
			}
		}
		return movie
	}
	read := func(movie *matroska.Movie) []int16 {
		t.Helper()
		if movie.Format().Channels != 2 || movie.Samples() == 0 || movie.Samples() != int64(movie.Format().Rate*18/60) {
			t.Fatal(movie.Format(), movie.Samples())
		}
		data := make([]int16, movie.Samples()*2)
		n, err := movie.ReadPCM(data, 0)
		if err != nil || n != int(movie.Samples()) {
			t.Fatal(n, err)
		}
		peak := 0
		for _, sample := range data {
			peak = max(peak, int(sample), -int(sample))
		}
		if peak < 100 {
			t.Fatal("expected real mixer output", peak)
		}
		t.Log("frames", movie.Frames(), "stereo samples", n, "rate", movie.Format().Rate, "peak", peak)
		return data
	}
	first := read(runMovie("true"))
	if second := read(runMovie("true")); !slices.Equal(first, second) {
		t.Fatal("audio changed on repeated capture")
	}
	if silent := runMovie("false"); silent.Format().Channels != 0 || silent.Samples() != 0 {
		t.Fatal(silent.Format())
	}
	t.Log("frames 5–22, 0 dropped, 300 ms, repeated stereo PCM identical, silent variant checked")
}

func TestCodeRendersScenarioGL(t *testing.T) {
	const file = "tests/scenarios/single-reward.scenario.json"
	s, replace, run, verify := setupCodeScenario(t)
	replace(file, `"maxFrames": 90,`, `"maxFrames":90, "movie":{"first":5,"last":22,"audio":false},`)
	replace(file, `{"tick": 12`, `{"frame":11,"phase":"after","capture":"before"},{"tick": 12`)
	run(scripteditor.CommandRenderScenario)
	verify()
	artifact := func(ext string) *os.File {
		t.Helper()
		paths, err := filepath.Glob(filepath.Join(s.App.Context().Project.Root, ".aego/cache/runs/scenario-*/"+"*."+ext))
		if err != nil || len(paths) != 1 {
			t.Fatal(err, paths, s.App.ConsoleMessages())
		}
		f, err := os.Open(paths[0])
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	f := artifact("mkv")
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	m, err := matroska.Open(f, st.Size())
	if err != nil || m.Frames() != 18 || m.Samples() != 0 {
		t.Fatal(err, m)
	}
	image := artifact("png")
	if _, err = png.Decode(image); err != nil || filepath.Dir(image.Name()) != filepath.Dir(f.Name()) {
		t.Fatal(err, image.Name(), f.Name())
	}
}

func TestScenarioEventMoviesGL(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	check := func(arg string, exit int) *run.MovieResult {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := run.Tool(p, []string{"test", "--scenario", "single-reward", "--render", "--json", "--movie", arg}, &stdout, &stderr)
		var suite run.TestSuite
		if code != exit || json.Unmarshal(stdout.Bytes(), &suite) != nil || len(suite.Scenarios) != 1 || suite.Failed != exit {
			t.Fatal(code, stdout.String(), stderr.String())
		}
		return suite.Scenarios[0].Movie
	}
	if got := check("after:granted:6", 0); got == nil || got.First != 13 || got.Last != 18 || got.Frames != 6 || got.Reason != "after:granted" {
		t.Fatal(got)
	}
	if got := check("after:missing:6", 1); got != nil {
		t.Fatal(got)
	}
	t.Log("frames 13–18 after granted, missing marker rejected")
	if got := check("failure:4", 0); got != nil {
		t.Fatal(got)
	}
	file := filepath.Join(p.Root, "tests/scenarios/single-reward.scenario.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, bytes.Replace(raw, []byte(`"equals": "12"`), []byte(`"equals": "25"`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	got := check("failure:4+audio", 1)
	if got == nil || got.Frames != 4 || got.First != 9 || got.Last != 12 || got.Reason != "failure" || got.Samples != got.Rate*4/60 {
		t.Fatal(got)
	}
	f, err := os.Open(filepath.Join(p.Root, got.Path))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	m, err := matroska.Open(f, info.Size())
	if err != nil || m.Samples() != int64(got.Samples) || m.Frames() != 4 || m.PTS(0) != 0 || m.PTS(3) != matroska.Second*3/60 {
		t.Fatal(err, m)
	}
	for _, index := range []int{0, 3} {
		if _, err := m.Decode(index); err != nil {
			t.Fatal(index, err)
		}
	}
	t.Log("frames 9–12, decoded endpoints and matching audio extent")
	if got = check("1..18", 1); got != nil {
		t.Fatal("published incomplete movie", got)
	}
	if files, _ := filepath.Glob(filepath.Join(p.Root, ".aego/cache/runs/*part")); len(files) != 0 {
		t.Fatal(files)
	}
}
