//go:build aego_editor

package docsession

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/editor/core/history/commands"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/core/selection"
	"go.akarpov.ru/aego/editor/core/shape"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/scene/scriptcomp"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/dnd"
)

const (
	MaxNodes  = 10_000
	ScenePath = "try.aescene"
	// Limits apply to string-list bridge edits, not to existing scene files.
	MaxStringListItems = 64
	MaxStringBytes     = 4096
	MaxStringListBytes = 16 << 10
)

const channel log.Channel = "docs"

type Options struct {
	Engine    *engine.Engine
	Renderer  *render.Renderer
	Loader    *loader.Loader
	Types     *scene.Types
	Sections  *module.Sections
	Scripts   context.ScriptHost
	UI        *core.Context
	Clipboard context.DataClipboard
	Log       *log.Logger
	OnChange  func(text []byte)
	// BeforeStart can isolate run-local services when a Try scene is restarted.
	BeforeStart func()
	AfterStart  func()
	Bare        bool
}

type State struct {
	Loaded   bool   `json:"loaded"`
	Running  bool   `json:"running"`
	Paused   bool   `json:"paused"`
	Held     bool   `json:"held"`
	Frames   uint64 `json:"frames"`
	Restarts int    `json:"restarts"`
	Nodes    int    `json:"nodes"`
	CanUndo  bool   `json:"canUndo"`
	CanRedo  bool   `json:"canRedo"`
}

type Session struct {
	opt           Options
	ctx           *context.Editor
	edit          *document.Manager
	doc           *document.SceneDocument
	run           *document.SceneDocument
	sel           *selection.Service
	play          *play.Controller
	origin        []byte
	text          []byte
	pick          string
	pendingFields []mutate.Op
	rebuild       bool
	dirty         bool
	want          bool
	restarts      int
	scratch       []ids.NodeID
}

func New(opt Options) *Session {
	if opt.Log == nil {
		opt.Log = log.Nop()
	}
	s := &Session{opt: opt, sel: selection.New()}
	s.edit = s.manager()
	s.ctx = &context.Editor{
		Engine:    opt.Engine,
		Renderer:  opt.Renderer,
		Loader:    opt.Loader,
		Types:     opt.Types,
		Docs:      s.manager(),
		Selection: s.sel,
		Commands:  command.New(),
		UI:        opt.UI,
		DnD:       &dnd.State{},
		Clipboard: opt.Clipboard,
		Log:       opt.Log.With(channel),
		Settings:  context.DefaultSettings(),
		Scripts:   opt.Scripts,
		Collapsed: map[string]bool{},
		Shapes:    shape.NewRegistry(),
		Sections:  opt.Sections,
		Problems:  problems.New(),
	}
	s.play = play.New(s.ctx)
	s.ctx.Play = s.play
	return s
}

func (s *Session) manager() *document.Manager {
	opt := document.Options{Types: s.opt.Types, Log: s.opt.Log}
	if s.opt.Loader != nil {
		opt.Resolver = s.opt.Loader
	}
	return document.NewManager(opt)
}

func (s *Session) Bare() bool {
	return s.opt.Bare
}

func (s *Session) Editor() *context.Editor {
	return s.ctx
}

func (s *Session) Controller() *play.Controller {
	return s.play
}

func (s *Session) Text() []byte {
	if s.dirty && s.doc != nil && !s.doc.History.InTransaction() {
		return sceneio.Save(s.doc.Scene())
	}
	return s.text
}

func (s *Session) parse(data []byte) (*scene.Scene, error) {
	if s.opt.Loader == nil {
		return nil, errs.New(errs.EditorDocument, "the docs session has no asset loader")
	}
	sc, rep, err := sceneio.Load(data, ScenePath, s.opt.Types, s.opt.Loader, sceneio.LoadOptions{KeepIDs: true})
	if err != nil {
		return nil, err
	}
	for _, w := range rep.Warnings {
		s.ctx.Notify(context.LevelWarn, fmt.Sprintf("%s:%d: %s", ScenePath, w.Pos.Line, w.Msg))
	}
	for _, u := range rep.Unknown {
		s.ctx.Notify(context.LevelWarn, i18n.Note("editor.docsession.component_u_is_not_available", "component {u} is not available in the docs runtime", i18n.Str("u", u)))
	}
	return sc, nil
}

