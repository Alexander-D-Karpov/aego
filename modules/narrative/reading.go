package narrative

import (
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
)

func readingSettings(r *module.Registry) {
	const flags = settings.User | settings.Project
	const cat = settings.CategoryAccessibility
	r.Setting(settings.Desc{ID: ID + ".auto", Kind: schema.KindBool, Title: "Advance dialogue automatically", Category: cat, Order: 180, Flags: flags,
		Doc: "Continue after the reading interval. Answers still require a choice."})
	r.Setting(settings.Desc{ID: ID + ".rate", Kind: schema.KindInt64, Title: "Dialogue speed", Category: cat, Order: 190, Flags: flags,
		Default: schema.Int64(34), Min: 0, Max: 240, HasMin: true, HasMax: true, Step: 1, Doc: "Graphemes per second. Set to zero to reveal the entire line immediately."})
	r.Setting(settings.Desc{ID: ID + ".hold", Kind: schema.KindInt64, Title: "Reading pause", Category: cat, Order: 200, Flags: flags,
		Default: schema.Int64(2500), Min: 500, Max: 20000, HasMin: true, HasMax: true, Step: 250, Unit: "ms", Doc: "Minimum time to read a fully visible line before automatic advance."})
}
