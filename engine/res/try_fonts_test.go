//go:build aego_try && !aego_runtime && !aego_playground

package res_test

import (
	"fmt"
	"io/fs"
	"testing"

	"go.akarpov.ru/aego/engine/res"
	"go.akarpov.ru/aego/ui/theme"
)

func TestTryMonoAtlasesMatchThemes(t *testing.T) {
	for _, th := range []theme.Theme{theme.Editor(), theme.Light()} {
		for _, density := range []int{1, 2} {
			for _, ext := range []string{"png", "json"} {
				path := fmt.Sprintf("fonts/ui-mono-%g@%d.%s", th.FontSize, density, ext)
				if _, err := fs.Stat(res.FS(), path); err != nil {
					t.Error(err)
				}
			}
		}
	}
}
