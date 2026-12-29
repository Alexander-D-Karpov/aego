package save

import (
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/platform"
)

type SlotInfo struct {
	Slot    string
	Path    string
	Size    int64
	Mod     time.Time
	Meta    Meta
	Preview string
	Err     error
}

type Store struct {
	writes  sync.Mutex
	publish sync.Mutex
	dir     string
	files   platform.UserFS
}

func NewStore(dir string) *Store {
	return NewStoreFS(dir, platform.UserFiles())
}

func NewStoreFS(dir string, files platform.UserFS) *Store {
	return &Store{dir: dir, files: files}
}

func ValidSlot(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) Path(slot string) (string, error) {
	if !ValidSlot(slot) {
		return "", errs.New(errs.PlatformConfig, "slot name may use letters, digits, - and _", log.F("slot", slot))
	}
	return filepath.Join(s.dir, slot+Ext), nil
}

func previewOf(path string) string {
	return strings.TrimSuffix(path, Ext) + PreviewExt
}

// WriteGame preserves a slot from another content set until the user explicitly deletes it.
func (s *Store) WriteGame(slot string, doc *Doc) error {
	return s.WriteChecked(slot, doc, nil)
}

func (s *Store) WriteChecked(slot string, doc *Doc, check func(ids.AssetID) error) error {
	if doc == nil {
		return errs.New(errs.SceneIOParse, "missing save data")
	}
	if err := doc.Meta.CheckContent(doc.Meta.Content); err != nil {
		return err
	}
	return s.write(slot, Encode(doc), nil, func() error {
		prior, err := s.Load(slot)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := prior.Meta.CheckContent(doc.Meta.Content); err != nil {
			return err
		}
		if check != nil && !prior.Meta.Scene.IsZero() && prior.Meta.Scene != doc.Meta.Scene {
			return check(prior.Meta.Scene)
		}
		return nil
	})
}

func (s *Store) Write(slot string, data, preview []byte) error {
	return s.write(slot, data, preview, nil)
}

func (s *Store) write(slot string, data, preview []byte, check func() error) error {
	path, err := s.Path(slot)
	if err != nil {
		return err
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	if err := s.publishSlot(slot, path, data, preview, check); err != nil {
		return err
	}
	// A load may already delete the published slot. Only a new writer needs to wait for the old preview cleanup.
	if len(preview) == 0 {
		s.files.Remove(previewOf(path))
	}
	return nil
}

func (s *Store) publishSlot(slot, path string, data, preview []byte, check func() error) error {
	s.publish.Lock()
	defer s.publish.Unlock()
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	if err := s.files.WriteFile(path, data); err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot write the save").With(log.F("slot", slot))
	}
	if len(preview) > 0 {
		if err := s.files.WriteFile(previewOf(path), preview); err != nil {
			return errs.Wrap(err, errs.VFSIO, "cannot write the save preview").With(log.F("slot", slot))
		}
	}
	return nil
}

func (s *Store) Read(slot string) ([]byte, error) {
	path, err := s.Path(slot)
	if err != nil {
		return nil, err
	}
	data, err := s.files.ReadFile(path)
	if err != nil {
		return nil, errs.Wrap(err, errs.VFSIO, "cannot read the save").With(log.F("slot", slot))
	}
	return data, nil
}

func (s *Store) Load(slot string) (*Doc, error) {
	data, err := s.Read(slot)
	if err != nil {
		return nil, err
	}
	return Decode(data, slot+Ext)
}

func (s *Store) Exists(slot string) bool {
	path, err := s.Path(slot)
	if err != nil {
		return false
	}
	_, err = s.files.Stat(path)
	return err == nil
}

func (s *Store) Delete(slot string) error {
	s.publish.Lock()
	defer s.publish.Unlock()
	path, err := s.Path(slot)
	if err != nil {
		return err
	}
	if err := s.files.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errs.Wrap(err, errs.VFSIO, "cannot delete the save").With(log.F("slot", slot))
	}
	s.files.Remove(previewOf(path))
	return nil
}

func (s *Store) List() []SlotInfo {
	entries, err := s.files.List(s.dir)
	if err != nil {
		return nil
	}
	var out []SlotInfo
	for _, e := range entries {
		if e.Dir || !strings.HasSuffix(e.Name, Ext) {
			continue
		}
		slot := strings.TrimSuffix(e.Name, Ext)
		path := filepath.Join(s.dir, e.Name)
		info := SlotInfo{Slot: slot, Path: path, Size: e.Size, Mod: e.Mod}
		if data, err := s.files.ReadFile(path); err != nil {
			info.Err = err
		} else if d, err := Decode(data, e.Name); err != nil {
			info.Err = err
		} else {
			info.Meta = d.Meta
		}
		if _, err := s.files.Stat(previewOf(path)); err == nil {
			info.Preview = previewOf(path)
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mod.After(out[j].Mod) })
	return out
}
