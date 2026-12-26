package addpalette

import (
	"testing"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/res"
	"go.akarpov.ru/aego/gpu/null"
	"go.akarpov.ru/aego/render/icons"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/vfs"
)

func TestEveryCategoryResolvesInAtlas(t *testing.T) {
	v, err := vfs.New(vfs.Mount{Scheme: "engine", Source: res.Source(), ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	set, err := icons.Load(v, texture.NewUploader(null.New()), "engine://icons")
	if err != nil {
		t.Fatal(err)
	}
	for category := range categoryTitles {
		id := CategoryIcon(category)
		for _, scale := range []float32{1, 2} {
			if _, ok := set.Region(id, 16, scale); id == "" || !set.Has(id) || !ok {
				t.Errorf("palette category %q lacks an atlas icon at scale %v (ID %q)", category, scale, id)
			}
		}
	}
}

func TestCategoryIconsAndTitles(t *testing.T) {
	bundle := i18n.Default()
	defer bundle.SetLanguage(bundle.Language())
	for _, category := range []struct{ en, ru, icon string }{
		{"Files", "Файлы", "file.folder"},
		{"Assets", "Ресурсы", "panel.assets"},
		{"Tiles", "Тайлы", "cat.tiles"},
		{"Game UI", "Игровой интерфейс", "cat.gameui"},
		{"Levels", "Уровни", "tiles.level"},
		{"Navigation", "Навигация", "tiles.agent"},
	} {
		if got := CategoryIcon(category.en); got != category.icon {
			t.Errorf("%s category icon = %q, want %q", category.en, got, category.icon)
		}
		for lang, title := range map[string]string{i18n.English: category.en, i18n.Russian: category.ru} {
			bundle.SetLanguage(lang)
			if got := CategoryTitle(category.en); got != title {
				t.Errorf("%s category in %s = %q, want %q", category.en, lang, got, title)
			}
		}
	}
}
