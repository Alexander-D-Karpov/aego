package sdk

import (
	"aego/asset"
	"aego/modules/narrative"
)

type (
	Narrative       = narrative.Service
	SequenceBinding = narrative.Binding
	DialogueRef     = asset.Ref[asset.Dialogue]
	SequenceRef     = asset.Ref[asset.Sequence]
	VideoRef        = asset.Ref[asset.Video]
)

// NarrativeOf returns the current world's dialogue, sequence and movie service.
func NarrativeOf(ctx *Context) *Narrative {
	if ctx == nil {
		return nil
	}
	return narrative.Of(ctx.World)
}
