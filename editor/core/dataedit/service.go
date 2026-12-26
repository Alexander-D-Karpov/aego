package dataedit

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"strings"
	"unsafe"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene/mutate"
)

type change struct {
	id        ids.AssetID
	field     *schema.FieldDescriptor
	before    schema.Value
	ptr       unsafe.Pointer
	inherited bool
}

type Service struct {
	ctx       *context.Editor
	docs      map[ids.AssetID]*Doc
	tables    map[ids.AssetID]*Table
	inspected ids.AssetID
	changes   []change
	types     map[ids.AssetID]string
	typesRev  uint64
	lib       *data.Library
	libSrc    asset.DataSource
	OnLive    func()
}

func New(ctx *context.Editor) *Service {
	return &Service{ctx: ctx, docs: map[ids.AssetID]*Doc{}, tables: map[ids.AssetID]*Table{}, types: map[ids.AssetID]string{}}
}

func (s *Service) reg() *schema.Registry {
	return s.ctx.Types.Schema()
}

func (s *Service) Inspect(id ids.AssetID) {
	s.inspected = id
}

// AssetDocument exposes the shared owner for workspace keyboard commands.
func (s *Service) AssetDocument(id ids.AssetID) *document.AssetDocument {
	if s.ctx.Docs == nil {
		return nil
	}
	return s.ctx.Docs.AssetDocument(id)
}

func (s *Service) Clear() {
	s.inspected = ids.AssetID{}
}

func (s *Service) Inspected() ids.AssetID {
	if s.inspected.IsZero() || s.ctx.Pipeline == nil {
		return ids.AssetID{}
	}
	if _, ok := s.ctx.Pipeline.PathOf(s.inspected); !ok && !asset.IsBuiltin(s.inspected) {
		s.inspected = ids.AssetID{}
	}
	return s.inspected
}

func (s *Service) InPlay() bool {
	return s.ctx.Docs != nil && s.ctx.Docs.InPlay()
}

func (s *Service) source() (asset.DataSource, bool) {
	if s.ctx.Loader == nil {
		return nil, false
	}
	src, ok := any(s.ctx.Loader).(asset.DataSource)
	return src, ok
}

func (s *Service) Library() (*data.Library, error) {
	src, ok := s.source()
	if !ok {
		return nil, data.ErrNoSource
	}
	if s.lib == nil || s.libSrc != src {
		s.lib, s.libSrc = data.NewLibrary(s.reg(), src), src
	}
	return s.lib, nil
}

func (s *Service) noPipeline() error {
	return errs.New(errs.EditorDocument, "the asset pipeline is not available")
}

func (s *Service) file(id ids.AssetID) (string, []byte, error) {
	pl := s.ctx.Pipeline
	if pl == nil {
		return "", nil, s.noPipeline()
	}
	rel, ok := pl.PathOf(id)
	if !ok {
		return "", nil, errs.New(errs.EditorDocument, "asset "+id.Short()+" is not in the project")
	}
	raw, err := os.ReadFile(pl.Abs(rel))
	if err != nil {
		return "", nil, errs.Wrap(err, errs.EditorDocument, "cannot read the data asset").With(log.F("path", rel))
	}
	return rel, raw, nil
}

func (s *Service) env() mutate.Env {
	env := mutate.Env{Types: s.ctx.Types}
	if pl := s.ctx.Pipeline; pl != nil {
		env.Lookup = pl.Lookup
		env.Assets = func(id ids.AssetID) bool {
			_, ok := pl.PathOf(id)
			return ok || asset.IsBuiltin(id)
		}
	}
	return env
}

func (s *Service) Doc(id ids.AssetID) (*Doc, error) {
	defer func() {
		if d := s.docs[id]; d != nil {
			s.bindDoc(d)
		}
	}()
	d := s.docs[id]
	if d != nil && d.rev == s.ctx.AssetRev {
		return d, nil
	}
	rel, raw, err := s.file(id)
	if err != nil {
		return nil, err
	}
	if d != nil && d.Dirty() {
		s.conflict(rel, raw, d.disk, &d.conflict)
		d.Path, d.rev = rel, s.ctx.AssetRev
		return d, d.load()
	}
	if d != nil && bytes.Equal(raw, d.disk) {
		d.Path, d.rev = rel, s.ctx.AssetRev
		return d, d.load()
	}
	lib, err := s.Library()
	if err != nil {
		return nil, err
	}
	nd, err := NewDoc(s.env(), lib, id, rel, raw)
	if err != nil {
		return nil, err
	}
	nd.disk, nd.rev = raw, s.ctx.AssetRev
	s.docs[id] = nd
	return nd, nil
}

