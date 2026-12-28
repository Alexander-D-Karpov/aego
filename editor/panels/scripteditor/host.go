package scripteditor

import (
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/presence"
	"go.akarpov.ru/aego/editor/core/services"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/scriptcomp"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/dock"
)

const (
	Scope         = "code"
	historyMax    = 64
	countsEvery   = 1.0
	refreshEvery  = 1.0
	AutosaveDelay = 1.0
	saveRetry     = 5.0
)

const (
	CommandFindInScripts  = "code.find_in_scripts"
	CommandBack           = "code.back"
	CommandForward        = "code.forward"
	CommandInlineErrors   = "code.inline_errors"
	CommandProblems       = "code.problems"
	CommandGuide          = "code.guide"
	CommandInlayHints     = "code.inlay_hints"
	CommandMinimap        = "code.minimap"
	CommandSplitRight     = "code.split_right"
	CommandSplitDown      = "code.split_down"
	CommandAutosave       = "file.autosave"
	CommandImplementation = "code.implementation"
	CommandRainbow        = "code.rainbow_brackets"
	CommandHighlightBlock = "code.highlight_block"
)

func PanelID(rel string) string {
	return "script:" + rel
}

type spot struct {
	path string
	off  int
}

type Deps struct {
	Settings         *settings.Store
	SettingKeys      settings.ScriptKeys
	DefaultsPreview  func(settings.Key) string
	PrefabCall       pipeline.PrefabCall
	ShowSetting      func(string)
	AssetUsers       func(ids.AssetID)
	AssetID          func(string) ids.AssetID
	ShowDependencies func(ids.AssetID, string)
	ExportHint       func(ids.AssetID) string
	ShowExportAsset  func(ids.AssetID)
	PinWatch         func(string)
	AssetPath        func(ids.AssetID) string
	PrefabID         func(string) ids.AssetID
	Tapes            tapeHost
	PlayRange        func() context.PlayRange
	CreateTest       func(context.PlayTest) (string, error)
	InspectScenario  scenario.Inspect
	Recordings       func(string, [32]byte) ([]scenario.SavedRecording, error)
	RunTests         func(context.TestRequest) error
	StopDebugTest    func()
	Tests            *context.TestRun
	ScenarioCalls    func() *trace.Calls
	ShowCalls        func(file string, line int)
	Docs             services.Documents
	Selection        services.Selection
	Commands         *command.Registry
	Notices          services.Notices
	Nav              services.Navigation
	Problems         services.Problems
	Scripts          context.ScriptHost
	Viewport         *services.Viewport
	Now              func() float64
	Submit           func(func())
	OnMain           func(func())
	// Presence marks the lines the agent changed or will change (11b5b).
	Presence *presence.Model
}

type autosaveMark struct {
	rev uint64
	at  float64
}

type Host struct {
	playDifference    context.PlayPosition
	reviewed          *context.TestReport
	debug             debugView
	lang              *langsvc.Service
	ws                *workspace.Workspace
	d                 Deps
	dock              *edws.Workspace
	panels            map[string]*Panel
	clones            map[string]*Panel
	nextClone         int
	active            *Panel
	pendingNavigation *codeNavigation
	find              *FindPanel
	queue             []func()
	checkAt           float64
	refreshAt         float64
	refreshing        bool
	back              []spot
	fwd               []spot
	live              []context.ScriptProblem
	liveRev           uint64
	liveSnap          *workspace.Snapshot
	replacedAt        uint64
	symSnap           *workspace.Snapshot
	syms              []context.SearchItem
	counts            map[string]int
	countsAt          float64
	edits             map[*document.ScriptDocument]autosaveMark
	zen               string
	Inline            bool
	Hints             bool
	Minimap           bool
	Rainbow           bool
	Block             bool
	Autosave          bool
	Virtual           func(path string) (*document.ScriptDocument, error)
	offDocs           func()
}

func NewHost(lang *langsvc.Service) *Host {
	h := &Host{
		lang:     lang,
		ws:       lang.Workspace(),
		panels:   map[string]*Panel{},
		clones:   map[string]*Panel{},
		counts:   map[string]int{},
		edits:    map[*document.ScriptDocument]autosaveMark{},
		Inline:   true,
		Hints:    true,
		Minimap:  true,
		Rainbow:  true,
		Block:    true,
		Autosave: true,
	}
	h.find = newFindPanel(h)
	h.Virtual = h.virtual
	return h
}

func (h *Host) docs() *document.Manager {
	return h.d.Docs.Documents()
}

