package editor

import (
	"path"
	"strings"

	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
)

func (v *screenView) actions() {
	run := func(fn func()) func() error {
		return func() error {
			v.refresh()
			if v.interact || !v.writable() {
				return v.problem
			}
			v.errorEdit = nil
			fn()
			return v.errorEdit
		}
	}
	copySelection := func() { *v.copy = selectionCopy{v.current, v.selection()} }
	v.doc.Binding.Actions = map[document.EditAction]func() error{
		document.ActionSaveAs: v.saveAs,
		document.ActionCopy:   run(copySelection),
		document.ActionCut: run(func() {
			if v.unlocked() {
				copySelection()
				v.remove()
			}
		}),
		document.ActionPaste:     run(func() { v.cloneGroup(false) }),
		document.ActionDuplicate: run(func() { v.cloneGroup(true) }),
		document.ActionDelete:    run(v.remove),
		document.ActionSelectAll: run(func() {
			v.choose(v.current.Root, false)
			root, _ := v.current.Lookup(v.current.Root)
			for j, id := range root.Children {
				if !v.locked[id] {
					v.choose(id, j != 0 && v.selected != v.current.Root)
				}
			}
		}),
	}
}
func (v *screenView) saveAs() error {
	d, ed := v.doc, v.ed
	if ed.CreateAsset == nil || ed.Pipeline == nil || ed.Docs.InPlay() {
		return nil
	}
	data, rev, err := d.Binding.PreviewSnapshot()
	if err != nil {
		return err
	}
	stem := strings.TrimSuffix(path.Base(d.Path), ".aeui")
	dest := assetops.UniqueFile(ed, path.Dir(d.Path), stem+"-copy", ".aeui")
	ed.Ask(context.Question{
		Title:  i18n.Tr("editor.gameui.copy_screen", "Save screen as…"),
		Fields: []string{i18n.Tr("editor.art.source_path", "Source path")}, Values: []string{dest},
		Buttons: []string{i18n.Tr("editor.common.save", "Save"), i18n.Tr("editor.art.cancel", "Cancel")},
		Submit: func(values []string) {
			if len(values) != 1 || ed.Docs.InPlay() || !d.Binding.PreviewCurrent(rev) {
				return
			}
			if path.Ext(values[0]) != ".aeui" {
				ed.Notify(context.LevelError, i18n.Tr("editor.gameui.extension", "Choose a path ending in .aeui."))
				return
			}
			id, err := ed.CreateAsset(values[0], data)
			if err == nil {
				_, err = ed.OpenAsset(id)
			}
			if err != nil {
				ed.Notify(context.LevelError, err.Error())
			}
		},
	})
	return nil
}
