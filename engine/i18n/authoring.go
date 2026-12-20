//go:build !aego_runtime && !aego_playground

package i18n

import "embed"

//go:embed messages/*.aetext data/*.aetext
var messages embed.FS

func loadAuthoring(b *Bundle) {
	if err := b.LoadOnce("engine", messages, "messages", ""); err != nil {
		panic("i18n: " + err.Error())
	}
	if err := b.LoadOnce("engine data", messages, "data", ""); err != nil {
		panic("i18n: " + err.Error())
	}
}
