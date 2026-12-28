package docs

import (
	"strings"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/richtext"
)

type guide struct {
	ref, en, ru string
}

var guides = []guide{
	{context.GuideDebug, "Stop on a script statement", "Остановка на операторе скрипта"},
	{context.GuideProfile, "Find an expensive script call", "Поиск дорогого вызова скрипта"},
	{context.GuideReplay, "Debug a recorded game", "Отладка записанной игры"},
	{context.GuideTests, "Test a script before saving", "Проверка скрипта до сохранения"},
	{context.GuideCrashes, "Crash Reports", "Отчёты о сбоях"},
	{context.GuideSettings, "", ""},
	{context.GuideReferences, "Find References", "Найти ссылки"},
	{context.GuideExport, "aego export", ""},
	{context.GuideContent, "aego content", ""},
	{context.GuideUpgrade, "aego project upgrade", ""},
	{context.GuideExtensions, "", ""},
}

func (g guide) heading() string {
	if g.ru != "" && i18n.Default().Language() == i18n.Russian {
		return g.ru
	}
	return g.en
}

func (p *Panel) Guides() []context.SearchItem {
	if p.reg == nil {
		return nil
	}
	items := make([]context.SearchItem, 0, len(guides))
	for _, g := range guides {
		id, _, _ := strings.Cut(strings.TrimPrefix(g.ref, "ref:"), "#")
		e, ok := p.reg.Get(id)
		if !ok {
			continue
		}
		title := localizedEntry(e).Title
		label := g.heading()
		if label == "" {
			label = title
		}
		items = append(items, context.SearchItem{Label: label, Detail: p.Title() + " · " + title, Loc: context.DocsAt(g.ref, "")})
	}
	return items
}

// Keep the tree selection on the article while history distinguishes its sections.
func (p *Panel) resolve(ref string) (string, bool) {
	if e, ok := p.reg.Resolve(ref); ok {
		return e.ID, true
	}
	ref = strings.TrimPrefix(ref, "ref:")
	for _, g := range guides {
		if g.ref == ref {
			id, _, _ := strings.Cut(ref, "#")
			_, ok := p.reg.Get(id)
			return ref, ok
		}
	}
	return "", false
}

func (p *Panel) revealHeading(ui *core.Context, width float32) {
	if !p.jump || ui.Font() == nil || width <= 0 {
		return
	}
	p.jump = false
	for _, g := range guides {
		if g.ref != p.address || g.en == "" {
			continue
		}
		p.text.Measure(ui, width)
		for _, line := range p.text.Doc().Lines {
			if line.Kind != richtext.HeadingLine {
				continue
			}
			if richtext.PlainText(p.text.Blocks()[line.Block].Spans) == g.heading() {
				p.text.Scroll = line.Y
				return
			}
		}
	}
	p.address = p.current
	p.text.Scroll = 0
}
