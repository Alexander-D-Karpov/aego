package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"weak"

	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/panels/watch"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform"
	headlessplatform "go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/tests/fixture"
	"go.akarpov.ru/aego/ui/theme"
)

func TestScriptStopInPlay(t *testing.T) {
	p := platformerAuthoringProject(t)
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	doc, err := s.App.Context().Docs.Open("scenes/main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	s.Step()
	pc := s.App.Play()
	dbg := s.Scripts.Debugger()
	const file = "scripts/player/player.aes"
	id, ok := s.Workspace.Committed().Sources.Lookup(file)
	if !ok {
		t.Fatal("missing player script", s.Workspace.Committed().Sources.Files())
	}
	source := s.Workspace.Committed().Sources.Source(id)
	offset := bytes.Index(source, []byte("motionPhase += dt"))
	if offset < 0 {
		t.Fatal("player update is missing")
	}
	line := bytes.Count(source[:offset], []byte{'\n'}) + 1
	dbg.Toggle(debugger.Position{File: file, Line: line})
	if err := pc.Start(doc); err != nil {
		t.Fatal(err)
	}
	s.Scripts.SetScriptProfile(2)
	for range 10 {
		pc.Tick(1.0 / 60)
		if pc.ScriptStopped() {
			break
		}
	}
	st := dbg.Stopped()
	if st == nil || st.Stack[0].File != file || st.Stack[0].Line != line {
		t.Fatalf("player failed to stop: %+v %+v", st, dbg.Points)
	}
	if v, err := dbg.Watch(st.ID, 0, "dt > 0"); err != nil || v != "true" {
		t.Fatal(v, err, st.Stack[0])
	}
	tick, frame := pc.Ticks(), pc.Frames()
	if st.Time == nil || st.Time.Tick != tick || st.Time.Updates != pc.World().Time.Updates() || st.Time.Updates == 0 {
		t.Fatal("wrong stopped clock", st.Time, tick, frame)
	}
	if pc.Stats().Updates == st.Time.Updates {
		t.Fatal("unfinished frame published too early")
	}
	pc.Pause()
	pc.StepFixed()
	if pc.Seek(0) == nil {
		t.Fatal("seek allowed in unfinished tick")
	}
	for range 3 {
		if !s.Step() {
			t.Fatal("UI exited")
		}
		pc.Tick(30)
	}
	if tick != pc.Ticks() || frame != pc.Frames() || st != dbg.Stopped() {
		t.Fatal("simulation moved during script stop")
	}
	ctx := s.App.Context()
	code := ctx.Docs.Script(file)
	if code == nil {
		t.Fatal("stop did not open the script editor")
	}
	if l, col := code.Code.LineCol(code.Code.Cursor()); l+1 != line || col+1 != st.Stack[0].Point.Column {
		t.Fatalf("caret %d:%d, want %d:%d", l+1, col+1, line, st.Stack[0].Point.Column)
	}
	if v, err := s.Scripts.FrameWatch("dt > 0"); err != nil || v != "true" {
		t.Fatal(v, err)
	}
	if err := ctx.Commands.Run(scripteditor.CommandPlayCoverage); err != nil {
		t.Fatal("inspect last frame at breakpoint", err)
	}
	if r, err := pc.PlayCoverage(); err != nil || !r.Previous || r.Frame != pc.Timeline().Cursor-1 || r.Tick != pc.Stats().Tick || r.Hash != [32]byte{} || len(r.Owners) != 0 || r.CanRecord || pc.CanSaveTape() || pc.CanBrowsePlay() {
		t.Fatal("published unfinished call", r, err)
	}
	for _, id := range []string{"code.loaded_source", "code.show_owner", "code.over", "code.into", "code.out", "code.run_to_cursor", "code.continue", "code.breakpoint"} {
		if cmd, ok := ctx.Commands.Get(id); !ok || cmd.Icon == "" || !ctx.Commands.Enabled(id) {
			t.Errorf("%s registered=%v icon=%v enabled=%v", id, ok, cmd.Icon, ctx.Commands.Enabled(id))
		}
	}
	target := pc.Scene().Find(pc.Scene().Find(pc.Scene().Root(), "Player"), "Slash")
	if id, ok := dbg.Reference(st.ID, 0, "self.Slash"); !ok || target.IsZero() || id != pc.Scene().ID(target).String() {
		t.Fatal("wrong reference", id, target, st.Stack[0].Variables)
	}
	if got, err := dbg.Watch(st.ID, 0, "self.Slash"); err != nil || got != "NodeRef · "+pc.Scene().ID(target).String() {
		t.Fatal(got, err)
	}
	if got, err := dbg.Watch(st.ID, 0, "self.Slash != nil && !(nil == self.Dust)"); err != nil || got != "true" {
		t.Fatal(got, err)
	}
	if _, ok := dbg.Reference(st.ID, 0, "dt"); ok {
		t.Fatal("interpreted scalar as node")
	}
	s.Step()
	s.Step()
	if pane, ok := s.App.Workspace().Panel(scripteditor.PanelID("aego-preview://play-state.txt")); !ok || pane.Title() == "" || dbg.Stopped() != st {
		t.Fatal("missing play boundary or changed stop")
	}
	if err := ctx.Commands.Run("code.locals"); err != nil {
		t.Fatal(err)
	}
	s.Step()
	s.Step()
	screen := s.Engine.Platform().(*headlessplatform.Platform)
	ev := platform.Event{Kind: platform.EvTextInput}
	ev.SetText("self.Slash")
	screen.Push(ev)
	s.Step()
	for _, k := range []platform.EventKind{platform.EvKeyDown, platform.EvKeyUp} {
		screen.Push(platform.Event{Kind: k, Key: input.KeyEvent{Scan: input.KeyEnter, Mods: input.ModShift}})
		s.Step()
	}
	s.Step()
	if nodes := ctx.Selected(); len(nodes) != 1 || nodes[0] != pc.Scene().ID(target) || dbg.Stopped() != st {
		t.Fatal("Locals failed to navigate to Slash", nodes)
	}
	ctx.Selection.Clear()
	ws := s.App.Workspace()
	pane, ok := ws.Panel(watch.ID)
	if !ok {
		t.Fatal("missing Watch")
	}
	watches := pane.(*watch.Panel)
	watches.SetExprs([]string{"$dt", "$ (self.Slash) "})
	ws.Show(watch.ID)
	ws.Focus(watch.ID)
	s.Step()
	s.Step()
	r, ok := ws.Tree.PanelRect(watch.ID)
	if !ok {
		t.Fatal("Watch is hidden")
	}
	th := ctx.UI.Theme
	control := codeTestInput(s)
	x := r.X + r.W/3
	y := r.Y + th.Padding + 1.5*th.RowHeight + th.Spacing
	control.click(x, y)
	control.key(input.KeyEnter, input.ModShift)
	s.Step()
	if len(ctx.Selected()) != 0 {
		t.Fatal("followed scalar as a reference")
	}
	control.click(x, y+th.RowHeight)
	control.key(input.KeyEnter, input.ModShift)
	s.Step()
	if nodes := ctx.Selected(); len(nodes) != 1 || nodes[0] != pc.Scene().ID(target) || dbg.Stopped() != st {
		t.Fatal("Watch failed to navigate to Slash", nodes, r)
	}
	watches.SetExprs(nil)
	if err := ctx.Commands.Run("code.loaded_source"); err != nil {
		t.Fatal(err)
	}
	s.Step()
	if pane, ok := s.App.Workspace().Panel(scripteditor.PanelID("aego-preview://running.source")); !ok || pane.Title() == "" || code.Code.Dirty() || dbg.Stopped() != st {
		t.Fatal("missing read-only Code tab or changed source/stop")
	}
	ownerID, ok := s.Scripts.FrameOwner(st.ID, 0)
	if !ok || ownerID != pc.Scene().ID(pc.Scene().Find(pc.Scene().Root(), "Player")) {
		t.Fatal("wrong receiver", ownerID)
	}
	if cmd, ok := ctx.Commands.Get("code.pin_watch"); !ok || cmd.Icon == "" || ctx.Commands.Enabled(cmd.ID) {
		t.Fatal("pin must require a valid expression", cmd.Icon)
	}
	if err := ctx.Commands.Run("code.show_owner"); err != nil {
		t.Fatal(err)
	}
	if nodes := ctx.Selected(); len(nodes) != 1 || nodes[0] != ownerID {
		t.Fatal("selection", nodes)
	}
	if err := ctx.Commands.Run("code.over"); err != nil {
		t.Fatal(err)
	}
	if _, ok := dbg.WatchReference(st.ID, 0, " (self.Slash)"); ok {
		t.Fatal("Watch retained a target after resume")
	}
	if _, err := s.Scripts.FrameWatch("dt > 0"); err == nil {
		t.Fatal("cached observation leaked through pending continue")
	}
	if _, ok := s.Scripts.FrameOwner(st.ID, 0); ok {
		t.Fatal("owner leaked through pending continue")
	}
	if _, ok := dbg.Reference(st.ID, 0, "self.Slash"); ok {
		t.Fatal("reference leaked through pending continue")
	}
	pc.Tick(30)
	if _, ok := s.Scripts.FrameOwner(st.ID, 0); ok {
		t.Fatal("stale owner")
	}
	if after := dbg.Stopped(); after == nil || after.Stack[0].Line != line+1 || pc.Frames() != frame {
		t.Fatal("wrong continuation", after)
	}
	mode, profile, ready := s.Scripts.ScriptProfile()
	if ready || mode != 2 || profile == nil || profile.Depth() == 0 {
		t.Fatal("unfinished stack missing")
	}
	s.Scripts.SetScriptProfile(0)
	if m, _, _ := s.Scripts.ScriptProfile(); m != mode {
		t.Fatal("profile detached during stop")
	}
	pc.Stop()
	if profile.Depth() != 0 || profile.Truncated == 0 {
		t.Fatal("unfinished spans on Stop", profile.Depth(), profile.Truncated)
	}
	found := false
	for _, c := range profile.Snapshot(nil) {
		if c.File == file && c.Owner != 0 && c.Generation == st.Generation && c.Frame == frame && c.Phase != "" {
			found = true
		}
	}
	if !found {
		t.Error("no player call in script profile", frame, st.Generation)
	}

	if dbg.Active() || pc.ScriptStopped() {
		t.Fatal("stale stop after Play")
	}
}

func TestScriptReloadDuringStop(t *testing.T) {
	p := platformerAuthoringProject(t)
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	doc, err := s.App.Context().Docs.Open("scenes/main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	s.Step()
	pc := s.App.Play()
	d := s.Scripts.Debugger()
	const file = "scripts/player/player.aes"
	abs := filepath.Join(p.Root, file)
	base, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(base, []byte("motionPhase += dt"))
	if at < 0 {
		t.Fatal("fixture changed")
	}
	line := 1 + bytes.Count(base[:at], []byte("\n"))
	d.Toggle(debugger.Position{File: file, Line: line})
	if err := pc.Start(doc); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12 && !pc.ScriptStopped(); i++ {
		pc.Tick(1.0 / 60)
	}
	st := d.Stopped()
	if st == nil {
		t.Fatal("no suspension")
	}
	edit := func(data []byte, broken bool) uint64 {
		if err := os.WriteFile(abs, data, 0644); err != nil {
			t.Fatal(err)
		}
		s.Workspace.Changed([]string{file})
		g, ds := s.Workspace.Build()
		if diag.HasErrors(ds) != broken {
			t.Fatal(ds)
		}
		if err := s.Scripts.Reload(); err != nil {
			t.Fatal(err)
		}
		s.Scripts.last.RunDeferred()
		if d.Generation != st.Generation || d.Stopped() != st {
			t.Fatal("replaced executing generation")
		}
		if text, err := d.Source(st.ID, 0); err != nil || text != string(base) {
			t.Fatal("lost running source", err)
		}
		return g.ID
	}
	edit([]byte("package player\nscript {"), true)
	next := edit(append([]byte("\n"), base...), false)
	if err := d.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
		t.Fatal(err)
	}
	pc.Tick(1.0 / 60)
	s.Scripts.last.RunDeferred()
	if d.Generation != next || !d.Points[0].Bound || d.Points[0].Line != line+1 {
		t.Fatalf("generation %d want %d, point %+v", d.Generation, next, d.Points[0])
	}
	if _, err := d.Source(st.ID, 0); err == nil {
		t.Error("obsolete source still available")
	}
	pc.Stop()
}

func TestScriptRepeatedPlayStop(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			t.Run(lang+"/"+mode, func(t *testing.T) { repeatPlayStop(t, lang, mode) })
		}
	}
}

