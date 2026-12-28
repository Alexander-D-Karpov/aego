package pipeline

import (
	"errors"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/project"
)

// WithProjectWrite acquires the editor's index lock without scanning or saving a replacement index.
func WithProjectWrite(p *project.Project, write func() error) error {
	if p == nil || write == nil {
		return os.ErrInvalid
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{".aego", ".aego/cache"} {
		if err = root.Mkdir(dir, 0755); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return errors.New("expected a local project cache directory")
		}
	}
	unlock, ok := acquireIndexLock(filepath.Join(p.Root, ".aego", "cache"))
	if !ok {
		return errors.New("project busy: close the editor and other importers before applying")
	}
	defer unlock()
	guard := newPipeline(p.Root, nil, nil)
	if err := guard.CheckSourceRecovery(); err != nil {
		return err
	}
	return guard.GuardSourceWrite(write)
}
