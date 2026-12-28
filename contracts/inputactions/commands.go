package inputactions

import "go.akarpov.ru/aego/core/ids"

// Command is an accepted simulation input. Tick is relative to the start of the recording.
type Command struct {
	Tick                     uint32
	Sequence                 uint64
	Owner, Placement, Source ids.NodeID
	Document                 ids.AssetID
	Player                   int
	Action, Payload          string
	Value                    float32
	Checked                  bool
}

type CommandTrack interface {
	Replaying() bool
	Recording() bool
	RecordCommand(Command)
	NextCommand() (Command, bool)
}

type CommandReceiver interface {
	FixedInput(CommandTrack)
}

// ButtonRecorder distinguishes authored buttons with no payload from free-form UI input.
type ButtonRecorder interface {
	RecordButton(Command)
}

// FixedHistory records resolved actions and plain buttons, without device IDs or user text.
type FixedHistory interface {
	ObserveTick(uint64)
	Prefix(project string, seed uint64, hz, ticks int) ([]byte, error)
}

type HistorySource interface {
	StartFixedHistory() FixedHistory
}
