package storyreplay

import (
	"fmt"
	"hash/crc32"
	"io/fs"
	"slices"
	"sync/atomic"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/sdk"
	"go.akarpov.ru/aego/vfs"
)

var Routes = []string{"reject", "single-load", "seal", "open", "skip", "cancel-before", "resume-after", "retry", "revisit"}

// CrewInput feeds synthetic device events after polling and before the ordinary input system.
type CrewInput struct{ pending []platform.Event }

func (*CrewInput) Info() sdk.ModuleInfo {
	return sdk.ModuleInfo{ID: "crewtest", Version: engine.Version, Requires: []string{actions.ID}}
}
func (p *CrewInput) Register(r *sdk.Registry) error {
	r.System(sdk.SystemDesc{ID: "crewtest.devices", Phase: sdk.PhaseInput, Before: []string{actions.SystemFrame}, Pause: sdk.PauseAlways, System: p})
	return nil
}
func (p *CrewInput) Run(c *sdk.Context) {
	for _, ev := range p.pending {
		platform.ApplyInput(c.Input(), ev)
	}
	p.pending = p.pending[:0]
}

type CrewResult struct {
	Language, Route, Renderer, Version         string
	Frames                                     int
	Joined, Handover, Saved, Restored          bool
	DecisionCount                              int
	SkippedIntro                               bool
	Music                                      []string
	Displays                                   []FilmDisplay `json:",omitempty"`
	Screens                                    [][]byte      `json:",omitempty"`
	VideoFrames                                int
	Caption                                    string
	CartMotion                                 float32
	YardReads                                  int32
	State                                      string
	RelayMask, Coins, RewardCount, Transitions int64
	GateOpen, Collision                        bool
}

type crewRun struct {
	Session
	input       *CrewInput
	result      CrewResult
	store       *save.Store
	err         error
	videos      map[uint32]bool
	localeReady bool
}

func (s Session) Crew(p *CrewInput, l *loader.Loader, lang, route string) (CrewResult, error) {
	if (route != "display" && !slices.Contains(Routes, route)) || lang != "en" && lang != "ru" {
		return CrewResult{}, fmt.Errorf("invalid crew route %s/%s", lang, route)
	}
	caps := s.Engine.Caps()
	r := &crewRun{Session: s, input: p, result: CrewResult{Language: lang, Route: route, Renderer: caps.Renderer, Version: caps.Version}, store: save.NewMemoryStore(), videos: make(map[uint32]bool)}
	s.Engine.SetService(persistence.StoreID, r.store)
	r.play(l)
	if r.err != nil {
		return r.result, fmt.Errorf("%s/%s frame %d: %w", lang, route, r.result.Frames, r.err)
	}
	return r.result, nil
}

func (r *crewRun) host() *gameui.Host      { return gameui.Of(r.Engine.MainWorld()) }
func (r *crewRun) owner() scene.NodeHandle { return r.Scene.Find(r.Scene.Root(), "Receiver") }
func (r *crewRun) check(ok bool, format string, args ...any) {
	if !ok && r.err == nil {
		r.err = fmt.Errorf(format, args...)
	}
}
func (r *crewRun) advance(n int) {
	for range n {
		if r.err != nil {
			return
		}
		if !r.Step() || len(r.Scripts.Faults()) != 0 {
			r.err = fmt.Errorf("simulation stopped: %v %v", r.Engine.Err(), r.Scripts.Faults())
			return
		}
		r.result.Frames++
		r.Scene, _ = engine.Service[*scene.Scene](r.Engine, scene.ServiceID)
		if r.Scene == nil {
			r.err = fmt.Errorf("receiver scene lost")
			return
		}
		w := r.Engine.MainWorld()
		if r.localeReady && r.host().Language() != r.result.Language {
			r.err = fmt.Errorf("locale changed to %q", r.host().Language())
			return
		}
		if a := audio.Of(w); a != nil {
			m := a.InspectMusic()
			if m.Section != "" && m.Next == "" && a.Playing(a.CurrentMusic()) && (len(r.result.Music) == 0 || r.result.Music[len(r.result.Music)-1] != m.Section) {
				r.result.Music = append(r.result.Music, m.Section)
			}
		}
		if img, alpha := narrative.Of(w).VideoFrame(r.owner(), "Feed"); img != nil && alpha > 0 {
			r.videos[crc32.ChecksumIEEE(img.Pix)] = true
			r.result.VideoFrames = len(r.videos)
			if r.result.Caption == "" {
				text := r.host().Translate("radio.storm", nil).Text
				for _, it := range r.host().Elements(r.owner()) {
					if it.Visible && it.Text == text && text != "" {
						r.result.Caption = text
					}
				}
			}
		}
	}
}

