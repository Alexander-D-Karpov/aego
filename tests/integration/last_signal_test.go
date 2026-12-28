package integration

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/vfs"
)

func TestDialogueRelayRoutePayloads(t *testing.T) {
	data, err := os.ReadFile("../../examples/last-signal/assets/relays.aedialogue")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := dialogue.Parse(data, "relays")
	if err != nil {
		t.Fatal(err)
	}
	g := doc.Graph()
	trial := dialogue.Trial{Entry: "relay", Globals: []aetext.Field{
		{Name: "status", Value: aetext.String("Active")},
		{Name: "relayMask", Value: aetext.Int(1)},
	}}
	report, err := g.Explore([]dialogue.Trial{trial}, 29, 128)
	if err != nil || report.Truncated || report.DeadEnd != nil {
		t.Fatal(report, err)
	}
	found := false
	for _, r := range report.Finals {
		if r.Result != "powered" {
			continue
		}
		if len(r.Steps) != 1 || r.Steps[0].Payload != "\"relayB\"" {
			t.Fatal(r)
		}
		run, n, err := g.Replay(trial, r.Steps)
		if err != nil || n != 1 || run.Result() != "powered" {
			t.Fatal(n, err)
		}
		r.Steps[0].Event = "other"
		if _, n, err := g.Replay(trial, r.Steps); err == nil || n != 0 {
			t.Fatal("event mismatch", n, err)
		}
		r.Steps[0].Event = "relay"
		r.Steps[0].Payload = "\"relayC\""
		if run, n, err := g.Replay(trial, r.Steps); err == nil || n != 0 || run.Node() != "panel" {
			t.Fatal("payload mismatch", n, err)
		}
		found = true
	}
	if !found {
		t.Fatal(report)
	}
}

func TestDialogueLastSignalOutcomes(t *testing.T) {
	raw, err := os.ReadFile("../../examples/last-signal/assets/relays.aedialogue")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := dialogue.Parse(raw, "relays.aedialogue")
	if err != nil {
		t.Fatal(err)
	}
	g, err := dialogue.Decode(doc.Binary(), "relays")
	if err != nil {
		t.Fatal(err)
	}
	for _, finish := range []string{"release", "seal"} {
		t.Run(finish, func(t *testing.T) {
			s := startStation(t)
			store := savegame.Of(s.world)
			var serial int64
			play := func(entry string, player int) *dialogue.Run {
				t.Helper()
				serial++
				source := entry
				if entry == "relayA" || entry == "relayB" {
					entry = "relay"
				}
				r, err := g.StartWith(entry, serial, 1, player, store, nil)
				if err == nil && entry == "relay" {
					ticket := r.Ticket()
					if r.Deliver(ticket, "relay", aetext.String("unknown")) == nil {
						t.Fatal("unknown relay accepted")
					}
					err = r.Deliver(ticket, "relay", aetext.String(source))
					if r.Deliver(ticket, "relay", aetext.String(source)) != dialogue.ErrStale {
						t.Fatal("reused relay ticket")
					}
				}
				if err != nil {
					t.Fatal(entry, err)
				}
				return r
			}
			verify := func(r *dialogue.Run, status string, mask, coins, reward, attempt int64, open bool) {
				t.Helper()
				for name, want := range map[string]int64{"coins": coins, "rewardCount": reward, "attempt": attempt, "relayMask": mask} {
					if got, err := r.Value(name); err != nil || got.Int != want {
						t.Fatalf("%s %s=%d, want %d: %v", r.Node(), name, got.Int, want, err)
					}
				}
				st, _ := r.Value("status")
				gate, _ := r.Value("gateOpen")
				if st.Str != status || gate.Bool != open {
					t.Fatalf("%s: %q %t", r.Node(), st.Str, gate.Bool)
				}
			}
			verify(play("relayA", 1), "Offered", 0, 7, 0, 0, false)
			verify(play("accept", 0), "Active", 0, 7, 0, 1, false)
			verify(play("accept", 1), "Active", 0, 7, 0, 1, false)
			verify(play("relayA", 1), "Active", 1, 7, 0, 1, false)
			verify(play("relayA", 0), "Active", 1, 7, 0, 1, false)
			verify(play("fail", 0), "Failed", 1, 7, 0, 1, false)
			verify(play("accept", 1), "Active", 0, 7, 0, 2, false)
			verify(play("relayB", 1), "Active", 2, 7, 0, 2, false)
			r := play("talk", 0)
			if opt, ok := r.Offer(0); !ok || opt.Enabled || opt.Reason != "radio.locked" || r.Choose(r.Ticket(), "release") != dialogue.ErrOption {
				t.Fatal("premature open", opt)
			}
			for _, q := range []string{"repeatHint", "repeatHint", "askCause"} {
				if err := r.Choose(r.Ticket(), q); err != nil {
					t.Fatal(err)
				}
				if err := r.Advance(r.Ticket()); err != nil {
					t.Fatal(err)
				}
			}
			if r.Choose(r.Ticket(), "askCause") != dialogue.ErrOption {
				t.Fatal("asked twice")
			}
			verify(play("relayA", 1), "Ready", 3, 7, 0, 2, false)
			if err := r.Choose(r.Ticket(), finish); err != dialogue.ErrChanged {
				t.Fatal("expected stale list", err)
			}
			r = play("talk", 0)
			peer := play("talk", 1)
			if r.Choose(r.Ticket(), "askCause") != dialogue.ErrOption {
				t.Fatal("reopened question")
			}
			if err := r.Choose(r.Ticket(), finish); err != nil {
				t.Fatal("decision", err)
			}
			if err := peer.Choose(peer.Ticket(), "release"); err == nil {
				t.Fatal("stale decision by second player")
			}
			if finish == "seal" {
				verify(r, "Sealed", 3, 7, 0, 2, false)
				for _, entry := range []string{"finish", "unlock", "accept", "fail", "talk"} {
					verify(play(entry, 0), "Sealed", 3, 7, 0, 2, false)
				}
				return
			}
			verify(play("finish", 0), "Opening", 3, 7, 0, 2, false)
			verify(play("unlock", 1), "Opening", 3, 7, 0, 2, true)
			verify(play("unlock", 0), "Opening", 3, 7, 0, 2, true)
			verify(play("finish", 0), "Completed", 3, 12, 1, 2, true)
			for _, entry := range []string{"finish", "unlock", "accept", "fail", "talk"} {
				verify(play(entry, 1), "Completed", 3, 12, 1, 2, true)
			}
		})
	}
}

