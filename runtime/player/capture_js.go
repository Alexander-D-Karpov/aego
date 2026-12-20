//go:build js

package player

// The web host records the presented canvas and the final Web Audio gain.
type captureState struct{}

func (*Player) finishCapture() error { return nil }
