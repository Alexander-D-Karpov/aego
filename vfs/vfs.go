package vfs

import (
	"context"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/vfs/osfs"
)

type File interface {
	io.ReadSeekCloser
	Size() int64
}

type Source interface {
	Open(name string) (File, error)
	Exists(name string) bool
	WriteFile(name string, data []byte) error
}

type FS interface {
	Open(path string) (File, error)
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, data []byte) error
	Exists(path string) bool
}

// MountToken uniquely identifies a mounted layer inside a scheme.
type MountToken uint64

type Mount struct {
	Token    MountToken
	Scheme   string
	Root     string
	ReadOnly bool
	Source   Source
}

type mountRecord struct {
	mount   Mount
	leases  atomic.Int32
	onClose func()
}

// The mount table owns one reference. Readers and explicit leases can outlive it.
func (r *mountRecord) release() {
	if r.leases.Add(-1) == 0 && r.onClose != nil {
		r.onClose()
	}
}

func releaseMounts(mounts []*mountRecord) {
	for _, r := range mounts {
		r.release()
	}
}

type Lease struct {
	rec      *mountRecord
	released atomic.Bool
}

func (l *Lease) Release() {
	if l == nil || !l.released.CompareAndSwap(false, true) {
		return
	}
	rec := l.rec
	l.rec = nil
	rec.release()
}

type VFS struct {
	mu      sync.RWMutex
	nextTok uint64
	mounts  map[string][]*mountRecord
	byToken map[MountToken]*mountRecord
}

var overlaySchemes = map[string]bool{"res": true, "engine": true, "bundle": true, "pak": true}

func New(mounts ...Mount) (*VFS, error) {
	v := &VFS{
		mounts:  make(map[string][]*mountRecord, len(mounts)),
		byToken: make(map[MountToken]*mountRecord, len(mounts)),
	}
	for _, m := range mounts {
		if _, err := v.MountWithToken(m); err != nil {
			return nil, err
		}
	}
	return v, nil
}

func (v *VFS) Mount(m Mount) error {
	_, err := v.MountWithToken(m)
	return err
}

