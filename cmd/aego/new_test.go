package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/bootstrap"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/project"
)

func TestNewProjectRendersPlaceholder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "game")
	if code := cmdNew([]string{dir}); code != 0 {
		t.Fatalf("aego new exited with %d", code)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.MainScene.IsZero() {
		t.Fatal("main scene was not recorded in project.aego")
	}
	app, err := run.Open(p, run.Config{Headless: true, Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	driver := app.Driver()
	for i := 0; i < 10; i++ {
		if !app.Engine.Step(driver) {
			t.Fatalf("engine stopped at frame %d: %v", i, app.Engine.Err())
		}
	}
	st := app.Runner.Stats()
	if st.Views != 1 {
		t.Fatalf("views = %d", st.Views)
	}
	if st.Sprites != 1 || st.MissingAssets != 0 {
		t.Fatalf("sprites=%d missing=%d", st.Sprites, st.MissingAssets)
	}
}

func TestNewGameUIScreenGuide(t *testing.T) {
	root := filepath.Join(t.TempDir(), "radio")
	if cmdNew([]string{root, "--template", "2d"}) != 0 {
		t.Fatal("new radio")
	}
	runCommand := func(args ...string) {
		t.Helper()
		code, out := captureStdout(t, func() int { return dispatch(append(args, "--json", "--project", root)) })
		if code != 0 {
			t.Fatalf("%v returned %d: %s", args, code, out)
		}
	}
	const mainScene = "scenes/main.aescene"
	ids := make(map[string]string)
	for _, example := range []struct{ preset, owner string }{{"hud", "Sprite"}, {"pause", "Menu"}} {
		path := "assets/" + example.preset + ".aeui"
		runCommand("ui", "create", path, "--template", example.preset)
		if example.owner == "Sprite" {
			runCommand("scene", "add-comp", mainScene, example.owner, "gameplay.Health")
		} else {
			runCommand("scene", "add-node", mainScene, example.owner)
		}
		runCommand("scene", "add-comp", mainScene, example.owner, "gameui.UIRoot")
		runCommand("scene", "set", mainScene, example.owner, "gameui.UIRoot.document", path)
		src, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := uidoc.Parse(src, path)
		if err != nil {
			t.Fatal(err)
		}
		for _, el := range doc.Elements {
			ids[el.Name] = el.ID.String()
		}
	}
	scenario := fmt.Sprintf(`{"version":1,"seed":14,"fps":60,"steps":[
        {"do":"viewport","x":1280,"y":720,"dpi":1},
        {"do":"assert","name":"errors","want":"0"},
        {"do":"assert","name":"text","at":{"element":%q},"want":"HP  3"},
        {"do":"click","at":{"element":%q}},
        {"do":"wait","name":"focus","want":"true","frames":15,"at":{"element":%q}},
        {"do":"assert","name":"paused","want":"true"},
        {"do":"click","at":{"element":%q}},
        {"do":"wait","name":"paused","want":"false","frames":15},
        {"do":"assert","name":"errors","want":"0"}
    ]}`, ids["Health"], ids["Pause"], ids["Resume"], ids["Resume"])
	dir := filepath.Join(root, "tests", "ui")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "guide.ui.json"), []byte(scenario), 0644); err != nil {
		t.Fatal(err)
	}
	runCommand("scene", "run", "--ui", "guide", "--frames", "90")

	path := filepath.Join(root, "assets", "hud.aeui")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const missing = "10000000000000000000000000000009"
	broken := strings.Replace(string(data), ids["Health"], missing, 1)
	if err := os.WriteFile(path, []byte(broken), 0644); err != nil {
		t.Fatal(err)
	}
	code, out := captureStdout(t, func() int {
		stderr := os.Stderr
		defer func() { os.Stderr = stderr }()
		os.Stderr = os.Stdout
		return cmdCheck([]string{root, "--explain"})
	})
	if code != 1 || !strings.Contains(string(out), missing) || !strings.Contains(string(out), "hud.aeui: error GUI001:") || !strings.Contains(string(out), "\nGUI001\n") {
		t.Fatalf("wanted a source diagnostic with an explanation, got %d: %s", code, out)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if code := cmdCheck([]string{root}); code != 0 {
		t.Fatalf("restored document still fails with %d", code)
	}
}

func TestNewNativeProjectPointsAtEngine(t *testing.T) {
	engine, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "native")
	if code := cmdNew([]string{dir, "--native", "--engine", engine}); code != 0 {
		t.Fatalf("aego new --native exited with %d", code)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	want := "replace go.akarpov.ru/aego => " + strconv.Quote(filepath.ToSlash(engine))
	if !strings.Contains(string(data), want) {
		t.Fatalf("go.mod does not replace aego:\n%s", data)
	}
	if testing.Short() {
		return
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bootstrap.Build(p, bootstrap.HostTarget(), bootstrap.ModeRun, engine, nil); err != nil {
		t.Fatalf("a fresh native project does not build: %v", err)
	}
}

func TestNewNativeRefusesWithoutEngine(t *testing.T) {
	t.Setenv("AEGO_ROOT", "")
	dir := filepath.Join(t.TempDir(), "native")
	if code := cmdNew([]string{dir, "--native", "--engine", t.TempDir()}); code == 0 {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			data, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
			if !strings.Contains(string(data), "replace go.akarpov.ru/aego") {
				t.Fatal("native project was created without a replace directive")
			}
		}
	}
}
