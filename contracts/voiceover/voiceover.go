// Package voiceover lets presenters control individual localized performances on the world mixer.
package voiceover

import "go.akarpov.ru/aego/core/ids"

const ServiceID = "voiceover.player"
const PreviewID = "voiceover.preview"

type Handle uint64

// Player receives a resolved clip. Zero means playback was unavailable.
type Player interface {
	StartVoice(clip ids.AssetID) Handle
	StopVoice(Handle)
	VoicePlaying(Handle) bool
}
