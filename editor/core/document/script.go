package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/code"
)

const ScriptExt = ".aes"

type ScriptDocument struct {
	ID       ID
	Path     string
	Code     *code.Doc
	ReadOnly bool
	// Metadata has explicit Save/Save All. Undo and preview never become an implicit source write through the code editor's autosave policy.
	ExplicitSave bool
	ValidateSave func([]byte) error
	SavedEdits   uint64
	Note         string
	DiskAt       time.Time
	DiskSize     int64
	OnDisk       bool
	// Conflict remains set until the user reloads or explicitly keeps this buffer. Save and autosave cannot overwrite an unacknowledged disk change.
	Conflict    bool
	removedAck  bool
	diskHash    [32]byte
	diskTracked bool
	views       int
}

// RetainView keeps the shared text journal alive while a Code view is open, even if a material/asset view of the same source closes first.
func (d *ScriptDocument) RetainView() func() {
	d.views++
	live := true
	return func() {
		if live {
			d.views--
			live = false
		}
	}
}

func (d *ScriptDocument) Dirty() bool {
	return d.Code.Dirty()
}

func (d *ScriptDocument) Name() string {
	return strings.TrimSuffix(path.Base(d.Path), ScriptExt)
}

func (m *Manager) Scripts() []*ScriptDocument {
	return m.scripts
}

func (m *Manager) Script(rel string) *ScriptDocument {
	rel = Clean(rel)
	for _, d := range m.scripts {
		if d.Path == rel {
			return d
		}
	}
	return nil
}

func (m *Manager) statScript(d *ScriptDocument) {
	if st, err := os.Stat(m.Abs(d.Path)); err == nil {
		d.OnDisk = true
		d.DiskAt, d.DiskSize = st.ModTime(), st.Size()
	}
}

func (m *Manager) addScript(rel string, data []byte) *ScriptDocument {
	m.next++
	d := &ScriptDocument{ID: m.next, Path: rel, Code: code.New(data)}
	d.diskHash, d.diskTracked = sha256.Sum256(data), true
	d.Code.GLSL = shaderText(rel)
	m.statScript(d)
	m.scripts = append(m.scripts, d)
	return d
}

func (m *Manager) OpenScript(rel string) (*ScriptDocument, error) {
	rel = Clean(rel)
	if !validProjectPath(rel) {
		return nil, errs.New(errs.EditorDocument, "source path must stay inside the project")
	}
	if d := m.Script(rel); d != nil {
		return d, nil
	}
	data, err := m.ReadSource(rel)
	if err != nil {
		return nil, errs.Wrap(err, errs.EditorDocument, "cannot read the script").With(log.F("path", rel))
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errs.New(errs.EditorDocument, "binary source cannot be opened in the text editor").With(log.F("path", rel))
	}
	return m.addScript(rel, data), nil
}

func volatileSaveError() error {
	return errs.New(errs.EditorDocument, "in-memory structured changes cannot be saved as text")
}

func (m *Manager) volatileScript() *ScriptDocument {
	for _, d := range m.scripts {
		if d.Code.VolatileDirty() {
			return d
		}
	}
	for _, a := range m.assets {
		for _, d := range []*ScriptDocument{a.Source, a.Metadata} {
			if d != nil && d.Code.VolatileDirty() {
				return d
			}
		}
	}
	return nil
}

func (m *Manager) volatileRecoveryScript() *ScriptDocument {
	for _, d := range m.scripts {
		if d.Code.HasVolatileHistory() {
			return d
		}
	}
	for _, a := range m.assets {
		for _, d := range []*ScriptDocument{a.Source, a.Metadata} {
			if d != nil && d.Code.HasVolatileHistory() {
				return d
			}
		}
	}
	return nil
}

// CheckVolatileRecovery rejects text-only recovery that would lose structured history; it is owner-thread only and does not ensure handoff.
func (m *Manager) CheckVolatileRecovery() error {
	if m == nil {
		return errs.New(errs.EditorDocument, "document manager is unavailable")
	}
	if m.volatileRecoveryScript() != nil {
		return errs.New(errs.EditorDocument, "in-memory structured changes have no recovery format")
	}
	return nil
}

