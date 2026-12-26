package editor

import (
	"fmt"
	"io"
	"os"
	"path"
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
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/locindex"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/ui/widgets"
)

const catalogHandler = gameui.ID + ".translations"

func catalogStarter(tag string) ([]byte, error) {
	tag, err := locales.Canonical(tag)
	if err != nil {
		return nil, err
	}
	t := &locales.Table{Version: locales.Version, Default: tag, Languages: []locales.Language{{Tag: tag}}, Entries: []locales.Entry{}}
	return t.Write()
}

func registerCatalog(r *ext.Registry, views map[*document.AssetDocument]*screenView) error {
	ed := r.Editor()
	name := i18n.Tr("editor.gameui.new_catalog", "Game translations (.aeloc)…")
	ask := func(dir string) error {
		if ed.Docs == nil || ed.CreateAsset == nil || ed.Docs.InPlay() {
			return fmt.Errorf("%s", i18n.Tr("editor.gameui.need_project", "Open a project in edit mode first."))
		}
		docs := ed.Docs
		ed.Ask(context.Question{Title: name, Fields: []string{i18n.Tr("editor.art.source_path", "Source path"), i18n.Tr("editor.gameui.source_language", "Source language")}, Values: []string{assetops.UniqueFile(ed, dir, "translations", ".aeloc"), "en"},
			Buttons: []string{i18n.Tr("editor.art.create", "Create"), i18n.Tr("editor.art.cancel", "Cancel")},
			Submit: func(values []string) {
				if docs != ed.Docs || ed.Docs.InPlay() || len(values) != 2 {
					return
				}
				if ed.Pipeline != nil {
					for _, a := range ed.Pipeline.Assets() {
						if a.Kind == asset.ArtLocales {
							_, err := ed.OpenAsset(a.ID)
							if err != nil {
								ed.Notify(context.LevelError, err.Error())
							}
							return
						}
					}
				}
				data, err := catalogStarter(values[1])
				if path.Ext(values[0]) != ".aeloc" {
					err = fmt.Errorf("%s", i18n.Tr("editor.gameui.loc_extension", "Choose a path ending in .aeloc."))
				}
				if err == nil {
					var id ids.AssetID
					id, err = ed.CreateAsset(values[0], data)
					if err == nil {
						_, err = ed.OpenAsset(id)
					}
				}
				if err != nil {
					ed.Notify(context.LevelError, err.Error())
				}
			}})
		return nil
	}
	if err := r.CreateAction(context.CreateAction{Key: catalogHandler, Name: name, Category: "Files", Icon: "file.locales", RunInFolder: ask, Run: func(ids.NodeID) error { return ask(ed.AssetCreateDirectory("assets")) }}); err != nil {
		return err
	}
	return r.DocumentHandler(document.Handler{
		ID: catalogHandler, Name: i18n.T("editor.gameui.catalog", "Game translations"), Icon: "file.locales", Kinds: []asset.ArtifactKind{asset.ArtLocales}, Extensions: []string{".aeloc"}, TextSource: true,
		Capabilities: document.View | document.EditSource | document.Preview | document.RevealSource | document.EditMetadata,
		Open: func(d *document.AssetDocument) error {
			if d.Source == nil {
				return r.DocumentInspector()(d)
			}
			d.Source.ExplicitSave = true
			d.Source.ValidateSave = func(src []byte) error { _, err := locales.Parse(src); return err }
			ed.BindSourceJournal(d)
			return r.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
				if current, ok := doc.View.(*catalogView); ok {
					return current.draw
				}
				v := &catalogView{ed: ed, doc: doc, views: views}
				doc.View = v
				doc.RevealElement = v.revealKey
				return v.draw
			})(d)
		},
	})
}

type catalogView struct {
	ed                          *context.Editor
	doc                         *document.AssetDocument
	views                       map[*document.AssetDocument]*screenView
	rev, assets                 uint64
	table                       *locales.Prepared
	index                       *locindex.Index
	locations                   map[string]ids.AssetID
	query, language, form, note string
	selected, filter, format    int
	loaded                      bool
	problem, issue              error
	plan                        *locales.Plan
	scroll, height, details     float32
	bar, side                   widgets.ScrollState
}

