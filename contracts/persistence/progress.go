package persistence

const MaxSceneProgress = 256 << 10

// SceneProgress isolates game-wide facts and clocks while a private recording is open.
type SceneProgress interface {
	SceneProgress() ([]byte, error)
	PrepareSceneProgress([]byte) (apply func() (restore func()), err error)
}