// CheckVolatileSave refuses Save All while an open structured document has unsupported in-memory edits.
func (m *Manager) CheckVolatileSave() error {
	if d := m.volatileScript(); d != nil {
		return volatileSaveError()
	}
	return nil
}

// GuardScriptCloseDecision snapshots the journal and disk baseline on the owner thread; it is not a filesystem CAS.
func (m *Manager) GuardScriptCloseDecision(d *ScriptDocument) func() bool {
	if m == nil || d == nil || d.Code == nil {
		return nil
	}
	id, path, journal, revision := d.ID, d.Path, d.Code, d.Code.Rev()
	savedEdits, hash, tracked := d.SavedEdits, d.diskHash, d.diskTracked
	diskAt, diskSize := d.DiskAt, d.DiskSize
	readOnly, explicitSave, conflict, onDisk, removed, validator := d.ReadOnly, d.ExplicitSave, d.Conflict, d.OnDisk, d.removedAck, d.ValidateSave != nil
	dirty, undo, redo, volatile := journal.Dirty(), journal.CanUndo(), journal.CanRedo(), journal.HasVolatileHistory()
	unchanged := func() bool {
		return m.Script(path) == d && d.ID == id && d.Path == path && d.Code == journal && journal.Rev() == revision &&
			d.SavedEdits == savedEdits && d.diskHash == hash && d.diskTracked == tracked && d.DiskAt.Equal(diskAt) && d.DiskSize == diskSize &&
			d.ReadOnly == readOnly && d.ExplicitSave == explicitSave && d.Conflict == conflict && d.OnDisk == onDisk &&
			d.removedAck == removed && (d.ValidateSave != nil) == validator && journal.Dirty() == dirty &&
			journal.CanUndo() == undo && journal.CanRedo() == redo && journal.HasVolatileHistory() == volatile
	}
	if !unchanged() {
		return nil
	}
	return unchanged
}

