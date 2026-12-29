package project

import (
	"errors"
	"os"
	"path/filepath"
)

const UpgradeMarker = ".aego/upgrade.pending"

var ErrUpgradePending = errors.New("interrupted project update: reopen in the launcher or run 'aego project upgrade status' with the original backup and plan ID")

// CheckUpgrade prevents imports from observing an uncommitted settings change.
func CheckUpgrade(root string) error {
	_, err := os.Lstat(filepath.Join(root, UpgradeMarker))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrUpgradePending
}