func (s *Service) Table(id ids.AssetID) (*Table, error) {
	defer func() {
		if t := s.tables[id]; t != nil {
			s.bindTable(t)
		}
	}()
	t := s.tables[id]
	if t != nil && t.rev == s.ctx.AssetRev {
		return t, nil
	}
	rel, raw, err := s.file(id)
	if err != nil {
		return nil, err
	}
	if t != nil && (t.Dirty() || bytes.Equal(raw, t.disk)) {
		if t.Dirty() {
			s.conflict(rel, raw, t.disk, &t.conflict)
		}
		t.Path, t.rev = rel, s.ctx.AssetRev
		return t, nil
	}
	nt, err := NewTable(s.env(), id, rel, raw)
	if err != nil {
		return nil, err
	}
	nt.disk, nt.rev = raw, s.ctx.AssetRev
	s.tables[id] = nt
	return nt, nil
}

func (s *Service) bindDoc(d *Doc) {
	if s.ctx.Docs == nil {
		return
	}
	owner := s.ctx.Docs.AssetDocument(d.ID)
	if owner == nil || owner.Path != d.Path {
		var err error
		if owner, err = s.ctx.DocumentForAsset(d.ID); err != nil {
			return
		}
	}
	if d.Type.Icon != "" {
		owner.Icon = d.Type.Icon
	}
	if owner.Binding.Model == d {
		return
	}
	closeView := owner.Binding.Close
	owner.Binding = s.DocBinding(d)
	owner.Binding.Close = closeView
}

func (s *Service) bindTable(t *Table) {
	if s.ctx.Docs == nil {
		return
	}
	if owner, err := s.ctx.DocumentForAsset(t.ID); err == nil {
		owner.Binding = s.TableBinding(t)
	}
}

// DocBinding and TableBinding share an owner-thread revision guard; completed writes remain.
func (s *Service) DocBinding(d *Doc) document.AssetBinding {
	return document.AssetBinding{Model: d, PreviewRevision: func() uint64 { return d.edits }, PreviewSource: d.Bytes,
		Dirty: d.Dirty, Undo: d.Undo, Redo: d.Redo, CanUndo: d.CanUndo, CanRedo: d.CanRedo,
		SaveGuard: func() func() bool { return s.guardDoc(d) }, Save: func() error { return s.SaveDoc(d) },
		Discard: func() { s.RevertDoc(d.ID) }}
}

func (s *Service) TableBinding(t *Table) document.AssetBinding {
	return document.AssetBinding{Model: t, PreviewRevision: func() uint64 { return t.edits }, PreviewSource: t.Bytes,
		Dirty: t.Dirty, Undo: t.Undo, Redo: t.Redo, CanUndo: t.CanUndo, CanRedo: t.CanRedo,
		SaveGuard: func() func() bool { return s.guardTable(t) }, Save: func() error { return s.SaveTable(t) },
		Discard: func() { s.RevertTable(t.ID) }}
}

func (s *Service) guardDoc(d *Doc) func() bool {
	if s == nil || s.ctx == nil || s.ctx.Docs == nil || d == nil || d.dd == nil || s.docs[d.ID] != d {
		return nil
	}
	manager, id, path, model, edits := s.ctx.Docs, d.ID, d.Path, d.dd, d.edits
	owner := manager.AssetDocument(id)
	if owner == nil || owner.Binding.Model != d {
		return nil
	}
	working, saved, disk := d.Bytes(), bytes.Clone(d.saved), bytes.Clone(d.disk)
	return func() bool {
		return s.ctx.Docs == manager && manager.AssetDocument(id) == owner && owner.Binding.Model == d &&
			s.docs[id] == d && d.ID == id && d.Path == path && d.dd == model && d.edits == edits &&
			bytes.Equal(d.Bytes(), working) && bytes.Equal(d.saved, saved) && bytes.Equal(d.disk, disk)
	}
}

func (s *Service) guardTable(t *Table) func() bool {
	if s == nil || s.ctx == nil || s.ctx.Docs == nil || t == nil || t.dd == nil || s.tables[t.ID] != t {
		return nil
	}
	manager, id, path, model, edits := s.ctx.Docs, t.ID, t.Path, t.dd, t.edits
	owner := manager.AssetDocument(id)
	if owner == nil || owner.Binding.Model != t {
		return nil
	}
	working, saved, disk := t.Bytes(), bytes.Clone(t.saved), bytes.Clone(t.disk)
	return func() bool {
		return s.ctx.Docs == manager && manager.AssetDocument(id) == owner && owner.Binding.Model == t &&
			s.tables[id] == t && t.ID == id && t.Path == path && t.dd == model && t.edits == edits &&
			bytes.Equal(t.Bytes(), working) && bytes.Equal(t.saved, saved) && bytes.Equal(t.disk, disk)
	}
}