func (m *Manager) SaveScript(d *ScriptDocument) error {
	if m == nil || d == nil || d.Code == nil || d.ReadOnly {
		return errs.New(errs.EditorDocument, "source document is read-only")
	}
	id, path, journal, rev := d.ID, d.Path, d.Code, d.Code.Rev()
	savedEdits, diskHash, diskTracked, onDisk, removedAck, conflict := d.SavedEdits, d.diskHash, d.diskTracked, d.OnDisk, d.removedAck, d.Conflict
	dirty, undo, redo, volatile := journal.Dirty(), journal.CanUndo(), journal.CanRedo(), journal.HasVolatileHistory()
	current := func() bool {
		return m.Script(path) == d && d.ID == id && d.Path == path && d.Code == journal && journal.Rev() == rev &&
			!d.ReadOnly && d.SavedEdits == savedEdits && d.diskHash == diskHash && d.diskTracked == diskTracked &&
			d.OnDisk == onDisk && d.removedAck == removedAck && d.Conflict == conflict && journal.Dirty() == dirty &&
			journal.CanUndo() == undo && journal.CanRedo() == redo && journal.HasVolatileHistory() == volatile
	}
	changed := func() error {
		return errs.New(errs.EditorDocument, "source document changed while saving; any completed file write was not rolled back").With(log.F("path", path))
	}
	if !current() {
		return changed()
	}
	if d.Code.VolatileDirty() {
		return errs.New(errs.EditorDocument, "in-memory structured changes cannot be saved as text")
	}
	if m.relatedVolatile(d) {
		return volatileSaveError()
	}
	data := journal.Bytes()
	if d.ValidateSave != nil {
		if err := d.ValidateSave(bytes.Clone(data)); err != nil {
			return err
		}
	}
	if !current() {
		return changed()
	}
	var publish func()
	if save := m.opt.SaveMetadata; save != nil && strings.HasSuffix(path, ".meta") && diskTracked && onDisk {
		if conflict || !m.scriptMatchesDisk(d) {
			d.Conflict = true
			return errs.New(errs.EditorDocument, "metadata changed on disk; reload before saving").With(log.F("path", path))
		}
		var err error
		publish, err = save(path, diskHash, bytes.Clone(data), func() bool { return current() && !m.relatedVolatile(d) })
		if err != nil {
			return err
		}
	}
	if publish == nil {
		calls, written := 0, false
		if err := m.writeSource(func() error {
			calls++
			if calls != 1 || !current() {
				return changed()
			}
			if d.Code.VolatileDirty() || m.relatedVolatile(d) {
				return volatileSaveError()
			}
			if d.Conflict || !m.scriptMatchesDisk(d) {
				d.Conflict = true
				return errs.New(errs.EditorDocument, "source changed on disk; reload or explicitly keep your changes before saving").With(log.F("path", d.Path))
			}
			if !current() {
				return changed()
			}
			if err := WriteAtomic(m.Abs(path), data); err != nil {
				return errs.Wrap(err, errs.EditorDocument, "cannot save the script").With(log.F("path", path))
			}
			written = true
			return nil
		}); err != nil {
			return err
		}
		if calls != 1 || !written {
			return changed()
		}
	}
	if !current() {
		return changed()
	}
	// Preserve newer recovery state created by host callbacks after the disk write.
	if d.Code.VolatileDirty() || m.relatedVolatile(d) {
		return volatileSaveError()
	}
	d.Code.MarkSaved()
	d.SavedEdits++
	d.diskHash, d.diskTracked = sha256.Sum256(data), true
	m.statScript(d)
	d.removedAck = false
	m.clearScriptRecovery(d.Path)
	// Subscribers may edit or reopen the path; written bytes remain, but stale success must not be reported.
	postSave := m.GuardScriptCloseDecision(d)
	if postSave == nil {
		return changed()
	}
	if publish != nil {
		publish()
	}
	m.emit(Event{Kind: EvSourceSaved, Doc: id, Path: path, Imported: publish != nil})
	if !postSave() {
		return changed()
	}
	if m.relatedVolatile(d) {
		return volatileSaveError()
	}
	return nil
}

func (m *Manager) CloseScript(d *ScriptDocument) {
	// Keep hidden structured history and recovery until explicit discard, even when the current value is clean.
	if m.scriptOwned(d) || d.views > 0 || d.Code.HasVolatileHistory() {
		return
	}
	for i, s := range m.scripts {
		if s == d {
			m.scripts = append(m.scripts[:i], m.scripts[i+1:]...)
			m.clearScriptRecovery(d.Path)
			return
		}
	}
}

// DiscardScript is explicit and shared by all views. Hiding a Code tab alone cannot discard its journal now that an asset view can retain the same model.
func (m *Manager) DiscardScript(d *ScriptDocument) error {
	if err := m.reloadScript(d, true); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if m == nil || d == nil || d.Code == nil || m.Script(d.Path) != d {
			return errs.New(errs.EditorDocument, "source document changed before discard")
		}
		// Discarding a removed file does not recreate it or keep hidden edits.
		d.Code = m.freshJournal(d, nil)
		d.Code.GLSL = shaderText(d.Path)
		d.Conflict, d.OnDisk, d.removedAck = false, false, true
		d.diskHash, d.diskTracked = sha256.Sum256(nil), true
		m.clearScriptRecovery(d.Path)
		return m.scriptReplaced(d)
	}
	return nil
}

func (m *Manager) ReloadScript(d *ScriptDocument) error {
	return m.reloadScript(d, false)
}

// Reject a replacement event's newer work; an already performed reload or discard remains.
func (m *Manager) scriptReplaced(d *ScriptDocument) error {
	id, path := d.ID, d.Path
	unchanged := m.GuardScriptCloseDecision(d)
	if unchanged == nil {
		return errs.New(errs.EditorDocument, "source document changed while replacing its contents").With(log.F("path", path))
	}
	m.emit(Event{Kind: EvScriptReplaced, Doc: id, Path: path})
	if !unchanged() {
		return errs.New(errs.EditorDocument, "source document changed while replacing its contents").With(log.F("path", path))
	}
	return nil
}

