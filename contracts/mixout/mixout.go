// Package mixout exposes a bounded copy of the player's final stereo mix.
package mixout

const ID = "mixout.stereo"

type Source interface {
	RecordOutput(capacity int) (Feed, error)
}

type Feed interface {
	SampleRate() int
	Discard(int64)
	Read([]float32) int
	Stop()
}