func (s *Service) conflict(rel string, raw, disk []byte, seen *[]byte) {
	if bytes.Equal(raw, disk) || bytes.Equal(raw, *seen) {
		return
	}
	*seen = raw
	s.ctx.Notify(context.LevelWarn, i18n.Note("editor.dataedit.external_conflict", "{rel} changed on disk while it has unsaved changes. Resolve the conflict before saving, or Revert to load the disk version.", i18n.Str("rel", rel)))
}

func (s *Service) RevertDoc(id ids.AssetID) {
	delete(s.docs, id)
	s.clearBinding(id)
}

func (s *Service) RevertTable(id ids.AssetID) {
	delete(s.tables, id)
	s.clearBinding(id)
}

func (s *Service) clearBinding(id ids.AssetID) {
	if s.ctx.Docs != nil {
		if owner := s.ctx.Docs.AssetDocument(id); owner != nil {
			owner.Binding = document.AssetBinding{Close: owner.Binding.Close}
		}
	}
}

func (s *Service) save(id ids.AssetID, rel string, b, expected []byte, before func() bool, done func([]byte) func() bool) error {
	pl := s.ctx.Pipeline
	if pl == nil {
		return s.noPipeline()
	}
	changed := func() error {
		return errs.New(errs.EditorDocument, "data asset changed while saving; any completed file write was not rolled back").With(log.F("path", rel))
	}
	if before == nil || !before() {
		return changed()
	}
	abs := pl.Abs(rel)
	// The source lock blocks pending journals but is not an external CAS.
	if err := pl.GuardSourceWrite(func() error {
		if expected == nil {
			if _, err := os.Lstat(abs); !os.IsNotExist(err) {
				return fmt.Errorf("source changed on disk; review the conflict before saving")
			}
		} else {
			current, err := os.ReadFile(abs)
			if err != nil || !bytes.Equal(current, expected) {
				return fmt.Errorf("source changed on disk; review the conflict before saving")
			}
		}
		return document.WriteAtomic(abs, b)
	}); err != nil {
		return errs.Wrap(err, errs.EditorDocument, "cannot save the data asset").With(log.F("path", rel))
	}
	if !before() {
		return changed()
	}
	after := done(b)
	if after == nil || !after() {
		return changed()
	}
	batch, err := pl.Reimport(id)
	s.ctx.ApplyBatch(batch)
	if !after() {
		return changed()
	}
	if d := s.docs[id]; d != nil {
		d.rev = s.ctx.AssetRev
	}
	if t := s.tables[id]; t != nil {
		t.rev = s.ctx.AssetRev
	}
	if err == nil && batch != nil && (len(batch.Failed) != 0 || len(batch.Retry) != 0) {
		return errs.New(errs.EditorDocument, "data source was saved, but its import failed or must be retried").With(log.F("path", rel))
	}
	return err
}

func (s *Service) playLocked() error {
	if s.InPlay() {
		return errs.New(errs.EditorCommand, "data assets are saved after Play")
	}
	return nil
}

func (s *Service) SaveDoc(d *Doc) error {
	if err := s.playLocked(); err != nil {
		return err
	}
	before := s.guardDoc(d)
	if before == nil || !before() {
		return errs.New(errs.EditorDocument, "data document changed while preparing to save")
	}
	if err := s.guardSave(d.Path, d.disk, before, func(raw []byte) {
		d.disk = raw
		d.conflict = nil
		s.ctx.Notify(context.LevelInfo, i18n.Note("editor.document.keep_metadata", "Your edits are kept in the document. Save to apply them."))
	}, func() { s.RevertDoc(d.ID) }); err != nil {
		return err
	}
	return s.save(d.ID, d.Path, d.Bytes(), bytes.Clone(d.disk), before, func(b []byte) func() bool {
		d.MarkSaved()
		d.disk = b
		return s.guardDoc(d)
	})
}

func (s *Service) SaveTable(t *Table) error {
	if err := s.playLocked(); err != nil {
		return err
	}
	before := s.guardTable(t)
	if before == nil || !before() {
		return errs.New(errs.EditorDocument, "table document changed while preparing to save")
	}
	if err := s.guardSave(t.Path, t.disk, before, func(raw []byte) {
		t.disk = raw
		t.conflict = nil
		s.ctx.Notify(context.LevelInfo, i18n.Note("editor.document.keep_metadata", "Your edits are kept in the document. Save to apply them."))
	}, func() { s.RevertTable(t.ID) }); err != nil {
		return err
	}
	return s.save(t.ID, t.Path, t.Bytes(), bytes.Clone(t.disk), before, func(b []byte) func() bool {
		t.MarkSaved()
		t.disk = b
		return s.guardTable(t)
	})
}

