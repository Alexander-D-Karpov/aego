//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/color"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/script/bytecode"
)

func TestStandaloneProfiles(t *testing.T) {
	checkStandaloneProfiles(t, "host")
}

func TestBrowserProfiles(t *testing.T) {
	checkStandaloneProfiles(t, "web")
}

func checkStandaloneProfiles(t *testing.T, target string) {
	t.Helper()
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	for _, game := range profileGames {
		t.Run(game, func(t *testing.T) {
			for _, mode := range []string{bundle.Debug, bundle.Development, bundle.Release} {
				t.Run(mode, func(t *testing.T) {
					p := profileProject(t, game)
					first := project.BuildPreset{Mode: mode, Target: target, MaxBytes: 1 << 30}.Duplicate("Default")
					second := first.Duplicate("Playtest")
					presets := []project.BuildPreset{first, second}
					if target == "web" && mode == bundle.Development {
						for _, profile := range []string{project.BuildServer, project.BuildMobile} {
							base := project.BuildPreset{Mode: profile, Target: target, MaxBytes: 1 << 30}.Duplicate(profile)
							copy := base.Duplicate(profile + " copy")
							if copy.ID == base.ID || copy.ID == "" {
								t.Fatal("invalid preset copy", copy)
							}
							presets = append(presets, base, copy)
						}
					}
					p.Builds = presets
					if err := p.Save(); err != nil {
						t.Fatal(err)
					}
					p, err := project.Load(p.Root)
					if err != nil || first.ID == second.ID || !slices.Equal(p.Builds, presets) {
						t.Fatal(p, err)
					}
					opts := Options{Project: p, Engine: root, Profile: mode, PresetID: second.ID, Target: second.Target, MaxBytes: second.MaxBytes, Out: filepath.Join(t.TempDir(), "game")}
					if mode != bundle.Debug {
						materialDependencyPNG(t, p, "assets/report-marker.png", color.NRGBA{R: 37, B: 92, A: 255})
					}
					if mode == bundle.Release {
						if err := os.WriteFile(filepath.Join(p.Root, "local-test.key"), []byte(privateMarker), 0600); err != nil {
							t.Fatal(err)
						}
					}
					rep := standaloneBuild(t, opts)
					if mode == bundle.Release {
						inspectRelease(t, game, rep, p)
					}
					if target == "web" {
						checkWebPlayer(t, root, rep, p, game, "profile")
					} else {
						runStandalone(t, rep, p.Root)
					}
					if mode == bundle.Release {
						t.Logf("release %s/endpoints checked", game)
					}
					t.Logf("profile %s/%s checked", game, mode)
					if mode != bundle.Debug {
						checkReportEdits(t, game, opts, rep)
					}
				})
			}
		})
	}
}

func standaloneBuild(t *testing.T, opts Options) *Report {
	t.Helper()
	target, err := ParseTarget(opts.Target)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Export(opts)
	if err != nil || rep == nil || !rep.Published || rep.Output == nil || rep.Layout == nil || rep.Profile != opts.Profile || rep.PresetID != opts.PresetID || rep.Blocked || rep.Target != target.String() {
		t.Fatalf("export: %v, %+v", err, rep)
	}
	var total int64
	err = filepath.WalkDir(rep.Out, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		st, err := entry.Info()
		if err != nil {
			return err
		}
		total += st.Size()
		switch filepath.Ext(file) {
		case ".aescene", ".aeprefab", ".aeui", ".aes", ".go", ".meta", ".key", ".pem", ".aesd":
			t.Errorf("unexpected source %s", file)
		}
		return nil
	})
	if err != nil || total != rep.Output.Total {
		t.Fatal(total, rep.Output, err)
	}
	for _, b := range rep.Layout.Blocks {
		if len(b.SHA256) != 64 || !b.validDigest() {
			t.Fatal(b)
		}
	}
	var buf bytes.Buffer
	if err := rep.JSON(&buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadReport(path)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := Compare(saved, rep)
	if err != nil || len(diff.Changes) != 0 || diff.NewPayload != 0 || diff.Bytes != 0 || diff.Initial != 0 {
		t.Fatal(diff, err)
	}
	return saved
}

func runStandalone(t *testing.T, r *Report, src string) {
	t.Helper()
	runWithSettings(t, r, src, "playtest", "")
}

