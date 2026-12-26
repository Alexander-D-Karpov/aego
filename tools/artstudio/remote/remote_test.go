package remote

import (
	"image"
	"testing"

	art "go.akarpov.ru/aego/modules/art/document"
	"go.akarpov.ru/aego/tools/artstudio/host"
)

func setupDirtyDesktopDoc(t *testing.T) (*host.Documents, string, *art.Session) {
	t.Helper()
	docs := host.New()
	doc, err := art.New(32, 32, art.RGBA, art.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	key, err := docs.Open(doc, "hero.aeart", true)
	if err != nil {
		t.Fatal(err)
	}
	s, err := docs.Session(key)
	if err != nil {
		t.Fatal(err)
	}
	return docs, key, s
}

func TestTabletEditsDirtyDocSharedUndoAndMidStrokeSwitch(t *testing.T) {
	docs, key1, s1 := setupDirtyDesktopDoc(t)
	doc2, _ := art.New(32, 32, art.RGBA, art.Limits{})
	key2, _ := docs.Open(doc2, "other.aeart", true)
	_ = docs.Select(key1)

	rh := NewHost(docs, nil)
	nonce := rh.IssuePairingNonce()
	dev, err := rh.PairDevice(nonce, "iPad Pro", Permissions{CanDraw: true, CanSave: true})
	if err != nil {
		t.Fatal(err)
	}
	// One-time nonce cannot be reused
	if _, err := rh.PairDevice(nonce, "Attacker", Permissions{CanDraw: true}); err == nil {
		t.Fatal("reused pairing nonce was accepted")
	}

	info0 := s1.Document.Info()
	redBrush := art.Brush{Size: 1, Paint: art.Paint{Color: art.Color{R: 255, G: 20, B: 20, A: 255}}}

	ack1 := rh.ExecuteCommand(MutatingCommand{
		DocumentGeneration: s1.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev.Token,
		DocumentKey:        key1,
		DocumentID:         info0.ID,
		CommandID:          "cmd-begin-1",
		BaseRevision:       DecimalRevision(info0.Revision),
		Frame:              info0.Frames[0].ID,
		Layer:              info0.Layers[0].ID,
		Channel:            art.Albedo,
		Kind:               "stroke-begin",
		StrokeID:           "stroke-1",
		Sequence:           1,
		Tool:               "pencil",
		Brush:              redBrush,
		Points:             []PressureSample{{X: 4, Y: 4, Pressure: 0.8}},
	})
	if !ack1.OK || len(ack1.TileDeltas) != 1 {
		t.Fatalf("stroke-begin failed: %+v", ack1)
	}

	n2 := rh.IssuePairingNonce()
	dev2, _ := rh.PairDevice(n2, "Android Stylus", Permissions{CanDraw: true})
	conflictAck := rh.ExecuteCommand(MutatingCommand{
		DocumentGeneration: s1.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev2.Token,
		DocumentKey:        key1,
		DocumentID:         info0.ID,
		CommandID:          "cmd-conflict",
		BaseRevision:       DecimalRevision(info0.Revision),
		Kind:               "stroke-begin",
		StrokeID:           "stroke-2",
		Tool:               "pencil",
		Brush:              redBrush,
		Points:             []PressureSample{{X: 10, Y: 10}},
	})
	if conflictAck.OK || conflictAck.State != StateWriterBusy {
		t.Fatalf("expected StateWriterBusy for concurrent writer, got %+v", conflictAck)
	}

	otherRevision := doc2.Revision()
	if err := docs.Select(key2); err != nil {
		t.Fatal(err)
	}
	gap := rh.ExecuteCommand(MutatingCommand{ProtocolVersion: ProtocolVersion, CommandID: "premature-end", SessionID: dev.Token, DocumentGeneration: s1.Generation(), Kind: "stroke-end", StrokeID: "stroke-1", Sequence: 3})
	if gap.OK || gap.State != StateRevisionConflict || !s1.Info().Gesture || s1.Info().Undo != 0 {
		t.Fatalf("committed an incomplete remote stroke: %+v", gap)
	}
	// Follow mode must keep a stroke pinned even when the client omits DocumentKey.
	ack2 := rh.ExecuteCommand(MutatingCommand{
		DocumentGeneration: s1.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev.Token,
		CommandID:          "cmd-move-1",
		Kind:               "stroke-points",
		StrokeID:           "stroke-1",
		Sequence:           2,
		Brush:              redBrush,
		Points:             []PressureSample{{X: 6, Y: 4, Pressure: 0.9}},
	})
	if !ack2.OK || ack2.DocumentKey != key1 {
		t.Fatalf("stroke-points redirected or failed: %+v", ack2)
	}

	ackEnd := rh.ExecuteCommand(MutatingCommand{
		DocumentGeneration: s1.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev.Token,
		CommandID:          "cmd-end-1",
		Kind:               "stroke-end",
		StrokeID:           "stroke-1",
		Sequence:           3,
	})
	if !ackEnd.OK || ackEnd.UndoCount != 1 || ackEnd.LastAuthor != "iPad Pro" {
		t.Fatalf("stroke-end unexpected ack: %+v", ackEnd)
	}

	cel := s1.ActiveCel()
	px, err := s1.Document.Pixel(cel, 5, 4)
	if err != nil || px.R != 255 {
		t.Fatalf("pixel (5,4) = %+v, err=%v", px, err)
	}

	if doc2.Revision() != otherRevision {
		t.Fatal("stroke modified the other document")
	}
	if err := docs.Select(key1); err != nil {
		t.Fatal(err)
	}
	// Desktop Undo and tablet Redo share the same history.
	if err := s1.Undo(); err != nil {
		t.Fatal(err)
	}
	if px, _ := s1.Document.Pixel(cel, 5, 4); px.A != 0 {
		t.Fatalf("desktop Undo did not revert tablet stroke: %+v", px)
	}
	ackRedo := rh.ExecuteCommand(MutatingCommand{
		DocumentGeneration: s1.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev.Token,
		DocumentKey:        key1,
		DocumentID:         info0.ID,
		CommandID:          "cmd-redo-1",
		BaseRevision:       DecimalRevision(s1.Document.Revision()),
		Kind:               "redo",
	})
	if !ackRedo.OK {
		t.Fatalf("tablet Redo failed: %+v", ackRedo)
	}
	if px, _ := s1.Document.Pixel(cel, 5, 4); px.R != 255 {
		t.Fatalf("tablet Redo did not restore stroke: %+v", px)
	}
}

func TestLostAckIdempotency(t *testing.T) {
	docs, key, s := setupDirtyDesktopDoc(t)
	rh := NewHost(docs, nil)
	dev, err := rh.PairDevice(rh.IssuePairingNonce(), "Tablet", Permissions{CanDraw: true, CanSave: true})
	if err != nil {
		t.Fatal(err)
	}
	info := s.Document.Info()
	brush := art.Brush{Size: 1, Paint: art.Paint{Color: art.Color{R: 10, G: 200, B: 50, A: 255}}}

	cmd := MutatingCommand{
		DocumentGeneration: s.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev.Token,
		DocumentKey:        key,
		DocumentID:         info.ID,
		CommandID:          "cmd-op-idempotent",
		BaseRevision:       DecimalRevision(info.Revision),
		Kind:               "op",
		Operation: &art.Operation{
			Kind:   "stroke",
			Brush:  brush,
			Points: []image.Point{{X: 2, Y: 2}, {X: 3, Y: 2}},
		},
	}

	first := rh.ExecuteCommand(cmd)
	if !first.OK || first.Duplicate || first.UndoCount != 1 {
		t.Fatalf("first execution failed: %+v", first)
	}
	revAfterFirst := s.Document.Revision()

	// Retry a lost ACK after the revision has advanced.
	retry := rh.ExecuteCommand(cmd)
	if !retry.OK || !retry.Duplicate || retry.Revision != first.Revision {
		t.Fatalf("retry did not return deduplicated ACK: %+v", retry)
	}
	if s.Document.Revision() != revAfterFirst || s.Info().Undo != 1 {
		t.Fatalf("duplicate command mutated document again: rev=%d undo=%d", s.Document.Revision(), s.Info().Undo)
	}
}

func TestSnapshotSavePreservesNewerDirtyState(t *testing.T) {
	docs, key, s := setupDirtyDesktopDoc(t)
	var savedSnap *art.Snapshot
	rh := NewHost(docs, func(_ string, snap *art.Snapshot, _ []byte) error {
		savedSnap = snap
		return nil
	})
	dev, _ := rh.PairDevice(rh.IssuePairingNonce(), "Tablet", Permissions{CanDraw: true, CanSave: true})
	info := s.Document.Info()
	brush := art.Brush{Size: 1, Paint: art.Paint{Color: art.Color{R: 255, G: 255, B: 255, A: 255}}}

	rh.ExecuteCommand(MutatingCommand{
		DocumentGeneration: s.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev.Token,
		DocumentKey:        key,
		DocumentID:         info.ID,
		CommandID:          "cmd-1",
		BaseRevision:       DecimalRevision(info.Revision),
		Kind:               "op",
		Operation: &art.Operation{
			Kind:   "stroke",
			Brush:  brush,
			Points: []image.Point{{X: 1, Y: 1}},
		},
	})
	if !s.Info().Dirty {
		t.Fatal("document should be dirty before save")
	}

	// Apply a newer edit before acknowledging the saved snapshot.
	snapR1, err := s.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	rh.ExecuteCommand(MutatingCommand{
		DocumentGeneration: s.Generation(),
		ProtocolVersion:    ProtocolVersion,
		SessionID:          dev.Token,
		DocumentKey:        key,
		DocumentID:         info.ID,
		CommandID:          "cmd-2",
		BaseRevision:       DecimalRevision(snapR1.Revision()),
		Kind:               "op",
		Operation: &art.Operation{
			Kind:   "stroke",
			Brush:  brush,
			Points: []image.Point{{X: 8, Y: 8}},
		},
	})

	if err := s.MarkSnapshotSaved(snapR1); err != nil {
		t.Fatal(err)
	}
	if !s.Info().Dirty {
		t.Fatal("MarkSnapshotSaved for R1 erroneously cleared dirty flag of newer revision R2")
	}

	if err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if s.Info().Dirty {
		t.Fatal("document should be clean when undone back to saved snapshot R1")
	}
	_ = savedSnap
}

// The editor document provider may reuse an asset key after closing and reopening a tab.
type reopenedDocument struct{ session *art.Session }

func (p *reopenedDocument) Active() string                       { return "asset-key" }
func (p *reopenedDocument) Session(string) (*art.Session, error) { return p.session, nil }

func TestDelayedCommandAfterReopenAtSameRevision(t *testing.T) {
	_, _, original := setupDirtyDesktopDoc(t)
	p := &reopenedDocument{original}
	h := NewHost(p, nil)
	dev, err := h.PairDevice(h.IssuePairingNonce(), "Tablet", Permissions{CanDraw: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd := MutatingCommand{ProtocolVersion: ProtocolVersion, CommandID: "delayed", SessionID: dev.Token, DocumentKey: p.Active(), DocumentID: original.Document.Info().ID, DocumentGeneration: original.Generation(), BaseRevision: DecimalRevision(original.Document.Revision()), Kind: "op", Operation: &art.Operation{Kind: "stroke", Brush: art.Brush{Size: 1, Paint: art.Paint{Color: art.Color{R: 255, A: 255}}}, Points: []image.Point{{X: 1, Y: 1}}}}
	if err := h.SetViewMode(dev.Token, ModePin, p.Active()); err != nil {
		t.Fatal(err)
	}
	p.session, err = art.NewSession(original.Document, art.NewJournal(art.Limits{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []ViewMode{ModePin, ModeFollow} {
		if mode == ModeFollow {
			if err := h.SetViewMode(dev.Token, mode, ""); err != nil {
				t.Fatal(err)
			}
		}
		if ack := h.ExecuteCommand(cmd); ack.OK || ack.State != StateDocumentClosed || p.session.Info().Undo != 0 {
			t.Fatalf("%s applied a stale command: %+v", mode, ack)
		}
	}
	cmd.DocumentGeneration = p.session.Generation()
	if ack := h.ExecuteCommand(cmd); !ack.OK || p.session.Info().Undo != 1 {
		t.Fatal(ack)
	}
}
