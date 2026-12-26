package editor

import (
	"fmt"
	"strings"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/captions"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/render/text/shaped"
)

// These are editorial warnings. The active player typefaces, padding and output determine actual wrapping.
func readingHint(text, lang string, c captions.Cue, length media.Tick, width float32, measure func(string) float32) string {
	if length > 0 && c.End > length {
		return i18n.Tr("editor.dialogue.cue_too_long", "The selected cue extends past the recording.")
	}
	if c.End <= c.Start || text == "" || text == "—" {
		return i18n.Tr("editor.dialogue.missing_text", "Translation missing")
	}
	limit := float64(20)
	switch locales.Base(lang) {
	case "zh", "ja", "ko":
		limit = 10
	}
	cps := float64(len(shaped.Boundaries([]rune(text), nil))-1) * float64(media.Second) / float64(c.End-c.Start)
	lines := 0
	for part := range strings.SplitSeq(text, "\n") {
		lines++
		var used float32
		for word := range strings.FieldsSeq(part) {
			w := measure(word)
			if w > width {
				return i18n.Tr("editor.dialogue.safe_area", "Check safe area in Play")
			}
			if used > 0 {
				used += measure(" ")
			}
			if used+w > width {
				used = 0
				lines++
			}
			used += w
		}
	}
	if lines > 3 {
		return i18n.Tr("editor.dialogue.too_many_lines", "Over three lines")
	}
	if cps > limit {
		return fmt.Sprintf("%s %.1f > %.0f", i18n.Tr("editor.dialogue.cps", "Characters/s"), cps, limit)
	}
	return ""
}
