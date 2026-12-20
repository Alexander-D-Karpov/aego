//go:build js

package shell

type gameRecording struct{}

func (*App) setupRecording()       {}
func (*App) closeRecording()       {}
func (*App) finishRecordingFrame() {}
