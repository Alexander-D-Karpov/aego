package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"sync"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/format/aetext"
)

var ErrChanged error = errs.New(errs.RevisionConflict, "project.aego changed since it was read. Reload the project and compare the changes")
var writes sync.Mutex

// Revision identifies the editable values. A separate byte digest protects even external formatting changes.
func (p *Project) Revision() string {
	sum := sha256.Sum256(aetext.Write(p.model()))
	return hex.EncodeToString(sum[:])
}

// BuildRevision omits the list of saved alternatives. The exporter includes the selected values separately.
func (p Project) BuildRevision() string {
	p.Builds = nil
	return p.Revision()
}

// CheckCurrent rejects a stale project snapshot even if an external edit preserved the file timestamp.
func (p *Project) CheckCurrent() error {
	raw, err := os.ReadFile(p.FilePath())
	if err != nil {
		return err
	}
	if sha256.Sum256(raw) != p.source {
		return ErrChanged
	}
	return nil
}

// Clone detaches project settings and module sections before handing a job to another goroutine.
func (p *Project) Clone() *Project {
	cp := *p
	cp.Builds = slices.Clone(p.Builds)
	cp.Overrides = slices.Clone(p.Overrides)
	for i, b := range cp.Overrides {
		cp.Overrides[i] = b.Clone()
	}
	cp.Extra = slices.Clone(p.Extra)
	for i, b := range cp.Extra {
		cp.Extra[i] = b.Clone()
	}
	cp.Settings = p.Settings.Clone()
	return &cp
}

func (p *Project) Save() error {
	writes.Lock()
	defer writes.Unlock()
	if p.original != nil {
		return p.write(p.CheckCurrent)
	}
	return p.write(nil)
}

// Commit checks the live document and rechecks disk just before rename. Other processes need not share our lock.
func (p *Project) Commit(next *Project, expected string) error {
	writes.Lock()
	defer writes.Unlock()
	if p.Root != next.Root || p.Revision() != expected || p.source == ([sha256.Size]byte{}) {
		return ErrChanged
	}
	if err := next.write(p.CheckCurrent); err != nil {
		return err
	}
	*p = *next
	return nil
}

func (p *Project) write(check func() error) error {
	if err := p.CheckOverrides(); err != nil {
		return err
	}
	if err := ValidateBuilds(p.Builds); err != nil {
		return err
	}
	data, err := p.EncodeChecked()
	if err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if check != nil {
		if err := check(); err != nil {
			return err
		}
		info, err := os.Lstat(p.FilePath())
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("project.aego must be a regular file")
		}
		mode = info.Mode().Perm()
		if current, err := os.ReadFile(p.FilePath()); err == nil && bytes.Equal(data, current) {
			p.source = sha256.Sum256(data)
			p.original = &originalDocument{raw: string(data), model: p.model().Clone()}
			return nil
		}
		if mode&0222 == 0 {
			return os.ErrPermission
		}
	}
	if err := writeAtomic(p.FilePath(), data, mode, check); err != nil {
		if errors.Is(err, ErrChanged) {
			return err
		}
		return errs.Wrap(err, errs.VFSIO, "cannot write project.aego")
	}
	p.source = sha256.Sum256(data)
	p.original = &originalDocument{raw: string(data), model: p.model().Clone()}
	return nil
}
