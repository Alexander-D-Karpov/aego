package project

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"unicode"

	"go.akarpov.ru/aego/core/ids"
)

// BuildApplication overrides the project defaults for one export without renaming the Go module.
type BuildApplication struct {
	AppID       string `json:"appId,omitempty"`
	GameVersion string `json:"gameVersion,omitempty"`
	Icon        string `json:"icon,omitempty"`
	MainScene   string `json:"mainScene,omitempty"`
}

func (a BuildApplication) Check() error {
	if a.AppID != "" && !ids.ApplicationID(a.AppID) {
		return fmt.Errorf("expected a lowercase application ID such as org.example.game")
	}
	if a.GameVersion != "" {
		parts := strings.Split(a.GameVersion, ".")
		if len(parts) != 3 {
			return fmt.Errorf("expected a game version such as 1.2.3")
		}
		for _, part := range parts {
			n, err := strconv.ParseUint(part, 10, 16)
			if err != nil || strconv.FormatUint(n, 10) != part {
				return fmt.Errorf("game version numbers must be between 0 and 65535 without leading zeros")
			}
		}
	}
	if a.Icon != "" && (!fs.ValidPath(a.Icon) || len(a.Icon) > 512 || strings.ContainsAny(a.Icon, "\\:") || strings.IndexFunc(a.Icon, unicode.IsControl) >= 0 || !strings.HasSuffix(strings.ToLower(a.Icon), ".png")) {
		return fmt.Errorf("expected a project-relative PNG icon path")
	}
	if a.MainScene != "" {
		id, err := ids.ParseAssetID(a.MainScene)
		if err != nil || id.IsZero() || id.String() != a.MainScene {
			return fmt.Errorf("invalid startup scene ID")
		}
	}
	return nil
}

func (a BuildApplication) ApplyTo(p *Project) (*Project, error) {
	if err := a.Check(); err != nil {
		return nil, err
	}
	next := p.Clone()
	if a.GameVersion != "" {
		next.GameVersion = a.GameVersion
	}
	if a.Icon != "" {
		next.Icon = a.Icon
	}
	if a.MainScene != "" {
		next.MainScene, _ = ids.ParseAssetID(a.MainScene)
	}
	return next, nil
}
