package export

import (
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/projectedit"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project"
)

func (p *Panel) LoadState(s *state.Editor) { p.recent = slices.Clone(s.RecentBuilds) }
func (p *Panel) SaveState(s *state.Editor) { s.RecentBuilds = slices.Clone(p.recent) }
func (p *Panel) remember(entry state.BuildResult) {
	if !entry.Valid() {
		return
	}
	p.recent = slices.DeleteFunc(p.recent, func(prev state.BuildResult) bool { return entry == prev })
	p.recent = append([]state.BuildResult{entry}, p.recent...)
	p.recent = p.recent[:min(len(p.recent), state.RecentBuildLimit)]
}

func (p *Panel) buildTarget() string {
	if p.arch != "" && p.target != "host" && p.target != "web" {
		return p.target + "/" + p.arch
	}
	return p.target
}

func (p *Panel) current() state.BuildResult {
	b := project.BuildPreset{Application: p.application, Target: p.buildTarget(), Mode: p.profile, TrimPrefabs: p.trimPrefabs, PrefabFolders: p.prefabFolders, StartMuted: p.startMuted, Split: p.split, SinglePackage: p.singlePackage, Stored: p.stored, MaxBytes: p.limit, ID: p.selected.ID, Name: p.selected.Name}
	return state.BuildResult{Build: b, Folder: p.out}
}

func (p *Panel) request(out string) services.ExportRequest {
	b := p.current().Build
	req := services.ExportRequest{Application: b.Application, Out: out, Target: b.Target, Profile: b.Mode, MaxBytes: b.MaxBytes, Split: b.Split, SinglePackage: b.SinglePackage, Stored: b.Stored, TrimPrefabs: b.TrimPrefabs, PrefabFolders: b.PrefabFolders, StartMuted: b.StartMuted}
	if b == p.selected {
		req.PresetID = b.ID
	}
	return req
}

func (p *Panel) resetResult() {
	p.msg, p.scroll = "", 0
	p.clearFocus()
	p.rep, p.issues, p.changes = nil, nil, nil
	p.available, p.comparing = false, false
}

func (p *Panel) choose(entry state.BuildResult) {
	if !entry.Valid() || p.running != nil {
		return
	}
	b := entry.Build
	p.application = b.Application
	p.selected = project.BuildPreset{}
	if b.ID != "" && p.d.Project != nil {
		if saved, ok := p.d.Project.BuildPreset(b.ID); ok && b == saved {
			p.selected = b
		}
	}
	p.target, p.arch, _ = strings.Cut(b.Target, "/")
	p.trimPrefabs, p.prefabFolders = b.TrimPrefabs, b.PrefabFolders
	p.split = b.Split
	p.singlePackage = b.SinglePackage
	p.profile, p.startMuted, p.stored, p.limit, p.out = b.Mode, b.StartMuted, b.Stored, b.MaxBytes, entry.Folder
	p.resetResult()
}

func (p *Panel) store(b project.BuildPreset, remove bool, rev string) error {
	src := p.d.Project
	if p.running != nil || src.Revision() != rev {
		return project.ErrChanged
	}
	next := src.Clone()
	i := slices.IndexFunc(next.Builds, func(v project.BuildPreset) bool { return v.ID == b.ID })
	switch {
	case remove:
		if i < 0 || next.Builds[i] != p.selected {
			return project.ErrChanged
		}
		next.Builds = slices.Delete(next.Builds, i, i+1)
		next.DropOverrides(b.ID)
	case i >= 0:
		if next.Builds[i] != p.selected {
			return project.ErrChanged
		}
		if next.Builds[i] == b {
			return nil
		}
		next.Builds[i] = b
	default:
		if b.ID == p.selected.ID {
			return project.ErrChanged
		}
		next.Builds = append(next.Builds, b)
		if p.selected.ID != "" {
			next.CopyOverrides(p.selected.ID, b.ID)
		}
	}
	if err := project.ValidateBuilds(next.Builds); err != nil {
		return err
	}
	title := i18n.Tr("editor.export.edit_presets", "Edit build presets")
	if err := p.presets.ExecTransition(&projectedit.Update{Name: title, Project: src, Before: projectedit.Snapshot{Document: src.Clone()}, After: projectedit.Snapshot{Document: next}}); err != nil {
		return err
	}
	if remove {
		b.Name, b.ID = "", ""
	}
	p.choose(state.BuildResult{Build: b, Folder: p.out})
	return nil
}

func (p *Panel) saveAs(copyPreset bool) {
	rev, entry := p.d.Project.Revision(), p.current()
	b := entry.Build
	title := i18n.Tr("editor.export.save_preset", "Save preset")
	name := b.Name
	if copyPreset {
		title = i18n.Tr("editor.export.clone", "Duplicate preset")
		name += " 2"
	}
	p.d.Ask(context.Question{Title: title, Fields: []string{i18n.Tr("editor.export.preset_name", "Preset name")}, Values: []string{name},
		Buttons: []string{title, i18n.Tr("editor.export.cancel", "Cancel")}, Submit: func(values []string) {
			if len(values) != 1 {
				return
			}
			if b.ID == "" || copyPreset {
				b = b.Duplicate(values[0])
			} else {
				b.Name = strings.TrimSpace(values[0])
			}
			if err := p.store(b, false, rev); err != nil {
				p.msg = err.Error()
			}
		}})
}

func (p *Panel) editPrefabFolders() {
	p.d.Ask(context.Question{Title: i18n.Tr("editor.export.prefab_folders", "Prefab folders"), Fields: []string{i18n.Tr("editor.export.prefab_paths", "Project folders separated by commas")}, Values: []string{p.prefabFolders},
		Buttons: []string{i18n.Tr("editor.export.apply", "Apply"), i18n.Tr("editor.export.cancel", "Cancel")}, Submit: func(values []string) {
			if len(values) != 1 || p.running != nil {
				return
			}
			dirs, err := project.ParsePrefabFolders(strings.TrimSpace(values[0]))
			if err != nil {
				p.msg = i18n.Tr("editor.export.bad_prefab_folders", "Enter up to 32 relative paths, e.g. prefabs/rooms, prefabs/props.")
				return
			}
			p.prefabFolders = strings.Join(dirs, ", ")
			p.resetResult()
		}})
}

func (p *Panel) editLimit() {
	title := i18n.Tr("editor.export.limit", "Output limit")
	p.d.Ask(context.Question{Title: title, Fields: []string{i18n.Tr("editor.export.bytes", "Bytes on disk (0 for no limit)")}, Values: []string{strconv.FormatInt(p.limit, 10)},
		Buttons: []string{i18n.Tr("editor.export.apply", "Apply"), i18n.Tr("editor.export.cancel", "Cancel")}, Submit: func(values []string) {
			if len(values) != 1 || p.running != nil {
				return
			}
			n, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 64)
			if err != nil || n < 0 || n > 1<<42 {
				p.msg = i18n.Tr("editor.export.invalid_limit", "Enter a whole number of bytes from 0 to 4398046511104.")
				return
			}
			p.limit = n
			p.resetResult()
		}})
}

func (p *Panel) historyStep(step func() error) {
	if err := step(); err != nil {
		p.msg = err.Error()
		return
	}
	entry := p.current()
	if b, ok := p.d.Project.BuildPreset(p.selected.ID); ok {
		entry.Build = b
	}
	p.choose(entry)
}
