package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/modules/settings"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/sdk"
)

type UIScenario struct {
	Version int
	Scene   string
	Seed    uint64
	FPS     int
	Steps   []UIStep
}
type UIStep struct {
	Do         string
	At         gameui.Address
	Name, Want string
	Frames     int
	X, Y, DPI  float32
	Safe       [4]float32
	Device     uint32
	Touch      bool
}
type UISeat struct {
	Player, Device              int
	State, Epoch, Actor, Camera string
	Area                        mathx.Rect
}

type UIResult struct {
	Layout       string
	Owner        int
	Seats        []UISeat
	Step, Frames int
	Seed, Tick   uint64
	Paused       bool
	Viewport     mathx.Vec2
	Player       int
	Actions      []string
	Tree         []gameui.OutlineEntry
	Receipts     []gameui.Receipt
	Hits         []gameui.Hit
	Focus        []string
	Failure      string
}
type UIDriver struct {
	app       *App
	host      *gameui.Host
	queue     *headless.Platform
	report    UIResult
	maxFrames int
	pointer   mathx.Vec2
}

func parseScenario(data []byte) (UIScenario, error) {
	var fixture UIScenario
	if len(data) > 1<<20 {
		return fixture, fmt.Errorf("UI fixture exceeds 1 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fixture); err != nil {
		return fixture, err
	}
	if dec.Decode(new(any)) != io.EOF || fixture.Version != 1 || len(fixture.Steps) == 0 || len(fixture.Steps) > 2048 {
		return fixture, fmt.Errorf("expected one v1 UI fixture with 1…2048 steps")
	}
	if fixture.FPS == 0 {
		fixture.FPS = 60
	}
	if fixture.FPS < 1 || fixture.FPS > 240 {
		return fixture, fmt.Errorf("invalid UI frame rate")
	}
	if fixture.Scene != "" && (!filepath.IsLocal(fixture.Scene) || filepath.Ext(fixture.Scene) != ".aescene") {
		return fixture, fmt.Errorf("invalid UI fixture scene")
	}
	return fixture, nil
}

func RunUIFixture(p *project.Project, data []byte, maxFrames int, mods ...sdk.Module) (UIResult, error) {
	f, err := parseScenario(data)
	if err != nil {
		return UIResult{}, err
	}
	if f.Scene != "" {
		path, err := filepath.EvalSymlinks(filepath.Join(p.Root, f.Scene))
		if err != nil {
			return UIResult{}, err
		}
		base, err := filepath.EvalSymlinks(p.Root)
		if err != nil {
			return UIResult{}, err
		}
		rel, err := filepath.Rel(base, path)
		if err != nil || !filepath.IsLocal(rel) {
			return UIResult{}, fmt.Errorf("UI scene must be inside the project")
		}
		f.Scene = path
	}
	a, err := Open(p, Config{Headless: true, frameJobs: true, Logger: log.Nop(), NoProfile: true, Seed: f.Seed, ScenePath: f.Scene, FrameTime: 1 / float64(f.FPS), SharedIndex: true}, mods...)
	if err != nil {
		return UIResult{}, err
	}
	defer a.Close()
	a.Engine.SetService(persistence.StoreID, save.NewMemoryStore())
	d, err := NewUIDriver(a, f.Seed, maxFrames)
	if err != nil {
		return UIResult{}, err
	}
	defer d.Close()
	if err = d.Frame(); err != nil {
		return d.result(err), err
	}
	for i, s := range f.Steps {
		d.report.Step = i + 1
		if err = d.Perform(s); err != nil {
			err = fmt.Errorf("UI fixture step %d (%s): %w", i+1, s.Do, err)
			return d.result(err), err
		}
	}
	return d.result(nil), nil
}
func NewUIDriver(a *App, seed uint64, maxFrames int) (*UIDriver, error) {
	q, ok := a.Engine.Platform().(*headless.Platform)
	h := gameui.Of(a.Engine.MainWorld())
	if !ok || h == nil || maxFrames < 1 || maxFrames > 36000 {
		return nil, fmt.Errorf("UI driver needs a headless game UI world and a budget of 1…36000 frames")
	}
	h.Trace(true)
	return &UIDriver{app: a, host: h, queue: q, maxFrames: maxFrames, report: UIResult{Seed: seed}}, nil
}
func (d *UIDriver) Close() { d.host.Trace(false) }
func (d *UIDriver) result(err error) UIResult {
	t := d.app.Engine.MainWorld().Time
	r := d.report
	r.Tick = t.Tick()
	r.Paused = t.Paused()
	r.Viewport = d.host.InputSize()
	if s := input.Of(d.app.Engine.MainWorld()); s != nil {
		r.Layout, r.Owner = s.Layout(), s.SessionOwner()
		for p := range s.Players() {
			v := s.Seat(p)
			info := UISeat{Player: p, Device: s.ActiveDevice(p), State: v.Status, Epoch: fmt.Sprint(v.Epoch), Area: s.Output(p, int(r.Viewport.X), int(r.Viewport.Y))}
			if !v.Actor.IsZero() {
				info.Actor = v.Actor.String()
			}
			if v.Occupied() && r.Layout != "shared" {
				info.Camera = fmt.Sprintf("seat%d", p)
			}
			r.Seats = append(r.Seats, info)
		}
	}
	if err != nil {
		r.Failure = err.Error()
		r.Tree = d.host.Outline(0, 128)
		r.Receipts = d.host.Receipts()
	}
	return r
}
func (d *UIDriver) Frame(events ...platform.Event) error {
	if d.report.Frames >= d.maxFrames {
		return fmt.Errorf("frame budget exhausted")
	}
	for _, ev := range events {
		d.queue.Push(ev)
	}
	if !d.app.Engine.Step(d.app.Driver()) {
		return fmt.Errorf("stopped at frame %d: %v", d.report.Frames, d.app.Engine.Err())
	}
	d.report.Frames++
	if h := gameui.Of(d.app.Engine.MainWorld()); h != d.host {
		if h == nil {
			return fmt.Errorf("game UI host lost during scene change")
		}
		d.host.Trace(false)
		d.host = h
		h.Trace(true)
	}
	if d.app.Scripts != nil && len(d.app.Scripts.Faults()) > 0 {
		return fmt.Errorf("script fault at frame %d", d.report.Frames)
	}
	return nil
}

func (d *UIDriver) Perform(s UIStep) error {
	p := 0
	if s.At.Player != nil {
		p = *s.At.Player
	}
	if uint(p) >= input.MaxPlayers || s.Frames < 0 || s.Frames > d.maxFrames {
		return fmt.Errorf("player or frame count outside budget")
	}
	d.report.Player = p
	if len(d.report.Actions) == 32 {
		d.report.Actions = slices.Delete(d.report.Actions, 0, 1)
	}
	if len(s.Do) > 40 {
		return fmt.Errorf("invalid UI action")
	}
	d.report.Actions = append(d.report.Actions, s.Do)
	w := d.app.Engine.MainWorld()
	h := d.host
	switch s.Do {
	case "frame", "ticks":
		n := max(s.Frames, 1)
		for start := w.Time.Tick(); ; {
			if err := d.Frame(); err != nil {
				return err
			}
			if s.Do == "frame" {
				n--
				if n == 0 {
					return nil
				}
			} else if w.Time.Tick()-start >= uint64(n) {
				return nil
			}
		}
	case "pause", "resume":
		w.Time.SetPaused(s.Do == "pause")
		return d.Frame()
	case "stepFixed":
		if !w.Time.Paused() {
			return fmt.Errorf("manual step requires pause")
		}
		start := w.Time.Tick()
		w.Time.StepFixed()
		if err := d.Frame(); err != nil {
			return err
		}
		if w.Time.Tick() != start+1 {
			return fmt.Errorf("expected one manual tick")
		}
		return nil
	case "viewport":
		if s.DPI == 0 {
			s.DPI = 1
		}
		if !(s.X >= 1 && s.Y >= 1 && s.DPI >= .5 && s.DPI <= 4 && s.X*s.DPI <= 8192 && s.Y*s.DPI <= 8192) {
			return fmt.Errorf("viewport outside limits")
		}
		for _, a := range s.Safe {
			if !(a >= 0 && a <= 16384) {
				return fmt.Errorf("invalid safe area")
			}
		}
		return d.Frame(platform.Event{Kind: platform.EvWindowResized, Window: platform.WindowMetrics{LogicalW: int(s.X), LogicalH: int(s.Y), PixelW: int(s.X * s.DPI), PixelH: int(s.Y * s.DPI), SafeInsets: s.Safe, PixelDensity: s.DPI, DisplayScale: s.DPI}})
	case "open", "close":
		id, err := ids.ParseNodeID(s.At.Screen)
		if err != nil {
			return err
		}
		node := d.app.Scene.Handle(id)
		if s.Do == "open" {
			if h.Open(node) == 0 {
				return fmt.Errorf("failed to open screen")
			}
		} else if !h.CloseScreen(h.Root(node)) {
			return fmt.Errorf("screen is not mounted")
		}
		return d.Frame()
	case "scrollTo":
		if err := h.ScrollTo(s.At); err != nil {
			return err
		}
		return d.Frame()
	case "setting", "locale":
		if s.Do == "locale" {
			s.Name = settings.KeyLanguage
		}
		key := d.app.Settings.Key(s.Name)
		desc := d.app.Settings.Desc(key)
		if desc == nil {
			return fmt.Errorf("unknown setting")
		}
		var value schema.Value
		switch desc.Kind {
		case schema.KindBool:
			b, err := strconv.ParseBool(s.Want)
			if err != nil {
				return fmt.Errorf("expected boolean")
			}
			value = schema.Bool(b)
		case schema.KindEnum:
			for _, x := range desc.Choices {
				if x.Name == s.Want {
					value = x.Value
					break
				}
			}
		case schema.KindString:
			value = schema.String(s.Want)
		case schema.KindFloat64:
			n, err := strconv.ParseFloat(s.Want, 64)
			if err != nil {
				return fmt.Errorf("expected number")
			}
			value = schema.Float64(n)
		case schema.KindInt64:
			n, err := strconv.ParseInt(s.Want, 10, 64)
			if err != nil {
				return fmt.Errorf("expected integer")
			}
			value = schema.Int64(n)
		}
		if value.Kind == schema.KindInvalid {
			return fmt.Errorf("unsupported setting or choice")
		}
		if s.Do == "locale" {
			// Seed the fixture's language without masking subsequent changes made by the game.
			tx := d.app.Settings.Begin()
			if err := tx.Set(key, value); err != nil {
				return err
			}
			if err := tx.Apply(); err != nil {
				return err
			}
		} else if err := d.app.Settings.Override(key, value); err != nil {
			return err
		}
		return d.Frame()
	case "click", "down", "up", "move", "cancel":
		kind := platform.EvMouseDown
		switch s.Do {
		case "move":
			kind = platform.EvMouseMove
		case "up", "cancel":
			kind = platform.EvMouseUp
		}
		at := mathx.Vec2{X: s.X, Y: s.Y}
		if s.Do == "click" || s.At.Placement != "" || s.At.Element != "" {
			var err error
			at, err = h.ClickPoint(s.At)
			if err != nil {
				d.observe(s.At)
				return err
			}
		}
		mouse := raw.MouseEvent{Pos: at, Delta: at.Sub(d.pointer), PointerID: int32(s.Device), Touch: s.Touch, Cancelled: s.Do == "cancel", Button: raw.MouseLeft}
		d.pointer = at
		if err := d.Frame(platform.Event{Kind: kind, Mouse: mouse}); err != nil {
			return err
		}
		if s.Do == "click" {
			mouse.Delta = mathx.Vec2{}
			return d.Frame(platform.Event{Kind: platform.EvMouseUp, Mouse: mouse})
		}
		return nil
	case "action":
		svc := input.Of(w)
		if svc == nil {
			return fmt.Errorf("no gameplay input")
		}
		if err := svc.InjectP(p, w.Time.Tick()+1, s.Name, mathx.Vec2{X: s.X, Y: s.Y}); err != nil {
			return err
		}
		return d.Frame()
	case "key", "keyDown", "keyUp":
		for k := raw.Scancode(1); k < raw.ScancodeCount; k++ {
			if key, ok := raw.KeyName(k); !ok || key != s.Name {
				continue
			}
			ev := platform.Event{Kind: platform.EvKeyDown, Key: raw.KeyEvent{Scan: k}}
			if s.Do != "keyUp" {
				if err := d.Frame(ev); err != nil {
					return err
				}
			}
			if s.Do != "keyDown" {
				ev.Kind = platform.EvKeyUp
				return d.Frame(ev)
			}
			return nil
		}
		return fmt.Errorf("unknown key")
	case "padAxis":
		if !(s.X >= -1 && s.X <= 1) {
			return fmt.Errorf("pad axis is outside [-1,1]")
		}
		for a := raw.PadAxis(0); a < raw.PadAxisCount; a++ {
			if a.String() == s.Name {
				return d.Frame(platform.Event{Kind: platform.EvPadAxis, Pad: raw.PadEvent{ID: s.Device, Axis: a, Value: s.X}})
			}
		}
		return fmt.Errorf("unknown pad axis")
	case "connect", "disconnect", "pad", "padDown", "padUp":
		ev := platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: s.Device, Name: "test pad"}}
		if s.Do == "connect" {
			return d.Frame(ev)
		}
		if s.Do == "disconnect" {
			ev.Kind = platform.EvPadRemoved
			return d.Frame(ev)
		}
		for b := raw.PadButton(0); b < raw.PadButtonCount; b++ {
			if b.String() != s.Name {
				continue
			}
			ev.Pad.Button = b
			if s.Do != "padUp" {
				ev.Kind = platform.EvPadButtonDown
				if err := d.Frame(ev); err != nil {
					return err
				}
			}
			if s.Do != "padDown" {
				ev.Kind = platform.EvPadButtonUp
				return d.Frame(ev)
			}
			return nil
		}
		return fmt.Errorf("unknown pad button")
	case "text", "compose":
		if !utf8.ValidString(s.Want) || len(s.Want) > 256<<10 {
			return fmt.Errorf("invalid text")
		}
		if s.Do == "compose" {
			return d.Frame(platform.Event{Kind: platform.EvTextEditing, Str: s.Want, EditStart: int32(s.X), EditLen: int32(s.Y)})
		}
		ev := platform.Event{Kind: platform.EvTextInput}
		ev.SetText(s.Want)
		return d.Frame(ev)
	case "assert", "wait":
		for i := 0; ; i++ {
			err := d.assert(s, p)
			if err == nil || s.Do == "assert" || i >= s.Frames {
				return err
			}
			if err = d.Frame(); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("unknown UI step")
}

func (d *UIDriver) observe(a gameui.Address) (gameui.Inspection, error) {
	z, err := d.host.InspectAddress(a)
	d.report.Focus = z.FocusPath
	d.report.Hits = z.Hits
	return z, err
}
func (d *UIDriver) assert(s UIStep, p int) error {
	t := d.app.Engine.MainWorld().Time
	var actual any
	switch s.Name {
	case "tick":
		actual = t.Tick()
	case "seat", "device", "epoch", "sessionOwner", "layout":
		a := input.Of(d.app.Engine.MainWorld())
		if a == nil || p >= a.Players() {
			return fmt.Errorf("unknown player %d", p)
		}
		switch s.Name {
		case "seat":
			actual = a.Seat(p).Status
		case "device":
			actual = a.ActiveDevice(p)
		case "epoch":
			actual = a.Seat(p).Epoch
		case "sessionOwner":
			actual = a.SessionOwner()
		case "layout":
			actual = a.Layout()
		}
	case "paused":
		actual = t.Paused()
	case "errors":
		if err := d.host.ValidateMounted(); err != nil {
			return err
		}
		actual = 0
	case "model":
		checks, err := parseChecks([]string{s.Want})
		if err != nil || len(checks) != 1 {
			return fmt.Errorf("invalid scene assertion")
		}
		checks[0].run(mutate.Wrap(d.app.Scene, "test", false, mutate.Env{}), d.report.Frames)
		if !checks[0].finish(d.report.Frames).OK {
			return fmt.Errorf("scene assertion failed")
		}
		return nil
	default:
		z, err := d.observe(s.At)
		if err != nil {
			return err
		}
		el := z.Info
		switch s.Name {
		case "role":
			actual = el.Role
		case "visible":
			actual = el.Visible
		case "enabled":
			actual = el.Enabled
		case "interactive":
			actual = el.Interactive
		case "focus":
			actual = el.Focus[p]
		case "capture":
			actual = el.Capture[p]
		case "checked":
			actual = el.Checked
		case "value":
			actual = el.Value
		case "selection":
			actual = el.Selection
		case "owner":
			actual = el.Owner
		case "open":
			actual = el.Open
		case "listeners":
			actual = z.Listeners
		case "invalid":
			actual = el.Invalid
		case "text":
			actual = el.Text
		case "clickable":
			_, err := d.host.ClickPoint(s.At)
			actual = err == nil
		default:
			kind, ok := strings.CutPrefix(s.Name, "event.")
			if !ok && s.Name != "commands" {
				return fmt.Errorf("invalid assertion %q", s.Name)
			}
			n := 0
			for _, ev := range d.host.Receipts() {
				if ev.Sender == el.Placement && ev.Player == p && (s.Name == "commands" && ev.Command || ok && !ev.Command && string(ev.Kind) == kind && ev.Receiver == ev.Sender && !ev.Consumed) {
					n++
				}
			}
			actual = n
		}
	}
	if fmt.Sprint(actual) != s.Want {
		return fmt.Errorf("assertion failed for %s", s.Name)
	}
	return nil
}

func runNamedUI(p *project.Project, name string, budget int, mods ...sdk.Module) (UIResult, error) {
	if name == "" || !filepath.IsLocal(name) || filepath.Base(name) != name || len(name) > 160 || strings.ContainsAny(name, "/\\") {
		return UIResult{}, fmt.Errorf("expected UI fixture name")
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return UIResult{}, err
	}
	defer root.Close()
	file, err := root.Open(filepath.Join("tests", "ui", name+".ui.json"))
	if err != nil {
		return UIResult{}, err
	}
	defer file.Close()
	if st, err := file.Stat(); err != nil || !st.Mode().IsRegular() {
		return UIResult{}, fmt.Errorf("expected regular fixture file")
	}
	data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil {
		return UIResult{}, err
	}
	return RunUIFixture(p, data, budget, mods...)
}
func testUI(p *project.Project, filter string, out, fail io.Writer, mods []sdk.Module) int {
	dir := filepath.Join(p.Root, "tests", "ui")
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(fail, err)
		return 1
	}
	code := 0
	for _, file := range files {
		name, ok := strings.CutSuffix(file.Name(), ".ui.json")
		if !ok || !strings.Contains(name, filter) {
			continue
		}
		rep, err := runNamedUI(p, name, 3600, mods...)
		if err != nil {
			fmt.Fprintf(fail, "FAIL %s · %v\n", file.Name(), err)
			_ = json.NewEncoder(fail).Encode(rep)
			code = 1
		} else {
			fmt.Fprintf(out, "PASS %s · %d steps · %d frames · tick %d\n", file.Name(), rep.Step, rep.Frames, rep.Tick)
		}
	}
	return code
}
