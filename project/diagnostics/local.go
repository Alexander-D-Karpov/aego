package diagnostics

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.akarpov.ru/aego/core/errs"
)

var errChanged = errors.New("report changed or unavailable, refresh the list")
var errForeign = errors.New("not an owned crash report")

type manifest struct {
	Version  int
	Sections []struct {
		File, SHA256 string
		Bytes        int
	}
}

func Find(root, id string) (CrashReport, error) {
	if len(id) != 64 {
		return CrashReport{}, errChanged
	}
	for _, r := range CrashReports(root) {
		if r.ID == id {
			return r, nil
		}
	}
	return CrashReport{}, errChanged
}

func openBase(root string) (*os.Root, error) {
	p, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	for _, part := range []string{".aego", filepath.Join(".aego", "crash")} {
		st, err := p.Lstat(part)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			return nil, errForeign
		}
	}
	return p.OpenRoot(filepath.Join(".aego", "crash"))
}

func openCurrent(base *os.Root, r CrashReport) (*os.Root, error) {
	name := filepath.Base(r.Dir)
	st, err := base.Lstat(name)
	if err != nil || !st.IsDir() || strings.HasPrefix(name, ".") {
		return nil, errChanged
	}
	d, err := base.OpenRoot(name)
	if err != nil {
		return nil, errChanged
	}
	if current := readCrash(d, name); current.ID != r.ID || current.Revision != r.Revision {
		d.Close()
		return nil, errChanged
	}
	return d, nil
}

// LocalSection never accepts a free-form path and never contributes to the public archive.
func (r CrashReport) LocalSection(root, file string) ([]byte, error) {
	if !slices.Contains(r.Sections, file) {
		return nil, errChanged
	}
	switch file {
	case "events.log", "log.txt", "go.stack", "trace.json", "scene.aescene":
	default:
		return nil, errForeign
	}
	base, err := openBase(root)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	d, err := openCurrent(base, r)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	raw, err := reportData(d, "manifest.json", 16<<10)
	if os.IsNotExist(err) && len(filepath.Base(r.Dir)) <= 25 {
		return reportData(d, file, 8<<20)
	}
	var m manifest
	if err != nil || json.Unmarshal(raw, &m) != nil || m.Version < 1 {
		return nil, errs.Wrap(errChanged, errs.FormatInvalid, "invalid crash report manifest")
	}
	if m.Version != 1 {
		return nil, errs.New(errs.FormatVersion, "unsupported crash report version")
	}
	index := -1
	for i, s := range m.Sections {
		if s.File == file {
			if index >= 0 {
				return nil, errs.Wrap(errChanged, errs.FormatInvalid, "duplicate crash report section")
			}
			index = i
		}
	}
	if index < 0 {
		return nil, errs.Wrap(errChanged, errs.FormatInvalid, "missing crash report section")
	}
	data, err := reportData(d, file, 8<<20)
	if err != nil {
		return nil, err
	}
	s := m.Sections[index]
	if s.Bytes != len(data) || s.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return nil, errs.Wrap(errChanged, errs.FormatInvalid, "crash report section checksum mismatch")
	}
	return data, nil
}

func ownedFiles(d *os.Root, name string) ([]string, string, error) {
	modern := len(name) == 52 && name[25] == '-' && strings.Trim(name[26:], "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
	if modern {
		if _, err := time.Parse("20060102-150405.000000000", name[:25]); err != nil {
			return nil, "", errForeign
		}
	} else if _, err := time.Parse("20060102-150405.000", name); err != nil {
		return nil, "", errForeign
	}
	f, err := d.Open(".")
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	entries, err := f.ReadDir(9)
	if err != nil && !errors.Is(err, io.EOF) || len(entries) > 8 {
		return nil, "", errForeign
	}
	var files []string
	for _, e := range entries {
		switch e.Name() {
		case "info.aetext", "go.stack", "script.stack", "events.log", "trace.json", "log.txt", "scene.aescene", "manifest.json":
		default:
			return nil, "", errForeign
		}
		files = append(files, e.Name())
	}
	if !slices.Contains(files, "info.aetext") || modern != slices.Contains(files, "manifest.json") {
		return nil, "", errForeign
	}
	slices.Sort(files)
	sum := sha256.New()
	total := 0
	for _, key := range files {
		data, err := reportData(d, key, 8<<20)
		total += len(data)
		if err != nil || total > 16<<20 {
			return nil, "", errForeign
		}
		fmt.Fprintf(sum, "%s:%d:", key, len(data))
		sum.Write(data)
	}
	return files, fmt.Sprintf("%x", sum.Sum(nil)), nil
}

// Removal binds the confirmation to the exact local files, including private attachments.
func (r CrashReport) Removal(root string) (string, error) {
	base, err := openBase(root)
	if err != nil {
		return "", err
	}
	defer base.Close()
	d, err := openCurrent(base, r)
	if err != nil {
		return "", err
	}
	defer d.Close()
	_, digest, err := ownedFiles(d, filepath.Base(r.Dir))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(r.ID+digest))), nil
}

func (r CrashReport) Remove(root, confirmation string) error {
	base, err := openBase(root)
	if err != nil {
		return err
	}
	defer base.Close()
	d, err := openCurrent(base, r)
	if err != nil {
		return err
	}
	name := filepath.Base(r.Dir)
	files, digest, err := ownedFiles(d, name)
	d.Close()
	if err != nil {
		return err
	}
	if confirmation != fmt.Sprintf("%x", sha256.Sum256([]byte(r.ID+digest))) {
		return errChanged
	}
	hidden := ".removing-" + rand.Text()
	if err = base.Rename(name, hidden); err != nil {
		return err
	}
	d, err = base.OpenRoot(hidden)
	if err == nil {
		_, again, e := ownedFiles(d, name)
		if e != nil || again != digest {
			err = errChanged
		}
	}
	if err != nil {
		if d != nil {
			d.Close()
		}
		if _, e := base.Lstat(name); os.IsNotExist(e) {
			_ = base.Rename(hidden, name)
		}
		return err
	}
	defer d.Close()
	for _, key := range files {
		if err = d.Remove(key); err != nil {
			return err
		}
	}
	return base.Remove(hidden)
}
