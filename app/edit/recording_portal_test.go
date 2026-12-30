package edit

import (
	"bytes"
	"slices"
	"strconv"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/render/rt"
)

func TestPlatformerPlayTape(t *testing.T) {
	checkLocalizedPortal(t, i18n.English)
}

func TestPlatformerPlayTapeRU(t *testing.T) {
	checkLocalizedPortal(t, i18n.Russian)
}

func checkLocalizedPortal(t *testing.T, lang string) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	t.Setenv("AEGO_LANG", lang)
	runCodeReplay(t, platformerAuthoringProject, func(t *testing.T, p *project.Project, fps int, fresh bool) {
		verifyPortalReplay(t, p, fps, fresh)
		if fresh {
			t.Logf("game %dfps/%s/platformer-stable checked", fps, lang)
		}
	})
}

func verifyPortalReplay(t *testing.T, p *project.Project, fps int, fresh bool) {
	p.Native = false
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx := s.App.Context()
	ctx.OpenScript("scripts/shared/shared_test.aes", 1)
	s.Step()
	pc := s.App.Play()
	dt := 1.0 / float64(fps)
	tick := func(n int) {
		for range n {
			pc.Tick(dt)
			s.Engine.Input().BeginFrame()
		}
	}
	if fresh {
		entries, err := pc.PrivateTapes()
		if err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
		if err := pc.OpenPrivateTape(entries[0].Name); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3*fps && pc.Timeline().Blocked != ""; i++ {
			pc.Tick(dt)
		}
		tl := pc.Timeline()
		if !pc.Held() || len(tl.Scenes) != 2 || pc.Replayed() != tl.Frames-tl.Scenes[1].Frame {
			t.Fatal(tl, pc.Replayed())
		}
	} else {
		if err := pc.TogglePlayTrace(); err != nil {
			t.Fatal(err)
		}
		if err := pc.StartProject(); err != nil {
			t.Fatal(err)
		}
		pc.SetCapture(true, mathx.Vec2{}, mathx.V2(800, 600))
		tick(fps / 2)
		cross := func(portal string) {
			t.Helper()
			sc := pc.Scene()
			target := sc.Find(sc.Root(), portal)
			if target.IsZero() {
				t.Fatal(portal)
			}
			pos := sc.WorldPosition(target)
			if portal == "CavernPortal" && pos.X != 66.5 {
				t.Fatal("foundry portal moved", pos)
			}
			sc.SetPosition(sc.Find(sc.Root(), "Player"), pos)
			for range 10 {
				pc.Tick(dt)
				s.Step()
				if sc != pc.Scene() {
					tick(fps / 2)
					return
				}
			}
			t.Fatal("failed to cross", portal)
		}
		cross("CavernPortal")
		sc := pc.Scene()
		hero := sc.Find(sc.Root(), "Player")
		if hero.IsZero() || !pc.Captured() {
			t.Fatal("lost player or capture in cavern")
		}
		start := sc.WorldPosition(hero)
		keys := s.Engine.Input()
		keys.ApplyKeyDown(input.KeyD, 0, 0, false)
		tick(fps / 3)
		moved := sc.WorldPosition(hero)
		keys.ApplyKeyDown(input.KeySpace, 0, 0, false)
		tick(fps / 8)
		if pos := sc.WorldPosition(hero); moved.X <= start.X || pos.Y >= moved.Y-.2 {
			t.Fatal("cavern input", start, moved, pos)
		}
		keys.ApplyKeyUp(input.KeySpace, 0, 0)
		keys.ApplyKeyUp(input.KeyD, 0, 0)
		tick(fps)
		cross("ReturnPortal")
		s.Engine.Input().ApplyKeyDown(input.KeyD, 0, 0, false)
		tick(fps / 3)
		pc.Pause()
	}
	history, err := pc.SceneHistory()
	if err != nil || len(history) != 3 || history[1].Arrival.Portal.IsZero() || history[2].Arrival.Portal.IsZero() || history[0].Name != history[2].Name || history[0].Seed == history[2].Seed {
		t.Fatal(history, err)
	}
	end := pc.StateHash()
	data, err := pc.SaveTape()
	if err != nil {
		t.Fatal(err, pc.Timeline())
	}
	if err := pc.OpenTape(data); err == nil || pc.StateHash() != end {
		t.Fatal("replaced live session")
	}
	if !fresh {
		if err := ctx.Commands.Run(scripteditor.CommandSaveTape); err != nil {
			t.Fatal(err)
		}
		if err := ctx.Commands.Run(scripteditor.CommandSaveTape); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := pc.PrivateTapes()
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if diff, err := pc.ComparePrivateTape(entries[0].Name, pc.PlayRevision()); err != nil || !diff.FinalMatch || diff.Frame != -1 || len(diff.Sections) == 0 {
		t.Fatal("identical", diff.Frame, diff.Reason, err)
	}
	pc.Stop()
	if err := ctx.Commands.Run(scripteditor.CommandOpenTape); err != nil {
		t.Fatal(err)
	}
	if err := pc.OpenPrivateTape(entries[0].Name); err != nil {
		t.Fatal(err)
	}
	pc.Tick(dt)
	if pc.Timeline().Blocked == "" || !pc.World().Replaying() || pc.CanSaveTape() {
		t.Fatal("unbounded replay or partial result exposed")
	}
	pc.Stop()
	if err := pc.OpenPrivateTape(entries[0].Name); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && pc.Timeline().Blocked != ""; i++ {
		pc.Tick(dt)
	}
	if !pc.Held() || pc.StateHash() != end {
		t.Fatal("could not resume cancelled replay")
	}
	pc.Stop()
	bad := slices.Clone(data)
	bad[len(bad)/2] ^= 1
	if err := pc.OpenTape(bad); err == nil || pc.State() != play.Stopped {
		t.Fatal("damaged tape accepted")
	}
	if err := pc.OpenTape(data); err != nil {
		t.Fatal(err)
	}
	if pc.StateHash() != end || !pc.Held() {
		t.Fatal("failed to replay end")
	}
	restored, err := pc.SceneHistory()
	if err != nil || !slices.Equal(restored, history) {
		t.Fatal(restored, history, err)
	}
	if err := ctx.Commands.RunFromSearch(scripteditor.CommandPlayPosition); err != nil {
		t.Fatal(err)
	}
	entriesAt := pc.PlayPositions("")
	if len(entriesAt) != 3 || entriesAt[2].Visit != 3 || entriesAt[0].Scene != entriesAt[2].Scene || entriesAt[0].Seed == entriesAt[2].Seed {
		t.Fatal(entriesAt)
	}
	pool := rt.New(s.Engine.GPU(), gpu.TexSRGBA8, "test.replay")
	output, err := pool.Resize(nil, 800, 600, true)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	defer pool.Release(output)
	mixer := audio.ModuleOf(s.Engine).Mixer()
	clip := audio.Of(pc.World()).LoopPosition().Clip
	if clip.IsZero() {
		t.Fatal("no recorded music")
	}
	// Retired scene owners fade out for OwnerFade seconds.
	out := make([]float32, 2*(int(audio.OwnerFade*float64(mixer.SampleRate()))+1024))
	checkPlayer := func(visit int) mathx.Vec2 {
		t.Helper()
		sc := pc.Scene()
		player := sc.Find(sc.Root(), "Player")
		if player.IsZero() {
			t.Fatal("missing player", visit)
		}
		pos := sc.WorldPosition(player)
		renderFrame(t, s, 800, 600, func() { pc.Render(output) })
		v, ok := camera.Of(pc.World()).View("")
		if !ok || !camera.Frame(v.Camera.Position, camera.ViewSize(v, 0)).Contains(pos) {
			t.Fatal("camera lost player", visit, pos, v.Camera.Position)
		}
		music := audio.Of(pc.World())
		mixer.Mix(out)
		mixer.Mix(out[:128])
		loop := music.LoopPosition()
		// Offline mixing can outrun the decoder after a seek.
		deadline := time.Now().Add(time.Second)
		for loop.Clip == clip && loop.Seconds == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			mixer.Mix(out[:128])
			loop = music.LoopPosition()
		}
		if mixer.Active() != 1 || !music.Playing(music.CurrentMusic()) || loop.Clip != clip || loop.Seconds <= 0 {
			t.Fatal("expected one restored music loop", visit, loop, mixer.Active())
		}
		t.Logf("visit %d at %v loop=%v active=%d", visit, pos, loop, mixer.Active())
		return pos
	}
	endPos := checkPlayer(2)
	caveFrame := history[1].Frame
	poseAt := func(offset int) mathx.Vec2 {
		t.Helper()
		positions := pc.PlayPositions(strconv.Itoa(caveFrame + offset))
		if len(positions) != 1 || positions[0].Visit != 2 {
			t.Fatal("missing cavern pose", positions)
		}
		if err := pc.GoToPlay(positions[0]); err != nil {
			t.Fatal(err)
		}
		return checkPlayer(1)
	}
	moving := fps/2 + fps/3
	before, ground, air := poseAt(fps/2), poseAt(moving), poseAt(moving+fps/8)
	if ground.X <= before.X || air.Y >= ground.Y-.2 {
		t.Fatal("replayed jump", before, ground, air)
	}
	for _, i := range []int{0, 1, 2, 1} {
		positions := pc.PlayPositions(strconv.Itoa(history[i].Frame + 5))
		if len(positions) != 1 || positions[0].Visit != i+1 {
			t.Fatal(positions)
		}
		if err := pc.GoToPlay(positions[0]); err != nil {
			t.Fatal(err)
		}
		if pc.World().Random.Seed() != history[i].Seed || pc.PlayDoc().Path != history[i].Name {
			t.Fatal("wrong scene", i)
		}
		pos := checkPlayer(i)
		if i == 2 && endPos.X <= pos.X {
			t.Fatal("replayed input did not move player", pos, endPos)
		}
	}
	pc.Pause()
	tick(3)
	pc.Pause()
	if err := pc.GoToPlay(entriesAt[2]); err == nil {
		t.Fatal("old visit in a new branch")
	}
	branch, err := pc.SaveTape()
	if err != nil || bytes.Equal(branch, data) || len(pc.Timeline().Scenes) != 1 {
		t.Fatal(err, pc.Timeline())
	}
	if _, err := pc.ComparePrivateTape(entries[0].Name, entriesAt[0].Revision); err == nil {
		t.Fatal("old session")
	}
	diff, err := pc.ComparePrivateTape(entries[0].Name, pc.PlayRevision())
	if err != nil || diff.Frame <= history[1].Frame || diff.FinalMatch || diff.Position.Visit != 2 || !pc.Held() {
		t.Fatal("branch", diff.Frame, diff.Reason, diff.Position, err)
	}
	pc.Stop()
	if err := pc.OpenTape(data); err != nil || pc.StateHash() != end {
		t.Fatal("mutated original", err)
	}
	if pos := checkPlayer(2); pos != endPos {
		t.Fatal("reopen changed player pose", pos, endPos)
	}
	if restored, err := pc.SaveTape(); err != nil || !bytes.Equal(restored, data) {
		t.Fatal("changed replay", err)
	}
	ui := gameui.Of(pc.World())
	lang := i18n.Default().Language()
	if err := ui.SetLanguage(lang); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"ru": "Убит 1 враг", "en": "1 foe down"}
	if got := ui.Translate("foundry.kills", locales.Args{"n": locales.Int(1)}); got.Text != want[lang] || got.Language != lang {
		t.Fatal("foundry HUD", got, lang)
	}
}
