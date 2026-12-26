package editor

import (
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/ui/widgets"
)

func drawProfile(ed *context.Editor) {
	h := gameui.Of(ed.PlayWorld())
	if h == nil {
		return
	}
	p := h.Profile()
	widgets.Label(ed.UI, i18n.Tr("editor.gameui.work", "{screens} screens, {items} elements, {commands} commands", i18n.Int("screens", int64(p.Screens)), i18n.Int("items", int64(p.Elements)), i18n.Int("commands", int64(p.Commands))))
	widgets.Label(ed.UI, i18n.Tr("editor.gameui.updates", "{layouts} layout passes, {views} viewport changes, {updates} binding updates", i18n.Int("layouts", int64(p.Layouts)), i18n.Int("views", int64(p.Viewports)), i18n.Int("updates", int64(p.Bindings))))
	count := func(k string, v uint64) i18n.Arg { return i18n.Int(k, int64(v)) }
	widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.bindingStats", "{sources} sources, {links} bindings, {listeners} listeners", count("sources", p.Sources), count("links", p.Links), count("listeners", p.Listeners)))
	widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.rowStats", "Rows visible {visible}, retained {held}, created {total}", count("visible", p.Rows), count("held", p.RowCapacity), count("total", p.RowsCreated)))
	widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.runStats", "{measure} measures, {shape} text runs, {hits} reused", count("measure", p.Measures), count("shape", p.Shapes), count("hits", p.TextHits)))
	widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.atlasStats", "Glyphs {hits} hits, {misses} misses, {pages} textures, {kb} KiB", count("hits", p.GlyphHits), count("misses", p.GlyphMisses), count("pages", p.Pages), count("kb", p.PageBytes/1024)))
	widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.uploadStats", "Font data {font} B, {uploads} uploads, {bytes} B uploaded", count("font", p.FontBytes), count("uploads", p.Uploads), count("bytes", p.UploadBytes)))
	timing := p.Timing
	if widgets.Checkbox(ed.UI, i18n.Tr("editor.gameui.measure", "Measure cumulative CPU time"), &timing.Enabled) {
		h.Measure(timing.Enabled)
		timing = h.Profile().Timing
	}
	if timing.Enabled {
		widgets.Label(ed.UI, i18n.Tr("editor.gameui.inputs", "Input and focus {input} µs, bindings {bind} µs", i18n.Int("input", timing.Input.Microseconds()), i18n.Int("bind", timing.Bind.Microseconds())))
		widgets.Label(ed.UI, i18n.Tr("editor.gameui.layoutCosts", "Layout {layout} µs, text {text} µs, atlas {atlas} µs", i18n.Int("layout", timing.Layout.Microseconds()), i18n.Int("text", timing.Shape.Microseconds()), i18n.Int("atlas", timing.Atlas.Microseconds())))
		output := func(name string, o gameui.OutputWork) {
			if o.Passes == 0 {
				return
			}
			widgets.Label(ed.UI, name+"  "+i18n.Tr("editor.gameui.screenStats", "{passes} passes, {batches} batches, {calls} GPU draws", count("passes", o.Passes), count("batches", o.Batches), count("calls", o.Draws)))
			widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.submitTime", "Commands {paint} µs, submit {send} µs", i18n.Int("paint", o.Paint.Microseconds()), i18n.Int("send", o.Submit.Microseconds())))
		}
		output(i18n.Tr("editor.gameui.sharedStats", "Shared"), timing.Shared)
		for i, o := range timing.Players {
			output(i18n.Tr("editor.gameui.seatStats", "Player {n}", i18n.Int("n", int64(i+1))), o)
		}
	}
	if p.Layouts == 0 {
		return
	}
	reason := i18n.Tr("editor.gameui.invalidation", "Content or interaction")
	if p.ViewChanged {
		reason = i18n.Tr("editor.gameui.displayChanged", "Viewport or scale")
	}
	widgets.LabelDim(ed.UI, reason+"  "+p.Document.String())
	widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.ownerNode", "Owner {node}", i18n.Str("node", p.Owner.String())))
	if !p.Element.IsZero() {
		widgets.LabelDim(ed.UI, i18n.Tr("editor.gameui.lastBinding", "Last binding {element}", i18n.Str("element", p.Element.String())))
	}
}
