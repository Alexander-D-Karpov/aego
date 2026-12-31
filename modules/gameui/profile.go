package gameui

import (
	"time"

	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/render/text/shaped"
)

type OutputWork struct {
	Passes, Batches, Draws uint64
	Paint, Submit          time.Duration
}

type Timing struct {
	Enabled                           bool
	BindPasses                        uint64
	Input, Bind, Layout, Shape, Atlas time.Duration
	Shared                            OutputWork
	Players                           [localplay.MaxSeats]OutputWork
}

func (t *Timing) begin() time.Time {
	if t != nil && t.Enabled {
		return time.Now()
	}
	return time.Time{}
}
func (t *Timing) end(start time.Time, total *time.Duration) {
	if !start.IsZero() {
		*total += time.Since(start)
	}
}

func (h *Host) Measure(on bool) {
	if h.profile.Timing.Enabled == on {
		return
	}
	h.profile.Timing = Timing{Enabled: on}
}

func (t *Timing) output(owner int) *OutputWork {
	if owner >= 0 && owner < len(t.Players) {
		return &t.Players[owner]
	}
	return &t.Shared
}

func (w *OutputWork) submitted(r *render.Renderer, start time.Time, batches, draws uint32) {
	w.Submit += time.Since(start)
	b, d := r.SubmissionCounts()
	w.Passes++
	w.Batches += uint64(b - batches)
	w.Draws += uint64(d - draws)
}

// Profile accounts for work performed since the world opened, outside the replay hash.
type Profile struct {
	Timing                                                                                Timing
	Measures, Shapes, TextHits, Sources, Links, Listeners, Rows, RowCapacity, RowsCreated uint64
	GlyphHits, GlyphMisses, Pages, PageBytes, Uploads, UploadBytes, FontBytes             uint64
	Layouts, Viewports, Bindings, Commands, Screens, Elements, Issues                     uint64
	Document                                                                              ids.AssetID
	Owner                                                                                 ids.NodeID
	Element                                                                               uidoc.ElementID
	ViewChanged                                                                           bool
}

func (h *Host) Profile() Profile {
	p := h.profile
	p.Commands = h.applied
	a := &h.fonts.atlas
	p.Listeners = uint64(len(h.listeners))
	p.GlyphHits, p.GlyphMisses, p.Uploads, p.UploadBytes = a.Hits, a.Misses, a.Uploads, a.Bytes
	p.Pages = uint64(a.Pages())
	p.PageBytes = p.Pages * 4 * shaped.PageSize * shaped.PageSize
	p.FontBytes = uint64(h.fonts.bytes)
	p.Screens = uint64(len(h.order))
	for _, k := range h.order {
		s, ok := h.arena.Get(k)
		if ok {
			p.Elements += uint64(len(s.boxes))
			p.Links += uint64(len(s.links))
			p.Sources += uint64(len(s.readers))
			for i := range s.state {
				rows := s.state[i].rows
				p.RowCapacity += uint64(cap(rows))
				if s.template != nil && i < len(s.boxes) && s.boxes[i].Visible && (s.template.Items[i].Element.Kind != "dropdown" || s.state[i].open) {
					p.Rows += uint64(len(rows))
				}
			}
		}
	}
	return p
}

func (h *Host) ProbeCounters(dst map[string]uint64) {
	p := h.Profile()
	dst[ID+".screens"] = p.Screens
	dst[ID+".elements"] = p.Elements
	dst[ID+".layouts"] = p.Layouts
	dst[ID+".viewportChanges"] = p.Viewports
	dst[ID+".bindingUpdates"] = p.Bindings
	dst[ID+".commands"] = p.Commands
	dst[ID+".issues"] = p.Issues
	dst[ID+".measures"] = p.Measures
	dst[ID+".shapes"] = p.Shapes
	dst[ID+".textHits"] = p.TextHits
	dst[ID+".sources"] = p.Sources
	dst[ID+".links"] = p.Links
	dst[ID+".listeners"] = p.Listeners
	dst[ID+".rows"] = p.Rows
	dst[ID+".rowCapacity"] = p.RowCapacity
	dst[ID+".rowsCreated"] = p.RowsCreated
	dst[ID+".glyphHits"] = p.GlyphHits
	dst[ID+".glyphMisses"] = p.GlyphMisses
	dst[ID+".pages"] = p.Pages
	dst[ID+".pageBytes"] = p.PageBytes
	dst[ID+".fontBytes"] = p.FontBytes
	dst[ID+".uploads"] = p.Uploads
	dst[ID+".uploadBytes"] = p.UploadBytes
}

func (h *Host) report(s *screen, id uidoc.ElementID, message string) {
	h.profile.Issues++
	if h.log == nil || h.profile.Issues > 64 {
		return
	}
	h.log.Error(message, log.F("code", CodeDocument), log.F("node", s.id.String()), log.F("asset", s.root.Document.ID.String()), log.F("revision", s.revision), log.F("element", id.String()), log.F("width", h.surface.Width), log.F("height", h.surface.Height), log.F("player", s.root.Player))
}