func (h *Host) Attach(d Deps, w *edws.Workspace) {
	if h.offDocs != nil {
		h.offDocs()
	}
	h.d, h.dock = d, w
	h.debug = debugView{}
	if src, ok := d.Scripts.(interface{ Debugger() *debugger.Session }); ok {
		h.debug.session = src.Debugger()
	}
	h.offDocs = h.docs().Subscribe(func(ev document.Event) {
		switch ev.Kind {
		case document.EvRenamed:
			h.Renamed(ev.OldPath, ev.Path)
		case document.EvScriptReplaced:
			if doc := h.docs().Script(ev.Path); doc != nil && doc.ID == ev.Doc {
				h.scriptReplaced(doc)
			}
		}
	})
	if err := w.Register(edws.Desc{Panel: h.find, Near: edws.Console, Order: 240}); err != nil {
		h.d.Notices.Notify(context.LevelError, err.Error())
	}
	h.registerCommands()
	h.registerZen()
	for _, rec := range h.docs().FindScriptRecovery() {
		doc, err := h.docs().RestoreScriptRecovery(rec)
		if err != nil {
			h.d.Notices.Notify(context.LevelWarn, err.Error())
			continue
		}
		h.show(doc)
		h.d.Notices.Notify(context.LevelInfo, i18n.Note("editor.scripteditor.restored_unsaved_changes_of_path", "Restored unsaved changes of {path}", i18n.Str("path", doc.Path)))
	}
}

func (h *Host) toggle(v *bool) func() error {
	return func() error {
		*v = !*v
		return nil
	}
}

