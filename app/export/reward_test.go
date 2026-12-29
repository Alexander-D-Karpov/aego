//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

// Observe only through the example's own signal, script fields and transform.
const observeReward = `
	var grants int
	var elapsedTicks int
	func Ready() {
		Granted.Connect(OnGrant)
	}
	func OnGrant() {
		grants++
	}
	func RecordState() {
		elapsedTicks++
		if elapsedTicks == 11 || elapsedTicks == 12 || elapsedTicks == 60 {
			log.Info("Reward tick=" + string(elapsedTicks) + " coins=" + string(Coins) + " grants=" + string(grants) + " x=" + string(int(node.Position().X)))
		}
	}
`

func rewardInputs(t *testing.T, root string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "tests/scenarios/single-reward.scenario.json"))
	if err != nil {
		t.Fatal(err)
	}
	var plan run.Scenario
	if err := json.Unmarshal(raw, &plan); err != nil || plan.Project != "scriptreload" || plan.Seed != "73" || plan.FixedHz != 60 || plan.Scene != "scenes/reward.aescene" {
		t.Fatal("unexpected single-reward plan", err)
	}
	var replay bytes.Buffer
	fmt.Fprintf(&replay, "aeinput 2\nproject %s\nseed %s\nfixedHz %d\nplayers 1\nactions horizontal\nframes %d\n", plan.Project, plan.Seed, plan.FixedHz, plan.MaxFrames)
	count := 0
	for _, s := range plan.Steps {
		if s.Action == "" {
			continue
		}
		if s.Action != "horizontal" || s.Player != 1 || s.Down == nil || s.Tick < 1 || s.Phase != "before" {
			t.Fatal(s)
		}
		flags := 4
		if *s.Down {
			flags = 3
		}
		fmt.Fprintf(&replay, "t %d 0 %d 0 0\n", s.Tick, flags)
		count++
	}
	if count != 4 {
		t.Fatal("expected two press/release pairs", count)
	}
	return replay.Bytes()
}

func rewardExport(t *testing.T, target string) (string, *Report, []byte) {
	t.Helper()
	engine, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	p := profileProject(t, "scriptreload")
	tape := rewardInputs(t, p.Root)
	p.MainScene, err = ids.ParseAssetID("476afe4ca71d41169c2ee58f0bd50802")
	if err != nil {
		t.Fatal(err)
	}
	p.Window.AllowRecording = true
	if err = p.Save(); err != nil {
		t.Fatal(err)
	}
	const file = "scripts/demo/reward.aes"
	source, err := os.ReadFile(filepath.Join(p.Root, file))
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(source), `import "aego/input"`, `import (
	"aego/input"
	"aego/log"
)`, 1)
	s = strings.Replace(s, "\n\tfunc FixedUpdate", observeReward+"\n\tfunc FixedUpdate", 1)
	s = strings.Replace(s, "Granted.Emit()\n\t\t}", "Granted.Emit()\n\t\t}\n\t\tRecordState()", 1)
	writeMaterialExportSource(t, p.Root, file, s)
	r := standaloneBuild(t, Options{Project: p, Engine: engine, Target: target, Profile: bundle.Release, Out: filepath.Join(t.TempDir(), "release")})
	inspectRelease(t, "scriptreload", r, p)
	if target == "web" {
		checkWebGame(t, engine, r, p, "scriptreload", "reward", base64.StdEncoding.EncodeToString(tape))
	} else {
		runStandalone(t, r, p.Root)
	}
	if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseTarget(r.Target)
	if err != nil {
		t.Fatal(err)
	}
	return layoutFor(parsed, r.Out, p).data, r, tape
}

func TestBrowserReward(t *testing.T) {
	rewardExport(t, "web")
}

func TestStandaloneReward(t *testing.T) {
	_, r, tape := rewardExport(t, "host")
	work := t.TempDir()
	input := filepath.Join(work, "reward.aeinput")
	if err := os.WriteFile(input, tape, 0600); err != nil {
		t.Fatal(err)
	}
	logfile := filepath.Join(work, "game.log")
	cmd := exec.CommandContext(t.Context(), filepath.Join(r.Out, filepath.FromSlash(r.Binary)), "--headless", "--frames", "75", "--replay", input, "--seed", "73", "--log", logfile)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "HOME="+work, "XDG_CONFIG_HOME="+work, "APPDATA="+work, "USERPROFILE="+work, "LOCALAPPDATA="+work, "SDL_AUDIO_DRIVER=dummy", "SDL_AUDIODRIVER=dummy")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("player: %v %s", err, out)
	}
	b, err := os.ReadFile(logfile)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Reward tick=11 coins=7 grants=0 x=0", "Reward tick=12 coins=12 grants=1 x=2", "Reward tick=60 coins=12 grants=1 x=2"} {
		if bytes.Count(b, []byte(text)) != 1 {
			t.Fatalf("missing %s in %s", text, b)
		}
	}
	t.Log("release player checked ticks 11, 12, 60 and rejected debug controls")
}

func TestVisibleReward(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if runtime.GOOS == "linux" && os.Getenv("AEGO_PRIVATE_XVFB") != "1" {
		t.Fatal("use tools/websmoke/private-xvfb.sh for the window test")
	}
	data, _, tape := rewardExport(t, "host")
	var frames []image.Image
	for _, tick := range []uint64{11, 12} {
		frames = append(frames, captureReward(t, data, tape, tick))
	}
	verifyMove(t, frames[0], frames[1])
	t.Log("window captured the player before and after the reward")
}

func captureReward(t *testing.T, data string, tape []byte, tick uint64) image.Image {
	t.Helper()
	g, err := player.Open(player.Config{Data: data, NoProfile: true, FrameTime: 1.0 / 60, Seed: 73, ReplayData: tape, Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	step := func() {
		t.Helper()
		if !g.Step() {
			t.Fatal("player stopped")
		}
	}
	step()
	if g.Engine.Window() == nil || g.Stats().Renderer == "" || g.Engine.MainWorld().Time.Tick() > 10 {
		t.Fatal("window not ready", g.Stats())
	}
	t.Log("renderer", g.Stats().Renderer)

	for i := 0; g.Engine.MainWorld().Time.Tick()+1 < tick; i++ {
		if i > 75 {
			t.Fatal("game clock did not advance", g.Stats())
		}
		step()
	}
	file := filepath.Join(t.TempDir(), "frame.png")
	if err := g.StartCapture(player.CaptureOptions{Path: file}); err != nil {
		t.Fatal(err)
	}
	step()
	if g.Engine.MainWorld().Time.Tick() != tick {
		t.Fatal("wrong capture tick", g.Stats())
	}
	end := time.Now().Add(3 * time.Second)
	for !g.CaptureStatus().Done && time.Now().Before(end) {
		step()
	}
	if status := g.CaptureStatus(); !status.Done || status.Err != nil {
		t.Fatal("capture did not complete", status)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err, g.CaptureStatus())
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func verifyMove(t *testing.T, before, after image.Image) {
	t.Helper()
	b := before.Bounds()
	if b != after.Bounds() || b.Dx() < 384 || b.Dy() < 128 {
		t.Fatal("wrong frame size", b, after.Bounds())
	}
	var moved int
	for y := b.Dy()/2 - 60; y < b.Dy()/2+60; y++ {
		for x := b.Dx()/2 - 60; x < b.Dx()/2+60; x++ {
			if before.At(x, y) != after.At(x, y) && before.At(x, y) == after.At(x+128, y) {
				moved++
			}
		}
	}
	if moved < 9000 {
		t.Fatal("expected sprite to move 2 units at 64 px/unit", moved, b)
	}
}
