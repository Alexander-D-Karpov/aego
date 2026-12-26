package audio

import (
	"go.akarpov.ru/aego/modules/audio/core/pump"
	"go.akarpov.ru/aego/platform"
)

// workerBackend exclusively owns mixer/output; failures must not replay uncertain commands through the pump.
type workerBackend interface {
	Tick()
	Reopen(platform.AudioSpec) error
	Stats() pump.Stats
	Close()
}