func repeatPlayStop(t *testing.T, lang, mode string) {
	t.Setenv("AEGO_LANG", lang)
	s, err := Open(platformerAuthoringProject(t), headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if !s.closing {
			s.Close()
		}
	}()
	s.Step()
	pc, dbg := s.App.Play(), s.Scripts.Debugger()
	var previous uint64
	var machines []weak.Pointer[vm.Machine]
	late := 0
	fixture.SampleLifetime(t, 0)
	for i := range 100 {
		if err := pc.StartProject(); err != nil {
			t.Fatal(i, err)
		}
		s.Scripts.SetScriptProfile(2)
		rt := s.Scripts.last
		m := rt.Machine()
		machines = append(machines, weak.Make(m))
		if mode == "input" {
			if err := s.App.Context().Commands.Run("code.pause_script"); err != nil {
				t.Fatal(err)
			}
		} else {
			dbg.Pause()
		}
		for n := 0; n < 4 && !pc.ScriptStopped(); n++ {
			pc.Tick(1.0 / 60)
		}
		st := dbg.Stopped()
		if st == nil || st.ID <= previous || !m.Busy() {
			t.Fatalf("stop %d: %+v", i, st)
		}
		if err := dbg.Resume(previous, debugger.Continue, 0, debugger.Position{}); err == nil {
			t.Fatal("accepted previous stop", previous)
		}
		rt.Defer(func() { late++ })
		previous = st.ID
		switch {
		case i == 99:
			s.Close()
		case mode == "input":
			s.Step()
			bh := theme.Editor().BarHeight
			bw := bh - 4
			codeTestInput(s).click((float32(s.Engine.Metrics().LogicalW)+4*bw+9)/2, bh*1.5)
		default:
			if i%2 == 0 {
				if err := dbg.Resume(st.ID, debugger.Over, 0, debugger.Position{}); err != nil {
					t.Fatal(err)
				}
			}
			pc.Stop()
		}
		rt.RunDeferred()
		if m.Busy() || m.Probe != nil || m.Profile != nil || pc.ScriptStopped() || dbg.Running || dbg.Loaded() || dbg.Active() || !dbg.HasSymbols() || s.Scripts.last != nil || late != 0 {
			t.Fatalf("leftover runtime at cycle %d, waiting %v, late callbacks %d", i, dbg.Waiting(), late)
		}
		if _, err := dbg.Watch(previous, 0, "dt"); err == nil {
			t.Fatal("expired frame")
		}
		if i%25 == 24 {
			fixture.SampleLifetime(t, i+1)
			for j, w := range machines {
				if w.Value() != nil {
					t.Fatal("retained VM", j, "after cycle", i)
				}
			}
			clear(machines)
			machines = machines[:0]
		}
	}
}