func (m *Manager) freshJournal(d *ScriptDocument, data []byte) *code.Doc {
	// Asset views use revision tokens for delayed forms. Standalone script views use journal identity.
	if m.scriptOwned(d) {
		return d.Code.Replacement(data)
	}
	return code.New(data)
}

func (m *Manager) reloadScript(d *ScriptDocument, discardVolatile bool) error {
	if m == nil || d == nil || d.Code == nil || m.Script(d.Path) != d {
		return errs.New(errs.EditorDocument, "source document is no longer open")
	}
	if !discardVolatile && d.Code.HasVolatileHistory() {
		return errs.New(errs.EditorDocument, "discard in-memory structured changes explicitly before reloading")
	}
	data, err := os.ReadFile(m.Abs(d.Path))
	if err != nil {
		return errs.Wrap(err, errs.EditorDocument, "cannot read the script").With(log.F("path", d.Path))
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return errs.New(errs.EditorDocument, "binary source cannot replace a text document")
	}
	d.Code = m.freshJournal(d, data)
	d.diskHash, d.diskTracked, d.Conflict = sha256.Sum256(data), true, false
	d.Code.GLSL = shaderText(d.Path)
	m.statScript(d)
	d.removedAck = false
	m.clearScriptRecovery(d.Path)
	return m.scriptReplaced(d)
}

// AcceptSavedScript adopts a source transaction already committed to disk.
func (m *Manager) AcceptSavedScript(d *ScriptDocument, before, after []byte) error {
	if d == nil || m.Script(d.Path) != d || d.ReadOnly || d.Dirty() || d.Conflict ||
		m.relatedVolatile(d) || !d.OnDisk || !d.diskTracked || sha256.Sum256(before) != d.diskHash ||
		!bytes.Equal(d.Code.Bytes(), normalizeScriptText(before)) {
		return errs.New(errs.EditorDocument, "source document changed before accepting the saved transaction")
	}
	if !utf8.Valid(after) || bytes.IndexByte(after, 0) >= 0 {
		return errs.New(errs.EditorDocument, "saved source cannot replace a text document")
	}
	f, err := m.OpenSource(d.Path)
	if err != nil {
		return err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, int64(len(after))+1))
	if err := errors.Join(readErr, f.Close()); err != nil {
		return err
	}
	if !bytes.Equal(data, after) {
		return errs.New(errs.EditorDocument, "saved source no longer matches the accepted transaction")
	}
	if d.Code.VolatileDirty() || m.relatedVolatile(d) {
		return volatileSaveError()
	}
	d.Code.ReplaceSnapshot(after, false)
	d.Code.MarkSaved()
	d.SavedEdits++
	d.diskHash, d.diskTracked = sha256.Sum256(after), true
	d.removedAck = false
	m.statScript(d)
	return nil
}