type interruptedYard struct {
	vfs.FS
	path  string
	reads atomic.Int32
}

func (f *interruptedYard) Open(path string) (vfs.File, error) {
	if path == f.path && f.reads.Add(1) == 1 {
		return nil, os.ErrNotExist
	}
	return f.FS.Open(path)
}

func TestDialogueLastSignalPanel(t *testing.T) {
	t.Run("intro", func(t *testing.T) { runRelayPanel(t, "intro") })
	t.Run("boundaries", func(t *testing.T) { runRelayPanel(t, "boundaries") })
	t.Run("receipts", func(t *testing.T) {
		root := copyExample(t, "last-signal")
		patch(t, filepath.Join(root, "scripts/radio/receiver.aes"),
			"script Receiver {", `script Receiver {
    var readyCalls int
    var loadCalls int
    @persist var finishCalls int
    @persist var choiceCalls int
    @persist var accepts int`,
			"func Ready() {", "func Ready() {\n        readyCalls++",
			"func OnLoad() {", "func OnLoad() {\n        loadCalls++",
			"if phase == \"choice\" && token == sequence.Token(film) {", `if phase == "completed" { finishCalls++ }
        if phase == "choice" && token == sequence.Token(film) {
            choiceCalls++`,
			"arrived = true", "accepts++\n                    arrived = true")
		playRelayPanel(t, "receipts", root, 2*media.Second)
	})
	t.Run("retry", func(t *testing.T) { runRelayPanel(t, "retry") })
	t.Run("retryAfterLoad", func(t *testing.T) { runRelayPanel(t, "retryAfterLoad") })
	t.Run("stopEarly", func(t *testing.T) { runRelayPanel(t, "stopEarly") })
	t.Run("restore", func(t *testing.T) { runRelayPanel(t, "restore") })
	t.Run("skip", func(t *testing.T) { runRelayPanel(t, "skip") })
	t.Run("watch", func(t *testing.T) { runRelayPanel(t, "watch") })
	t.Run("watchUpdate", func(t *testing.T) {
		root := copyExample(t, "last-signal")
		patch(t, filepath.Join(root, "assets/night-watch.aedialogue"), "radio.watchReply", "radio.watchReplyAlt")
		playRelayPanel(t, "watchUpdate", root, 2*media.Second)
	})
	t.Run("crew", func(t *testing.T) { runRelayPanel(t, "crew") })
	t.Run("crewRetry", func(t *testing.T) { runRelayPanel(t, "crewRetry") })
	t.Run("touch", func(t *testing.T) { runRelayPanel(t, "touch") })
	t.Run("reading", func(t *testing.T) { runRelayPanel(t, "reading") })
}

