package scenario

// RecordingRef identifies a reviewed artifact without keeping its private input in the editor.
type RecordingRef struct {
	Name, Digest string
}

type SavedRecording struct {
	Ref         RecordingRef
	Saved       string
	Frame, Step int
	Tick        uint64
	Failed      bool
}