func (h *Host) registerCommands() {
	hasActive := func() bool { return h.active != nil }
	list := []command.Desc{
		{ID: CommandFindInScripts, Name: "Find in Scripts", Category: "Scripts", Order: 100,
			Shortcut: command.Key(input.KeyF, command.ModPrimary|command.ModShift),
			Run: func() error {
				h.FindInScripts(h.query())
				return nil
			}},
		{ID: CommandBack, Name: "Back", Category: "Scripts", Order: 200,
			Shortcut: command.Key(input.KeyLeft, command.ModPrimary|command.ModAlt),
			Enabled:  func() bool { return len(h.back) > 0 },
			Run: func() error {
				h.Back()
				return nil
			}},
		{ID: CommandForward, Name: "Forward", Category: "Scripts", Order: 210,
			Shortcut: command.Key(input.KeyRight, command.ModPrimary|command.ModAlt),
			Enabled:  func() bool { return len(h.fwd) > 0 },
			Run: func() error {
				h.Forward()
				return nil
			}},
		{ID: CommandImplementation, Name: "Go to Implementation", Category: "Scripts", Order: 220,
			Shortcut: command.Key(input.KeyB, command.ModPrimary|command.ModAlt), Enabled: hasActive,
			Run: func() error {
				p := h.active
				h.queue = append(h.queue, func() {
					if h.owns(p) {
						p.implementation(h.d.Viewport.UI)
					}
				})
				return nil
			}},
		{ID: CommandGuide, Name: "Developer Guide", Category: "Scripts", Icon: "help.book", Order: 310,
			Enabled: func() bool { return h.active != nil && h.d.Nav != nil },
			Run: func() error {
				h.d.Nav.Open(context.DocsAt(h.active.guide(), ""))
				return nil
			}},
		{ID: CommandProblems, Name: "Problems", Category: "Scripts", Order: 300,
			Run: func() error {
				h.d.Nav.Open(context.ProblemsAt(""))
				return nil
			}},
		{ID: CommandSplitRight, Name: "Split Right", Category: "Scripts", Order: 350, Enabled: hasActive,
			Run: func() error {
				h.split(h.active, false)
				return nil
			}},
		{ID: CommandSplitDown, Name: "Split Down", Category: "Scripts", Order: 360, Enabled: hasActive,
			Run: func() error {
				h.split(h.active, true)
				return nil
			}},
		{ID: CommandInlineErrors, Name: "Inline Error Messages", Category: "Scripts", Order: 400,
			Checked: func() bool { return h.Inline }, Run: h.toggle(&h.Inline)},
		{ID: CommandInlayHints, Name: "Parameter Name Hints", Category: "Scripts", Order: 410,
			Checked: func() bool { return h.Hints }, Run: h.toggle(&h.Hints)},
		{ID: CommandMinimap, Name: "Minimap", Category: "Scripts", Order: 420,
			Checked: func() bool { return h.Minimap }, Run: h.toggle(&h.Minimap)},
		{ID: CommandRainbow, Name: "Rainbow Brackets", Category: "Scripts", Order: 430,
			Checked: func() bool { return h.Rainbow }, Run: h.toggle(&h.Rainbow)},
		{ID: CommandHighlightBlock, Name: "Highlight Current Block", Category: "Scripts", Order: 440,
			Checked: func() bool { return h.Block }, Run: h.toggle(&h.Block)},
		{ID: CommandAutosave, Name: "Autosave Scripts", Category: "File", Order: 250,
			Checked: func() bool { return h.Autosave }, Run: h.toggle(&h.Autosave)},
	}
	list = append(list, h.debugCommands()...)
	if h.d.Tapes != nil {
		list = append(list, h.tapeCommands()...)
	}
	if h.d.AssetPath != nil && h.d.AssetUsers != nil {
		list = append(list, command.Desc{ID: "code.asset_references", Name: "Find Asset References at Cursor", Category: "Scripts", Order: 513,
			Enabled: hasActive,
			Run: func() error {
				h.active.navigateAsset(false)
				return nil
			}})
	}
	if h.d.AssetID != nil && h.d.ShowDependencies != nil {
		source := func() ids.AssetID {
			if hasActive() && h.active.assetSource() {
				return h.d.AssetID(h.active.doc.Path)
			}
			return ids.AssetID{}
		}
		list = append(list, command.Desc{ID: CommandDependencies, Name: "File Dependencies", Category: "Scripts", Order: 512, Icon: "panel.references",
			Enabled: func() bool { return !source().IsZero() },
			Run: func() error {
				if id := source(); !id.IsZero() {
					h.d.ShowDependencies(id, "")
				}
				return nil
			}})
	}
	if h.d.ShowExportAsset != nil && h.d.AssetPath != nil {
		list = append(list, command.Desc{ID: CommandExportAsset, Name: "Show Asset in Build Report", Category: "Scripts", Order: 514, Icon: "file.package",
			Enabled: hasActive,
			Run: func() error {
				h.active.navigateAsset(true)
				return nil
			}})
	}
	if h.d.RunTests != nil && h.d.Tests != nil {
		list = append(list, h.resultsCommand())
		list = append(list, h.reportCommands()...)
		if h.d.InspectScenario != nil {
			list = append(list, h.planCommand())
		}
		if h.d.PlayRange != nil && h.d.CreateTest != nil {
			list = append(list, h.historyCommand())
		}
		if h.d.StopDebugTest != nil {
			list = append(list, command.Desc{ID: CommandStopScenario, Name: "Stop Scenario", Category: "Scripts", Order: 517, Icon: "play.stop", Enabled: h.canStopScenario, Run: func() error { h.d.StopDebugTest(); return nil }})
		}
		if h.d.StopDebugTest != nil && h.debug.session != nil {
			if h.d.Recordings != nil && h.d.Submit != nil && h.d.OnMain != nil {
				list = append(list, h.recordingCommand())
			}
			list = append(list,
				command.Desc{ID: CommandDebugScenario, Name: "Debug Scenario", Category: "Scripts", Order: 516, Icon: "play.step", Enabled: func() bool {
					return h.active != nil && context.IsScenario(h.active.doc.Path) && !h.d.Tests.Running && !h.debug.session.Running
				}, Run: func() error { return h.testFile(h.active, CommandDebugScenario) }})
		}
		list = append(list, command.Desc{ID: CommandTestFile, Name: "Run Tests in File", Category: "Scripts", Order: 512, Enabled: func() bool {
			return h.active != nil && (workspace.IsTest(h.active.doc.Path) || context.IsTestFixture(h.active.doc.Path)) && !h.d.Tests.Running
		}, Run: func() error { return h.testFile(h.active, CommandTestFile) }}, command.Desc{ID: CommandProfileScenario, Name: "Profile Scenario", Icon: "anim.record", Category: "Scripts", Order: 514,
			Enabled: func() bool { return h.active != nil && context.IsScenario(h.active.doc.Path) && !h.d.Tests.Running },
			Run:     func() error { return h.testFile(h.active, CommandProfileScenario) }},
			command.Desc{ID: CommandRenderScenario, Name: "Run Scenario with Rendering", Icon: "play.start", Category: "Scripts", Order: 515, Enabled: func() bool { return h.active != nil && context.IsScenario(h.active.doc.Path) && !h.d.Tests.Running }, Run: func() error { return h.testFile(h.active, CommandRenderScenario) }})
	}
	for _, d := range list {
		if err := h.d.Commands.Register(d); err != nil {
			h.d.Notices.Notify(context.LevelError, err.Error())
		}
	}
}

func (h *Host) Open(rel string, line int) {
	h.Goto(context.At(rel, line, 1))
}

func (h *Host) OpenAt(rel string, off int) {
	h.Goto(context.AtOffset(rel, off))
}

func (h *Host) Goto(l context.Location) {
	h.queue = append(h.queue, func() { h.goTo(l, true) })
}

func (h *Host) document(p string) (*document.ScriptDocument, error) {
	if pn := h.panels[p]; pn != nil {
		return pn.doc, nil
	}
	if previewPath(p) {
		return nil, errs.New(errs.EditorDocument, "source snapshot has expired")
	}
	if strings.HasPrefix(p, context.StubPrefix) || strings.HasPrefix(p, context.GoPrefix) {
		if h.Virtual == nil {
			return nil, errs.New(errs.EditorDocument, "library sources are not available")
		}
		return h.Virtual(p)
	}
	return h.docs().OpenScript(document.Clean(p))
}

