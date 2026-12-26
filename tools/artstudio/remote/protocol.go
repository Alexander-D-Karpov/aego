package remote

import (
	"fmt"
	"image"
	"strconv"
	"time"

	art "go.akarpov.ru/aego/modules/art/document"
)

const (
	ProtocolVersion = 2
	DefaultPort     = 17854
	MaxDedupEntries = 512
	MaxBatchPoints  = 2048
	MaxPayloadBytes = 2 << 20
	DefaultLeaseTTL = 10 * time.Second
	DefaultNonceTTL = 3 * time.Minute
)

type ViewMode string

const (
	ModeFollow ViewMode = "follow"
	ModePin    ViewMode = "pin"
)

type ConnState string

const (
	StateConnected         ConnState = "connected"
	StateDisconnected      ConnState = "disconnected"
	StateReconnecting      ConnState = "reconnecting"
	StateRevoked           ConnState = "revoked"
	StateDocumentClosed    ConnState = "document_closed"
	StateServerRestarted   ConnState = "server_restarted"
	StateIncompatibleProto ConnState = "incompatible_protocol"
	StateRevisionConflict  ConnState = "revision_conflict"
	StateWriterBusy        ConnState = "writer_busy"
)

type Permissions struct {
	CanDraw bool `json:"canDraw"`
	CanSave bool `json:"canSave"`
}

// DecimalRevision marshals uint64 revisions as a decimal string in JSON.
type DecimalRevision uint64

func (r DecimalRevision) MarshalJSON() ([]byte, error) {
	return []byte(`"` + strconv.FormatUint(uint64(r), 10) + `"`), nil
}

func (r *DecimalRevision) UnmarshalJSON(b []byte) error {
	s := string(b)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return fmt.Errorf("remote: invalid decimal revision %q: %w", string(b), err)
	}
	*r = DecimalRevision(v)
	return nil
}

type PressureSample struct {
	X        int     `json:"x"`
	Y        int     `json:"y"`
	Pressure float32 `json:"pressure,omitempty"`
}

type MutatingCommand struct {
	DocumentGeneration string           `json:"documentGeneration"`
	ProtocolVersion    int              `json:"protocolVersion"`
	SessionID          string           `json:"sessionId"`
	DocumentKey        string           `json:"documentKey"`
	DocumentID         string           `json:"documentId"`
	CommandID          string           `json:"commandId"`
	BaseRevision       DecimalRevision  `json:"baseRevision"`
	Frame              art.ID           `json:"frame,omitempty"`
	Layer              art.ID           `json:"layer,omitempty"`
	Cel                art.ID           `json:"cel,omitempty"`
	Channel            art.Channel      `json:"channel,omitempty"`
	Kind               string           `json:"kind"` // "stroke-begin", "stroke-points", "stroke-end", "stroke-cancel", "op", "undo", "redo", "save"
	StrokeID           string           `json:"strokeId,omitempty"`
	Sequence           uint32           `json:"sequence,omitempty"`
	Tool               string           `json:"tool,omitempty"`
	Brush              art.Brush        `json:"brush,omitempty"`
	Filled             bool             `json:"filled,omitempty"`
	Points             []PressureSample `json:"points,omitempty"`
	Operation          *art.Operation   `json:"operation,omitempty"`
}

type DirtyTileDelta struct {
	TileX int    `json:"tileX"`
	TileY int    `json:"tileY"`
	RGBA  []byte `json:"rgba"` // 16x16x4 = 1024 bytes raw RGBA
}

type CommandAck struct {
	CommandID   string           `json:"commandId"`
	OK          bool             `json:"ok"`
	Duplicate   bool             `json:"duplicate,omitempty"`
	State       ConnState        `json:"state"`
	Message     string           `json:"message,omitempty"`
	DocumentKey string           `json:"documentKey"`
	DocumentID  string           `json:"documentId"`
	Revision    DecimalRevision  `json:"revision"`
	Dirty       bool             `json:"dirty"`
	UndoCount   int              `json:"undoCount"`
	RedoCount   int              `json:"redoCount"`
	LastAuthor  string           `json:"lastAuthor,omitempty"`
	DirtyRect   image.Rectangle  `json:"dirtyRect,omitempty"`
	TileDeltas  []DirtyTileDelta `json:"tileDeltas,omitempty"`
}

type dedupRing struct {
	order []string
	acks  map[string]CommandAck
}

func newDedupRing() *dedupRing {
	return &dedupRing{acks: make(map[string]CommandAck, MaxDedupEntries)}
}

func (d *dedupRing) lookup(cmdID string) (CommandAck, bool) {
	ack, ok := d.acks[cmdID]
	if ok {
		ack.Duplicate = true
	}
	return ack, ok
}

func (d *dedupRing) store(cmdID string, ack CommandAck) {
	if cmdID == "" {
		return
	}
	if _, exists := d.acks[cmdID]; !exists {
		if len(d.order) >= MaxDedupEntries {
			oldest := d.order[0]
			d.order = d.order[1:]
			delete(d.acks, oldest)
		}
		d.order = append(d.order, cmdID)
	}
	// Reconnect obtains current pixels from state. Retain only the command receipt.
	ack.TileDeltas = nil
	d.acks[cmdID] = ack
}
