//go:build !js

package edit

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/projects/upgrade"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/shell/launcher"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestUpgradeFromLauncher(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "radio")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	raw := []byte("project version=1 { name=\"Radio\" module=\"radio\" input { axes { move { negative=A positive=D } } } }\n")
	path := filepath.Join(src, project.FileName)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	opt := launcher.Options{Home: dir, Upgrade: upgradeProject}
	ui, in := core.New(nil), &input.State{}
	ui.Theme = theme.Editor()
	app := launcher.New(opt)
	defer func() { app.Close() }()

	if err := app.Open(src); err != nil {
		t.Fatal(err)
	}
	draw := func(keys ...input.Scancode) {
		t.Helper()
		in.BeginFrame()
		for _, k := range keys {
			in.ApplyKeyDown(k, 0, 0, false)
		}
		ui.Begin(in, mathx.Vec2{X: 780, Y: 520}, 1)
		app.Draw(ui, mathx.Rect{W: 780, H: 520})
		ui.End()
		for _, k := range keys {
			in.ApplyKeyUp(k, 0, 0)
		}
	}
	await := func() {
		t.Helper()
		end := time.Now().Add(8 * time.Second)
		for {
			draw()
			root, busy, problem := app.ProjectReview()
			if problem != "" || root != src || time.Now().After(end) {
				t.Fatal(root, problem)
			}
			if !busy {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	check := func(upgraded bool) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || bytes.Equal(data, raw) == upgraded {
			t.Fatal("unexpected file", string(data), err)
		}
	}
	await()
	check(false)
	plan, err := upgrade.Preview(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	backup := src + ".backup-" + plan.ID[:10]
	if err := upgrade.Backup(t.Context(), src, backup, plan.ID); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(backup)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".aego"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"apply", "rollback"} {
		marker := fmt.Sprintf("%s %s %x\n", op, plan.ID, sha256.Sum256([]byte(canonical)))
		if err := os.WriteFile(filepath.Join(src, project.UpgradeMarker), []byte(marker), 0600); err != nil {
			t.Fatal(err)
		}
		app.Close()
		app = launcher.New(opt)
		if err := app.Open(src); err != nil {
			t.Fatal(err)
		}
		await()
		check(op == "rollback")
		draw(input.KeyDown)
		draw(input.KeyEnter)
		await()
		check(op == "apply")
		if err := project.CheckUpgrade(src); err != nil {
			t.Fatal(err)
		}
	}
	draw(input.KeyDown)
	draw(input.KeyDown)
	draw(input.KeyEnter)
	draw(input.KeyEnter)
	check(false)
	draw(input.KeyDown)
	draw(input.KeyDown)
	draw(input.KeyEnter)
	draw(input.KeyDown, input.KeyEnter)
	check(false)
	draw(input.KeyEnter)
	await()
	check(true)
	draw(input.KeyDown)
	draw(input.KeyEnter)
	ui.Theme = theme.Light()
	await()
	check(false)
	draw(input.KeyDown)
	draw(input.KeyEnter)
	deadline := time.Now().Add(8 * time.Second)
	for {
		draw()
		if out, ok := app.Result(); ok {
			if out == src {
				t.Fatal("opened original instead of copy")
			}
			p, err := project.Load(out)
			if err != nil || p.Block("input") == nil {
				t.Fatal(err)
			}
			if _, ok := p.Block("input").Attr("version"); !ok {
				t.Fatal("copy was not migrated")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(app.ProjectReview())
		}
		time.Sleep(time.Millisecond)
	}
	check(false)
}
