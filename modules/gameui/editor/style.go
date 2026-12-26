package editor

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/ui/widgets"
)

var styleStates = [...]uidoc.State{0, uidoc.Hover, uidoc.Pressed, uidoc.Focus, uidoc.Selected, uidoc.Disabled}
var styleNames = [...]string{"", "hover", "pressed", "focus", "selected", "disabled"}

func (p fields) picker(key, label string, current ids.AssetID, kinds ...asset.ArtifactKind) (aetext.Value, bool) {
	var empty aetext.Value
	ui := p.ui
	if p.ed.Pipeline == nil {
		return empty, false
	}
	ui.PushID(key)
	defer ui.PopID()
	row := widgets.Field(ui, label)
	id := ui.ID("picker")
	name := "…"
	if !current.IsZero() {
		name = current.Short()
	}
	thumb := func(r mathx.Rect, assetID ids.AssetID) {
		if p.ed.Thumbs != nil && !assetID.IsZero() && key == "sprite" {
			if reg, ok := p.ed.Thumbs.ByID(assetID); ok {
				r.W = r.H
				ui.List().Texture(reg, r, mathx.White)
			}
		}
	}
	clear := row
	clear.X += row.W - row.H
	clear.W = row.H
	row.W -= clear.W + 2
	if widgets.ButtonRect(ui, ui.ID("clear"), clear, "×") {
		return empty, true
	}
	thumb(row, current)
	if key == "sprite" {
		row.X += row.H
		row.W -= row.H
	}
	if widgets.ButtonRect(ui, ui.ID("open"), row, name) {
		p.inspectors.query = ""
		ui.OpenPopup(id, mathx.Vec2{X: row.X, Y: row.Y + row.H})
	}
	if !ui.BeginPopup(id, 320) {
		return empty, false
	}
	defer ui.EndPopup()
	widgets.SearchField(ui, ui.ID("query"), ui.Cursor().Next(0), &p.inspectors.query)
	q := strings.ToLower(strings.TrimSpace(p.inspectors.query))
	items := slices.DeleteFunc(p.ed.Pipeline.Assets(), func(a pipeline.AssetInfo) bool {
		return a.ID == p.doc.Asset || !slices.Contains(kinds, a.Kind) || q != "" && !strings.Contains(strings.ToLower(a.Path), q)
	})
	if len(items) == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.references.no_matching_assets", "No matching assets"))
	}
	for _, a := range items[:min(len(items), 50)] {
		r := ui.Cursor().Next(0)
		thumb(r, a.ID)
		if key == "sprite" {
			r.X += r.H
			r.W -= r.H
		}
		if widgets.ButtonRect(ui, ui.ID(a.Path), r, a.Path) {
			ui.ClosePopup(id)
			return aetext.AssetRef(a.ID.String()), true
		}
	}
	return empty, false
}
func (p fields) style() {
	idx := p.at(p.e.ID)
	if idx < 0 {
		return
	}
	e, ui, a := p.e, p.ui, &p.inspectors
	if x, ok := p.picker("theme", i18n.Tr("editor.gameui.theme", "Theme"), p.current.Theme, asset.ArtUIDocument); ok {
		n := p.current.Source()
		if x.Kind == aetext.VInvalid {
			n.RemoveField("theme")
		} else {
			n.SetField("theme", x)
		}
		p.commit(uidoc.Parse(aetext.Write(n), p.doc.Path))
	}
	if !p.current.Theme.IsZero() && widgets.Button(ui, i18n.Tr("editor.gameui.theme_source", "Open theme source")) {
		_, p.errorEdit = p.ed.OpenAsset(p.current.Theme)
	}
	p.text("variant", i18n.Tr("editor.gameui.variant", "Variant"), e.Appearance.Variant)
	widgets.Combo(ui, ui.ID("state"), widgets.Field(ui, i18n.Tr("editor.gameui.state", "Preview state")), &a.state, []string{i18n.Tr("editor.gameui.default", "Default"), i18n.Tr("editor.gameui.hover", "Hover"), i18n.Tr("editor.gameui.pressed", "Pressed"), i18n.Tr("editor.gameui.focus", "Focus"), i18n.Tr("editor.gameui.selected", "Selected"), i18n.Tr("editor.gameui.disabled", "Disabled")}, false)
	flags := styleStates[a.state]
	names := []string{i18n.Tr("editor.gameui.fill", "Fill"), i18n.Tr("editor.gameui.ink", "Text color"), i18n.Tr("editor.gameui.border", "Border"), i18n.Tr("editor.gameui.ring", "Focus ring"), i18n.Tr("editor.gameui.tint", "Tint")}
	widgets.Combo(ui, ui.ID("rule"), widgets.Field(ui, i18n.Tr("editor.gameui.rule", "Theme rule")), &a.rule, names, false)
	field := [...]string{"fill", "ink", "border", "focusColor", "tint"}[a.rule]
	var chain []string
	st := p.tpl.Items[idx].Style(flags, func(layer string, b uidoc.Property) {
		if b&uidoc.Properties[field] != 0 {
			chain = append(chain, layer)
		}
	})
	name := field + styleNames[a.state]
	if a.themeKey != name {
		a.themeKey = name
		a.color = [...]mathx.Color{st.Fill, st.Ink, st.Border, st.Focus, st.Tint}[a.rule]
	}
	if widgets.ColorField(ui, ui.ID("ruleColor"), widgets.Field(ui, e.Kind), &a.color, false).End {
		p.commit(p.current.SetRule(e.Kind, e.Appearance.Variant, styleNames[a.state], field, aetext.Color(a.color.SRGBA32())))
	}
	widgets.LabelWrapped(ui, strings.Join(chain, " → "), false)
	if widgets.Button(ui, i18n.Tr("editor.gameui.reset_rule", "Reset theme property")) {
		p.commit(p.current.SetRule(e.Kind, e.Appearance.Variant, styleNames[a.state], field, aetext.Value{}))
	}
	widgets.LabelDim(ui, i18n.Tr("editor.gameui.local", "Override"))
	if x, ok := p.picker("font", i18n.Tr("editor.gameui.font", "Font"), st.Font, asset.ArtFont); ok {
		p.change("font", x)
	}
	if x, ok := p.picker("sprite", i18n.Tr("editor.gameui.sprite", "Image"), st.Sprite, asset.ArtTexture, asset.ArtSpriteRegion); ok {
		p.change("sprite", x)
	}
	p.number("fontSize", i18n.Tr("editor.gameui.font_size", "Font size"), st.FontSize)
	p.number("leading", i18n.Tr("editor.gameui.leading", "Line height"), st.Leading)
	p.number("duration", i18n.Tr("editor.gameui.duration", "Transition (s)"), st.Duration)
	p.number("borderWidth", i18n.Tr("editor.gameui.thickness", "Border width"), st.BorderWidth)
	p.enum("cursor", i18n.Tr("editor.gameui.cursor", "Cursor"), st.Cursor, "arrow", "hand", "text", "crosshair")
	p.flag("wrapText", i18n.Tr("editor.gameui.wrap", "Wrap text"), e.Appearance.Wrap)
	if e.Kind == "label" {
		pos := e.Appearance.CaptionRegion
		if pos == "" {
			pos = "none"
		}
		p.enum("captionRegion", i18n.Tr("editor.gameui.caption_region", "Subtitle region"), pos, "none", "top", "bottom")
	}
	if e.Kind == "notice" {
		p.flag("worldAnchor", i18n.Tr("editor.gameui.world_anchor", "Follow world position"), e.Appearance.WorldAnchor)
	}
	if e.Kind == "image" {
		pos := e.Appearance.Portrait
		if pos == "" {
			pos = "none"
		}
		p.enum("portrait", i18n.Tr("editor.gameui.speaker_portrait", "Speaker portrait"), pos, "none", "active", "left", "center", "right")
	}
	p.enum("imageMode", i18n.Tr("editor.gameui.image_mode", "Image mode"), e.Appearance.ScaleMode, "native", "contain", "cover", "stretch", "nine")
	if e.Appearance.ScaleMode == "nine" {
		s := e.Appearance.Slice
		p.number("slice", "9-slice", float32(s[0]), float32(s[1]), float32(s[2]), float32(s[3]))
	}
	p.flag("directional", i18n.Tr("editor.gameui.directional", "Mirror icon in RTL"), e.Appearance.Directional)
	p.flag("flipX", i18n.Tr("editor.gameui.flip_x", "Flip X"), e.Appearance.FlipX)
	p.flag("flipY", i18n.Tr("editor.gameui.flip_y", "Flip Y"), e.Appearance.FlipY)
	p.flag("pixelArt", i18n.Tr("editor.gameui.nearest", "Pixel art"), e.Appearance.PixelArt)
}