func (r *crewRun) event(e platform.Event) {
	if r.err != nil {
		return
	}
	r.input.pending = append(r.input.pending, e)
	r.advance(1)
	r.check(len(r.input.pending) == 0, "input system did not run")
}
func (r *crewRun) key(k raw.Scancode, frames int) {
	e := platform.Event{Kind: platform.EvKeyDown, Key: raw.KeyEvent{Scan: k}}
	r.event(e)
	r.advance(frames - 1)
	e.Kind = platform.EvKeyUp
	r.event(e)
	r.advance(3)
}
func (r *crewRun) pad(b raw.PadButton) {
	for _, kind := range []platform.EventKind{platform.EvPadButtonDown, platform.EvPadButtonUp} {
		r.event(platform.Event{Kind: kind, Pad: raw.PadEvent{ID: 64, Button: b}})
	}
	r.advance(3)
}

func (r *crewRun) wait(action, translation string, enabled bool) gameui.ElementInfo {
	for i := 0; i < 660 && r.err == nil; i++ {
		text := ""
		if translation != "" {
			tr := r.host().Translate("radio."+translation, nil)
			if !tr.Found || tr.Language != r.result.Language || tr.Text == "" {
				r.err = fmt.Errorf("missing %s in %s", translation, r.result.Language)
				break
			}
			text = tr.Text
		}
		for _, it := range r.host().Elements(r.owner()) {
			if it.Visible && it.Action == action && (action == "" || it.Enabled == enabled) && (text == "" || text == it.Text) {
				return it
			}
		}
		if i > 12 {
			time.Sleep(time.Millisecond)
		}
		r.advance(1)
	}
	if r.err == nil {
		var shown []string
		for _, it := range r.host().Elements(r.owner()) {
			if it.Visible {
				shown = append(shown, it.Action+"="+it.Text)
			}
		}
		r.err = fmt.Errorf("missing %q/%q enabled=%t: %v", action, translation, enabled, shown)
	}
	return gameui.ElementInfo{}
}

func (r *crewRun) tap(action string) {
	item := r.wait(action, "", true)
	if r.err != nil {
		return
	}
	point, err := r.host().ClickPoint(gameui.Address{Element: item.Element.String()})
	if err != nil {
		r.err = err
		return
	}
	for _, k := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
		r.event(platform.Event{Kind: k, Mouse: raw.MouseEvent{Pos: point, Button: raw.MouseLeft, PointerID: 7, Touch: true}})
	}
	r.advance(5)
}

func (r *crewRun) verify(state string, mask, coins, rewards, transitions int64, open bool) {
	if r.err != nil {
		return
	}
	game := savegame.Of(r.Engine.MainWorld())
	out := &r.result
	s, ok := game.Global("status")
	out.State = s.Str
	r.check(ok && s.Str == state, "quest state %q, expected %q", s.Str, state)
	for _, c := range []struct {
		name string
		want int64
		dst  *int64
	}{{"relayMask", mask, &out.RelayMask}, {"coins", coins, &out.Coins}, {"rewardCount", rewards, &out.RewardCount}, {"arrivals", transitions, &out.Transitions}} {
		v, ok := game.Global(c.name)
		*c.dst = v.Int
		r.check((ok || c.name == "arrivals" && transitions == 0) && v.Int == c.want, "%s = %d, expected %d", c.name, v.Int, c.want)
	}
	gate, ok := game.Global("gateOpen")
	out.GateOpen = gate.Bool
	r.check(ok && gate.Bool == open, "gate open = %t, expected %t", gate.Bool, open)
	q, ok := engine.ServiceOf[physics2d.Queries](r.Engine.MainWorld(), physics2d.ServiceID)
	if !ok {
		r.check(false, "missing physics")
		return
	}
	hit, solid := q.Raycast(mathx.Vec2{X: 1}, mathx.Vec2{X: 1}, 4, physics2d.QueryFilter{LayerMask: ^uint32(0)})
	out.Collision = solid
	r.check(solid != open && (!solid || r.Scene.Name(hit.Node) == "Door"), "wrong door collision %v, hit %v", solid, hit)
}

