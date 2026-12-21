package cinematic

import (
	"aego/core/ids"
	media "aego/core/mediatime"
	"aego/scene"
)

const TrackMixerID = "cinematic.trackMixer"

// SoundCue samples one bound timeline clip. Source is absolute in the original recording.
type SoundCue struct {
	Asset            ids.AssetID
	Target           scene.NodeHandle
	Kind, Bus        string
	Source           media.Tick
	Gain, Pan, Speed float32
	Spatial          bool
}

// TrackMixer retains no playback state across restore. A zero handle is silent.
type TrackMixer interface {
	StartCue(SoundCue) uint64
	SyncCue(handle uint64, gain, speed float32) (at float64, live bool)
	StopCue(uint64)
}
