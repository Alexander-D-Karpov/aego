package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/modules/tween"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
)

func sequenceStage(t *testing.T, nodes, tracks string, files map[string]string) (*run.App, ids.AssetID, func()) {
	t.Helper()
	isolatedReadingProfile(t)
	root := copyExample(t, "last-signal")
	original, err := os.ReadFile(filepath.Join(root, "scenes/main.aescene"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("scenes/main.aescene", strings.Replace(string(original), "scene version=1 {", "scene version=1 {\n"+nodes+"\n", 1))
	for path, src := range files {
		write("assets/"+path, src)
	}
	write("assets/airlock.aesequence", "sequence version=1 {\n duration=141120000 fps=60\n"+tracks+"\n}")
	id, err := ids.ParseAssetID("15e10000000000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	app := openAt(t, root)
	step := func() {
		t.Helper()
		if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) != 0 {
			t.Fatal(app.Engine.Err(), app.Scripts.Faults())
		}
	}
	step()
	return app, id, step
}

func TestSequenceAnimatorAndTween(t *testing.T) {
	app, id, step := sequenceStage(t, `node "15e2000000000000000000000000ff01" name="Crank" {
  transform { position=[2,1] scale=[1,1] }
  component "engine.SpriteRenderer" { sprite=asset("ae900000000000000000000000000010") size=[1,1] tint=#ffffffff }
  component "physics.Body2D" {type=static}
  component "physics.BoxCollider2D" {size=[1,1]}
  component "animation.Animator" {controller=asset("15e2000000000000000000000000ff02") playOnStart=true speed=1}
}`, `role id="lever" {kind="actor"}
track id="base" {kind="pose" role="lever" property="x"
  clip id="reach" {start=0 end=141120000 key {at=0 value=9}}}
track id="top" {kind="pose" role="lever" property="x" priority=1
  clip id="pull" {start=0 end=35280000 key {at=0 value=11}}}
track id="alpha" {kind="property" role="lever" property="engine.SpriteRenderer.tint.a"
  clip id="dim" {start=0 end=141120000 key {at=0 value=0.25}}}`, map[string]string{
		"crank.aectrl.meta": `meta version=1 {
 id="15e2000000000000000000000000ff02" importer="animctrl" importerVersion=1 settings {}
}`,
		"crank.aectrl": `controller version=1 {
 entry="idle"
 state "idle" clip=asset("15d10000000000000000000000000005") {}
}`,
		"listen.aeanim": `anim version=1 length=2 loop=loop {
 track "" prop="transform.position" kind=vec2 { key t=0 v=[2,1] {} }
 track "" prop="SpriteRenderer.tint" kind=color { key t=0 v=#ffffff80 {} }
}`,
	})
	sc, w := app.Scene, app.Engine.MainWorld()
	h := sc.Find(sc.Root(), "Crank")
	owner := sc.Find(sc.Root(), "Camera")
	s := narrative.Of(w)
	anim := tween.Of(w)
	q, ok := engine.ServiceOf[physics2d.Queries](w, physics2d.ServiceID)
	if !ok || anim == nil {
		t.Fatal("missing physics or tween service")
	}
	layer, ok := engine.ServiceOf[cinematic.Layer](w, cinematic.ServiceID)
	if !ok {
		t.Fatal("missing render layer")
	}
	runID, err := s.PlaySequence(owner, id, "override", "one", []narrative.Binding{{Role: "lever", Target: h}})
	if err != nil {
		t.Fatal(err)
	}
	handle, err := anim.Position(h, mathx.V2(30, 5), 2, tween.Options{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(x float32, active bool) {
		t.Helper()
		p, _, ok := q.BodyPose(h)
		if !ok || p != mathx.V2(2, 1) || sc.WorldPosition(h) != p || sc.RenderWorld(h)[6] != x {
			t.Fatal("pose", ok, p, sc.WorldPosition(h), sc.RenderWorld(h)[6], x)
		}
		sprite, ok := scene.Get[render2d.SpriteRenderer](sc, h)
		if !ok || sprite.Tint.A < .5 || sprite.Tint.A > .51 || !anim.Done(handle) {
			t.Fatal("Animator must retain ownership", sprite, anim.Done(handle))
		}
		layered, ok := layer.Sprite(h)
		if ok != active || active && layered.Alpha.Apply(sprite.Tint.A) != .25 {
			t.Fatal("alpha", layered, ok)
		}
	}
	step()
	check(11, true)
	for range 30 {
		step()
	}
	check(9, true)
	if !s.ControlSequence(owner, runID, 0, "cancel", "") {
		t.Fatal("cancel")
	}
	step()
	check(2, false)
}

func TestSequenceCameraOwnership(t *testing.T) {
	var nodes strings.Builder
	for i, name := range []string{"Backup", "Gameplay", "First", "Second", "Monitor"} {
		output := ""
		if name == "Monitor" {
			output = "security"
		}
		fmt.Fprintf(&nodes, `node "15e2000000000000000000000000ff%02x" name="%s" {
  transform { position=[%d,0] scale=[1,1] }
  component "camera.VirtualCamera2D" {priority=%d output="%s" blendTime=0}
}
`, i, name, i+1, []int{10, 20, 1, 2, 30}[i], output)
	}
	nodes.WriteString(`node "15e2000000000000000000000000ff11" name="MonitorOut" {
  component "engine.Camera2D" {zoom=48 active=true}
  component "camera.CameraBrain2D" {output="security"}
}`)
	app, id, step := sequenceStage(t, nodes.String(), `role id="lens" {kind="shot"}
track id="take" {kind="shot" property="active" role="lens"
 clip id="live" {start=0 end=141120000}}`, nil)
	sc, w := app.Scene, app.Engine.MainWorld()
	c := camera.Of(w)
	s := narrative.Of(w)
	find := func(name string) scene.NodeHandle { return sc.Find(sc.Root(), name) }
	first, second, main, aux := find("First"), find("Second"), find("Camera"), find("MonitorOut")
	check := func(name string, x float32, film bool) {
		t.Helper()
		step()
		for _, test := range []struct {
			out  scene.NodeHandle
			want string
			x    float32
			film bool
		}{{main, name, x, film}, {aux, "Monitor", 5, false}} {
			v := c.Adjust(test.out, view.View{Viewport: mathx.Rect{W: 1, H: 1}, TargetW: 960, TargetH: 540, PixelScale: 1, Camera: view.Camera2D{Zoom: 48}})
			owner, on := c.FrameOwner(test.out)
			if v.Camera.Position.X != test.x || owner != find(test.want) || on != test.film {
				t.Fatal(test, owner, on, v.Camera.Position)
			}
		}
	}
	play := func(h scene.NodeHandle, key string) int64 {
		t.Helper()
		m, err := s.PlaySequence(h, id, "shots", key, []narrative.Binding{{Role: "lens", Target: h}})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	check("Gameplay", 2, false)
	a := play(first, "one")
	check("First", 3, true)
	b := play(second, "two")
	check("Second", 4, true)
	if !s.ControlSequence(first, a, 0, "cancel", "") {
		t.Fatal("old cancel")
	}
	check("Second", 4, true)
	sc.Destroy(find("Gameplay"))
	sc.Destroy(first)
	sc.Flush()
	check("Second", 4, true)
	if !s.ControlSequence(second, b, 0, "cancel", "") {
		t.Fatal("new cancel")
	}
	check("Backup", 1, false)
}