func (r *crewRun) join() {
	r.tap("coop")
	if r.err != nil {
		return
	}
	r.event(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 64, Name: "Relay"}})
	r.pad(raw.PadStart)
	r.pad(raw.PadA)
	r.key(raw.KeyEnter, 1)
	r.key(raw.KeySpace, 1)
	a := actions.Of(r.Engine.MainWorld())
	r.result.Joined = a.Seat(0).Status == localplay.Ready && a.Seat(1).Status == localplay.Ready && a.SessionOwner() == 1
	r.check(r.result.Joined, "two seats not ready: %+v %+v owner %d", a.Seat(0), a.Seat(1), a.SessionOwner())
}
func (r *crewRun) handover() {
	if r.err != nil {
		return
	}
	r.event(platform.Event{Kind: platform.EvPadRemoved, Pad: raw.PadEvent{ID: 64}})
	r.advance(7)
	w := r.Engine.MainWorld()
	a := actions.Of(w)
	r.result.Handover = a.Seat(1).Status == localplay.Reserved && a.SessionOwner() == 0 && !w.Time.Paused()
	r.check(r.result.Handover, "missing handover: %+v %+v owner %d", a.Seat(0), a.Seat(1), a.SessionOwner())
}

func (r *crewRun) saveSlot() {
	r.tap("save")
	r.wait("load", "load", true)
	r.result.Saved = r.store.Exists("receiver")
	r.check(r.result.Saved, "missing receiver save")
}
func (r *crewRun) restore() {
	before := r.Scene
	r.tap("load")
	r.result.Restored = r.Scene != before
	r.check(r.result.Restored, "scene did not reload")
}

type brokenYard struct {
	vfs.FS
	path  string
	reads atomic.Int32
}

func (f *brokenYard) Open(path string) (vfs.File, error) {
	if path == f.path && f.reads.Add(1) == 1 {
		return nil, fs.ErrNotExist
	}
	return f.FS.Open(path)
}

func (r *crewRun) retry(l *loader.Loader) {
	inst, ok := scene.Get[tiles.SceneInstance](r.Scene, r.owner())
	if !ok {
		r.check(false, "missing platform instance")
		return
	}
	e, ok := l.Index().Lookup(inst.Scene.ID)
	if !ok {
		r.check(false, "missing platform source")
		return
	}
	a, ok := e.Artifact(asset.ArtScene)
	if !ok {
		r.check(false, "missing platform data")
		return
	}
	files := &brokenYard{FS: l.Artifacts(), path: a.Path}
	if err := l.Mount(l.Index(), files); err != nil {
		r.err = err
		return
	}
	r.tap("skip")
	r.wait("skip", "tryAgain", true)
	r.wait("", "transferError", true)
	r.verify("Completed", 3, 12, 1, 0, true)
	r.check(files.reads.Load() == 1, "load retried without input")
	r.tap("skip")
	r.wait("radio", "", true)
	r.result.YardReads = files.reads.Load()
	r.check(r.result.YardReads == 2, "expected one retry, got %d attempts", r.result.YardReads)
}