func (h *Host) goTo(l context.Location, record bool) {
	if h.dock == nil {
		return
	}
	d, err := h.document(l.Path)
	if err != nil {
		h.d.Notices.Notify(context.LevelError, err.Error())
		return
	}
	if record {
		h.mark()
	}
	p := h.show(d)
	h.dock.Focus(p.ID())
	c := d.Code
	p.restoreSel()
	jump := true
	switch {
	case l.Offset >= 0:
		c.SetCursor(l.Offset, false)
	case l.Target == context.TargetSourceField && l.Line > 0:
		start, end := c.LineStart(l.Line-1), c.LineEnd(l.Line-1)
		c.SetCursor(start+min(max(l.Col-1, 0), end-start), false)
	case l.Line > 0:
		c.SetCursor(c.Offset(l.Line-1, max(l.Col-1, 0)), false)
	default:
		jump = false
	}
	p.saveSel()
	p.wantFocus = true
	if jump {
		p.reveal = true
		p.flashLine, p.flashAt = c.Line(c.Cursor()), h.d.Now()
	}
	h.active = p
}

// Follow shows a script at a line for follow mode: it scrolls there without moving the caret or taking the keyboard.
func (h *Host) Follow(rel string, line int) {
	if h.dock == nil {
		return
	}
	d, err := h.document(rel)
	if err != nil {
		return
	}
	p := h.show(d)
	p.followLine = max(line, 1)
	h.active = p
}

// Text is an open script's text, for follow mode to find where an edit goes.
func (h *Host) Text(rel string) (string, bool) {
	d := h.docs().Script(rel)
	if d == nil {
		return "", false
	}
	return string(d.Code.Bytes()), true
}

