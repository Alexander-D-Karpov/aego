package export

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/engine/i18n"
)

func cacheTitle() string { return i18n.Tr("editor.export.cache", "Installed packages") }
func cacheState(reason string) string {
	switch reason {
	case "current":
		return i18n.Tr("editor.export.cache_current", "Current")
	case "previous":
		return i18n.Tr("editor.export.cache_previous", "Rollback")
	case "trial":
		return i18n.Tr("editor.export.cache_trial", "Trial")
	case "busy":
		return i18n.Tr("editor.export.cache_busy", "In use")
	case "pinned":
		return i18n.Tr("editor.export.cache_pin_state", "Pinned")
	case "":
		return i18n.Tr("editor.export.cache_free", "Unused")
	default:
		return i18n.Tr("editor.export.cache_unknown", "Unrecognized")
	}
}

func (p *Panel) inspectStore(store services.ContentStore, folder string, change func(*tasks.Task) error) {
	if p.running != nil || folder == "" {
		return
	}
	var report services.ContentUsage
	title := cacheTitle()
	p.stage.Store(title)
	p.running = p.d.Tasks.Work(tasks.Spec{Kind: "content", Title: title, Detail: folder}, func(t *tasks.Task) error {
		if change != nil {
			if err := change(t); err != nil {
				return err
			}
		}
		var err error
		report, err = store.ContentUsage(t.Context(), folder)
		return err
	}).Then(func(t *tasks.Task) {
		p.running = nil
		if t.State() == tasks.Canceled {
			return
		}
		if err := t.Err(); err != nil {
			p.d.Ask(context.Question{Title: title, Message: i18n.Tr("editor.export.cache_failed", "Check the selected content store and refresh the list. {error}", i18n.Str("error", err.Error())), Buttons: []string{i18n.Tr("editor.common.ok", "OK")}})
			return
		}
		p.showVersions(store, folder, report)
	})
}

func (p *Panel) showVersions(store services.ContentStore, folder string, report services.ContentUsage) {
	cancel := i18n.Tr("editor.export.cancel", "Cancel")
	q := context.Question{Title: cacheTitle(), Message: folder + "\n" + i18n.Tr("editor.export.cache_total", "{size} on disk, {free} removable", i18n.Str("size", report.Total), i18n.Str("free", report.Removable))}
	if len(report.Versions) == 0 {
		q.Buttons = []string{i18n.Tr("editor.common.ok", "OK")}
		p.d.Ask(q)
		return
	}
	labels := make([]string, len(report.Versions))
	for i, e := range report.Versions {
		name := e.Name
		if len(name) >= 64 {
			name = name[:12] + name[64:]
		}
		labels[i] = strconv.Itoa(i+1) + ". " + name + " · " + e.Size + " · " + cacheState(e.Keep)
		if e.Pinned && e.Keep != "pinned" {
			labels[i] += " · " + cacheState("pinned")
		}
	}
	q.Fields = []string{i18n.Tr("editor.export.cache_version", "Installed version")}
	q.Choices = [][]string{labels}
	q.Values = []string{labels[0]}
	q.Buttons = []string{i18n.Tr("editor.export.cache_details", "Details"), cancel}
	q.Submit = func(values []string) {
		if len(values) != 1 || p.running != nil {
			return
		}
		i := slices.Index(labels, values[0])
		if i >= 0 {
			p.versionActions(store, folder, report.Versions[i])
		}
	}
	p.d.Ask(q)
}

func (p *Panel) versionActions(store services.ContentStore, folder string, v services.ContentVersion) {
	q := context.Question{Title: cacheTitle(), Message: filepath.Join(folder, v.Name) + "\n" + v.Size + " · " + cacheState(v.Keep)}
	refresh := i18n.Tr("editor.export.cache_refresh", "Refresh")
	pin := i18n.Tr("editor.export.cache_pin", "Keep offline")
	if v.Pinned {
		pin = i18n.Tr("editor.export.cache_unpin", "Unpin")
	}
	remove := i18n.Tr("editor.export.cache_remove", "Remove from disk")
	options := []string{refresh}
	if len(v.Name) == 64 && !strings.Contains(v.Name, ".") && v.Keep != "unknown" {
		options = append(options, pin)
	}
	if v.Keep == "" {
		options = append(options, remove)
	}
	q.Fields = []string{i18n.Tr("editor.export.cache_action", "Action")}
	q.Choices = [][]string{options}
	q.Values = []string{refresh}
	cancel := i18n.Tr("editor.export.cancel", "Cancel")
	q.Buttons = []string{i18n.Tr("editor.export.apply", "Apply"), cancel}
	q.Submit = func(values []string) {
		if len(values) != 1 || !slices.Contains(options, values[0]) || p.running != nil {
			return
		}
		switch values[0] {
		case refresh:
			p.inspectStore(store, folder, nil)
		case pin:
			p.inspectStore(store, folder, func(t *tasks.Task) error { return store.PinContent(t.Context(), folder, v.Name, !v.Pinned) })
		case remove:
			p.d.Ask(context.Question{Title: remove, Message: i18n.Tr("editor.export.cache_confirm", "Remove {size} from {path}? Saves may need this version again.", i18n.Str("size", v.Size), i18n.Str("path", filepath.Join(folder, v.Name))), SafeChoice: true, Buttons: []string{remove, cancel}, Then: func(choice int) {
				if choice == 0 {
					p.inspectStore(store, folder, func(t *tasks.Task) error { return store.RemoveContent(t.Context(), folder, v.Name) })
				}
			}})
		}
	}
	p.d.Ask(q)
}
