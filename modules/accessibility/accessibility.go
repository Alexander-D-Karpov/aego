package accessibility

import (
	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/contracts/camera2d"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
)

const (
	ID               = "accessibility"
	KeyReducedMotion = ID + ".reducedMotion"
	KeyScreenShake   = ID + ".screenShake"
	KeyHighContrast  = ID + ".highContrast"
	KeyColorblind    = ID + ".colorblindPalette"
	KeySubtitles     = ID + ".subtitles"
)

const (
	KeyTextScale  = ID + ".textScale"
	KeyFlash      = ID + ".reduceFlashing"
	KeySounds     = ID + ".soundCaptions"
	KeySpeaker    = ID + ".showSpeaker"
	KeySize       = ID + ".subtitleSize"
	KeyInk        = ID + ".subtitleColor"
	KeyBackground = ID + ".subtitleBackground"
	KeyOpacity    = ID + ".subtitleOpacity"
	KeyAlignment  = ID + ".subtitleAlignment"
	KeyLines      = ID + ".subtitleLines"
)

type Module struct{}

func New() Module {
	return Module{}
}

func (Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Builtin: true, DisplayName: "Accessibility", DocsOrder: 140, DocsIcon: "help.about"}
}

func (Module) Register(r *module.Registry) error {
	both := settings.User | settings.Project | settings.Portable
	cat := settings.CategoryAccessibility
	r.Setting(settings.Desc{ID: KeyReducedMotion, Kind: schema.KindBool, Title: "Reduce Motion", Category: cat, Order: 10, Flags: both,
		Doc: "Cameras, particles and transitions cut large or fast motion."})
	r.Setting(settings.Desc{ID: KeyScreenShake, Kind: schema.KindFloat64, Default: schema.Float64(1), Title: "Screen Shake", Category: cat, Order: 20,
		Flags: both, Min: 0, Max: 1, HasMin: true, HasMax: true, Step: 0.05,
		Doc: "Scales camera shake; 0 turns it off."})
	r.Setting(settings.Desc{ID: KeyHighContrast, Kind: schema.KindBool, Title: "High Contrast", Category: cat, Order: 30, Flags: both})
	r.Setting(settings.Desc{ID: KeyColorblind, Kind: schema.KindEnum, Title: "Colorblind Palette", Category: cat, Order: 40, Flags: both,
		Choices: []settings.Choice{
			{Name: "none", Label: "None", Value: schema.Enum(0)},
			{Name: "protanopia", Label: "Protanopia", Value: schema.Enum(1)},
			{Name: "deuteranopia", Label: "Deuteranopia", Value: schema.Enum(2)},
			{Name: "tritanopia", Label: "Tritanopia", Value: schema.Enum(3)},
		}})
	r.Setting(settings.Desc{ID: KeySubtitles, Kind: schema.KindBool, Title: "Subtitles", Category: cat, Order: 50, Flags: both})
	r.Setting(settings.Desc{ID: KeyTextScale, Title: "Text size", Category: cat, Order: 60, Flags: both, Kind: schema.KindFloat64, Default: schema.Float64(1), Min: .75, Max: 2, HasMin: true, HasMax: true, Step: .05, Doc: "Scale text separately from interface geometry."})
	r.Setting(settings.Desc{ID: KeyFlash, Title: "Reduce flashing", Category: cat, Order: 70, Flags: both, Kind: schema.KindBool, Doc: "Keep highlights steady while a control is pressed."})
	r.Setting(settings.Desc{ID: KeySounds, Title: "Sound captions", Category: cat, Order: 80, Flags: both, Kind: schema.KindBool, Doc: "Show cues for important sounds even when audio is muted."})
	r.Setting(settings.Desc{ID: KeySpeaker, Title: "Show speaker", Category: cat, Order: 90, Flags: both, Kind: schema.KindBool, Default: schema.Bool(true)})
	r.Setting(settings.Desc{ID: KeySize, Title: "Subtitle size", Category: cat, Order: 100, Flags: both, Kind: schema.KindFloat64, Default: schema.Float64(22), Min: 12, Max: 64, HasMin: true, HasMax: true, Step: 1})
	r.Setting(settings.Desc{ID: KeyInk, Title: "Subtitle text", Category: cat, Order: 110, Flags: both, Kind: schema.KindColor, Default: schema.Color(mathx.White)})
	r.Setting(settings.Desc{ID: KeyBackground, Title: "Subtitle background", Category: cat, Order: 120, Flags: both, Kind: schema.KindColor, Default: schema.Color(mathx.Gray(0))})
	r.Setting(settings.Desc{ID: KeyOpacity, Title: "Background opacity", Category: cat, Order: 130, Flags: both, Kind: schema.KindFloat64, Default: schema.Float64(.82), Min: 0, Max: 1, HasMin: true, HasMax: true, Step: .05})
	r.Setting(settings.Desc{ID: KeyAlignment, Title: "Subtitle alignment", Category: cat, Order: 140, Flags: both, Kind: schema.KindEnum, Choices: []settings.Choice{
		{Name: "center", Label: "Center", Value: schema.Enum(0)}, {Name: "start", Label: "Start", Value: schema.Enum(1)}, {Name: "end", Label: "End", Value: schema.Enum(2)},
	}})
	r.Setting(settings.Desc{ID: KeyLines, Title: "Maximum subtitle lines", Category: cat, Order: 150, Flags: both, Kind: schema.KindInt64, Default: schema.Int64(3), Min: 1, Max: 8, HasMin: true, HasMax: true, Step: 1})
	r.Provide(access.ProfileKind, access.Preferences{TextScale: KeyTextScale, HighContrast: KeyHighContrast, Motion: KeyReducedMotion, Flash: KeyFlash, Subtitles: KeySubtitles, Sounds: KeySounds, Speaker: KeySpeaker, Size: KeySize, Ink: KeyInk, Background: KeyBackground, Opacity: KeyOpacity, Alignment: KeyAlignment, Lines: KeyLines})
	r.Provide(camera2d.AccessibilityKind, camera2d.Accessibility{ScreenShake: KeyScreenShake, ReducedMotion: KeyReducedMotion})
	return nil
}