func (s *Session) Load(data []byte, pick string) error {
	return s.LoadSnapshot(data, nil, pick)
}

// LoadSnapshot restores edits when revisiting a demo and keeps the authored scene as the Reset target.
func (s *Session) LoadSnapshot(origin, edited []byte, pick string) error {
	data := origin
	if len(edited) != 0 {
		data = edited
	}
	sc, err := s.parse(data)
	if err != nil {
		return err
	}
	s.origin, s.pick, s.restarts = bytes.Clone(origin), pick, 0
	s.install(sc)
	s.want = true
	return s.start()
}

func (s *Session) Reset() error {
	if s.origin == nil {
		return errs.New(errs.EditorDocument, "no scene is loaded")
	}
	sc, err := s.parse(s.origin)
	if err != nil {
		return err
	}
	s.install(sc)
	s.want = true
	return s.start()
}

func (s *Session) install(sc *scene.Scene) {
	s.play.Stop()
	if s.doc != nil {
		s.doc.History.OnPublish(nil)
	}
	s.edit = s.manager()
	s.doc = s.edit.New(ScenePath, sc)
	s.ctx.Docs = s.manager()
	s.run = s.ctx.Docs.New(ScenePath, sc)
	s.doc.History.OnPublish(s.edited)
	s.pendingFields, s.rebuild = nil, false
	s.dirty = false
	s.text = sceneio.Save(sc)
	s.sel.Set()
	if n, ok := s.find(s.pick); ok {
		s.Select(n)
	}
	s.emit()
}

func (s *Session) component(full string) (*schema.TypeDescriptor, bool) {
	if full == "" {
		return nil, false
	}
	for _, td := range s.opt.Types.Schema().Components() {
		if td.FullName == full {
			return td, true
		}
	}
	return nil, false
}

func (s *Session) find(full string) (ids.NodeID, bool) {
	sc := s.doc.Scene()
	order := sc.PreOrder()
	if td, ok := s.component(full); ok {
		for _, h := range order {
			if _, has := sc.GetByType(h, td.ID); has {
				return sc.ID(h), true
			}
		}
	}
	for _, h := range order {
		if h != sc.Root() {
			return sc.ID(h), true
		}
	}
	return ids.NodeID{}, false
}

func (s *Session) emit() {
	if s.opt.OnChange != nil {
		s.opt.OnChange(s.text)
	}
}

func (s *Session) start() error {
	if s.run == nil {
		return errs.New(errs.EditorDocument, "no scene is loaded")
	}
	if s.opt.BeforeStart != nil {
		s.opt.BeforeStart()
	}
	if err := s.play.Start(s.run); err != nil {
		s.ctx.Notify(context.LevelError, err.Error())
		return err
	}
	if s.opt.AfterStart != nil {
		s.opt.AfterStart()
	}
	return nil
}

func (s *Session) restart() error {
	paused := s.play.State() == play.Paused
	if err := s.start(); err != nil {
		return err
	}
	if paused {
		s.play.Pause()
	}
	s.restarts++
	return nil
}

// Restart replays the current authoring document and preserves its edit history.
func (s *Session) Restart() error {
	if s.doc == nil || s.doc.History.InTransaction() {
		return errs.New(errs.EditorDocument, "finish editing the current document before restarting")
	}
	if s.dirty {
		s.text = sceneio.Save(s.doc.Scene())
		s.emit()
		s.dirty = false
	}
	s.pendingFields, s.rebuild = nil, false
	s.want = true
	return s.restart()
}

func (s *Session) TogglePause() {
	if s.play.State() == play.Stopped {
		s.want = true
		s.start()
		return
	}
	s.play.Pause()
}

