//go:build aego_runtime || aego_playground

package i18n

import (
	"strings"
	"testing"
)

func TestPlayerSettingsCatalog(t *testing.T) {
	b := engineBundle()
	en, ru := b.Catalog(English), b.Catalog(Russian)
	if en == nil || ru == nil || len(en.Msgs) != len(ru.Msgs) {
		t.Fatal("incomplete player translations")
	}
	for _, k := range []string{"settings.apply", "setting.display.preset", "editor.projectsettings.no_setting_matches", "setting.narrative.rate"} {
		if en.Msgs[k].Text == "" || ru.Msgs[k].Text == "" || ru.Msgs[k].Text == en.Msgs[k].Text {
			t.Errorf("untranslated game setting %q", k)
		}
	}
	for k := range en.Msgs {
		if !strings.HasPrefix(k, "settings.") && !strings.HasPrefix(k, "setting.") && !strings.HasPrefix(k, "editor.projectsettings.") {
			t.Errorf("unexpected key in game %s", k)
		}
		if _, ok := ru.Msgs[k]; !ok {
			t.Errorf("missing translation for %s", k)
		}
	}
}