func (v *catalogView) refresh() {
	rev := v.doc.Source.Code.Rev()
	if v.loaded && v.rev == rev && v.assets == v.ed.AssetRev {
		return
	}
	v.loaded, v.rev, v.assets = true, rev, v.ed.AssetRev
	v.table, v.problem = locales.Parse(v.doc.Source.Code.Bytes())
	v.plan = nil
	if v.problem != nil {
		return
	}
	if !v.table.Graph.Has(v.language) {
		v.language = v.table.Default
	}
	if v.form == "" {
		v.form = locales.Other
	}
	v.selected = max(0, min(v.selected, len(v.table.Entries)-1))
	v.scan()
}
func (v *catalogView) scan() {
	v.index = locindex.New(v.table)
	v.locations = map[string]ids.AssetID{}
	if v.ed.Pipeline == nil {
		return
	}
	for _, a := range v.ed.Pipeline.Assets() {
		ext := path.Ext(a.Path)
		if ext != ".aeui" && ext != ".aes" && ext != ".aedialogue" {
			continue
		}
		v.locations[a.Path] = a.ID
		src := v.ed.Docs.Script(a.Path)
		if d := v.ed.Docs.AssetDocument(a.ID); d != nil && d.Source != nil {
			src = d.Source
		}
		var b []byte
		var err error
		if src != nil {
			b = src.Code.Bytes()
		} else {
			b, err = v.read(a.Path)
		}
		if err == nil {
			if ext == ".aes" {
				err = v.index.Script(a.Path, b)
			} else if ext == ".aedialogue" {
				err = v.index.Dialogue(a.Path, b)
			} else {
				var d *uidoc.Document
				d, err = uidoc.Parse(b, a.Path)
				if err == nil {
					v.index.Screen(a.Path, d)
				}
			}
		}
		if err != nil {
			v.issue = err
		}
	}
}

func (v *catalogView) read(rel string) ([]byte, error) {
	f, err := os.OpenInRoot(v.ed.Docs.Abs("."), rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, locales.MaxSource+1))
	if len(b) > locales.MaxSource {
		return nil, fmt.Errorf("%s too large", rel)
	}
	return b, err
}

func (v *catalogView) revealKey(key string) bool {
	v.refresh()
	if v.problem != nil || v.table == nil {
		return false
	}
	index, ok := v.table.Keys[key]
	if !ok {
		return false
	}
	v.query = v.table.Entries[index].Key()
	v.filter, v.scroll, v.details = 0, 0, 0
	v.selected = index
	v.form = locales.Other
	v.scan()
	return true
}

func (v *catalogView) jump(u locindex.Use) {
	if u.Line != 0 && v.ed.OpenScript != nil {
		v.ed.OpenScript(u.Path, u.Line)
		return
	}
	doc, err := v.ed.OpenAsset(v.locations[u.Path])
	if err != nil {
		v.issue = err
		return
	}
	if doc.RevealElement != nil && doc.RevealElement(u.Element) {
		return
	}
	if screen := v.views[doc]; screen != nil {
		screen.refresh()
		screen.language = v.language
		screen.selected, _ = ids.ParseNodeID(u.Element)
		screen.extra = nil
		screen.section = 5
	}
}

func (v *catalogView) edit(fn func(*locales.Table) error) {
	if v.table == nil {
		return
	}
	t := v.table.Clone()
	if err := fn(t); err != nil {
		v.issue = err
		return
	}
	b, err := t.Write()
	if err == nil {
		err = ApplyCatalog(v.ed, v.doc, v.rev, b)
	}
	v.issue = err
}

func (v *catalogView) planImport(format string, b []byte) {
	v.plan = nil
	var saved *locales.Table
	if v.doc.Dirty() {
		data, err := v.read(v.doc.Path)
		if err != nil {
			v.issue = err
			return
		}
		p, err := locales.Parse(data)
		if err != nil {
			v.issue = err
			return
		}
		saved = p.Table
	}
	v.plan, v.issue = v.table.Import(format, b, saved)
}

func (v *catalogView) applyPlan() {
	if v.plan == nil {
		return
	}
	next, err := v.plan.Apply(v.table.Table)
	if err != nil {
		v.issue = err
		return
	}
	v.edit(func(t *locales.Table) error { *t = *next; return nil })
}

func (v *catalogView) exchange(format string, write bool) {
	rev, docs := v.rev, v.ed.Docs
	v.ed.Ask(context.Question{Title: i18n.Tr("editor.gameui.exchange", "Translation exchange"), Fields: []string{i18n.Tr("editor.gameui.exchange_path", "File in project")}, Values: []string{"translations-" + v.language + "." + format}, Buttons: []string{i18n.Tr("editor.gameui.continue", "Continue"), i18n.Tr("editor.art.cancel", "Cancel")}, Submit: func(values []string) {
		if len(values) != 1 || v.ed.Docs != docs || docs.AssetDocument(v.doc.Asset) != v.doc || v.rev != rev || v.doc.Source.Code.Rev() != rev {
			return
		}
		rel := strings.TrimSpace(values[0])
		if path.Ext(rel) != "."+format || strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			v.issue = fmt.Errorf("expected a .%s file in the project", format)
			return
		}
		if !write {
			b, err := v.read(rel)
			if err != nil {
				v.issue = err
				return
			}
			v.planImport(format, b)
			return
		}
		b, err := v.table.Export(format, v.language)
		if err != nil {
			v.issue = err
			return
		}
		root, err := os.OpenRoot(docs.Abs("."))
		if err != nil {
			v.issue = err
			return
		}
		defer root.Close()
		file, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			_, err = file.Write(b)
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		}
		v.issue = err
		if err == nil {
			v.note = rel
		}
	}})
}

// ApplyCatalog guards structured and automated edits with the same document revision as the grid.
func ApplyCatalog(ed *context.Editor, d *document.AssetDocument, revision uint64, data []byte) error {
	return ed.ApplyDocumentSource(d, catalogHandler, revision, data)
}
