//go:build aego_try

package play

// The embedded Game View has no timeline. Inspector undo uses document history.
const RecordingEnabled = false