func runRelayPanel(t *testing.T, mode string) {
	t.Helper()
	playRelayPanel(t, mode, copyExample(t, "last-signal"), 2*media.Second)
}

func playRelayPanel(t *testing.T, mode, root string, gateAt media.Tick) {
	watch := mode == "watch" || mode == "watchUpdate"
	isolatedReadingProfile(t)
	app := openAt(t, root)
	st := save.NewMemoryStore()
	app.Engine.SetService(persistence.StoreID, st)
	p := app.Engine.Platform().(*headless.Platform)
	step := func() {
		t.Helper()
		if !app.Engine.Step(app.Driver()) {
			t.Fatal(app.Engine.Err())
		}
		if len(app.Scripts.Faults()) > 0 {
			t.Fatal(app.Scripts.Faults())
		}
	}
	elements := func() []gameui.ElementInfo {
		host := gameui.Of(app.Engine.MainWorld())
		out := host.Elements(app.Scene.Find(app.Scene.Root(), "Receiver"))
		if watch {
			for _, h := range app.Scene.PreOrder() {
				if name := app.Scene.Name(h); name == "Relay cart" || name == "Night watch" {
					out = append(out, host.Elements(h)...)
				}
			}
		}
		return out
	}
	wait := func(action, text string, enabled bool) gameui.ElementInfo {
		t.Helper()
		// The restored eight-second film needs up to 480 headless frames before the yard can load.
		until := time.Now().Add(4 * time.Second)
		for frames := 0; frames <= 8*60 || time.Now().Before(until); frames++ {
			for _, item := range elements() {
				if item.Visible && item.Action == action && (text == "" || text == item.Text) && (action == "" || item.Enabled == enabled) {
					return item
				}
			}
			step()
			time.Sleep(time.Millisecond)
		}
		for _, i := range elements() {
			if i.Visible {
				t.Log(i.Action, i.Text, i.Enabled, i.Issue)
			}
		}
		t.Fatalf("missing %s %q", action, text)
		return gameui.ElementInfo{}
	}
	tap := func(action string) {
		t.Helper()
		item := wait(action, "", true)
		pt, err := gameui.Of(app.Engine.MainWorld()).ClickPoint(gameui.Address{Element: item.Element.String()})
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
			p.Push(platform.Event{Kind: ev, Mouse: raw.MouseEvent{Pos: pt, Button: raw.MouseLeft, PointerID: 7, Touch: true}})
			step()
		}
		for range 8 {
			step()
		}
	}
	checkSeal := func(want bool) {
		t.Helper()
		q, ok := engine.ServiceOf[physics2d.Queries](app.Engine.MainWorld(), physics2d.ServiceID)
		if !ok {
			t.Fatal("no physics service")
		}
		hit, ok := q.Raycast(mathx.Vec2{X: 1}, mathx.Vec2{X: 1}, 4, physics2d.QueryFilter{LayerMask: ^uint32(0)})
		if ok != want || ok && app.Scene.Name(hit.Node) != "Door" {
			t.Fatalf("airlock, collision = %v, want %v, hit=%+v", ok, want, hit)
		}
	}
	verify := func(name string, want int64) {
		t.Helper()
		x, ok := savegame.Of(app.Engine.MainWorld()).Global(name)
		if !ok || x.Int != want {
			t.Fatal(name, x, want)
		}
	}
	for range 5 {
		step()
	}
	music := func(want string) audio.Sound {
		t.Helper()
		s := audio.Of(app.Engine.MainWorld())
		if s == nil {
			t.Fatal("missing audio service")
		}
		got := s.MusicStatus()
		if got.Section != want || got.Next != "" || !s.Playing(s.CurrentMusic()) {
			t.Fatalf("expected %q playback, got %+v, %d voices", want, got, s.Voices())
		}
		return s.CurrentMusic()
	}
	music("watch")
	if wait("language", "", true).Text == "EN" {
		tap("language")
	}
	if mode == "reading" {
		tx := app.Settings.Begin()
		for id, value := range map[string]int64{"narrative.rate": 0, "narrative.hold": 500} {
			if err := tx.SetID(id, schema.Int64(value)); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Apply(); err != nil {
			t.Fatal(err)
		}
		tap("call")
		wait("call", "Continue", true)
		wait("auto", "Manual", true)
		tap("auto")
		wait("auto", "Auto", true)
		for range 90 {
			step()
		}
		wait("call", "Continue", true)
		for range 190 {
			step()
		}
		wait("first", "I’ll do it", true)
		for range 310 {
			step()
		}
		wait("second", "Not yet", true)
		tap("second")
		wait("call", "Call back", true)
		tap("call")
		wait("auto", "Auto", true)
		tap("auto")
		wait("auto", "Manual", true)
		for range 310 {
			step()
		}
		wait("call", "Continue", true)
		return
	}
	answer := func() {
		t.Helper()
		tap("call")
		wait("reveal", "Show full line", true)
		tap("reveal")
		wait("call", "Continue", true)
		tap("call")
	}
	answer()
	checkSeal(true)
	tap("save")
	wait("load", "Load", true)
	tap("second")
	wait("call", "Call back", true)
	declined := app.Scene
	tap("load")
	if app.Scene == declined {
		t.Fatal("reply checkpoint not restored")
	}
	wait("second", "Not yet", true)
	checkSeal(true)
	bed := music("watch")
	tap("first")
	wait("talk", "Call Mira", true)
	if mode == "touch" {
		tap("coop")
		seats := actions.Of(app.Engine.MainWorld())
		if seats.SessionOwner() != -1 {
			t.Fatal("lobby did not open")
		}
		tap("relayA")
		if seats.Seat(0).Status != localplay.Joined {
			t.Fatal("cannot join on touch screen", seats.Seat(0))
		}
		tap("relayA")
		if seats.Seat(0).Status != localplay.Ready {
			t.Fatal("cannot confirm by touch", seats.Seat(0))
		}
		verify("relayMask", 0)
		tap("relayB")
		verify("relayMask", 2)
		return
	}
	if mode == "crew" || mode == "crewRetry" {
		tap("coop")
		seats := actions.Of(app.Engine.MainWorld())
		pad := func(b raw.PadButton) {
			for _, kind := range []platform.EventKind{platform.EvPadButtonDown, platform.EvPadButtonUp} {
				p.Push(platform.Event{Kind: kind, Pad: raw.PadEvent{ID: 64, Button: b}})
				step()
			}
			for range 3 {
				step()
			}
		}
		p.Push(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 64, Name: "Relay"}})
		step()
		pad(raw.PadStart)
		pad(raw.PadA)
		exampleKey(app, raw.KeyEnter)
		exampleKey(app, raw.KeySpace)
		step()
		if seats.Seat(1).Status != localplay.Ready || seats.Seat(0).Status != localplay.Ready || seats.SessionOwner() != 1 {
			t.Fatal(seats.Seat(0), seats.Seat(1), seats.SessionOwner())
		}
		pad(raw.PadX)
		verify("relayMask", 1)
		exampleKey(app, raw.KeyA)
		step()
		verify("relayMask", 1)
		if mode == "crewRetry" {
			verify("attempt", 1)
			tap("fail")
			tap("call")
			verify("attempt", 2)
			verify("relayMask", 0)
			receiver := app.Scene.Find(app.Scene.Root(), "Receiver")
			delayed, ok := app.Scripts.Method(receiver, "relay", 3)
			if !ok || !app.Scripts.CallMethod(&delayed, []vm.Value{app.Scripts.Intern("relayB"), vm.Int(0), app.Scripts.Intern("1")}) {
				t.Fatal("could not replay the delayed relay request")
			}
			step()
			verify("relayMask", 0)
			pad(raw.PadX)
			verify("relayMask", 1)
		}
		exampleKey(app, raw.KeyB)
		step()
		verify("relayMask", 3)
		wait("talk", "Call Mira", true)
		tap("talk")
		wait("option0", "Open airlock", true)
		p.Push(platform.Event{Kind: platform.EvPadRemoved, Pad: raw.PadEvent{ID: 64}})
		for range 8 {
			step()
		}
		if seats.Seat(1).Status != localplay.Reserved || seats.SessionOwner() != 0 || app.Engine.MainWorld().Time.Paused() {
			t.Fatal("missing handover", seats.Seat(1), seats.SessionOwner())
		}
		panel := gameui.Of(app.Engine.MainWorld())
		panel.Trace(true)
		tap("option1")
		accepted := 0
		for _, receipt := range panel.Receipts() {
			if receipt.Command {
				accepted++
				if receipt.Player != 0 {
					t.Fatal("disconnected seat received the decision")
				}
			}
		}
		if accepted != 1 {
			t.Fatal("expected one answer", accepted)
		}
		wait("", "Airlock secured. Thanks for staying with us.", true)
		verify("relayMask", 3)
		verify("coins", 7)
		verify("rewardCount", 0)
		checkSeal(true)
		return
	}
	tap("relayA")
	tap("relayA")
	verify("relayMask", 1)
	if bed != music("watch") {
		t.Fatal("first relay restarted the music")
	}
	wait("", "Relays   1 / 2     •     Coins   7", true)
	tap("save")
	wait("load", "Load", true)
	if !st.Exists("receiver") {
		t.Fatal("missing mid-quest save")
	}
	tap("relayB")
	verify("relayMask", 3)
	before := app.Scene
	tap("load")
	if before == app.Scene {
		t.Fatal("did not reload")
	}
	tap("relayA")
	verify("relayMask", 1)
	tap("talk")
	wait("option0", "Open airlock", false)
	wait("", "Restore both relays before opening the airlock.", true)
	tap("option2")
	wait("", "A solar flare knocked out the station’s main grid.", true)
	tap("reveal")
	wait("call", "Continue", true)
	tap("call")
	wait("option2", "Back to work", true)
	tap("option2")
	tap("fail")
	tap("call")
	verify("attempt", 2)
	verify("relayMask", 0)
	tap("relayB")
	tap("relayA")
	tap("talk")
	if mode == "intro" {
		wait("", "Power restored. The east airlock is on your screen.", true)
		tap("skip")
		atQuestion := func() {
			t.Helper()
			wait("option0", "Open airlock", true)
			wait("option1", "Keep sealed", true)
			checkSeal(true)
			verify("coins", 7)
			verify("rewardCount", 0)
			h := app.Scene.Find(app.Scene.Root(), "Receiver")
			inst, ok := app.Scripts.InstanceOf(h, app.Project.Module+".radio.Receiver")
			if !ok {
				t.Fatal("missing receiver")
			}
			id, ok := app.Scripts.Field(inst, "film")
			if !ok {
				t.Fatal("no intro run")
			}
			state, ok := narrative.Of(app.Engine.MainWorld()).SequenceState(h, id.Int())
			if !ok || state.Phase != sequence.Choosing || state.Branch != "" || state.Skip || state.Cursor != media.Second*3/2 {
				t.Fatalf("expected an unanswered question after the approach, got %+v", state)
			}
			if narrative.Of(app.Engine.MainWorld()).ControlSequence(h, id.Int(), 0, "skip", "") {
				t.Fatal("skipped the question")
			}
		}
		atQuestion()
		tap("save")
		wait("save", "Save", true)
		tap("option2")
		wait("reveal", "", true)
		before := app.Scene
		tap("load")
		if before == app.Scene {
			t.Fatal("did not restore the question")
		}
		atQuestion()
		tap("option3")
		wait("talk", "Call Mira", true)
		tap("talk")
		tap("skip")
		atQuestion()
		tap("option1")
		wait("", "Airlock secured. Thanks for staying with us.", true)
		for range 150 {
			step()
		}
		checkSeal(true)
		verify("coins", 7)
		verify("rewardCount", 0)
		return
	}
	wait("option0", "Open airlock", true)
	wait("option1", "Keep sealed", true)
	wait("option3", "Back to work", true)
	tap("option0")
	wait("skip", "Skip scene", true)
	gateOpen := func() bool { v, _ := savegame.Of(app.Engine.MainWorld()).Global("gateOpen"); return v.Bool }
	if gateOpen() {
		t.Fatal("gate opened before marker")
	}
	if mode == "boundaries" || mode == "receipts" {
		count := func(name string, want int64) {
			t.Helper()
			if mode != "receipts" {
				return
			}
			h := app.Scene.Find(app.Scene.Root(), "Receiver")
			inst, ok := app.Scripts.InstanceOf(h, app.Project.Module+".radio.Receiver")
			if !ok {
				t.Fatal("missing instrumented script")
			}
			value, ok := app.Scripts.Field(inst, name)
			if !ok || value.Int() != want {
				t.Fatalf("%s got %d, want %d", name, value.Int(), want)
			}
		}
		read := func() (scene.NodeHandle, int64, sequence.State) {
			t.Helper()
			h := app.Scene.Find(app.Scene.Root(), "Receiver")
			inst, ok := app.Scripts.InstanceOf(h, app.Project.Module+".radio.Receiver")
			if !ok {
				t.Fatal("receiver disconnected")
			}
			run, ok := app.Scripts.Field(inst, "film")
			if !ok || run.Int() <= 0 {
				t.Fatal("missing film")
			}
			cur, ok := narrative.Of(app.Engine.MainWorld()).SequenceState(h, run.Int())
			if !ok {
				t.Fatal("missing run", run.Int())
			}
			return h, run.Int(), cur
		}
		checkpoint := func() {
			t.Helper()
			const slot = "boundary"
			_, _, cur := read()
			svc := savegame.Of(app.Engine.MainWorld())
			doc, err := svc.Capture(slot)
			if err != nil {
				t.Fatal(cur, err)
			}
			if err := st.Write(slot, save.Encode(doc), nil); err != nil {
				t.Fatal(err)
			}
			old := app.Scene
			if err := svc.Load(slot); err != nil {
				t.Fatal(err)
			}
			svc.Flush()
			for range 60 {
				step()
				if app.Scene != old {
					if mode == "receipts" {
						// Scene replacement can precede delivery of OnLoad while the yard is being restored.
						for limit := 0; limit < 60 && app.Scripts.Pending() > 0; limit++ {
							step()
						}
						if app.Scripts.Pending() > 0 {
							t.Fatal("delivery timed out")
						}
					}
					count("readyCalls", 1)
					count("loadCalls", 1)
					count("choiceCalls", 1)
					_, _, now := read()
					if now.Identity != cur.Identity || now.Revision != cur.Revision || now.Cursor < cur.Cursor || now.Cursor > cur.Cursor+media.Second/60 || now.Next < cur.Next {
						t.Fatalf("restore: %+v -> %+v", cur, now)
					}
					return
				}
			}
			t.Fatal("boundary load never committed", cur)
		}
		seek := func(tick media.Tick, phase sequence.Phase) {
			t.Helper()
			for range 600 {
				_, _, cur := read()
				if cur.Cursor == tick && cur.Phase == phase {
					return
				}
				if cur.Cursor > tick {
					t.Fatalf("passed %d/%s: %+v", tick, phase, cur)
				}
				step()
			}
			_, _, cur := read()
			t.Fatalf("stalled before %d/%s: %+v", tick, phase, cur)
		}
		const frame = media.Second / 60
		seek(gateAt-frame, sequence.Playing)
		music("alarm")
		checkSeal(true)
		if gateOpen() {
			t.Fatal("opened early")
		}
		seek(gateAt, sequence.Playing)
		if !gateOpen() {
			t.Fatal("missing gate command")
		}
		checkSeal(false)
		if fact, ok := savegame.Of(app.Engine.MainWorld()).Global("unlocked"); !ok || !fact.Bool {
			t.Fatal("door opened without unlocking", fact)
		}
		checkpoint()
		reportClip := "15a10000000000000000000000000005"
		tracks := func(voice, beacon bool) {
			t.Helper()
			w := app.Engine.MainWorld()
			mix := audio.Of(w)
			var lines, notes int
			mix.EachVoice(func(v audio.VoiceInfo) {
				switch v.Clip.String() {
				case "15a10000000000000000000000000005", "15a10000000000000000000000000006":
					if v.Clip.String() != reportClip || v.Owner != app.Scene.Find(app.Scene.Root(), "Receiver") || v.Pan != 0 || v.Gain <= 0 {
						t.Fatal("misrouted report", v)
					}
					lines++
				case "15f20000000000000000000000000002":
					if v.Owner != app.Scene.Find(app.Scene.Root(), "Airlock/Handle") || v.Bus != audio.BusMusic || v.Pan != -.25 || v.Gain <= 0 {
						t.Fatal("misrouted beacon", v)
					}
					notes++
				}
			})
			if voice != (lines == 1) || beacon != (notes == 1) || lines > 1 || notes > 1 || voice != narrative.Of(w).Voiced(0) {
				t.Fatalf("wanted voice=%t beacon=%t, got %d and %d", voice, beacon, lines, notes)
			}
		}
		seek(5*media.Second/2-frame, sequence.Playing)
		tracks(false, true)
		seek(3*media.Second, sequence.Playing)
		tracks(true, true)
		wait("", "A solar flare knocked out the station’s main grid.", true)
		tap("language")
		wait("", "Вспышка на Солнце вывела сеть станции из строя.", true)
		tracks(true, true)
		checkpoint()
		reportClip = "15a10000000000000000000000000006"
		seek(7*media.Second/2, sequence.Playing)
		tracks(true, true)
		tap("language")
		wait("", "A solar flare knocked out the station’s main grid.", true)
		tracks(true, true)
		seek(21*media.Second/4, sequence.Playing)
		tracks(true, false)
		seek(11*media.Second/2+frame, sequence.Playing)
		tracks(false, false)
		seek(6*media.Second-frame, sequence.Playing)
		music("alarm")
		verify("coins", 7)
		verify("rewardCount", 0)
		seek(6*media.Second, sequence.Playing)
		verify("coins", 12)
		verify("rewardCount", 1)
		checkpoint()
		seek(7*media.Second, sequence.Waiting)
		state := audio.Of(app.Engine.MainWorld()).MusicStatus()
		if state.Section != "calm" && state.Next != "calm" {
			t.Fatal("missing reward transition", state)
		}
		verify("rewardCount", 1)
		checkpoint()
		for range 240 {
			if x, ok := savegame.Of(app.Engine.MainWorld()).Global("arrivals"); ok && x.Int > 0 {
				break
			}
			step()
		}
		verify("arrivals", 1)
		if _, _, cur := read(); cur.Cursor >= 8*media.Second {
			t.Fatal("arrival delayed until end", cur)
		}
		checkpoint()
		seek(8*media.Second-frame, sequence.Playing)
		h, run, _ := read()
		service := narrative.Of(app.Engine.MainWorld())
		for range 2 {
			if !service.ControlSequence(h, run, 0, "skip", "") {
				t.Fatal("skip rejected at last frame")
			}
		}
		step()
		if _, _, cur := read(); cur.Phase != sequence.Completed || cur.Cursor != 8*media.Second {
			t.Fatal(cur)
		}
		if service.ControlSequence(h, run, 0, "skip", "") {
			t.Fatal("accepted skip after completion")
		}
		if mode == "receipts" {
			step()
			for range 2 {
				count("finishCalls", 1)
				count("accepts", 1)
				checkpoint()
				verify("arrivals", 1)
				verify("rewardCount", 1)
				verify("coins", 12)
				step()
			}
			count("finishCalls", 1)
			count("accepts", 1)
		}
	} else if mode == "retry" || mode == "retryAfterLoad" {
		yard, ok := app.Pipeline.Lookup("scenes/yard.aescene")
		if !ok {
			t.Fatal("missing yard")
		}
		entry, ok := app.Pipeline.Entry(yard)
		if !ok {
			t.Fatal("missing yard entry")
		}
		part, ok := entry.Artifact(asset.ArtScene)
		if !ok {
			t.Fatal("missing yard artifact")
		}
		fs := &interruptedYard{FS: app.Pipeline.Artifacts(), path: part.Path}
		if err := app.Loader.Mount(app.Pipeline.Index(), fs); err != nil {
			t.Fatal(err)
		}
		tap("skip")
		wait("skip", "Retry", true)
		wait("", "No signal from the platform. Try again.", true)
		verify("coins", 12)
		verify("rewardCount", 1)
		if fs.reads.Load() != 1 {
			t.Fatal("spontaneous retry", fs.reads.Load())
		}
		if mode == "retryAfterLoad" {
			tap("save")
			wait("load", "Load", true)
			old := app.Scene
			tap("load")
			if old == app.Scene {
				t.Fatal("failed request was not restored")
			}
			wait("skip", "Retry", true)
			verify("coins", 12)
			verify("rewardCount", 1)
		}
		tap("skip")
		wait("radio", "Call back", true)
		if fs.reads.Load() != 2 {
			t.Fatal("expected one retry", fs.reads.Load())
		}
	} else if mode == "stopEarly" {
		tap("stopFilm")
		wait("call", "", true)
		if gateOpen() {
			t.Fatal("cancel opened gate")
		}
		checkSeal(true)
		verify("coins", 7)
		verify("rewardCount", 0)
		tap("call")
		wait("skip", "Skip scene", true)
		tap("skip")
	} else if mode == "skip" || watch {
		tap("skip")
	} else {
		wait("", "Pressure equalized. The door is open.", true)
		checkSeal(false)
		if !gateOpen() {
			t.Fatal("gate stayed closed")
		}
		verify("coins", 7)
		verify("rewardCount", 0)
		tap("stopFilm")
		wait("call", "", true)
		if !gateOpen() {
			t.Fatal("abort rolled back committed gate")
		}
		tap("call")
		wait("skip", "Skip scene", true)
		tap("save")
		wait("load", "Load", true)
		old := app.Scene
		tap("load")
		if old == app.Scene {
			t.Fatal("save inside movie not restored")
		}
		wait("skip", "Skip scene", true)
	}
	wait("radio", "Call back", true)
	for range 126 {
		step()
	}
	music("calm")
	checkRoom := func() {
		t.Helper()
		h := app.Scene.Find(app.Scene.Root(), "Receiver")
		inst, ok := scene.Get[tiles.SceneInstance](app.Scene, h)
		if !ok || inst.State != tiles.LevelActive {
			t.Fatal("yard did not activate", inst)
		}
		n := 0
		for _, h := range app.Scene.PreOrder() {
			if app.Scene.Name(h) == "Relay cart" {
				n++
			}
		}
		if n != 1 {
			t.Fatal("expected one cart", n)
		}
		if !gateOpen() {
			t.Fatal("missing gate")
		}
		checkSeal(false)
		verify("arrivals", 1)
		verify("rewardCount", 1)
		verify("coins", 12)
	}
	checkRoom()
	cartX := func() float32 {
		t.Helper()
		for _, h := range app.Scene.PreOrder() {
			if app.Scene.Name(h) == "Relay cart" {
				return app.Scene.WorldPosition(h).X
			}
		}
		t.Fatal("missing cart")
		return 0
	}
	x := cartX()
	p.Push(platform.Event{Kind: platform.EvKeyDown, Key: raw.KeyEvent{Scan: raw.KeyD}})
	for range 30 {
		step()
	}
	p.Push(platform.Event{Kind: platform.EvKeyUp, Key: raw.KeyEvent{Scan: raw.KeyD}})
	step()
	moved := cartX()
	if moved < x+2 || moved > x+4 {
		t.Fatal("control not released to the cart", x, moved)
	}
	tap("save")
	wait("load", "Load", true)
	before = app.Scene
	tap("load")
	if before == app.Scene {
		t.Fatal("did not reload final state")
	}
	wait("radio", "Call back", true)
	checkRoom()
	music("calm")
	if got := cartX(); got != moved {
		t.Fatal("cart position was lost", got, moved)
	}
	if watch {
		installed := func(active bool) {
			t.Helper()
			foundCart, rooms := false, 0
			for _, h := range app.Scene.PreOrder() {
				switch app.Scene.Name(h) {
				case "Relay cart":
					foundCart = true
					room, ok := scene.Get[tiles.SceneInstance](app.Scene, h)
					if !ok || active && room.State != tiles.LevelActive || !active && room.State != tiles.LevelUnloaded {
						t.Fatalf("expected active=%t, got %+v", active, room)
					}
				case "Night watch":
					rooms++
				}
			}
			if !foundCart || active && rooms != 1 || !active && rooms != 0 {
				t.Fatalf("cart %t, recordings %d", foundCart, rooms)
			}
		}
		en := "I flashed my lamp twice. The other light flashed twice, too."
		ru := "Я дважды мигнула фонарём. Второй огонь мигнул в ответ. Дважды."
		wait("watch", "Night watch", true)
		installed(false)
		if mode == "watchUpdate" {
			en = "Three short flashes. The night train is coming home."
			ru = "Три коротких вспышки. Ночной поезд возвращается домой."
			id, ok := app.Pipeline.Lookup("scenes/night-watch.aescene")
			if !ok {
				t.Fatal("missing optional scene")
			}
			entry, ok := app.Pipeline.Entry(id)
			if !ok {
				t.Fatal("missing optional entry")
			}
			part, ok := entry.Artifact(asset.ArtScene)
			if !ok {
				t.Fatal("missing optional artifact")
			}
			fs := &interruptedYard{FS: app.Pipeline.Artifacts(), path: part.Path}
			if err := app.Loader.Mount(app.Pipeline.Index(), fs); err != nil {
				t.Fatal(err)
			}
			tap("watch")
			wait("watch", "Recording unavailable. Retry?", true)
			wait("radio", "Call back", true)
			checkRoom()
			if fs.reads.Load() != 1 {
				t.Fatal("spontaneous retry", fs.reads.Load())
			}
		}
		tap("watch")
		wait("", "I counted two lights beyond the tracks. One was our beacon.", true)
		installed(true)
		tap("watchBack")
		wait("watch", "Night watch", true)
		installed(false)
		checkRoom()
		tap("watch")
		wait("watchNext", "Keep listening", true)
		tap("watchNext")
		wait("", en, true)
		installed(true)
		tap("watchNext")
		wait("watch", "Listen again", true)
		installed(false)
		checkRoom()
		tap("save")
		wait("load", "Load", true)
		old := app.Scene
		tap("load")
		wait("watch", "Listen again", true)
		installed(false)
		if old == app.Scene || cartX() != moved {
			t.Fatal("watch progress did not survive reload")
		}
		tap("language")
		wait("watch", "Слушать снова", true)
		tap("watch")
		wait("", "За путями горели два огня. Один был нашим маяком.", true)
		tap("watchNext")
		wait("", ru, true)
		tap("watchNext")
		wait("watch", "Слушать снова", true)
		tap("language")
		checkRoom()
	}
	tap("radio")
	wait("", "Safe passage. Your crew earned five coins.", true)
	checkRoom()
}
