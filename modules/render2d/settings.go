package render2d

import (
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
)

const (
	SectionID            = ID
	DefaultPixelsPerUnit = 64
	PostProcessingKey    = ID + ".postProcessing"
)

type Settings struct {
	PixelsPerUnit int32 `aego:"pixelsPerUnit,min=0"`
}

func DefaultSettings() Settings {
	return Settings{PixelsPerUnit: DefaultPixelsPerUnit}
}

func (s Settings) PPU() float32 {
	if s.PixelsPerUnit <= 0 {
		return DefaultPixelsPerUnit
	}
	return float32(s.PixelsPerUnit)
}

func validateSettings(s *Settings) error {
	if s.PixelsPerUnit < 0 {
		return errs.New(errs.ProjectBadFile, "render2d: pixelsPerUnit must not be negative")
	}
	return nil
}

func registerSettings(r *module.Registry) error {
	if err := module.Struct[Settings](r,
		schema.Name("render2d.Settings"),
		schema.FieldDoc("pixelsPerUnit", "Texture pixels per world unit; a texture dropped into the scene gets size = pixels / this value. Zero uses 64."),
	); err != nil {
		return err
	}
	r.Setting(settings.Desc{
		ID: PostProcessingKey, Kind: schema.KindBool, Default: schema.Bool(true),
		Title: "Camera Post-processing", Doc: "Apply the camera's post-processing effects.",
		Category: settings.CategoryAccessibility, Order: 16, Flags: settings.User | settings.Project | settings.Accessibility,
	})
	r.ProjectSection(module.SectionDesc[Settings]{SettingsGroup: "group/quality",
		ID:       SectionID,
		Former:   []string{"render"},
		Title:    "Render",
		Order:    100,
		Default:  DefaultSettings,
		Validate: validateSettings,
	})
	return nil
}