func (s *Session) prune() {
	if s.doc == nil {
		return
	}
	sc := s.doc.Scene()
	s.sel.Prune(s.doc.ID, func(id ids.NodeID) bool {
		h := sc.Handle(id)
		return !h.IsZero() && sc.IsAlive(h)
	})
}

func (s *Session) Undo() error {
	if s.doc == nil {
		return nil
	}
	err := s.doc.History.Undo()
	s.prune()
	return err
}

func (s *Session) Redo() error {
	if s.doc == nil {
		return nil
	}
	err := s.doc.History.Redo()
	s.prune()
	return err
}

func (s *Session) Set(component, field string, v float64) error {
	return s.set(component, field, func(fd *schema.FieldDescriptor) (schema.Value, error) {
		val := schema.Value{Kind: fd.Kind}
		switch fd.Kind {
		case schema.KindFloat32, schema.KindFloat64:
			val.F = v
		case schema.KindInt32, schema.KindInt64, schema.KindBool, schema.KindEnum:
			if math.Trunc(v) != v || math.Abs(v) > 1<<53-1 || (fd.Kind == schema.KindInt32 && (v < math.MinInt32 || v > math.MaxInt32)) || (fd.Kind == schema.KindBool && v != 0 && v != 1) {
				return schema.Value{}, errs.New(errs.EditorCommand, "integer value out of range, use decimal text for a 64-bit integer")
			}
			val.I = int64(v)
		default:
			return schema.Value{}, errs.New(errs.EditorCommand, field+" is not a number field")
		}
		return val, nil
	})
}

// SetCoordinates applies a vector, linear RGBA color or rectangle as one Inspector edit.
func (s *Session) SetCoordinates(component, field string, coords []float32) error {
	return s.set(component, field, func(fd *schema.FieldDescriptor) (schema.Value, error) {
		switch {
		case fd.Kind == schema.KindVec2 && len(coords) == 2:
			return schema.Vec2(mathx.V2(coords[0], coords[1])), nil
		case fd.Kind == schema.KindVec3 && len(coords) == 3:
			return schema.Vec3(mathx.V3(coords[0], coords[1], coords[2])), nil
		case fd.Kind == schema.KindVec4 && len(coords) == 4:
			return schema.Vec4(mathx.V4(coords[0], coords[1], coords[2], coords[3])), nil
		case fd.Kind == schema.KindColor && len(coords) == 4:
			return schema.Color(mathx.Color{R: coords[0], G: coords[1], B: coords[2], A: coords[3]}), nil
		case fd.Kind == schema.KindRect && len(coords) == 4:
			return schema.Rect(mathx.Rect{X: coords[0], Y: coords[1], W: coords[2], H: coords[3]}), nil
		}
		return schema.Value{}, errs.New(errs.EditorCommand, "numeric array does not match "+field)
	})
}

func (s *Session) SetBool(component, field string, v bool) error {
	return s.set(component, field, func(fd *schema.FieldDescriptor) (schema.Value, error) {
		if fd.Kind != schema.KindBool {
			return schema.Value{}, errs.New(errs.EditorCommand, field+" is not a boolean field")
		}
		return schema.Bool(v), nil
	})
}

// SetRect commits all four coordinates as a single Inspector edit.
func (s *Session) SetRect(component, field string, r mathx.Rect) error {
	return s.set(component, field, func(fd *schema.FieldDescriptor) (schema.Value, error) {
		if fd.Kind != schema.KindRect {
			return schema.Value{}, errs.New(errs.EditorCommand, field+" is not a rectangle field")
		}
		return schema.Rect(r), nil
	})
}

