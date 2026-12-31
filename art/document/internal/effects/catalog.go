package effects

import (
	"embed"
	"fmt"
	"slices"
)

type Template struct {
	ID             string `json:"id"`
	NameEN         string `json:"nameEN"`
	NameRU         string `json:"nameRU"`
	ParticlePreset string `json:"particlePreset"`
}

var effectTemplates = []Template{
	{"dust", "Dust", "Пыль", "Dust"},
	{"spark", "Spark", "Искры", "Spark"},
	{"smoke", "Smoke", "Дым", "Smoke"},
	{"explosion", "Explosion", "Взрыв", "Explosion"},
	{"fire", "Fire", "Огонь", "Fire"},
	{"hit-flash", "Hit Flash", "Вспышка удара", "HitFlash"},
	{"magic-projectile", "Magic Projectile", "Магический снаряд", "MagicProjectile"},
	{"trail", "Trail", "След", "Trail"},
}

//go:embed res
var effectSources embed.FS

// List returns detached, localized catalogue entries shared by all hosts.
func List() []Template { return slices.Clone(effectTemplates) }

func Lookup(id string) (Template, bool) {
	for _, template := range effectTemplates {
		if template.ID == id {
			return template, true
		}
	}
	return Template{}, false
}

// Read returns an independent copy of the versioned starter document.
func Read(id string) ([]byte, error) {
	if _, ok := Lookup(id); !ok {
		return nil, fmt.Errorf("art: unknown effect template %q", id)
	}
	return effectSources.ReadFile("res/" + id + ".aeart")
}
