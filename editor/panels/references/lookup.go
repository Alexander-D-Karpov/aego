package references

import (
	"errors"
	"slices"

	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/engine/i18n"
)

func (p *Panel) cancelLookup() {
	if p.lookup != nil {
		p.lookup.Cancel()
		p.lookup = nil
	}
}

func (p *Panel) Close() {
	p.cancelLookup()
	p.version = 0
}

func (p *Panel) resolveNext(start int) {
	for start < len(p.hits) && !p.hits[start].Pending {
		start++
	}
	if start == len(p.hits) {
		return
	}
	end := min(start+40, len(p.hits))
	page := slices.Clone(p.hits[start:end])
	version, target, pl := p.version, p.target, p.d.Pipeline
	title := i18n.Tr("editor.references.loading", "Reading reference locations…")
	p.lookup = p.d.Tasks.Work(tasks.Spec{Kind: "preview", Title: title}, func(t *tasks.Task) error {
		for i, h := range page {
			if t.Canceled() {
				return nil
			}
			page[i] = refs.Resolve(pl, target, h)
			t.SetProgress(float32(i+1) / float32(len(page)))
		}
		return nil
	})
	p.lookup.Then(func(t *tasks.Task) {
		if t != p.lookup {
			return
		}
		p.lookup = nil
		if t.Canceled() {
			p.issue = errors.New(i18n.Tr("editor.references.lookup_cancelled", "Search canceled. Refresh to load all locations."))
			return
		}
		if p.d.Refs.Refresh() != version {
			return
		}
		copy(p.hits[start:end], page)
		p.filterRows()
		p.resolveNext(end)
	})
}
