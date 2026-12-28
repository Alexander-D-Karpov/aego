package refactor

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/project"
)

var writeMu sync.Mutex

func checkFile(path string, want []byte) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
		return fmt.Errorf("%s is not a writable source file", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("%s changed after preview", path)
	}
	return nil
}

func checkEdits(abs func(string) string, edits []Edit) error {
	seen := make(map[string]bool, len(edits))
	for _, e := range edits {
		if !filepath.IsLocal(e.Path) {
			return fmt.Errorf("invalid source path %q", e.Path)
		}
		path := filepath.Clean(abs(e.Path))
		if seen[path] {
			return fmt.Errorf("duplicate source edit for %s", e.Path)
		}
		seen[path] = true
		if err := checkFile(path, e.Before); err != nil {
			return err
		}
	}
	return nil
}

func backupEdits(dir string, edits []Edit) error {
	for _, e := range edits {
		file := filepath.Join(dir, filepath.FromSlash(e.Path))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, writeErr := f.Write(e.Before)
		if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
			return err
		}
	}
	return nil
}

// WriteEdits verifies all sources and creates all backups before publishing the first file.
func WriteEdits(root string, abs func(string) string, backup string, edits []Edit) ([]string, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := checkEdits(abs, edits); err != nil {
		return nil, err
	}
	if backup != "" {
		if !filepath.IsLocal(backup) {
			return nil, errors.New("invalid recovery location")
		}
		if err := backupEdits(filepath.Join(root, filepath.FromSlash(backup)), edits); err != nil {
			return nil, err
		}
	}
	return publishEdits(abs, edits, project.WriteChecked)
}

func publishEdits(abs func(string) string, edits []Edit, write func(string, []byte, []byte) error) ([]string, error) {
	done := make([]string, 0, len(edits))
	for i, e := range edits {
		if err := write(abs(e.Path), e.Before, e.After); err != nil {
			var remaining []string
			for j := i - 1; j >= 0; j-- {
				old := edits[j]
				if undoErr := write(abs(old.Path), old.After, old.Before); undoErr != nil {
					remaining = append(remaining, old.Path)
					err = errors.Join(err, fmt.Errorf("could not restore %s: %w", old.Path, undoErr))
				}
			}
			return remaining, fmt.Errorf("cannot update %s: %w", e.Path, err)
		}
		done = append(done, e.Path)
	}
	return done, nil
}

func WriteAll(abs func(string) string, edits []Edit) error {
	_, err := WriteEdits("", abs, "", edits)
	return err
}

func Reverse(edits []Edit) []Edit {
	out := make([]Edit, len(edits))
	for i, e := range edits {
		e.Before, e.After = e.After, e.Before
		out[i] = e
	}
	return out
}

// PrepareSources retains originals for recovery. Actual writes go through the importer's source journal.
func PrepareSources(root string, abs func(string) string, backup string, edits []Edit) ([]pipeline.SourceEdit, error) {
	if err := checkEdits(abs, edits); err != nil {
		return nil, err
	}
	if len(edits) != 0 {
		if !filepath.IsLocal(backup) {
			return nil, errors.New("invalid recovery location")
		}
		if err := backupEdits(filepath.Join(root, filepath.FromSlash(backup)), edits); err != nil {
			return nil, err
		}
	}
	out := make([]pipeline.SourceEdit, len(edits))
	for i, e := range edits {
		out[i] = pipeline.SourceEdit{Path: e.Path, Before: e.Before, After: e.After}
	}
	return out, nil
}
