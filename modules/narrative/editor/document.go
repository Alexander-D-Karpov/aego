// Package editor provides the dialogue document view in the desktop editor.
package editor

import (
	"errors"
	"path"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/narrative"
)

const handlerID = narrative.ID + ".graph"

const starter = `dialogue version=1 {
  entry id="start" {
    name="start" position=[0,64]
    next={id="offer" to="answer"}
  }
  choice id="answer" {
    position=[226,64] fallback={id="empty" to="leave"}
    option id="yes" {text="dialogue.accept" next={id="accepted" to="stay"}}
    option id="no" {text="dialogue.decline" next={id="declined" to="leave"}}
  }
  end id="stay" {result="accept" position=[452,0]}
  end id="leave" {result="decline" position=[452,148]}
}
`

func Hook(r *ext.Registry) error {
	r.Profiler(i18n.T("editor.story.profile", "Story and video"), true, drawStoryProfile)
	if err := registerVideo(r); err != nil {
		return err
	}
	audio := new(audition)
	if err := registerSequence(r, audio); err != nil {
		return err
	}
	ed := r.Editor()
	clip := new(clipboard)
	r.Tick(audio.tick)
	title := i18n.Tr("editor.dialogue.new", "Dialogue graph (.aedialogue)…")
	ask := func(dir string) error {
		docs, pl := ed.Docs, ed.Pipeline
		if docs == nil || pl == nil || docs.InPlay() || ed.CreateAsset == nil {
			return errors.New(i18n.Tr("editor.gameui.need_project", "Open a project in edit mode first."))
		}
		names, sources := presets()
		ed.Ask(context.Question{Title: title, Fields: []string{i18n.Tr("editor.art.source_path", "Source path"), i18n.Tr("editor.gameui.preset", "Preset")}, Values: []string{assetops.UniqueFile(ed, dir, "dialogue", ".aedialogue"), names[0]}, Choices: [][]string{nil, names},
			Buttons: []string{i18n.Tr("editor.art.create", "Create"), i18n.Tr("editor.art.cancel", "Cancel")},
			Submit: func(values []string) {
				if len(values) != 2 || ed.Docs != docs || ed.Pipeline != pl || docs.InPlay() || ed.CreateAsset == nil {
					return
				}
				rel := strings.TrimSpace(values[0])
				if path.Ext(rel) != ".aedialogue" {
					ed.Notify(context.LevelError, i18n.Tr("editor.dialogue.extension", "Choose a path ending in .aedialogue."))
					return
				}
				i := slices.Index(names, values[1])
				if i < 0 {
					ed.Notify(context.LevelError, i18n.Tr("editor.dialogue.invalid_template", "Select a dialogue preset."))
					return
				}
				id, err := ed.CreateAsset(rel, []byte(sources[i]))
				if err == nil {
					_, err = ed.OpenAsset(id)
				}
				if err != nil {
					ed.Notify(context.LevelError, err.Error())
				}
			}})
		return nil
	}
	if err := r.CreateAction(context.CreateAction{Key: handlerID, Name: title, Category: "Files", Icon: "file.dialogue", RunInFolder: ask, Run: func(ids.NodeID) error { return ask(ed.AssetCreateDirectory("assets")) }}); err != nil {
		return err
	}
	return r.DocumentHandler(document.Handler{
		ID: handlerID, Name: i18n.T("editor.dialogue.title", "Dialogue graph"), Icon: "file.dialogue", Kinds: []asset.ArtifactKind{asset.ArtDialogue}, Extensions: []string{".aedialogue"}, TextSource: true,
		Capabilities: document.View | document.EditSource | document.Preview | document.RevealSource | document.EditMetadata,
		Open: func(d *document.AssetDocument) error {
			if d.Source == nil {
				return r.DocumentInspector()(d)
			}
			d.Source.ExplicitSave = true
			d.Source.ValidateSave = func(data []byte) error { _, err := dialogue.Parse(data, d.Path); return err }
			ed.BindSourceJournal(d)
			return r.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
				if current, ok := doc.View.(*graphView); ok {
					return current.draw
				}
				v := &graphView{doc: doc, ed: ed, clipboard: clip, audio: audio}
				doc.View = v
				v.initLayout()
				doc.RevealElement = v.reveal
				return v.draw
			})(d)
		},
	})
}
