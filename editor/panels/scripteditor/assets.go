package scripteditor

import (
	"path"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project/refs/scriptlinks"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	CommandExportAsset  = "code.export_asset"
	CommandDependencies = "code.file_dependencies"
)

// boundAsset resolves the declaration against the selected instance. Never pick an arbitrary value when instances differ.
func (p *Panel) boundAsset(off int) ids.AssetID {
	var zero ids.AssetID
	if p.host.d.Docs == nil || !p.synced() {
		return zero
	}
	file, ok := p.file()
	if !ok {
		return zero
	}
	doc := p.host.docs().Edit()
	if doc == nil {
		return zero
	}
	for _, s := range p.host.lang.SymbolsIn(p.snap, file) {
		if s.Kind != langsvc.SymScript || !strings.HasPrefix(s.Detail, scriptHead) || off < int(s.Span.Start) || off >= int(s.Span.End) {
			continue
		}
		full := strings.TrimPrefix(s.Detail, scriptHead)
		td, ok := doc.Scene().Registry().ByName(full)
		if !ok {
			return zero
		}
		for _, f := range s.Children {
			if f.Kind != langsvc.SymField || off < int(f.Selection.Start) || off > int(f.Selection.End) {
				continue
			}
			fd, ok := td.Field(f.Name)
			if !ok || fd.Kind != schema.KindAssetRef {
				return zero
			}
			if s := p.host.debug.session; s != nil && s.Waiting() {
				st, frame := s.Stopped(), s.Selected
				if s.FrameScript(st.ID, frame) == full {
					site := st.Stack[frame]
					if site.File != p.doc.Path || site.SourceHash != p.documentHash() {
						return zero
					}
					raw, _ := s.Asset(st.ID, frame, "self."+f.Name)
					id, _ := ids.ParseAssetID(raw)
					return id
				}
			}
			nodes := attached(doc, full)
			var selected, all []ids.AssetID
			for _, node := range nodes {
				v, err := doc.Props.Get(node, td.ID, fd.ID)
				if err != nil {
					return zero
				}
				all = append(all, v.Asset)
				if p.host.d.Selection != nil && p.host.d.Selection.IsSelected(node) {
					selected = append(selected, v.Asset)
				}
			}
			if len(selected) > 0 {
				all = selected
			}
			if len(all) == 0 {
				return zero
			}
			for _, id := range all {
				if id != all[0] {
					return zero
				}
			}
			return all[0]
		}
	}
	return zero
}

func (p *Panel) prefabArgumentAt(off int) langsvc.StringArgument {
	if off >= 0 && strings.HasSuffix(p.doc.Path, document.ScriptExt) && p.synced() {
		if file, ok := p.file(); ok {
			call := p.host.d.PrefabCall
			if a, ok := langsvc.HostStringAt(p.snap, file, uint32(off)); ok && a.Module == call.Module && a.Function == call.Function {
				return a
			}
		}
	}
	return langsvc.StringArgument{}
}

func (p *Panel) prefabCandidates(off int) (ids.AssetID, string) {
	d := p.host.d
	if d.ShowDependencies != nil && d.AssetID != nil {
		if folder := scriptlinks.DynamicFolder(p.prefabArgumentAt(off)); folder != "" {
			return d.AssetID(p.doc.Path), folder
		}
	}
	return ids.AssetID{}, ""
}

func (p *Panel) assetAt(off int) (ids.AssetID, string) {
	var id ids.AssetID
	if p.host.d.AssetPath == nil {
		return id, ""
	}
	if strings.HasSuffix(p.doc.Path, document.ScriptExt) {
		if name := scriptlinks.PrefabArgument(p.prefabArgumentAt(off)); name != "" && p.host.d.PrefabID != nil {
			id = p.host.d.PrefabID(name)
		}
		if id.IsZero() {
			id = p.boundAsset(off)
		}
	} else if ext := path.Ext(p.doc.Path); strings.HasPrefix(ext, ".ae") || ext == ".meta" {
		c := p.doc.Code
		if off < 0 || off >= c.Len() {
			return id, ""
		}
		l := c.Line(off)
		line := c.LineBytes(l, nil)
		if !strings.Contains(string(line), "asset") {
			return id, ""
		}
		id, _ = ids.ParseAssetID(aetext.AssetAt(line, off-c.LineStart(l)))
	}
	if id.IsZero() {
		return id, ""
	}
	return id, p.host.d.AssetPath(id)
}