// SetString routes string edits through the same property history as the UI.
func (s *Session) SetString(component, field, value string) error {
	return s.set(component, field, func(fd *schema.FieldDescriptor) (schema.Value, error) {
		if fd.Kind == schema.KindAssetRef {
			if value == "" {
				return schema.Asset(ids.AssetID{}), nil
			}
			id, err := ids.ParseAssetID(value)
			if err != nil || (!id.IsZero() && !context.PreparedAssetMatches(s.opt.Loader, fd.AssetKind, id)) {
				return schema.Value{}, errs.New(errs.EditorCommand, field+" requires a compatible prepared asset")
			}
			return schema.Asset(id), nil
		}
		if fd.Kind == schema.KindNodeRef {
			if value == "" {
				return schema.Node(ids.NodeID{}), nil
			}
			id, err := ids.ParseNodeID(value)
			if err != nil || (!id.IsZero() && s.doc.Scene().Handle(id).IsZero()) {
				return schema.Value{}, errs.New(errs.EditorCommand, field+" requires a node in this scene")
			}
			return schema.Node(id), nil
		}
		if fd.Kind == schema.KindInt64 {
			i, err := strconv.ParseInt(value, 10, 64)
			return schema.Int64(i), err
		}
		if fd.Kind != schema.KindString {
			return schema.Value{}, errs.New(errs.EditorCommand, field+" is not a string field")
		}
		return schema.String(value), nil
	})
}

// SetStringList bounds and validates tags before applying them through Inspector property history.
func (s *Session) SetStringList(component, field string, values []string) error {
	return s.set(component, field, func(fd *schema.FieldDescriptor) (schema.Value, error) {
		if fd.Kind != schema.KindList || fd.Elem != schema.KindString {
			return schema.Value{}, errs.New(errs.EditorCommand, field+" is not a string-list field")
		}
		if len(values) > MaxStringListItems {
			return schema.Value{}, errs.New(errs.EditorCommand, "string list exceeds its item budget")
		}
		items := make([]schema.Value, len(values))
		bytes := 0
		for i, value := range values {
			bytes += len(value)
			if len(value) > MaxStringBytes || bytes > MaxStringListBytes {
				return schema.Value{}, errs.New(errs.EditorCommand, "string list exceeds its byte budget")
			}
			if component == scene.TagsName && strings.EqualFold(fd.Name, "tags") && !scene.ValidTag(value) {
				return schema.Value{}, errs.New(errs.EditorCommand, "malformed tag name")
			}
			items[i] = schema.String(value)
		}
		return schema.List(items...), nil
	})
}

// SetScriptEnabled performs the same undoable operation as the Inspector's attachment switch, on the single selected node and an existing script only.
func (s *Session) SetScriptEnabled(name string, enabled bool) error {
	if s.doc == nil {
		return errs.New(errs.EditorDocument, "no scene is loaded")
	}
	if name == "" || len(name) > 256 {
		return errs.New(errs.EditorCommand, "invalid script name")
	}
	selected := s.Selected()
	if len(selected) != 1 {
		return errs.New(errs.EditorCommand, "exactly one node must be selected")
	}
	sc := s.doc.Scene()
	h := sc.Handle(selected[0])
	if h.IsZero() || !sc.IsAlive(h) {
		return errs.New(errs.EditorCommand, "selected node is absent")
	}
	td, ok := sc.Registry().ByName(name)
	if !ok || td.Kind != schema.TypeScript {
		return errs.New(errs.EditorCommand, "unknown script "+name)
	}
	scripts, ok := scriptcomp.ScriptsOf(sc, h)
	if !ok {
		return errs.New(errs.EditorCommand, "selected node has no scripts")
	}
	i := scripts.Index(name)
	if i < 0 {
		return errs.New(errs.EditorCommand, "script is not attached to the selected node")
	}
	before := scripts.Attachments[i].Enabled
	if before == enabled {
		return nil
	}
	return s.doc.History.Exec(&commands.SetScriptEnabled{Node: selected[0], TypeName: name, Before: before, After: enabled})
}

