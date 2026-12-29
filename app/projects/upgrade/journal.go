//go:build !js

package upgrade

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/vfs/osfs"
)

// Store only the identity of the chosen backup. A project cannot direct recovery to an arbitrary path.
type intent struct{ op, id, location string }

func location(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return hash([]byte(path)), nil
}

func readIntent(src string) (intent, error) {
	var in intent
	if err := project.CheckUpgrade(src); !errors.Is(err, project.ErrUpgradePending) {
		return in, err
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return in, err
	}
	defer root.Close()
	st, err := root.Lstat(project.UpgradeMarker)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 160 {
		return in, errors.New("invalid project upgrade marker")
	}
	file, err := root.Open(project.UpgradeMarker)
	if err != nil {
		return in, err
	}
	defer file.Close()
	b, err := io.ReadAll(io.LimitReader(file, 161))
	if err != nil {
		return in, err
	}
	parts := strings.Fields(string(b))
	if len(parts) != 3 || parts[0] != "apply" && parts[0] != "rollback" {
		return in, errors.New("invalid project upgrade operation")
	}
	for _, part := range parts[1:] {
		if _, err := hex.DecodeString(part); err != nil || len(part) != 64 {
			return in, errors.New("invalid project upgrade identity")
		}
	}
	return intent{parts[0], parts[1], parts[2]}, nil
}

func (i intent) matches(backup, id string) error {
	key, err := location(backup)
	if err != nil {
		return err
	}
	if i.id != id || i.location != key {
		return fmt.Errorf("resume interrupted %s with the original backup for plan %s", i.op, i.id)
	}
	return nil
}

// Interrupted returns only a launcher-created sibling. Custom backup locations require explicit CLI selection.
func Interrupted(src string) (Status, error) {
	in, err := readIntent(src)
	if err != nil || in.op == "" {
		return Status{}, err
	}
	backup := filepath.Clean(src) + ".backup-" + in.id[:10]
	if err := in.matches(backup, in.id); err != nil {
		return Status{}, fmt.Errorf("%w (%s %s)", project.ErrUpgradePending, in.op, in.id)
	}
	return Status{Backup: backup, ID: in.id, Pending: in.op}, nil
}

func beginIntent(src, backup, id, op string) error {
	path := filepath.Join(src, project.UpgradeMarker)
	in, err := readIntent(src)
	if err != nil {
		return err
	}
	if in.op != "" {
		if in.op != op {
			return project.ErrUpgradePending
		}
		return in.matches(backup, id)
	}
	key, err := location(backup)
	if err != nil {
		return err
	}
	data := []byte(op + " " + id + " " + key + "\n")
	if err := requireSpace(filepath.Dir(path), int64(len(data)), osfs.AvailableBytes); err != nil {
		return err
	}
	if err := project.WriteAtomic(path, data); err != nil {
		return err
	}
	return flush(filepath.Dir(path))
}
