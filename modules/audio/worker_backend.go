package audio

import (
	"aego/audio/pump"
	"aego/platform"
)

// workerBackend exclusively owns mixer/output; failures must not replay uncertain commands through the pump.
type workerBackend interface {
	Tick()
	Reopen(platform.AudioSpec) error
	Stats() pump.Stats
	Close()
}
