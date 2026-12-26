// Package portrait exposes the visual state of an active speaker to game screens.
package portrait

import "go.akarpov.ru/aego/core/ids"

const (
	ServiceID        = "portrait.source"
	AnimationService = "portrait.frames"
)

type Face struct {
	Sprite ids.AssetID
	Mirror bool
}

// Source resolves a speaker slot on the bound owner. Seat -1 requires one unambiguous shared conversation.
type Source interface {
	Portrait(owner ids.NodeID, seat int, slot string, reduced bool) (Face, bool)
}

// Frames only samples the root sprite channel. It must not deliver events or claim scene properties.
type Frames interface {
	SpriteFrame(clip ids.AssetID, seconds float64) (ids.AssetID, bool)
}