func (h *Host) byID(id string) *Panel {
	if p := h.clones[id]; p != nil {
		return p
	}
	for _, p := range h.panels {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

func (h *Host) query() string {
	if h.owns(h.active) {
		return h.active.selectionQuery()
	}
	return ""
}

func (h *Host) owns(p *Panel) bool {
	return p != nil && (h.panels[p.doc.Path] == p || h.clones[p.ID()] == p)
}

func (h *Host) current() (spot, bool) {
	p := h.active
	if !h.owns(p) {
		return spot{}, false
	}
	return spot{path: p.doc.Path, off: p.cursor()}, true
}

func (h *Host) mark() {
	s, ok := h.current()
	if !ok {
		return
	}
	if n := len(h.back); n > 0 && h.back[n-1] == s {
		return
	}
	h.back = append(h.back, s)
	if len(h.back) > historyMax {
		h.back = append(h.back[:0], h.back[1:]...)
	}
	h.fwd = h.fwd[:0]
}

func (h *Host) step(from, to *[]spot) {
	n := len(*from)
	if n == 0 {
		return
	}
	s := (*from)[n-1]
	*from = (*from)[:n-1]
	if cur, ok := h.current(); ok {
		*to = append(*to, cur)
	}
	h.goTo(context.AtOffset(s.path, s.off), false)
}

func (h *Host) Back() {
	h.queue = append(h.queue, func() { h.step(&h.back, &h.fwd) })
}

func (h *Host) Forward() {
	h.queue = append(h.queue, func() { h.step(&h.fwd, &h.back) })
}

func (h *Host) show(d *document.ScriptDocument) *Panel {
	if p := h.panels[d.Path]; p != nil {
		h.dock.Show(p.ID())
		return p
	}
	p := newPanel(h, d)
	if err := h.dock.Register(edws.Desc{Panel: p, Hidden: true}); err != nil {
		h.d.Notices.Notify(context.LevelError, err.Error())
		p.dispose()
		return p
	}
	h.panels[d.Path] = p
	if target := h.docTarget(p); target != 0 {
		h.dock.Tree.DockPanel(p.ID(), target, dock.SideCenter)
	}
	h.dock.Show(p.ID())
	return p
}

// docTarget is where a new script tab goes: next to open scripts, else the Scene or Game View, else the largest area.
func (h *Host) docTarget(p *Panel) dock.NodeID {
	t := h.dock.Tree
	best, area := dock.NodeID(0), float32(-1)
	for _, o := range h.panels {
		if o == p {
			continue
		}
		if id := t.FindPanel(o.ID()); id != 0 {
			if n, ok := t.Node(id); ok && n.Rect.W*n.Rect.H > area {
				best, area = id, n.Rect.W*n.Rect.H
			}
		}
	}
	if large := t.Largest(); best != 0 && large != 0 {
		if n, ok := t.Node(large); ok && area*2 >= n.Rect.W*n.Rect.H {
			return best
		}
	}
	for _, id := range []string{edws.Scene, edws.Game} {
		if n := t.FindPanel(id); n != 0 {
			return n
		}
	}
	return t.Largest()
}

func (h *Host) split(p *Panel, down bool) {
	if p == nil {
		return
	}
	h.queue = append(h.queue, func() {
		if !h.owns(p) {
			return
		}
		h.nextClone++
		c := newPanel(h, p.doc)
		c.clone, c.idx = true, h.nextClone
		c.fid = core.IDSeq(core.IDOf("code.split"), c.idx)
		c.own, c.ownRev, c.ownSet = p.own, p.ownRev, p.ownSet
		c.scrollY = p.scrollY
		if err := h.dock.Register(edws.Desc{Panel: c, Hidden: true}); err != nil {
			h.d.Notices.Notify(context.LevelError, err.Error())
			c.dispose()
			return
		}
		h.clones[c.ID()] = c
		side := dock.SideRight
		if down {
			side = dock.SideBottom
		}
		h.dock.Tree.DockPanel(c.ID(), h.dock.Tree.FindPanel(p.ID()), side)
		h.dock.Focus(c.ID())
		c.wantFocus = true
	})
}

// Close predicates bind the panel and journal on the owner thread, not external disk writes; Save may advance its checkpoint.
func (h *Host) codeCloseGuard(p *Panel) (func() bool, func() bool) {
	if h == nil || p == nil || p.clone || p.doc == nil || p.doc.Code == nil || h.d.Docs == nil {
		return nil, nil
	}
	manager, d := h.docs(), p.doc
	if manager == nil {
		return nil, nil
	}
	managerState := manager.GuardScriptCloseDecision(d)
	if managerState == nil {
		return nil, nil
	}
	id, path, journal, revision := d.ID, d.Path, d.Code, d.Code.Rev()
	undo, redo, volatile := journal.CanUndo(), journal.CanRedo(), journal.HasVolatileHistory()
	savedEdits, dirty, readOnly, conflict, onDisk, explicitSave := d.SavedEdits, journal.Dirty(), d.ReadOnly, d.Conflict, d.OnDisk, d.ExplicitSave
	work := func() bool {
		return h.d.Docs != nil && h.docs() == manager && manager.Script(path) == d && h.panels[path] == p &&
			p.doc == d && d.ID == id && d.Path == path && d.Code == journal && journal.Rev() == revision &&
			journal.CanUndo() == undo && journal.CanRedo() == redo && journal.HasVolatileHistory() == volatile
	}
	state := func() bool {
		return work() && managerState() && work() && d.SavedEdits == savedEdits && journal.Dirty() == dirty && d.ReadOnly == readOnly &&
			d.Conflict == conflict && d.OnDisk == onDisk && d.ExplicitSave == explicitSave
	}
	if !state() {
		return nil, nil
	}
	return work, state
}

func (h *Host) requestClose(p *Panel) {
	h.queue = append(h.queue, func() {
		if p.clone || p.doc.ReadOnly || !p.doc.Dirty() {
			h.close(p)
			return
		}
		work, unchanged := h.codeCloseGuard(p)
		changed := func() {
			h.d.Notices.Notify(context.LevelWarn, i18n.Tr("editor.document.history_close_changed", "The document changed while confirming. Review it before closing."))
		}
		if unchanged == nil {
			changed()
			return
		}
		d, journal, savedEdits := p.doc, p.doc.Code, p.doc.SavedEdits
		// A deferred workspace close may run after another edit.
		closeWhenCurrent := func() {
			_, after := h.codeCloseGuard(p)
			if after == nil || d.Dirty() {
				changed()
				return
			}
			h.queue = append(h.queue, func() {
				if !after() || d.Dirty() {
					changed()
					return
				}
				h.close(p)
			})
		}
		answered := false
		h.d.Notices.Ask(context.Question{
			Title:   i18n.Tr("editor.scripteditor.unsaved_script", "Unsaved script"),
			Message: i18n.Tr("editor.scripteditor.path_has_unsaved_changes", "{path} has unsaved changes.", i18n.Str("path", p.doc.Path)),
			Buttons: []string{i18n.Tr("editor.scripteditor.save", "Save"), i18n.Tr("editor.scripteditor.discard", "Discard"), i18n.Tr("editor.scripteditor.cancel", "Cancel")},
			Then: func(choice int) {
				if answered {
					return
				}
				answered = true
				if choice != 0 && choice != 1 {
					return
				}
				if !unchanged() {
					changed()
					return
				}
				switch choice {
				case 0:
					if err := h.docs().SaveScript(d); err != nil {
						h.d.Notices.Notify(context.LevelError, err.Error())
						return
					}
					if !work() || d.Dirty() || d.SavedEdits != savedEdits+1 {
						changed()
						return
					}
					closeWhenCurrent()
				case 1:
					if err := h.docs().DiscardScript(d); err != nil {
						h.d.Notices.Notify(context.LevelError, err.Error())
						return
					}
					if d.Code == journal || d.Dirty() || d.Code.CanUndo() || d.Code.CanRedo() {
						changed()
						return
					}
					closeWhenCurrent()
				}
			},
		})
	})
}

func (h *Host) drop(p *Panel) {
	h.dock.Unregister(p.ID())
	p.dispose()
	if h.active == p {
		h.active = nil
	}
}

func (h *Host) close(p *Panel) {
	if p.clone {
		if h.clones[p.ID()] == p {
			delete(h.clones, p.ID())
			h.drop(p)
		}
		return
	}
	if h.panels[p.doc.Path] != p {
		return
	}
	for id, c := range h.clones {
		if c.doc == p.doc {
			delete(h.clones, id)
			h.drop(c)
		}
	}
	if p.doc.Path == replayPreview {
		h.reviewed = nil
	}
	delete(h.panels, p.doc.Path)
	delete(h.edits, p.doc)
	h.drop(p)
	if !p.doc.ReadOnly {
		h.docs().CloseScript(p.doc)
		h.ws.ClearOverlay(p.doc.Path)
		h.lang.Invalidate()
	}
	if len(h.panels) == 0 {
		h.live, h.liveSnap = nil, nil
		h.liveRev++
	}
}

func (h *Host) eachView(d *document.ScriptDocument, fn func(*Panel)) {
	if p := h.panels[d.Path]; p != nil && p.doc == d {
		fn(p)
	}
	for _, c := range h.clones {
		if c.doc == d {
			fn(c)
		}
	}
}

// Invalidate all views on the owner thread when another tab replaces the shared Code journal.
func (h *Host) scriptReplaced(d *document.ScriptDocument) {
	// Replace All can leave a working overlay without opening a Code panel.
	_, known := h.ws.FileID(d.Path)
	seen, language := false, known || strings.HasSuffix(d.Path, workspace.Ext)
	h.eachView(d, func(p *Panel) {
		seen = true
		language = language || !p.foreignSource()
		p.resync()
		p.ownSet = false
	})
	delete(h.edits, d)
	if language {
		if seen {
			h.ws.SetOverlay(d.Path, d.Code.Bytes())
		} else {
			// A clean document with no Code view no longer needs an overlay; keeping one would mask subsequent file-watcher updates.
			h.ws.ClearOverlay(d.Path)
			if d.OnDisk {
				h.ws.Changed([]string{d.Path})
			} else {
				h.ws.Removed([]string{d.Path})
			}
		}
		h.replacedAt = h.ws.Version()
		h.lang.Invalidate()
		h.find.sourceReplaced()
		// Every language snapshot describes the workspace, not just the panel's own file.
		invalidate := func(p *Panel) {
			if p.doc == d || p.foreignSource() {
				return
			}
			conflict := p.conflict
			p.resync()
			p.conflict = conflict
		}
		for _, p := range h.panels {
			invalidate(p)
		}
		for _, p := range h.clones {
			invalidate(p)
		}
		if h.liveSnap != nil {
			h.live, h.liveSnap = nil, nil
			h.liveRev++
		}
	}
}

func (h *Host) Tick(now float64) {
	if h.dock == nil {
		return
	}
	q := h.queue
	h.queue = nil
	for _, fn := range q {
		fn()
	}
	h.followStop()
	if n := h.pendingNavigation; n != nil {
		switch {
		case !n.current(h):
			h.cancelNavigation()
		case now-n.start > 10:
			h.cancelNavigation()
			n.panel.flash(now, analyzing())
		}
	}
	h.find.tick(now)
	h.refreshCounts(now)
	h.refresh(now)
	h.autosave(now)
	if now < h.checkAt {
		return
	}
	h.checkAt = now + 1
	reloaded, conflicts := h.docs().CheckExternalScripts()
	for _, d := range reloaded {
		h.eachView(d, func(p *Panel) { p.resync() })
		h.d.Notices.Notify(context.LevelInfo, i18n.Note("editor.scripteditor.reloaded_path", "Reloaded {path}", i18n.Str("path", d.Path)))
	}
	for _, d := range conflicts {
		h.eachView(d, func(p *Panel) { p.conflict = true })
	}
}

// Refreshing reports whether the language workspace refresh is still in flight, including its queued main-thread completion.
func (h *Host) Refreshing() bool {
	return h.refreshing
}

func (h *Host) refresh(now float64) {
	if h.refreshing || now < h.refreshAt {
		return
	}
	h.refreshAt = now + refreshEvery
	if s := h.lang.Latest(); s != nil && s.Gen == h.ws.Version() {
		return
	}
	h.refreshing = true
	h.d.Submit(func() {
		h.lang.Refresh()
		h.d.OnMain(func() { h.refreshing = false })
	})
}

func (h *Host) buildStatus() (string, bool) {
	if h.d.Scripts == nil {
		return "", false
	}
	gen, failed := h.d.Scripts.Status()
	n := 0
	ps, _ := h.d.Scripts.Problems()
	for _, pr := range ps {
		if pr.Error {
			n++
		}
	}
	switch {
	case n > 0:
		return i18n.Tr("editor.scripteditor.scripts_n_build_errors_problems", "Scripts: {n} build errors · Problems", i18n.Str("n", strconv.Itoa(n))), true
	case failed:
		return i18n.Tr("editor.scripteditor.latest_build_failed", "Scripts: the latest build failed · Problems"), true
	}
	return i18n.Tr("editor.scripteditor.scripts_build_formatuint_ok", "Scripts: build {formatuint} · ok", i18n.Str("formatuint", strconv.FormatUint(gen, 10))), false
}

func (h *Host) ensure() {
	// Ordinary edits retain their asynchronous refresh behavior. A workspace query must not, however, return a snapshot from before a replacement.
	if snap := h.lang.Latest(); snap == nil || snap.Gen < h.replacedAt {
		h.lang.Refresh()
	}
}

func (h *Host) blocked(d *document.ScriptDocument) bool {
	p := h.panels[d.Path]
	return d.ReadOnly || d.ExplicitSave || d.Conflict || (p != nil && p.conflict)
}

func (h *Host) saveDoc(d *document.ScriptDocument, now float64) bool {
	if err := h.docs().SaveScript(d); err != nil {
		h.d.Notices.Notify(context.LevelError, i18n.Note("editor.scripteditor.autosave_failed_error", "autosave failed: {error}", i18n.Str("error", err.Error())))
		h.edits[d] = autosaveMark{rev: d.Code.Rev(), at: now + saveRetry}
		return false
	}
	delete(h.edits, d)
	return true
}

func (h *Host) autosave(now float64) {
	if !h.Autosave {
		return
	}
	for _, d := range h.docs().Scripts() {
		if !d.Dirty() || h.blocked(d) {
			delete(h.edits, d)
			continue
		}
		rev := d.Code.Rev()
		m, ok := h.edits[d]
		if !ok || m.rev != rev {
			h.edits[d] = autosaveMark{rev: rev, at: now}
			continue
		}
		if now-m.at >= AutosaveDelay {
			h.saveDoc(d, now)
		}
	}
}

func (h *Host) FlushAutosave() int {
	if h.dock == nil || !h.Autosave {
		return 0
	}
	now, n := h.d.Now(), 0
	for _, d := range h.docs().Scripts() {
		if d.Dirty() && !h.blocked(d) && h.saveDoc(d, now) {
			n++
		}
	}
	return n
}

func (h *Host) Caret(id string) (int, int, bool) {
	p := h.byID(id)
	if p == nil {
		return 0, 0, false
	}
	l, c := p.doc.Code.LineCol(p.cursor())
	return l + 1, c + 1, true
}

func (h *Host) setLive(snap *workspace.Snapshot) {
	if snap == nil || snap == h.liveSnap || (h.liveSnap != nil && snap.Gen < h.liveSnap.Gen) {
		return
	}
	h.liveSnap = snap
	h.live = h.live[:0]
	sm := snap.Sources
	for _, d := range snap.Diagnostics {
		if d.Severity == diag.Info || !d.Primary.Valid() {
			continue
		}
		line, col := sm.LineCol(d.Primary.File, d.Primary.Start)
		h.live = append(h.live, context.ScriptProblem{
			Package: snap.Packages[d.Primary.File],
			Path:    sm.Path(d.Primary.File),
			Line:    line,
			Col:     col,
			Code:    d.Code,
			Error:   d.Severity == diag.Error,
			Message: d.Message,
			Help:    diag.HelpText(d.Code),
		})
	}
	h.liveRev++
}

func (h *Host) LiveProblems() ([]context.ScriptProblem, uint64) {
	if len(h.panels) == 0 || h.liveSnap == nil {
		return nil, 0
	}
	return h.live, h.liveRev
}

func (h *Host) toContext(l langsvc.Location, snap *workspace.Snapshot) context.Location {
	if p := h.panels[l.Path]; p != nil && snap != nil && p.snap == snap {
		if s, _, ok := p.doc.Code.MapSpan(p.snapRev, int(l.Span.Start), int(l.Span.End)); ok {
			return context.AtOffset(l.Path, s)
		}
	}
	if snap != nil && l.Span.Valid() {
		line, col := snap.Sources.LineCol(l.Span.File, l.Span.Start)
		return context.At(l.Path, line, col)
	}
	return context.AtOffset(l.Path, int(l.Span.Start))
}

func (h *Host) Declaration(typeName, field string) (context.Location, bool) {
	h.ensure()
	l, ok := h.lang.ScriptDeclaration(typeName, field)
	if !ok {
		return context.Location{}, false
	}
	return h.toContext(l, h.lang.Latest()), true
}

func (h *Host) FindUsages(typeName, field string) {
	h.ensure()
	locs, snap := h.lang.ScriptUsages(typeName, field)
	title := typeName[strings.LastIndexByte(typeName, '.')+1:]
	if field != "" {
		title += "." + field
	}
	h.showUsages(title, locs, snap)
}

func (h *Host) showUsages(title string, locs []langsvc.Location, snap *workspace.Snapshot) {
	var ms []workspace.Match
	if snap != nil {
		sm := snap.Sources
		for _, l := range locs {
			line, col := sm.LineCol(l.Span.File, l.Span.Start)
			ls := sm.Offset(l.Span.File, line, 1)
			ms = append(ms, workspace.Match{
				Path:   l.Path,
				Line:   line,
				Col:    col,
				Offset: int(l.Span.Start - ls),
				Len:    int(l.Span.Len()),
				Text:   sm.Line(l.Span.File, line),
			})
		}
	}
	h.find.showUsages(i18n.Tr("editor.scripteditor.usages_of", "Usages of {name}", i18n.Str("name", title)), ms)
	h.dock.Show(FindID)
}

func (h *Host) FindInScripts(q string) {
	h.find.start(q)
	h.dock.Show(FindID)
}

func (h *Host) Symbols() []context.SearchItem {
	h.ensure()
	snap := h.lang.Latest()
	if snap == nil || snap == h.symSnap {
		return h.syms
	}
	h.symSnap = snap
	h.syms = h.syms[:0]
	for _, s := range h.lang.WorkspaceSymbols() {
		detail := s.Path
		if s.Container != "" {
			detail = s.Container + " · " + s.Path
		}
		h.syms = append(h.syms, context.SearchItem{
			Label:  s.Name,
			Detail: detail,
			Kind:   s.Kind.String(),
			Loc:    context.At(s.Path, s.Line, s.Col),
		})
	}
	return h.syms
}

func (h *Host) refreshCounts(now float64) {
	if now < h.countsAt {
		return
	}
	h.countsAt = now + countsEvery
	clear(h.counts)
	for _, d := range h.docs().Docs() {
		scene.Store[scriptcomp.ScriptComponent](d.Scene()).EachAll(func(_ scene.NodeHandle, sc *scriptcomp.ScriptComponent) {
			for i := range sc.Attachments {
				h.counts[sc.Attachments[i].TypeName]++
			}
		})
	}
}

func attached(d *document.SceneDocument, full string) []ids.NodeID {
	s := d.Scene()
	var out []ids.NodeID
	scene.Store[scriptcomp.ScriptComponent](s).EachAll(func(n scene.NodeHandle, sc *scriptcomp.ScriptComponent) {
		if sc.Index(full) >= 0 && s.IsAlive(n) {
			out = append(out, s.ID(n))
		}
	})
	return out
}

func (h *Host) selectAttached(full string) {
	docs := h.docs()
	var target *document.SceneDocument
	var nodes []ids.NodeID
	if d := docs.Edit(); d != nil {
		if n := attached(d, full); len(n) > 0 {
			target, nodes = d, n
		}
	}
	if target == nil {
		for _, d := range docs.Docs() {
			if n := attached(d, full); len(n) > 0 {
				target, nodes = d, n
				break
			}
		}
	}
	if target == nil {
		h.d.Notices.Notify(context.LevelInfo, i18n.Note("editor.scripteditor.no_open_scene_uses_full", "No open scene uses {full}", i18n.Str("full", full)))
		return
	}
	docs.SetActive(target.ID)
	h.d.Selection.Select(nodes...)
	h.dock.Show(edws.Hierarchy)
}

func (h *Host) Renamed(oldRel, newRel string) {
	if h.debug.session != nil {
		h.debug.session.Rename(oldRel, newRel)
	}
	moved := func(p string) (string, bool) {
		switch {
		case p == oldRel:
			return newRel, true
		case p == oldRel+".meta":
			return newRel + ".meta", true
		case strings.HasPrefix(p, oldRel+"/"):
			return newRel + strings.TrimPrefix(p, oldRel), true
		}
		return "", false
	}
	type move struct {
		from, to string
		p        *Panel
	}
	var list []move
	for path, pn := range h.panels {
		if np, ok := moved(path); ok {
			list = append(list, move{path, np, pn})
		}
	}
	var listViews []*Panel
	for _, mv := range list {
		delete(h.panels, mv.from)
		h.panels[mv.to] = mv.p
		h.ws.ClearOverlay(mv.from)
		h.eachView(mv.p.doc, func(p *Panel) { listViews = append(listViews, p) })
	}
	for _, view := range listViews {
		old := view.ID()
		view.pid = ""
		if err := h.dock.RekeyPanel(old); err != nil {
			view.pid = old
			h.d.Notices.Notify(context.LevelError, err.Error())
		} else if view.clone {
			delete(h.clones, old)
			h.clones[view.ID()] = view
		}
		view.resync()
	}
	for _, s := range [][]spot{h.back, h.fwd} {
		for i := range s {
			if np, ok := moved(s[i].path); ok {
				s[i].path = np
			}
		}
	}
	if len(list) > 0 {
		h.lang.Invalidate()
	}
}

func (h *Host) GotoSymbol(stub, symbol string) {
	h.queue = append(h.queue, func() {
		h.ensure()
		line := 1
		if st, ok := h.lang.Stub(stub); ok {
			if l, ok := st.Lines[symbol]; ok {
				line = l + 1
			}
		}
		h.goTo(context.At(stub, line, 1), true)
	})
}
