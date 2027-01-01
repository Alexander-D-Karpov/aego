// Package storyreplay compares the same fixed-tick recording on development and packaged players.
package storyreplay

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"go.akarpov.ru/aego/audio/mix"
	"go.akarpov.ru/aego/contracts/voiceover"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/scene"
	scriptruntime "go.akarpov.ru/aego/script/runtime"
)

type Session struct {
	Engine  *engine.Engine
	Scene   *scene.Scene
	Scripts *scriptruntime.Runtime
	Step    func() bool
	Seal    bool
}

type Command struct {
	Tick, Order uint64
	Action, Key string
}

type Mark struct {
	Tick  uint64
	State string
}

type Trace struct {
	Tape     []byte
	Commands []Command
	Marks    []Mark
}

type Observation struct {
	Language, Renderer, Version string
	FPS                         int
	Audio                       bool
	Peak                        float32
	Blocks                      uint64
	Frames                      uint64
	TapeHash                    string
	Trace                       Trace
}

var openPresses = []struct {
	at     uint64
	action string
}{
	{6, "call"}, {28, "reveal"}, {54, "call"}, {74, "first"}, {90, "relayA"}, {108, "relayB"}, {126, "talk"}, {146, "skip"}, {166, "option0"}, {336, "skip"},
}

// Run records through real pointer events when no reference is supplied.
func (s Session) Run(fps int, language string, sound bool, ref *Trace) (*Observation, error) {
	presses := openPresses
	status, coins, rewards := "Completed", int64(12), int64(1)
	if s.Seal {
		// The sealed route ends at the choice, before the yard sequence.
		presses = slices.Clone(openPresses[:len(openPresses)-1])
		presses[len(presses)-1].action = "option1"
		status, coins, rewards = "Sealed", 7, 0
	}
	w := s.Engine.MainWorld()
	mod := audio.ModuleOf(s.Engine)
	if mod == nil || mod.Mixer() == nil {
		return nil, fmt.Errorf("missing audio mixer")
	}
	if !sound {
		w.RemoveService(voiceover.ServiceID)
		mod.SetBusMuted(audio.BusMaster, true)
	}
	caps := s.Engine.Caps()
	out := &Observation{Language: language, FPS: fps, Audio: sound, Renderer: caps.Renderer, Version: caps.Version}
	owner := s.Scene.Find(s.Scene.Root(), "Receiver")
	host, reader, game := gameui.Of(w), actions.Of(w), savegame.Of(w)
	if err := host.SetLanguage(language); err != nil {
		return nil, err
	}
	step := func() error {
		if !s.Step() || len(s.Scripts.Faults()) != 0 || host.ReplayError() != nil {
			return fmt.Errorf("tick %d: %v %v %v", w.Time.Tick(), s.Engine.Err(), s.Scripts.Faults(), host.ReplayError())
		}
		out.Frames++
		meter := mod.Mixer().Stats(int(audio.BusMaster))
		for _, peak := range meter.Peak {
			if !(peak >= 0 && peak <= 1) {
				return fmt.Errorf("invalid master peak %v", peak)
			}
			out.Peak = max(out.Peak, peak)
		}
		return nil
	}
	until := func(tick uint64) error {
		for i := 0; w.Time.Tick() < tick && i < 1200; i++ {
			if w.Time.Barrier() {
				time.Sleep(time.Millisecond)
			}
			if err := step(); err != nil {
				return err
			}
		}
		if w.Time.Tick() != tick {
			return fmt.Errorf("tick %d, want %d, streaming barrier=%v", w.Time.Tick(), tick, w.Time.Barrier())
		}
		return nil
	}
	if err := until(2); err != nil {
		return nil, err
	}
	items := host.Elements(owner)
	if len(items) == 0 || host.Language() != language {
		return nil, fmt.Errorf("receiver elements %d, locale %q", len(items), host.Language())
	}
	tr := &out.Trace
	off := host.Listen(owner, items[0].Placement, gameui.Applied, gameui.Bubble, func(ev *gameui.UIEvent) {
		tr.Commands = append(tr.Commands, Command{ev.Tick, ev.Sequence, ev.Action, ev.Key})
	})
	if off == nil {
		return nil, fmt.Errorf("receiver is not active")
	}
	defer off()
	meta := actions.RecordMeta{Project: "last-signal", Seed: 42, FixedHz: 60}
	if ref == nil {
		reader.Record(meta)
	} else {
		if m, err := reader.Replay(ref.Tape); err != nil || m != meta {
			return nil, fmt.Errorf("replay metadata %+v: %v", m, err)
		}
		tr.Tape = ref.Tape
	}
	for i := 0; i <= len(presses); i++ {
		at := uint64(400)
		if i < len(presses) {
			at = presses[i].at
		}
		if err := until(at); err != nil {
			return nil, err
		}
		h := rewind.NewHasher()
		narrative.Of(w).Hash(h)
		for _, name := range []string{"coins", "rewardCount", "status", "gateOpen", "arrivals", "relayMask", "unlocked", "inYard"} {
			v, ok := game.Global(name)
			h.Bool(ok)
			h.I64(v.Int)
			h.Bool(v.Bool)
			h.Bytes([]byte(v.Str))
		}
		mark := Mark{at, fmt.Sprintf("%x", h.Sum())}
		tr.Marks = append(tr.Marks, mark)
		if ref != nil {
			if len(ref.Marks) != len(presses)+1 || ref.Marks[i] != mark {
				return nil, fmt.Errorf("state diverged at tick %d: %s", at, mark.State)
			}
			continue
		}
		if i < len(presses) {
			p, ok := s.Engine.Platform().(*headless.Platform)
			if !ok {
				return nil, fmt.Errorf("capture requires a headless input queue")
			}
			if err := click(p, host, owner, presses[i].action, step); err != nil {
				return nil, err
			}
		}
	}
	if ref == nil {
		data, err := reader.FinishRecording()
		if err != nil || len(data) == 0 {
			return nil, fmt.Errorf("empty or incomplete recording: %v", err)
		}
		tr.Tape = data
	} else if !slices.Equal(tr.Commands, ref.Commands) {
		return nil, fmt.Errorf("actions %v, expected %v", tr.Commands, ref.Commands)
	}
	if len(tr.Commands) != len(presses) {
		return nil, fmt.Errorf("unexpected decisions %v", tr.Commands)
	}
	for i, c := range tr.Commands {
		if c.Action != presses[i].action {
			return nil, fmt.Errorf("unexpected action %v at %d", c, i)
		}
	}
	if v, ok := game.Global("status"); !ok || v.Str != status {
		return nil, fmt.Errorf("status: got %v, want %s", v, status)
	}
	if v, ok := game.Global("gateOpen"); !ok || v.Bool == s.Seal {
		return nil, fmt.Errorf("gateOpen: got %v, want %t", v, !s.Seal)
	}
	if v, ok := game.Global("arrivals"); (!ok && !s.Seal) || v.Int != rewards {
		return nil, fmt.Errorf("arrivals: got %v, want %d", v, rewards)
	}
	for k, n := range map[string]int64{"coins": coins, "rewardCount": rewards} {
		if v, ok := game.Global(k); !ok || v.Int != n {
			return nil, fmt.Errorf("%s: got %v, want %d", k, v, n)
		}
	}
	out.TapeHash = fmt.Sprintf("%x", sha256.Sum256(tr.Tape))
	out.Blocks = mod.Stats().Blocks
	master := mod.Mixer().Stats(int(audio.BusMaster))
	if out.Blocks == 0 || (out.Peak > 0) != sound || (master.Layers[mix.LayerSession] > 0) != sound {
		return nil, fmt.Errorf("audio=%t, rendered blocks %d, peak %v, session gain %v", sound, out.Blocks, out.Peak, master.Layers[mix.LayerSession])
	}
	return out, nil
}

func click(p *headless.Platform, host *gameui.Host, owner scene.NodeHandle, action string, step func() error) error {
	for _, x := range host.Elements(owner) {
		if x.Action != action || !x.Visible || !x.Enabled || !x.Interactive {
			continue
		}
		pt, err := host.ClickPoint(gameui.Address{Element: x.Element.String()})
		if err != nil {
			return err
		}
		for _, e := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
			p.Push(platform.Event{Kind: e, Mouse: raw.MouseEvent{Pos: pt, Button: raw.MouseLeft}})
			if err := step(); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("missing action %s", action)
}
