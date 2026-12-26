package cinematic

import (
	"image"

	"go.akarpov.ru/aego/scene"
)

const VideoID = "cinematic.video"
const SoundID = "cinematic.sound"

// Pictures publishes read-only sRGB images to a named image element on one UI root.
type Pictures interface {
	VideoFrame(root scene.NodeHandle, element string) (*image.RGBA, float32)
}

// PCM is indexed in per-channel sample frames. Reads may block and run on the feeder.
type PCM interface {
	ReadPCM(samples []int16, start int64) (int, error)
}

type AudioTrack struct {
	Reader         PCM
	Rate, Channels int
	Start, End     int64
	Gain           float32
}

type Sound interface {
	PlayVideoSound(AudioTrack) uint64
	VideoSoundPosition(uint64) (float64, bool)
	VideoSoundGain(uint64, float32)
	StopVideoSound(uint64)
}