func (r *crewRun) play(l *loader.Loader) {
	route := r.result.Route
	r.advance(5)
	if r.host().Language() == r.result.Language {
		r.tap("language")
	}
	r.tap("language")
	r.localeReady = true
	r.advance(1)
	r.verify("Offered", 0, 7, 0, 0, false)
	answer := func() {
		r.tap("call")
		r.tap("reveal")
		r.tap("call")
		r.wait("first", "accept", true)
	}
	answer()
	if route == "reject" {
		r.tap("second")
		r.wait("call", "repeat", true)
		r.verify("Offered", 0, 7, 0, 0, false)
		answer()
	}
	r.tap("first")
	r.join()
	r.verify("Active", 0, 7, 0, 0, false)
	if route == "reject" || r.err != nil {
		return
	}
	r.pad(raw.PadX)
	r.verify("Active", 1, 7, 0, 0, false)
	r.key(raw.KeyA, 1)
	r.verify("Active", 1, 7, 0, 0, false)
	if route == "single-load" {
		r.handover()
		r.saveSlot()
		r.key(raw.KeyB, 1)
		r.verify("Ready", 3, 7, 0, 0, false)
		r.restore()
		r.key(raw.KeyEnter, 1)
		r.key(raw.KeySpace, 1)
		r.key(raw.KeyA, 1)
		r.verify("Active", 1, 7, 0, 0, false)
		r.tap("talk")
		r.wait("option0", "open", false)
		r.wait("", "locked", true)
		return
	}
	r.key(raw.KeyB, 1)
	r.verify("Ready", 3, 7, 0, 0, false)
	r.tap("talk")
	r.wait("", "beforeDecision", true)
	if route == "skip" || route == "seal" {
		r.tap("skip")
		r.result.SkippedIntro = true
	}
	r.wait("option0", "open", true)
	r.wait("option1", "seal", true)
	r.verify("Ready", 3, 7, 0, 0, false)
	r.handover()
	if r.err != nil {
		return
	}
	r.host().Trace(true)
	if route == "seal" {
		r.tap("option1")
	} else {
		r.tap("option0")
	}
	for _, receipt := range r.host().Receipts() {
		if receipt.Command {
			r.result.DecisionCount++
			r.check(receipt.Player == 0, "decision went to disconnected player")
		}
	}
	r.check(r.result.DecisionCount == 1, "got %d decisions", r.result.DecisionCount)
	if route == "seal" {
		r.wait("", "sealed", true)
		r.verify("Sealed", 3, 7, 0, 0, false)
		return
	}
	r.wait("skip", "proceed", true)
	r.verify("Opening", 3, 7, 0, 0, false)
	if r.err != nil {
		return
	}
	switch route {
	case "display":
		r.displays()
	case "cancel-before":
		r.tap("stopFilm")
		r.wait("call", "resume", true)
		r.verify("Opening", 3, 7, 0, 0, false)
		return
	case "resume-after":
		r.wait("", "released", true)
		r.tap("stopFilm")
		r.wait("call", "resume", true)
		r.verify("Opening", 3, 7, 0, 0, true)
		r.tap("call")
		r.wait("skip", "proceed", true)
		r.saveSlot()
		r.restore()
		r.key(raw.KeyEnter, 1)
		r.key(raw.KeySpace, 1)
	case "retry":
		r.retry(l)
	case "skip", "revisit":
		r.tap("skip")
	}
	r.wait("radio", "", true)
	// The mixer advances on the device sample clock even in accelerated simulation.
	for deadline := time.Now().Add(5 * time.Second); r.err == nil && time.Now().Before(deadline); {
		if len(r.result.Music) > 0 && r.result.Music[len(r.result.Music)-1] == "calm" {
			break
		}
		if r.result.Renderer != "null" {
			time.Sleep(12 * time.Millisecond)
		}
		r.advance(1)
	}
	r.verify("Completed", 3, 12, 1, 1, true)
	if r.err != nil {
		return
	}
	r.check(len(r.result.Music) > 0 && r.result.Music[len(r.result.Music)-1] == "calm", "missing calm section: %v (%+v)", r.result.Music, audio.Of(r.Engine.MainWorld()).InspectMusic())
	if route == "open" {
		r.check(slices.Equal(r.result.Music, []string{"watch", "alarm", "calm"}), "unexpected music %v", r.result.Music)
		r.check(r.result.VideoFrames >= 2 && r.result.Caption != "", "missing archive video or caption: %+v", r.result)
	}
	cart := r.Scene.Find(r.Scene.Root(), "Relay cart")
	if cart.IsZero() {
		for _, node := range r.Scene.PreOrder() {
			if r.Scene.Name(node) == "Relay cart" {
				cart = node
				break
			}
		}
	}
	if cart.IsZero() {
		r.check(false, "missing relay cart")
		return
	}
	x := r.Scene.WorldPosition(cart).X
	r.key(raw.KeyD, 30)
	r.result.CartMotion = r.Scene.WorldPosition(cart).X - x
	r.check(r.result.CartMotion > 2 && r.result.CartMotion < 4, "control not released: dx=%f", r.result.CartMotion)
	if route == "revisit" {
		r.tap("radio")
		r.wait("", "completed", true)
		r.verify("Completed", 3, 12, 1, 1, true)
	}
}