func (s *Service) guardSave(rel string, expected []byte, unchanged func() bool, keep func([]byte), reload func()) error {
	if expected == nil || s.ctx.Pipeline == nil {
		return nil
	}
	ed, pl := s.ctx, s.ctx.Pipeline
	raw, err := os.ReadFile(pl.Abs(rel))
	if err == nil && bytes.Equal(raw, expected) {
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	current := func() bool {
		return s.ctx == ed && ed.Pipeline == pl && unchanged != nil && unchanged()
	}
	stale := func() {
		ed.Notify(context.LevelWarn, i18n.Tr("editor.dataedit.conflict_stale", "The document changed while resolving the conflict. Review it and save again."))
	}
	answered := false
	ed.Ask(context.Question{
		Title:   i18n.Tr("editor.document.external_change", "File changed on disk"),
		Message: i18n.Tr("editor.document.data_conflict", "{path} changed outside this document. Reload the disk version or explicitly keep your local edits before saving.", i18n.Str("path", rel)),
		Buttons: []string{i18n.Tr("editor.scripteditor.reload", "Reload"), i18n.Tr("editor.scripteditor.keep_mine", "Keep mine"), i18n.Tr("editor.common.cancel", "Cancel")},
		Then: func(choice int) {
			if answered {
				return
			}
			answered = true
			if choice != 0 && choice != 1 {
				return
			}
			if !current() {
				stale()
				return
			}
			switch choice {
			case 0:
				reload()
			case 1:
				raw, err := os.ReadFile(pl.Abs(rel))
				if err != nil && !os.IsNotExist(err) {
					ed.Notify(context.LevelError, err.Error())
					return
				}
				if !current() {
					stale()
					return
				}
				keep(raw)
			}
		},
	})
	return errs.New(errs.EditorDocument, "source changed on disk; resolve the conflict before saving")
}

func csvPath(rel string) string {
	return strings.TrimSuffix(rel, path.Ext(rel)) + ".csv"
}

func (s *Service) ExportCSV(t *Table) (string, error) {
	if s.ctx.Pipeline == nil {
		return "", s.noPipeline()
	}
	b, err := t.ExportCSV()
	if err != nil {
		return "", err
	}
	rel := csvPath(t.Path)
	if err := document.WriteAtomic(s.ctx.Pipeline.Abs(rel), b); err != nil {
		return "", errs.Wrap(err, errs.EditorDocument, "cannot write "+rel)
	}
	return rel, nil
}

func (s *Service) ImportCSV(t *Table) (string, error) {
	if s.ctx.Pipeline == nil {
		return "", s.noPipeline()
	}
	rel := csvPath(t.Path)
	b, err := os.ReadFile(s.ctx.Pipeline.Abs(rel))
	if err != nil {
		return rel, errs.Wrap(err, errs.EditorDocument, "cannot read "+rel)
	}
	return rel, t.ImportCSV(b)
}

func (s *Service) AssetLabel(id ids.AssetID) string {
	if s.ctx.Pipeline != nil {
		if e, ok := s.ctx.Pipeline.Entry(id); ok && !e.Missing {
			return path.Base(e.Name)
		}
	}
	return id.Short()
}

func (s *Service) TypeOf(id ids.AssetID) (string, bool) {
	if s.typesRev != s.ctx.AssetRev {
		clear(s.types)
		s.typesRev = s.ctx.AssetRev
	}
	t, ok := s.types[id]
	if !ok {
		t = s.readType(id)
		s.types[id] = t
	}
	return t, t != ""
}

func (s *Service) readType(id ids.AssetID) string {
	src, ok := s.source()
	if !ok {
		return ""
	}
	if raw, ok := src.Data(id); ok {
		if d, err := data.ParseDoc(raw, id.String()); err == nil {
			return d.Type
		}
	}
	if raw, ok := src.Table(id); ok {
		if t, err := data.ParseTable(raw, id.String()); err == nil {
			return t.Type
		}
	}
	return ""
}

func (s *Service) LiveRecord(id ids.AssetID) (unsafe.Pointer, error) {
	lib, err := s.Library()
	if err != nil {
		return nil, err
	}
	rec, err := lib.Record(id)
	if err != nil {
		return nil, err
	}
	return rec.Ptr, nil
}

func (s *Service) LiveSet(id ids.AssetID, fd *schema.FieldDescriptor, v schema.Value) error {
	if !fd.Flags.Has(schema.FlagLive) {
		return errs.New(errs.EditorCommand, fd.Name+" is not a live field, change it after Play")
	}
	lib, err := s.Library()
	if err != nil {
		return err
	}
	rec, err := lib.Record(id)
	if err != nil {
		return err
	}
	heirs := s.heirs(lib, rec, fd, nil, 0)
	if err := s.patch(rec, fd, v, false); err != nil {
		return err
	}
	for _, h := range heirs {
		if err := s.patch(h, fd, v, true); err != nil {
			return err
		}
	}
	if s.OnLive != nil {
		s.OnLive()
	}
	return nil
}

func (s *Service) heirs(lib *data.Library, rec *data.Record, fd *schema.FieldDescriptor, out []*data.Record, depth int) []*data.Record {
	if depth >= data.MaxDepth || s.ctx.Pipeline == nil {
		return out
	}
	for _, dep := range s.ctx.Pipeline.Dependents(rec.ID) {
		child, err := lib.Record(dep)
		if err != nil || child.Base != rec.ID || child.Type != rec.Type || s.overrides(dep, fd.Name) {
			continue
		}
		out = append(out, child)
		out = s.heirs(lib, child, fd, out, depth+1)
	}
	return out
}

func (s *Service) overrides(id ids.AssetID, name string) bool {
	src, ok := s.source()
	if !ok {
		return false
	}
	raw, ok := src.Data(id)
	if !ok {
		return false
	}
	d, err := data.ParseDoc(raw, id.String())
	if err != nil {
		return false
	}
	for _, f := range d.Fields {
		if f.Name == name {
			return true
		}
	}
	return false
}

func (s *Service) touched(id ids.AssetID, fd *schema.FieldDescriptor) bool {
	for _, c := range s.changes {
		if c.id == id && c.field == fd {
			return true
		}
	}
	return false
}

func (s *Service) patch(rec *data.Record, fd *schema.FieldDescriptor, v schema.Value, inherited bool) error {
	if !s.touched(rec.ID, fd) {
		var before schema.Value
		fd.Get(rec.Ptr, &before)
		s.changes = append(s.changes, change{id: rec.ID, field: fd, before: before, ptr: rec.Ptr, inherited: inherited})
	}
	return fd.Set(rec.Ptr, v)
}

func (s *Service) LiveChanges() int {
	return len(s.changes)
}

func (s *Service) PlayStopped() {
	if len(s.changes) == 0 {
		return
	}
	list := s.changes
	s.changes = nil
	own := map[ids.AssetID]bool{}
	fields := 0
	for _, c := range list {
		if !c.inherited {
			own[c.id] = true
			fields++
		}
	}
	s.ctx.Ask(context.Question{
		Title:   i18n.Tr("editor.dataedit.live_data_changes", "Live data changes"),
		Message: fmt.Sprintf("%d field(s) in %d data asset(s) were tuned during Play. Keep them in the assets?", fields, len(own)),
		Buttons: []string{i18n.Tr("editor.dataedit.keep", "Keep"), i18n.Tr("editor.dataedit.discard", "Discard")},
		Then: func(choice int) {
			if choice == 0 {
				s.keep(list)
				return
			}
			s.discard(list)
		},
	})
}

func (s *Service) discard(list []change) {
	for i := len(list) - 1; i >= 0; i-- {
		c := list[i]
		c.field.Set(c.ptr, c.before)
	}
}

type kept struct {
	fd *schema.FieldDescriptor
	v  schema.Value
}

func (s *Service) keep(list []change) {
	var order []ids.AssetID
	byID := map[ids.AssetID][]kept{}
	for _, c := range list {
		if c.inherited {
			continue
		}
		var v schema.Value
		c.field.Get(c.ptr, &v)
		if _, ok := byID[c.id]; !ok {
			order = append(order, c.id)
		}
		byID[c.id] = append(byID[c.id], kept{fd: c.field, v: v})
	}
	s.discard(list)
	for _, id := range order {
		d, err := s.Doc(id)
		if err != nil {
			s.ctx.Notify(context.LevelError, err.Error())
			continue
		}
		for i, k := range byID[id] {
			if err := d.Set(k.fd, k.v, i == 0); err != nil {
				s.ctx.Notify(context.LevelError, err.Error())
			}
		}
		if err := s.SaveDoc(d); err != nil {
			s.ctx.Notify(context.LevelError, err.Error())
			continue
		}
		s.ctx.Notify(context.LevelInfo, i18n.Note("editor.dataedit.kept_the_live_changes_in", "Kept the live changes in {path}", i18n.Str("path", d.Path)))
	}
}