// MountWithToken returns a token for unmounting m without disturbing other mounts on the same scheme.
func (v *VFS) MountWithToken(m Mount) (MountToken, error) {
	if m.Scheme == "" {
		return 0, errs.New(errs.VFSMount, "mount needs a scheme")
	}
	if m.Source == nil {
		m.Source = dirSource{dir: osfs.Dir{Root: m.Root}}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	existing := v.mounts[m.Scheme]
	if len(existing) > 0 && !overlaySchemes[m.Scheme] {
		return 0, errs.New(errs.VFSMount, "scheme does not support overlay mounts",
			log.F("scheme", m.Scheme), log.F("root", m.Root))
	}
	rec := v.register(m)
	v.mounts[m.Scheme] = append(slices.Clip(existing), rec)
	return rec.mount.Token, nil
}

func (v *VFS) register(m Mount) *mountRecord {
	v.nextTok++
	tok := MountToken(v.nextTok)
	m.Token = tok
	rec := &mountRecord{mount: m}
	rec.leases.Store(1)
	if closer, ok := m.Source.(io.Closer); ok {
		rec.onClose = func() { _ = closer.Close() }
	}
	v.byToken[tok] = rec
	return rec
}

// ReplaceSource atomically replaces one layer. Existing readers retain the old source.
func (v *VFS) ReplaceSource(tok MountToken, src Source) (MountToken, error) {
	if src == nil {
		return 0, errs.New(errs.VFSMount, "replacement source is nil")
	}
	v.mu.Lock()
	old := v.byToken[tok]
	if old == nil {
		v.mu.Unlock()
		return 0, errs.New(errs.VFSMount, "mount was already removed or replaced")
	}
	m := old.mount
	m.Source, m.Root = src, ""
	layers := slices.Clone(v.mounts[m.Scheme])
	next := v.register(m)
	layers[slices.Index(layers, old)] = next
	v.mounts[m.Scheme] = layers
	delete(v.byToken, tok)
	v.mu.Unlock()
	old.release()
	return next.mount.Token, nil
}

// AcquireLease retains a mount's backing source until Release is called.
func (v *VFS) AcquireLease(tok MountToken) (*Lease, bool) {
	v.mu.RLock()
	rec, ok := v.byToken[tok]
	if !ok {
		v.mu.RUnlock()
		return nil, false
	}
	rec.leases.Add(1)
	v.mu.RUnlock()
	return &Lease{rec: rec}, true
}

// UnmountToken removes one overlay mount and defers backing-data cleanup until its last lease is released.
func (v *VFS) UnmountToken(tok MountToken) bool {
	if tok == 0 {
		return false
	}
	v.mu.Lock()
	rec, ok := v.byToken[tok]
	if !ok {
		v.mu.Unlock()
		return false
	}
	delete(v.byToken, tok)
	scheme := rec.mount.Scheme
	list := v.mounts[scheme]
	for i := range list {
		if list[i] == rec {
			list = slices.Delete(list, i, i+1)
			break
		}
	}
	if len(list) == 0 {
		delete(v.mounts, scheme)
	} else {
		v.mounts[scheme] = list
	}
	v.mu.Unlock()
	rec.release()
	return true
}

func (v *VFS) Unmount(scheme string) {
	v.mu.Lock()
	list := v.mounts[scheme]
	delete(v.mounts, scheme)
	for _, rec := range list {
		delete(v.byToken, rec.mount.Token)
	}
	v.mu.Unlock()
	releaseMounts(list)
}

func (v *VFS) Schemes() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]string, 0, len(v.mounts))
	for s := range v.mounts {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func Split(p string) (scheme, rel string, err error) {
	i := strings.Index(p, "://")
	if i <= 0 {
		return "", "", errs.New(errs.VFSBadPath, "path must be scheme://path", log.F("path", p))
	}
	scheme = p[:i]
	rest := p[i+3:]
	if strings.ContainsRune(rest, '\\') || strings.ContainsRune(rest, 0) {
		return "", "", errs.New(errs.VFSBadPath, "path contains forbidden characters", log.F("path", p))
	}
	rel = strings.TrimPrefix(path.Clean("/"+rest), "/")
	return scheme, rel, nil
}

func (v *VFS) lookup(p string) (string, []*mountRecord, error) {
	scheme, rel, err := Split(p)
	if err != nil {
		return "", nil, err
	}
	if rel == "" {
		return "", nil, errs.New(errs.VFSBadPath, "empty path", log.F("path", p))
	}
	v.mu.RLock()
	mounts := slices.Clone(v.mounts[scheme])
	for _, rec := range mounts {
		rec.leases.Add(1)
	}
	v.mu.RUnlock()
	if len(mounts) == 0 {
		return "", nil, errs.New(errs.VFSUnknownScheme, "no mount for scheme", log.F("scheme", scheme), log.F("path", p))
	}
	return rel, mounts, nil
}

type leasedFile struct {
	mu   sync.Mutex
	file File
	rec  *mountRecord
	size int64
}

func (f *leasedFile) Size() int64 { return f.size }

func (f *leasedFile) current() File {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.file
}

func (f *leasedFile) Read(p []byte) (int, error) {
	if opened := f.current(); opened != nil {
		return opened.Read(p)
	}
	return 0, fs.ErrClosed
}

func (f *leasedFile) Seek(offset int64, whence int) (int64, error) {
	if opened := f.current(); opened != nil {
		return opened.Seek(offset, whence)
	}
	return 0, fs.ErrClosed
}

func (f *leasedFile) Close() error {
	f.mu.Lock()
	file, rec := f.file, f.rec
	f.file, f.rec = nil, nil
	f.mu.Unlock()
	if file == nil {
		return nil
	}
	err := file.Close()
	rec.release()
	return err
}

// OpenContext lets a remote source cancel a pending transfer without changing local backends.
func OpenContext(ctx context.Context, source interface{ Open(string) (File, error) }, name string) (File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if remote, ok := source.(interface {
		OpenContext(context.Context, string) (File, error)
	}); ok {
		return remote.OpenContext(ctx, name)
	}
	return source.Open(name)
}

func (v *VFS) Open(p string) (File, error) {
	return v.OpenContext(context.Background(), p)
}

func (v *VFS) OpenContext(ctx context.Context, p string) (File, error) {
	rel, mounts, err := v.lookup(p)
	if err != nil {
		return nil, err
	}
	defer releaseMounts(mounts)
	for i := len(mounts) - 1; i >= 0; i-- {
		rec := mounts[i]
		f, err := OpenContext(ctx, rec.mount.Source, rel)
		if err == nil {
			rec.leases.Add(1)
			return &leasedFile{file: f, rec: rec, size: f.Size()}, nil
		}
		if !errs.Has(err, errs.VFSNotFound) {
			return nil, err
		}
	}
	return nil, errs.New(errs.VFSNotFound, "file not found", log.F("path", p))
}

func (v *VFS) ReadFile(p string) ([]byte, error) {
	f, err := v.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, f.Size())
	if _, err := io.ReadFull(f, buf); err != nil {
		return nil, errs.Wrap(err, errs.VFSIO, "read failed").With(log.F("path", p))
	}
	return buf, nil
}

func (v *VFS) WriteFile(p string, data []byte) error {
	rel, mounts, err := v.lookup(p)
	if err != nil {
		return err
	}
	defer releaseMounts(mounts)
	for i := len(mounts) - 1; i >= 0; i-- {
		if mounts[i].mount.ReadOnly {
			continue
		}
		return mounts[i].mount.Source.WriteFile(rel, data)
	}
	return errs.New(errs.VFSReadOnly, "no writable mount for path", log.F("path", p))
}

func (v *VFS) Exists(p string) bool {
	rel, mounts, err := v.lookup(p)
	if err != nil {
		return false
	}
	defer releaseMounts(mounts)
	for i := len(mounts) - 1; i >= 0; i-- {
		if mounts[i].mount.Source.Exists(rel) {
			return true
		}
	}
	return false
}

type dirSource struct {
	dir osfs.Dir
}

func (s dirSource) Open(name string) (File, error) {
	return s.dir.Open(name)
}

func (s dirSource) Exists(name string) bool {
	return s.dir.Exists(name)
}

func (s dirSource) WriteFile(name string, data []byte) error {
	return s.dir.WriteFile(name, data)
}
