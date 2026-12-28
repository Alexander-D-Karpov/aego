package export

import (
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
)

func (p *Panel) clearFocus() {
	p.selectedAsset, p.reveal = ids.AssetID{}, false
	p.assetRows = nil
	p.selectedBounds = mathx.Rect{}
}

func (p *Panel) SelectedAssetRect() mathx.Rect { return p.selectedBounds }

func (p *Panel) SelectedAsset() ids.AssetID { return p.selectedAsset }

func (p *Panel) asset(id ids.AssetID) (services.ExportAsset, int) {
	if p.rep != nil && p.rep.Published && !p.rep.Blocked && !id.IsZero() {
		if p.assetRows == nil {
			p.assetRows = make(map[ids.AssetID]int, len(p.rep.Assets))
			for i := len(p.rep.Assets) - 1; i >= 0; i-- {
				p.assetRows[p.rep.Assets[i].ID] = i
			}
		}
		if i, ok := p.assetRows[id]; ok {
			return p.rep.Assets[i], i
		}
	}
	return services.ExportAsset{}, -1
}

func (p *Panel) footprint(row services.ExportAsset) string {
	var hint string
	if p.builtTarget == "web" {
		hint += "\n" + i18n.Tr("editor.export.startup", "Web startup payload {n} B", i18n.Str("n", strconv.FormatInt(row.Startup, 10)))
	}
	if row.Shared {
		hint += "\n" + i18n.Tr("editor.export.shared", "Includes shared data counted once in the total.")
		hint += " " + i18n.Tr("editor.export.charged", "{n} B counted for this asset", i18n.Str("n", strconv.FormatInt(row.Charged, 10)))
	}
	if reason := p.inclusion(row); reason != "" {
		hint += "\n" + reason
	}
	return hint
}

func (p *Panel) inclusion(row services.ExportAsset) string {
	if row.Root == "" && row.Parent.IsZero() {
		return ""
	}
	other := row.OtherParents
	chain := []string{row.Path}
	for !row.Parent.IsZero() {
		if len(chain) == 6 {
			chain = append(chain, "…")
			break
		}
		parent, i := p.asset(row.Parent)
		if i < 0 {
			return ""
		}
		chain = append(chain, parent.Path)
		row = parent
	}
	slices.Reverse(chain)
	result := strings.Join(chain, " → ")
	if row.Root != "" {
		result = row.Root + " · " + result
	}
	if other > 0 {
		result += "\n" + i18n.Tr("editor.export.additional_uses", "{n} more assets refer to this one", i18n.Str("n", strconv.Itoa(other)))
	}
	return result
}

func (p *Panel) AssetHint(id ids.AssetID) string {
	row, index := p.asset(id)
	if index < 0 {
		return ""
	}
	target := p.builtTarget
	if profile := profileNames()[p.builtProfile]; profile != "" {
		target += " · " + profile
	}
	if p.builtPreset != "" {
		target += " · " + p.builtPreset
	}
	return i18n.Tr("editor.export.from_report", "Build report ({target}) · {bundle} · {n} B stored", i18n.Str("target", target), i18n.Str("bundle", row.Bundle), i18n.Str("n", strconv.FormatInt(row.Stored, 10))) + p.footprint(row)
}

func (p *Panel) FocusAsset(id ids.AssetID) bool {
	if _, i := p.asset(id); i < 0 {
		p.clearFocus()
		return false
	}
	p.selectedBounds = mathx.Rect{}
	p.selectedAsset, p.reveal, p.comparing = id, true, false
	return true
}

func (p *Panel) revealAsset(headers int, rowH, height float32) {
	if !p.reveal || height < rowH {
		return
	}
	p.reveal = false
	if _, i := p.asset(p.selectedAsset); i >= 0 {
		p.scroll = max(0, float32(headers+i)*rowH-(height-rowH)/2)
	}
}
