package addpalette

import (
	"aego/engine/i18n"
	"testing"
)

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