func runWithSettings(t *testing.T, r *Report, src, settings, module string) {
	t.Helper()
	moved := src + ".offline"
	if err := os.Rename(src, moved); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(moved, src); err != nil {
			t.Fatal(err)
		}
	}()
	home := t.TempDir()
	logfile := filepath.Join(home, "play.log")
	var profileFile string
	if module != "" {
		// Only the selected profile should be read and its damaged settings backed up.
		base := home
		if runtime.GOOS == "darwin" {
			base = filepath.Join(home, "Library", "Application Support")
		}
		profileFile = filepath.Join(base, "aego", filepath.FromSlash(module), "profiles", settings, platform.ProfileFile)
		if err := os.MkdirAll(filepath.Dir(profileFile), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(profileFile, []byte("broken-"+settings), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--headless", "--frames", "120", "--profile", settings, "--log", logfile}
	if r.Profile == bundle.Debug {
		args = append(args, "--script-step")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	exe := filepath.Join(r.Out, filepath.FromSlash(r.Binary))
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "APPDATA=" + home, "LOCALAPPDATA=" + home, "XDG_CONFIG_HOME=" + home, "SDL_AUDIO_DRIVER=dummy", "SDL_AUDIODRIVER=dummy"}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	cmd.Stdin = strings.NewReader("stack\ncontinue\n")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("player: %v\n%s", err, output)
	}
	log, err := os.ReadFile(logfile)
	if err != nil || !bytes.Contains(log, []byte("profile="+r.Profile+" ")) {
		t.Fatalf("player: %v\n%s", err, log)
	}
	if profileFile != "" {
		backup, err := os.ReadFile(profileFile + ".bad")
		if err != nil || string(backup) != "broken-"+settings {
			t.Fatal("player did not load the named settings profile", settings, err)
		}
	}
	if r.Profile == bundle.Release {
		for _, probe := range []struct {
			arg, want string
			code      int
		}{
			{"--script-step", "flag provided but not defined: -script-step", 2},
			{"--debug", "debug mode requires", 1},
		} {
			proc := exec.CommandContext(ctx, exe, "--headless", "--frames", "1", probe.arg)
			proc.Dir, proc.Env = home, cmd.Env
			out, err := proc.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != probe.code || !bytes.Contains(out, []byte(probe.want)) {
				t.Fatalf("%s: expected rejection, got %v: %s", probe.arg, err, out)
			}
		}
	}
}

func checkReportEdits(t *testing.T, game string, opt Options, old *Report) {
	t.Helper()
	mode := opt.Profile
	id := ""
	for _, r := range old.Layout.Assets {
		if r.Source == "assets/report-marker.png" {
			id = r.ID
		}
	}
	if id == "" {
		t.Fatal("marker missing")
	}
	t.Logf("report %s/%s/original checked", game, mode)
	src, dst := "assets/report-marker.png", "assets/renamed-marker.png"
	for _, suffix := range []string{"", ".meta"} {
		if err := os.Rename(filepath.Join(opt.Project.Root, src+suffix), filepath.Join(opt.Project.Root, dst+suffix)); err != nil {
			t.Fatal(err)
		}
	}
	for _, action := range []string{"rename", "replace"} {
		if action == "replace" {
			materialDependencyPNG(t, opt.Project, dst, color.NRGBA{G: 118, A: 255})
		}
		opt.Compare = old
		next := standaloneBuild(t, opt)
		comparison := next.Comparison
		if comparison == nil || comparison.Bytes != next.Output.Total-old.Output.Total {
			t.Fatal(comparison)
		}
		i := slices.IndexFunc(comparison.Changes, func(c Change) bool { return c.ID == id })
		if i < 0 {
			t.Fatal("missing change", comparison)
		}
		c := comparison.Changes[i]
		changed, moved := slices.Contains(c.Changes, "content"), slices.Contains(c.Changes, "moved")
		if c.Path != dst || action == "rename" && (!moved || changed || c.Previous != src || comparison.NewPayload != 0) || action == "replace" && (moved || !changed || comparison.NewPayload <= 0) {
			t.Fatal(action, c, comparison.NewPayload)
		}
		t.Logf("report %s/%s/%s checked", game, mode, action)
		old = next
	}
}

const privateMarker = "local unpublished settings 0a256598"

func inspectRelease(t *testing.T, game string, rep *Report, p *project.Project) {
	t.Helper()
	if rep.CheckedPackages == 0 || rep.RuntimeInputs == "" {
		t.Fatal("no release dependency audit")
	}
	t.Logf("release %s/imports checked", game)
	target, err := ParseTarget(rep.Target)
	if err != nil {
		t.Fatal(err)
	}
	l := layoutFor(target, rep.Out, p)
	d, files, err := player.Mount(l.data)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Unmount(bundle.Scheme)
	if !d.Release() || d.Archive == "" && len(d.Packages) == 0 {
		t.Fatal("expected packaged Release")
	}
	verify := func(name string, raw []byte) {
		t.Helper()
		for _, marker := range []string{p.Root, filepath.ToSlash(p.Root), privateMarker} {
			if bytes.Contains(raw, []byte(marker)) {
				t.Fatalf("private project data in %s", name)
			}
		}
	}
	err = filepath.WalkDir(rep.Out, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		verify(file, raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var count int
	d.Index.Each(func(e *asset.Entry) {
		for _, a := range e.Artifacts {
			raw, err := files.ReadFile(a.Path)
			sum := sha256.Sum256(raw)
			if err != nil || int64(len(raw)) != a.Size || hex.EncodeToString(sum[:8]) != a.Hash {
				t.Fatal(a, err)
			}
			verify(a.Path, raw)
			if a.Kind == asset.ArtScript {
				m, err := bytecode.Decode(raw)
				if err != nil || m.Package != a.Name {
					t.Fatal("unexpected script payload", a, err)
				}
				if _, err := bytecode.DecodeDebug(raw); err == nil {
					t.Fatal("debug data", a)
				}
			}
			count++
		}
	})
	if count != rep.Artifacts || count == 0 {
		t.Fatalf("read %d of %d artifacts", count, rep.Artifacts)
	}
	t.Logf("release %s/inventory checked", game)
}