func (p *Panel) assetHover(h *hoverState) bool {
	id, rel := p.assetAt(h.off)
	if id.IsZero() {
		if file, folder := p.prefabCandidates(h.off); !file.IsZero() {
			h.info = langsvc.Hover{Signature: folder, Doc: i18n.Tr("editor.scripteditor.prefab_candidates", "F12 lists the prefabs the game can choose from this folder.")}
			h.ok = true
			return true
		}
		return false
	}
	hint := i18n.Tr("editor.scripteditor.asset_jump", "F12 reveals the asset. Shift+F12 shows its references.")
	if rel == "" {
		rel = i18n.Tr("editor.scripteditor.asset_missing", "Missing asset")
		hint = i18n.Tr("editor.scripteditor.asset_repair", "Shift+F12 shows where this ID is used.")
	}
	if fn := p.host.d.ExportHint; fn != nil {
		if build := fn(id); build != "" {
			hint += "\n" + build
		}
	}
	if h.ok {
		h.info.Doc += "\n" + rel + " · " + id.String() + "\n" + hint
	} else {
		h.info = langsvc.Hover{Signature: rel, Doc: id.String() + "\n" + hint}
	}
	h.ok = true
	return true
}

func (p *Panel) navigateAsset(report bool) {
	action := navReferences
	if report {
		action = navReport
	}
	h := p.host
	if h.d.Now != nil && p.waitForCode(action, h.d.Now()) {
		return
	}
	if report {
		if id, _ := p.assetAt(p.cursor()); !id.IsZero() {
			h.d.ShowExportAsset(id)
			return
		}
	} else if p.jumpAsset(true) {
		return
	}
	h.d.Notices.Notify(context.LevelInfo, i18n.Note("editor.scripteditor.no_asset", "Select an asset ID or an AssetRef declaration. For different values, select one owner in the scene."))
}

func (p *Panel) jumpAsset(uses bool) bool {
	id, rel := p.assetAt(p.cursor())
	if id.IsZero() {
		if file, folder := p.prefabCandidates(p.cursor()); !file.IsZero() {
			p.host.d.ShowDependencies(file, folder)
			return true
		}
		return false
	}
	if (uses || rel == "") && p.host.d.AssetUsers != nil {
		p.host.d.AssetUsers(id)
		return true
	}
	if rel != "" && p.host.d.Nav != nil {
		p.host.d.Nav.Open(context.AssetAt(rel))
		return true
	}
	return false
}

// Recheck the selected frame after the popup has released input.
func (h *Host) assetLink(ui *core.Context, wid core.ID, row *mathx.Rect, s *debugger.Session, expr string, selected bool) bool {
	if row.W < row.H || h.d.AssetUsers == nil || h.d.AssetPath == nil {
		return false
	}
	stop, frame := s.Stopped().ID, s.Selected
	raw, ok := s.Asset(stop, frame, expr)
	id, err := ids.ParseAssetID(raw)
	if !ok || err != nil || id.IsZero() {
		return false
	}
	row.W -= row.H
	icon := mathx.Rect{X: row.X + row.W, Y: row.Y, W: row.H, H: row.H}
	clicked := widgets.IconButtonRect(ui, wid, icon, "panel.references")
	path := h.d.AssetPath(id)
	if path == "" {
		path = i18n.Tr("editor.scripteditor.asset_missing", "Missing asset")
	}
	hint := i18n.Tr("editor.scripteditor.inspect_asset", "Find references to {asset} (Shift+Enter)", i18n.Str("asset", path)) + "\n" + id.String()
	if h.d.ExportHint != nil {
		if info := h.d.ExportHint(id); info != "" {
			hint += "\n" + info
		}
	}
	widgets.Tooltip(ui, wid, hint)
	if !clicked && !(selected && ui.Mods().Has(input.ModShift) && enterKey(ui)) {
		return false
	}
	h.queue = append(h.queue, func() {
		if h.debug.session != s || s.Selected != frame {
			return
		}
		if current, live := s.Asset(stop, frame, expr); live && current == raw {
			h.d.AssetUsers(id)
		}
	})
	return true
}