// The text editor normalizes line endings but the guarded disk checkpoint must continue to describe the exact original file bytes.
func normalizeScriptText(b []byte) []byte {
	return bytes.ReplaceAll(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
}

func (m *Manager) KeepScript(d *ScriptDocument) {
	data, err := os.ReadFile(m.Abs(d.Path))
	if err != nil && !os.IsNotExist(err) {
		return
	}
	d.diskHash, d.diskTracked = sha256.Sum256(data), true
	d.Conflict = false
	d.OnDisk = err == nil
	if d.OnDisk {
		m.statScript(d)
	}
}

func (m *Manager) scriptMatchesDisk(d *ScriptDocument) bool {
	if !d.diskTracked {
		return true
	}
	data, err := os.ReadFile(m.Abs(d.Path))
	if os.IsNotExist(err) {
		return !d.OnDisk
	}
	if err != nil || !d.OnDisk {
		return false
	}
	return sha256.Sum256(data) == d.diskHash
}

func (m *Manager) CheckExternalScripts() ([]*ScriptDocument, []*ScriptDocument) {
	var reloaded, conflicts []*ScriptDocument
	for _, d := range m.scripts {
		if !d.OnDisk {
			continue
		}
		st, err := os.Stat(m.Abs(d.Path))
		if err != nil {
			if os.IsNotExist(err) && !d.removedAck {
				d.removedAck = true
				d.Conflict = true
				conflicts = append(conflicts, d)
			}
			continue
		}
		if st.ModTime().Equal(d.DiskAt) && st.Size() == d.DiskSize {
			continue
		}
		if !d.Dirty() && !d.Code.HasVolatileHistory() {
			if err := m.ReloadScript(d); err == nil {
				reloaded = append(reloaded, d)
			}
			continue
		}
		d.DiskAt, d.DiskSize = st.ModTime(), st.Size()
		d.Conflict = true
		conflicts = append(conflicts, d)
	}
	return reloaded, conflicts
}

func (m *Manager) scriptRecoveryFile(rel string) string {
	return filepath.Join(m.recoveryDir(), hex.EncodeToString([]byte(rel))+ScriptExt)
}

func (m *Manager) clearScriptRecovery(rel string) {
	if err := m.discardOwnedRecovery(m.scriptRecoveryFile(rel)); err != nil {
		m.log.Warn("cannot clear changed script recovery file", log.F("path", rel), log.F("err", err.Error()))
	}
}

func (m *Manager) writeScriptRecovery() (int, error) {
	n := 0
	var first error
	for _, d := range m.scripts {
		if d.Code.HasVolatileHistory() {
			if first == nil {
				first = errs.New(errs.EditorDocument, "in-memory structured changes have no recovery format")
			}
			continue
		}
		if !d.Dirty() {
			m.clearScriptRecovery(d.Path)
			continue
		}
		name, data := m.scriptRecoveryFile(d.Path), d.Code.Bytes()
		if err := m.writeRecoveryFile(name, data); err != nil {
			if first == nil {
				first = errs.Wrap(err, errs.EditorDocument, "cannot write the script recovery file")
			}
			continue
		}
		n++
	}
	return n, first
}

func (m *Manager) FindScriptRecovery() []Recovery {
	entries, err := os.ReadDir(m.recoveryDir())
	if err != nil {
		return nil
	}
	var out []Recovery
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ScriptExt) {
			continue
		}
		raw, err := hex.DecodeString(strings.TrimSuffix(name, ScriptExt))
		if err != nil {
			continue
		}
		rel := string(raw)
		if !validProjectPath(rel) || Clean(rel) != rel || m.Script(rel) != nil {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		full := filepath.Join(m.recoveryDir(), name)
		out = append(out, Recovery{Path: rel, File: full, Time: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func (m *Manager) RestoreScriptRecovery(r Recovery) (*ScriptDocument, error) {
	if !validProjectPath(r.Path) || Clean(r.Path) != r.Path || r.File != m.scriptRecoveryFile(r.Path) {
		return nil, errs.New(errs.EditorDocument, "invalid source recovery path")
	}
	if d := m.Script(r.Path); d != nil {
		return d, nil
	}
	info, err := os.Lstat(r.File)
	if err != nil || !info.Mode().IsRegular() || !r.Time.IsZero() && !info.ModTime().Equal(r.Time) {
		return nil, errs.New(errs.EditorDocument, "source recovery changed or is not a regular file")
	}
	data, err := m.ReadSource(filepath.ToSlash(filepath.Join(RecoveryDir, filepath.Base(r.File))))
	if err != nil {
		return nil, err
	}
	disk, err := m.ReadSource(r.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(disk) || bytes.IndexByte(disk, 0) >= 0 {
		return nil, errs.New(errs.EditorDocument, "binary data cannot be restored in the text editor")
	}
	// Legacy recovery files contain only edited text. Timestamps cannot prove which disk version it replaces.
	d := m.addScript(r.Path, disk)
	d.Code.ReplaceSnapshot(data, false)
	d.Conflict = d.Dirty()
	m.trackRecovery(r.File, data)
	return d, nil
}

func shaderText(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".aeshader", ".glsl", ".vert", ".frag":
		return true
	}
	return false
}
