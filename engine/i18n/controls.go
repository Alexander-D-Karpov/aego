//go:build !aego_runtime && !aego_playground

package i18n

import "embed"

//go:embed controls/*.aetext
var controls embed.FS

func loadControls(b *Bundle) {
	if err := b.LoadOnce("editor controls", controls, "controls", ""); err != nil {
		panic("i18n: " + err.Error())
	}
}
