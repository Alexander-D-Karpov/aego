package integration

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
)

func TestPlatformerCavernPatrolAndReturn(t *testing.T) {
	pf := openPlatformer(t)
	sc := pf.app.Scene
	entry := sc.Find(sc.Root(), "CavernPortal")
	pf.step(35)
	if sc.WorldPosition(entry).X != sc.WorldPosition(sc.Find(sc.Root(), "Finish")).X {
		t.Fatal("portal is not aligned with Finish")
	}
	voice := audio.Of(pf.app.Engine.MainWorld()).CurrentMusic()
	checkMusic := func() {
		t.Helper()
		s := audio.Of(pf.app.Engine.MainWorld())
		if voice == 0 || s.CurrentMusic() != voice || !s.Playing(voice) {
			t.Fatalf("theme changed from %v to %v", voice, s.CurrentMusic())
		}
	}
	checkMusic()
	checkPlayerHUD := func() {
		t.Helper()
		count := 0
		scene.Query1[gameui.UIRoot](pf.app.Scene).Each(func(n scene.NodeHandle, c *gameui.UIRoot) {
			if c.Visible {
				count++
			}
		})
		if count != 1 || !hudElement(t, pf.app, "Player", "1002").Visible {
			t.Fatalf("player HUDs: %d", count)
		}
	}
	checkPlayerHUD()
	sc.SetPosition(pf.player, mathx.V2(65.5, 2.97))
	if err := actionsOf(t, pf).Inject(0, "Move", 1); err != nil {
		t.Fatal(err)
	}
	for range 120 {
		pf.step(1)
		if pf.app.Scene != sc {
			break
		}
	}
	pf.step(5)
	checkMusic()
	checkPlayerHUD()
	sc = pf.app.Scene
	scout := sc.Find(sc.Root(), "CavernScout")
	agent, ok := scene.Get[tiles.NavAgent2D](sc, scout)
	if !ok {
		t.Fatal("cavern portal did not lead to the scout")
	}
	start := sc.WorldPosition(scout)
	turned := false
	for range 1200 {
		pf.step(1)
		pos := sc.WorldPosition(scout)
		if pos.X > start.X+13 {
			turned = true
		}
		if turned && pos.Sub(start).Len() < 0.4 {
			break
		}
	}
	if !turned || sc.WorldPosition(scout).Sub(start).Len() >= 0.4 {
		t.Fatalf("incomplete scout patrol: %v -> %v, status %v", start, sc.WorldPosition(scout), agent.Status())
	}
	pf.noFaults(t)
	geology, ok := pf.app.Scripts.InstanceOf(sc.Find(sc.Root(), "CavernTiles"), "mygame.cavern.OreVeins")
	if !ok {
		t.Fatal("missing cavern geology script")
	}
	column, ok := pf.app.Scripts.Field(geology, "column")
	if !ok || column.Int() != 13 {
		t.Fatal("copper vein generation did not finish")
	}
	pf.player = sc.Find(sc.Root(), "Player")
	output := sc.Find(sc.Root(), "Camera")
	follow, ok := scene.Get[camera.CameraFollow2D](sc, output)
	if !ok {
		t.Fatal("missing cavern follow camera")
	}
	if target, ok := follow.Target.Resolve(sc); !ok || target != pf.player {
		t.Fatal("cavern camera lost its player during the portal transition")
	}
	svc := camera.Of(pf.app.Engine.MainWorld())
	if svc == nil {
		t.Fatal("missing camera service after portal transition")
	}
	base := view.View{Viewport: mathx.Rect{W: 1, H: 1}, TargetW: 768, TargetH: 432, PixelScale: 1,
		Camera: view.Camera2D{Position: sc.WorldPosition(output), Zoom: 48},
		Scale:  view.ScaleFitVirtual, Virtual: mathx.V2(768, 432)}
	startX := svc.Adjust(output, base).Camera.Position.X
	cameraMoved := false
	in := actionsOf(t, pf)
	if err := in.Inject(0, "Move", 1); err != nil {
		t.Fatal(err)
	}
	for i := range 600 {
		jump := float32(0)
		if i%36 < 25 {
			jump = 1
		}
		if err := in.Inject(0, "Jump", jump); err != nil {
			t.Fatal(err)
		}
		pf.step(1)
		if pf.app.Scene == sc {
			cameraMoved = cameraMoved || svc.Adjust(output, base).Camera.Position.X > startX+2
		} else {
			if !cameraMoved {
				t.Fatal("cavern camera never followed the moving player")
			}
			if pf.app.Scene.Find(pf.app.Scene.Root(), "CavernPortal").IsZero() {
				t.Fatal("return portal did not load the first level")
			}
			pf.step(5)
			checkMusic()
			checkPlayerHUD()
			return
		}
	}
	t.Fatalf("player did not reach return portal, position %v, velocity %v", sc.WorldPosition(pf.player), pf.motion().Velocity)
}

func TestApproachingCavernStreamsSceneryWithOnePlayer(t *testing.T) {
	pf := openPlatformer(t)
	sc := pf.app.Scene
	pf.step(35)
	sc.SetPosition(pf.player, mathx.V2(67.8, 2.9))
	var active bool
	for range 180 {
		pf.step(1)
		p, ok := scene.Get[tiles.SceneInstance](sc, sc.Find(sc.Root(), "CavernApproach"))
		if ok && p.State == tiles.LevelActive {
			active = true
			break
		}
	}
	if !active || pf.app.Scene != sc {
		t.Fatal("approach failed to load in the foundry")
	}
	var players, lamps int
	for _, h := range sc.PreOrder() {
		switch sc.Name(h) {
		case "Player":
			players++
		case "Gallery beyond the gate", "FoundryArchPoly", "FoundryCableSpline":
			t.Fatalf("unexpected foreground at the exit: %s", sc.Name(h))
		case "Gate lamp":
			lamps++
		}
	}
	if players != 1 || lamps != 1 {
		t.Fatalf("players=%d lamps=%d", players, lamps)
	}
	pf.noFaults(t)
}
