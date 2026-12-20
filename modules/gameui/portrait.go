package gameui

import (
	"aego/contracts/portrait"
	"aego/core/ids"
	"aego/engine"
	"aego/format/uidoc"
)

// Authored sprites remain visible in the editor preview until a live presenter takes ownership.
func (h *Host) applyPortrait(s *screen, a uidoc.Appearance, style *uidoc.Style) bool {
	if a.Portrait == "" || h.scene == nil {
		return false
	}
	src, ok := engine.ServiceOf[portrait.Source](h.world, portrait.ServiceID)
	if !ok {
		return false
	}
	face, ok := src.Portrait(h.scene.ID(s.modelNode(h.scene)), int(s.root.Player), a.Portrait, h.reduced)
	if !ok {
		style.Sprite = ids.AssetID{}
		return false
	}
	style.Sprite = face.Sprite
	return face.Mirror
}
