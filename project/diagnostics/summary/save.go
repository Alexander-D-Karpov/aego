package summary

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/core/stats"
)

func (p Archive) Save(project string) (string, error) {
	archive := p.archive
	if len(archive) == 0 {
		return "", errors.New("preview the report first")
	}
	return save(project, "diagnostic-", ".zip", archive)
}

func SaveMetrics(project string, metrics *stats.Diagnostics) (string, error) {
	view, _ := metrics.Snapshot()
	data, err := json.MarshalIndent(view, "", "  ")
	if err != nil {
		return "", err
	}
	return save(project, "metrics-", ".json", data)
}

func save(project, prefix, suffix string, archive []byte) (string, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return "", err
	}
	defer root.Close()
	dir := filepath.Join(".aego", "diagnostics")
	if err = root.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	name := filepath.Join(dir, prefix+rand.Text()+suffix)
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(archive)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(name)
		return "", err
	}
	return filepath.Join(project, name), nil
}