func (s *Session) set(component, field string, value func(*schema.FieldDescriptor) (schema.Value, error)) error {
	if s.doc == nil {
		return errs.New(errs.EditorDocument, "no scene is loaded")
	}
	td, ok := s.component(component)
	if !ok {
		return errs.New(errs.SchemaUnknownType, "unknown component "+component)
	}
	var fd *schema.FieldDescriptor
	for i := range td.Fields {
		if strings.EqualFold(td.Fields[i].Name, field) {
			fd = &td.Fields[i]
			break
		}
	}
	if fd == nil {
		return errs.New(errs.SchemaUnknownType, component+" has no field "+field)
	}
	val, err := value(fd)
	if err != nil {
		return err
	}
	nodes := append([]ids.NodeID(nil), s.Selected()...)
	if len(nodes) == 0 {
		n, ok := s.find(component)
		if !ok {
			return errs.New(errs.EditorCommand, "no node has "+component)
		}
		nodes = append(nodes, n)
	}
	return s.doc.Props.Set(nil, nodes, td.ID, fd.ID, val)
}

// Read the final authored value for both forward edits and Undo. Structural changes and fields with startup semantics require a fresh play world.
func (s *Session) edited(cmds []history.Command) {
	s.dirty = true
	if s.rebuild {
		return
	}
	sc := s.doc.Scene()
	for _, cmd := range cmds {
		mutation, ok := cmd.(*commands.Mutation)
		if !ok || len(mutation.Changes()) == 0 {
			s.rebuild = true
			return
		}
		for _, change := range mutation.Changes() {
			td, ok := sc.Registry().ByID(change.Type)
			if !ok || change.Op != mutate.KindSet {
				s.rebuild = true
				return
			}
			fd, ok := td.FieldByID(change.Field)
			if !ok || !fd.Flags.Has(schema.FlagLive) {
				s.rebuild = true
				return
			}
			v, err := s.doc.Props.Get(change.NodeID, td.ID, fd.ID)
			if err != nil {
				s.rebuild = true
				return
			}
			op := mutate.SetValue(commands.Ref(change.NodeID), td.FullName+"."+fd.Name, sceneio.WriteValue(sc.Registry(), fd, v)).Runtime()
			s.pendingFields = append(s.pendingFields, op)
		}
	}
}

func (s *Session) applyEdits() {
	defer func() { s.pendingFields, s.rebuild = nil, false }()
	if !s.want {
		return
	}
	if sc := s.play.Scene(); sc != nil && !s.rebuild && len(s.pendingFields) > 0 {
		doc := mutate.Wrap(sc, ScenePath, false, commands.EnvFor(sc))
		if _, err := doc.Apply(mutate.Tx{Ops: s.pendingFields}); err == nil {
			return
		}
	}
	s.restart()
}

func (s *Session) Tick(dt float64) {
	if s.doc != nil && s.dirty && !s.doc.History.InTransaction() {
		s.dirty = false
		s.text = sceneio.Save(s.doc.Scene())
		s.emit()
		s.applyEdits()
	}
	if sc := s.play.Scene(); sc != nil && sc.Stats().Alive > MaxNodes {
		s.play.Stop()
		s.want = false
		s.ctx.Notify(context.LevelError, fmt.Sprintf("the scene grew past %d nodes, the game was stopped", MaxNodes))
	}
	s.play.Tick(dt)
}

func (s *Session) State() State {
	st := State{Loaded: s.doc != nil, Frames: s.play.Frames(), Restarts: s.restarts}
	switch s.play.State() {
	case play.Playing:
		st.Running = true
	case play.Paused:
		st.Running, st.Paused = true, true
		st.Held = s.play.Held()
	}
	if sc := s.play.Scene(); sc != nil {
		st.Nodes = sc.Stats().Alive - 1
	}
	if s.doc != nil {
		st.CanUndo, st.CanRedo = s.doc.History.CanUndo(), s.doc.History.CanRedo()
	}
	return st
}

// Unload drops the current document and play world while leaving the session reusable.
func (s *Session) Unload() {
	s.Close()
	s.sel.Set()
	s.edit, s.ctx.Docs = s.manager(), s.manager()
	s.doc, s.run, s.origin, s.text = nil, nil, nil, nil
	s.want, s.dirty, s.pick, s.restarts = false, false, "", 0
	s.scratch = nil
}

func (s *Session) Close() {
	s.play.Stop()
	if s.doc != nil {
		s.doc.History.OnPublish(nil)
	}
	s.pendingFields, s.rebuild = nil, false
}
