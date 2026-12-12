package remote

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aego/art"
)

// ToolState holds synchronized drawing tool settings shared between native editor and remote clients.
type ToolState struct {
	Tool         string `json:"tool,omitempty"`
	Primary      string `json:"primary,omitempty"`
	Secondary    string `json:"secondary,omitempty"`
	Size         int    `json:"size,omitempty"`
	Round        bool   `json:"round"`
	Filled       bool   `json:"filled"`
	PixelPerfect bool   `json:"pixelPerfect"`
	MirrorX      bool   `json:"mirrorX"`
	MirrorY      bool   `json:"mirrorY"`
	Onion        bool   `json:"onion"`
	Revision     uint64 `json:"revision"`
}

type DeviceSession struct {
	Token            string
	DeviceID         string
	DeviceName       string
	Permissions      Permissions
	Mode             ViewMode
	PinnedKey        string
	PinnedGeneration string
	Revoked          bool
	dedup            *dedupRing
}

type writerLease struct {
	ownerSession string
	authorName   string
	strokeID     string
	docKey       string
	generation   string
	baseRev      uint64
	lastSeq      uint32
	expiresAt    time.Time
}

// DocumentProvider abstracts access to the currently open Art Studio documents
// (either standalone host.Documents or the live desktop editor's artedit.Document sessions).

// DocumentActivator is optionally implemented by DocumentProvider to switch
// the active art document tab in the native editor when selected remotely.
type DocumentActivator interface {
	SetActive(key string) error
}

// ToolStateProvider is optionally implemented by DocumentProvider for
// bidirectional synchronization of native art tools, colors, and brush flags.
type ToolStateProvider interface {
	ReadToolState(docKey string) (ToolState, bool)
	WriteToolState(docKey string, st ToolState) bool
}

type DocumentProvider interface {
	Active() string
	Session(key string) (*art.Session, error)
}

type HistoryStepMeta struct {
	Author   string
	Label    string
	Revision uint64
}

// Host bridges LAN tablet clients, desktop UI, and Agent edits to the single authoritative host.Documents instance.
type Host struct {
	sockets     map[net.Conn]*deviceSocket
	persistMu   sync.Mutex
	mu          sync.Mutex
	docs        DocumentProvider
	onMain      func(func())
	staticDir   string
	statePath   string
	serverGen   string
	leaseTTL    time.Duration
	nonce       string
	nonceExp    time.Time
	devices     map[string]*DeviceSession
	toolState   ToolState
	leases      map[string]*writerLease // docKey -> active writer lease
	lastAuthor  map[string]string       // docKey -> author of last committed history step
	saveHandler func(docKey string, snapshot *art.Snapshot, encoded []byte) error
	nowFn       func() time.Time
	approve     func(context.Context, string) (Permissions, bool)
}

func NewHost(docs DocumentProvider, saveHandler func(docKey string, snapshot *art.Snapshot, encoded []byte) error) *Host {
	return &Host{
		docs:        docs,
		serverGen:   randomHex(8),
		leaseTTL:    DefaultLeaseTTL,
		devices:     map[string]*DeviceSession{},
		leases:      map[string]*writerLease{},
		lastAuthor:  map[string]string{},
		saveHandler: saveHandler,
		nowFn:       time.Now,
	}
}

func randomHex(bytesLen int) string {
	b := make([]byte, bytesLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (h *Host) now() time.Time {
	if h.nowFn != nil {
		return h.nowFn()
	}
	return time.Now()
}

// IssuePairingNonce generates a short-lived one-time pairing nonce for the QR code fragment.
func (h *Host) IssuePairingNonce() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.issueNonceLocked()
}

func (h *Host) ActiveOrNewNonce() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.nonce != "" && h.now().Before(h.nonceExp) {
		return h.nonce
	}
	return h.issueNonceLocked()
}

func (h *Host) RotatePairingNonce() string { return h.IssuePairingNonce() }

func (h *Host) issueNonceLocked() string {
	h.nonce = randomHex(16)
	h.nonceExp = h.now().Add(DefaultNonceTTL)
	return h.nonce
}

// PairDevice consumes the one-time nonce and registers an approved tablet session.
func (h *Host) PairDevice(nonce, deviceName string, perms Permissions) (*DeviceSession, error) {
	return h.PairDeviceWithID(nonce, deviceName, "", perms)
}

func (h *Host) PairDeviceWithID(nonce, deviceName, deviceID string, perms Permissions) (*DeviceSession, error) {
	if !h.consumeNonce(nonce) {
		return nil, errors.New("remote: invalid or expired pairing nonce")
	}
	return h.registerDevice(deviceName, deviceID, perms), nil
}

func (h *Host) consumeNonce(nonce string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if nonce == "" || nonce != h.nonce || !h.now().Before(h.nonceExp) {
		return false
	}
	h.nonce = ""
	return true
}

func (h *Host) SetPairApproval(fn func(context.Context, string) (Permissions, bool)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.approve = fn
}

func (h *Host) registerDevice(deviceName, deviceID string, perms Permissions) *DeviceSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	if deviceName == "" {
		deviceName = "Tablet"
	}

	// Remove previous sessions for the same physical device (including revoked ones)
	for oldTok, existing := range h.devices {
		sameDevice := (deviceID != "" && existing.DeviceID == deviceID) || (existing.DeviceID == "" && (existing.DeviceName == deviceName || strings.HasPrefix(existing.DeviceName, deviceName+" #")))
		staleRevoked := existing.Revoked && (existing.DeviceName == deviceName || strings.HasPrefix(existing.DeviceName, deviceName+" #"))
		if sameDevice || staleRevoked {
			h.disconnectDeviceLocked(oldTok)
			delete(h.devices, oldTok)
		}
	}

	// Disambiguate display name if another active device already uses it
	usedNames := make(map[string]bool, len(h.devices))
	for _, existing := range h.devices {
		if !existing.Revoked {
			usedNames[existing.DeviceName] = true
		}
	}
	finalName := deviceName
	if usedNames[finalName] {
		for n := 2; ; n++ {
			cand := fmt.Sprintf("%s #%d", deviceName, n)
			if !usedNames[cand] {
				finalName = cand
				break
			}
		}
	}

	tok := randomHex(24)
	dev := &DeviceSession{
		Token:       tok,
		DeviceID:    deviceID,
		DeviceName:  finalName,
		Permissions: perms,
		Mode:        ModeFollow,
		dedup:       newDedupRing(),
	}
	h.devices[tok] = dev
	go h.saveState()
	copy := *dev
	return &copy
}

// RevokeDevice immediately terminates access and cancels the device's uncommitted stroke.
func (h *Host) RevokeDevice(token string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	dev, ok := h.devices[token]
	if !ok {
		return false
	}
	dev.Revoked = true
	h.disconnectDeviceLocked(token)
	go h.saveState()
	return true
}

func (h *Host) disconnectDeviceLocked(token string) {
	for conn, socket := range h.sockets {
		if socket.token == token {
			socket.cancel()
			conn.Close()
		}
	}
	for docKey, l := range h.leases {
		if l.ownerSession == token {
			if s, err := h.docs.Session(docKey); err == nil && s.Generation() == l.generation {
				s.CancelGesture()
			}
			delete(h.leases, docKey)
		}
	}
}

func (h *Host) SetViewMode(token string, mode ViewMode, pinDocKey string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	dev, ok := h.devices[token]
	if !ok || dev.Revoked {
		return errors.New("remote: unauthorized session")
	}
	if mode == ModePin {
		s, err := h.docs.Session(pinDocKey)
		if err != nil {
			return err
		}
		dev.Mode = ModePin
		dev.PinnedKey = pinDocKey
		dev.PinnedGeneration = s.Generation()
	} else {
		dev.Mode = ModeFollow
		dev.PinnedKey = ""
		dev.PinnedGeneration = ""
	}
	return nil
}

// ExpireLeases releases abandoned gestures on the desktop mutation thread.
func (h *Host) ExpireLeases() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.expireLeasesLocked()
}

// Disconnect ends the server session and drops its pending gestures on the desktop thread.
func (h *Host) Disconnect() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key, lease := range h.leases {
		if session, err := h.docs.Session(key); err == nil && session.Generation() == lease.generation {
			session.CancelGesture()
		}
	}
	for conn, socket := range h.sockets {
		socket.cancel()
		conn.Close()
	}
	clear(h.leases)
	clear(h.devices)
	h.nonce = ""
	h.serverGen = randomHex(8)
}
func (h *Host) expireLeasesLocked() {
	now := h.now()
	for docKey, l := range h.leases {
		if !now.Before(l.expiresAt) {
			if s, err := h.docs.Session(docKey); err == nil && s.Generation() == l.generation {
				s.CancelGesture()
			}
			delete(h.leases, docKey)
		}
	}
}

func (h *Host) resolveTargetDocLocked(dev *DeviceSession, cmd MutatingCommand) (string, *art.Session, ConnState, error) {
	// Keep an active stroke pinned to its document even if the desktop switches tabs.
	if cmd.StrokeID != "" {
		for docKey, l := range h.leases {
			if l.ownerSession == dev.Token && l.strokeID == cmd.StrokeID {
				s, err := h.docs.Session(docKey)
				if err != nil || s.Generation() != l.generation {
					delete(h.leases, docKey)
					return "", nil, StateDocumentClosed, errors.New("remote: stroke document was closed")
				}
				if cmd.DocumentGeneration != l.generation {
					return "", nil, StateDocumentClosed, errors.New("remote: stroke generation mismatch")
				}
				return docKey, s, StateConnected, nil
			}
		}
	}
	targetKey := cmd.DocumentKey
	if dev.Mode == ModePin && dev.PinnedKey != "" {
		targetKey = dev.PinnedKey
	}
	if targetKey == "" {
		targetKey = h.docs.Active()
	}
	s, err := h.docs.Session(targetKey)
	if err != nil {
		return "", nil, StateDocumentClosed, err
	}
	info := s.Document.Info()
	if dev.Mode == ModePin && dev.PinnedGeneration != s.Generation() || cmd.DocumentID != "" && cmd.DocumentID != info.ID || cmd.DocumentGeneration != s.Generation() {
		return "", nil, StateDocumentClosed, errors.New("remote: document identity mismatch")
	}
	return targetKey, s, StateConnected, nil
}

// ExecuteCommand checks revisions and writer leases and deduplicates acknowledgements for retried commands.
func (h *Host) ExecuteCommand(cmd MutatingCommand) CommandAck {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cmd.ProtocolVersion != ProtocolVersion {
		return CommandAck{CommandID: cmd.CommandID, State: StateIncompatibleProto, Message: "incompatible protocol version"}
	}
	dev, ok := h.devices[cmd.SessionID]
	if !ok {
		return CommandAck{CommandID: cmd.CommandID, State: StateDisconnected, Message: "unknown session"}
	}
	if dev.Revoked {
		return CommandAck{CommandID: cmd.CommandID, State: StateRevoked, Message: "device access has been revoked"}
	}
	if cmd.CommandID == "" || len(cmd.CommandID) > 128 {
		return CommandAck{State: StateRevisionConflict, Message: "invalid command ID"}
	}
	// Return the cached ACK without reapplying an already processed command.
	if ack, dup := dev.dedup.lookup(cmd.CommandID); dup {
		return ack
	}

	h.expireLeasesLocked()

	docKey, session, stateCode, err := h.resolveTargetDocLocked(dev, cmd)
	if err != nil {
		return CommandAck{CommandID: cmd.CommandID, State: stateCode, Message: err.Error()}
	}
	docInfo := session.Document.Info()

	makeAck := func(ok bool, st ConnState, msg string, dirty image.Rectangle, deltas []DirtyTileDelta) CommandAck {
		si := session.Info()
		ack := CommandAck{
			CommandID:   cmd.CommandID,
			OK:          ok,
			State:       st,
			Message:     msg,
			DocumentKey: docKey,
			DocumentID:  si.Document.ID,
			Revision:    DecimalRevision(si.Document.Revision),
			Dirty:       si.Dirty,
			UndoCount:   si.Undo,
			RedoCount:   si.Redo,
			LastAuthor:  h.lastAuthor[docKey],
			DirtyRect:   dirty,
			TileDeltas:  deltas,
		}
		if ok {
			dev.dedup.store(cmd.CommandID, ack)
		}
		return ack
	}

	if h.isPendingRecovery(docKey) {
		return makeAck(false, StateConnected, "Recover or discard unsaved drawing in Aego Editor before editing.", image.Rectangle{}, nil)
	}
	if !dev.Permissions.CanDraw && cmd.Kind != "save" {
		return makeAck(false, StateRevoked, "drawing permission denied", image.Rectangle{}, nil)
	}

	// Only one writer gesture may be active per document.
	if activeLease, busy := h.leases[docKey]; busy && activeLease.ownerSession != dev.Token {
		return makeAck(false, StateWriterBusy, "document is currently being edited by "+activeLease.authorName, image.Rectangle{}, nil)
	}

	switch cmd.Kind {
	case "stroke-begin":
		// Clean up any dangling lease from the same device so a new stroke never stalls.
		if prev, hasPrev := h.leases[docKey]; hasPrev && prev.ownerSession == dev.Token {
			delete(h.leases, docKey)
			session.CancelGesture()
			docInfo = session.Document.Info()
		}
		if uint64(cmd.BaseRevision) != docInfo.Revision {
			return makeAck(false, StateRevisionConflict, "stale base revision", image.Rectangle{}, nil)
		}
		if cmd.StrokeID == "" || len(cmd.Points) == 0 {
			return makeAck(false, StateConnected, "stroke-begin requires strokeId and initial point", image.Rectangle{}, nil)
		}
		if err := session.Select(cmd.Layer, cmd.Frame, cmd.Channel); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		brush := cmd.Brush
		pt := image.Pt(cmd.Points[0].X, cmd.Points[0].Y)
		if err := session.BeginPinnedGesture(cmd.Tool, pt, brush, cmd.Filled, cmd.Points[0].Pressure); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		h.leases[docKey] = &writerLease{
			ownerSession: dev.Token,
			authorName:   dev.DeviceName,
			strokeID:     cmd.StrokeID,
			docKey:       docKey,
			generation:   session.Generation(),
			baseRev:      docInfo.Revision,
			lastSeq:      cmd.Sequence,
			expiresAt:    h.now().Add(h.leaseTTL),
		}
		bRect := session.GestureDamage()
		return makeAck(true, StateConnected, "", bRect, extractDirtyTiles(session, bRect))

	case "stroke-points":
		lease, ok := h.leases[docKey]
		if !ok || lease.ownerSession != dev.Token || lease.strokeID != cmd.StrokeID {
			return makeAck(false, StateRevisionConflict, "no active stroke lease for stroke-points", image.Rectangle{}, nil)
		}
		if len(cmd.Points) > MaxBatchPoints {
			return makeAck(false, StateConnected, "point batch exceeds limit", image.Rectangle{}, nil)
		}
		if cmd.Sequence == 0 || cmd.Sequence-1 != lease.lastSeq {
			return makeAck(false, StateRevisionConflict, "missing or out-of-order stroke points", image.Rectangle{}, nil)
		}
		lease.lastSeq = cmd.Sequence
		lease.expiresAt = h.now().Add(h.leaseTTL)

		pts := make([]image.Point, len(cmd.Points))
		pressures := make([]float32, len(pts))
		for i, sp := range cmd.Points {
			pts[i] = image.Pt(sp.X, sp.Y)
			pressures[i] = sp.Pressure
		}
		if err := session.MovePressureGesture(pts, pressures); err != nil {
			delete(h.leases, docKey)
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		bounds := session.GestureDamage()
		return makeAck(true, StateConnected, "", bounds, extractDirtyTiles(session, bounds))

	case "stroke-end":
		lease, ok := h.leases[docKey]
		if !ok || lease.ownerSession != dev.Token || lease.strokeID != cmd.StrokeID {
			return makeAck(false, StateRevisionConflict, "no active stroke lease to commit", image.Rectangle{}, nil)
		}
		if cmd.Sequence == 0 || cmd.Sequence-1 != lease.lastSeq {
			return makeAck(false, StateRevisionConflict, "stroke end is missing preceding points", image.Rectangle{}, nil)
		}
		damage := session.GestureDamage()
		delete(h.leases, docKey)
		if err := session.EndGesture(); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		h.lastAuthor[docKey] = dev.DeviceName
		return makeAck(true, StateConnected, "", damage, extractDirtyTiles(session, damage))

	case "stroke-cancel":
		lease := h.leases[docKey]
		if lease == nil || lease.ownerSession != dev.Token || lease.strokeID != cmd.StrokeID {
			return makeAck(false, StateRevisionConflict, "no matching stroke to cancel", image.Rectangle{}, nil)
		}
		delete(h.leases, docKey)
		session.CancelGesture()
		return makeAck(true, StateConnected, "", image.Rectangle{}, nil)

	case "op":
		if uint64(cmd.BaseRevision) != docInfo.Revision {
			return makeAck(false, StateRevisionConflict, "stale base revision", image.Rectangle{}, nil)
		}
		if cmd.Operation == nil {
			return makeAck(false, StateConnected, "missing operation payload", image.Rectangle{}, nil)
		}
		if _, err := session.Execute(context.Background(), *cmd.Operation); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		h.lastAuthor[docKey] = dev.DeviceName
		full := image.Rect(0, 0, docInfo.Canvas.Width, docInfo.Canvas.Height)
		return makeAck(true, StateConnected, "", full, extractDirtyTiles(session, full))

	case "undo":
		if uint64(cmd.BaseRevision) != docInfo.Revision {
			return makeAck(false, StateRevisionConflict, "stale base revision", image.Rectangle{}, nil)
		}
		if err := session.Undo(); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		h.lastAuthor[docKey] = dev.DeviceName
		full := image.Rect(0, 0, docInfo.Canvas.Width, docInfo.Canvas.Height)
		return makeAck(true, StateConnected, "", full, extractDirtyTiles(session, full))

	case "redo":
		if uint64(cmd.BaseRevision) != docInfo.Revision {
			return makeAck(false, StateRevisionConflict, "stale base revision", image.Rectangle{}, nil)
		}
		if err := session.Redo(); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		h.lastAuthor[docKey] = dev.DeviceName
		full := image.Rect(0, 0, docInfo.Canvas.Width, docInfo.Canvas.Height)
		return makeAck(true, StateConnected, "", full, extractDirtyTiles(session, full))

	case "save":
		if !dev.Permissions.CanSave {
			return makeAck(false, StateRevoked, "remote save capability is not enabled for this device", image.Rectangle{}, nil)
		}
		if uint64(cmd.BaseRevision) != docInfo.Revision {
			return makeAck(false, StateRevisionConflict, "stale base revision for save", image.Rectangle{}, nil)
		}
		snap, err := session.Document.Snapshot()
		if err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		encoded, err := snap.Encode()
		if err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		if h.saveHandler == nil {
			return makeAck(false, StateConnected, "the desktop save service is unavailable", image.Rectangle{}, nil)
		}
		if err := h.saveHandler(docKey, snap, encoded); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		if err := session.MarkSnapshotSaved(snap); err != nil {
			return makeAck(false, StateConnected, err.Error(), image.Rectangle{}, nil)
		}
		return makeAck(true, StateConnected, "", image.Rectangle{}, nil)

	default:
		return makeAck(false, StateConnected, "unsupported command kind: "+cmd.Kind, image.Rectangle{}, nil)
	}
}

// extractDirtyTiles extracts 16x16 tiles intersecting dirtyRect instead of encoding a full PNG on every sample.
func extractDirtyTiles(session *art.Session, dirtyRect image.Rectangle) []DirtyTileDelta {
	canvas := session.Document.Info().Canvas
	dirtyRect = dirtyRect.Intersect(image.Rect(0, 0, canvas.Width, canvas.Height))
	if dirtyRect.Empty() {
		return nil
	}
	tx0, ty0 := dirtyRect.Min.X/art.TileSize, dirtyRect.Min.Y/art.TileSize
	tx1, ty1 := (dirtyRect.Max.X-1)/art.TileSize, (dirtyRect.Max.Y-1)/art.TileSize
	// Larger edits use the existing document snapshot on the subsequent refresh.
	if int64(tx1-tx0+1)*int64(ty1-ty0+1) > 256 {
		return nil
	}
	im, err := session.PreviewRegion(image.Rect(tx0*art.TileSize, ty0*art.TileSize, (tx1+1)*art.TileSize, (ty1+1)*art.TileSize))
	if err != nil {
		return nil
	}
	bounds := im.Bounds()
	var deltas []DirtyTileDelta
	for ty := ty0; ty <= ty1; ty++ {
		for tx := tx0; tx <= tx1; tx++ {
			buf := make([]byte, art.TileSize*art.TileSize*4)
			x0, y0 := tx*art.TileSize, ty*art.TileSize
			for py := range art.TileSize {
				sy := y0 + py
				if sy >= bounds.Max.Y {
					break
				}
				for px := range art.TileSize {
					sx := x0 + px
					if sx >= bounds.Max.X {
						break
					}
					srcOff := im.PixOffset(sx, sy)
					dstOff := (py*art.TileSize + px) * 4
					copy(buf[dstOff:dstOff+4], im.Pix[srcOff:srcOff+4])
				}
			}
			deltas = append(deltas, DirtyTileDelta{TileX: tx, TileY: ty, RGBA: buf})
		}
	}
	return deltas
}

// Handler exposes the Remote Art command endpoint, not Agent, MCP or shell endpoints.
func (h *Host) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", h.serveStaticOrClient)
	mux.HandleFunc("/api/art/pair", h.handlePair)
	mux.HandleFunc("/api/art/socket", h.artSocket)
	mux.HandleFunc("/api/art/state", h.handleState)
	mux.HandleFunc("/api/art/select", h.handleSelect)
	mux.HandleFunc("/api/art/tool", h.handleTool)
	mux.HandleFunc("/api/art/command", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/mcp") || strings.HasPrefix(r.URL.Path, "/agent") {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxPayloadBytes+1))
		if err != nil || len(body) > MaxPayloadBytes {
			http.Error(w, "payload exceeds limit", http.StatusRequestEntityTooLarge)
			return
		}
		var cmd MutatingCommand
		if err := json.Unmarshal(body, &cmd); err != nil {
			http.Error(w, "invalid command json", http.StatusBadRequest)
			return
		}
		var ack CommandAck
		h.runSync(r.Context(), func() { ack = h.ExecuteCommand(cmd) })
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ack)
	})
	return mux
}

func (h *Host) SetMainThread(fn func(func())) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onMain = fn
}

func (h *Host) SetStaticDir(dir string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.staticDir = dir
}

func (h *Host) runSync(ctx context.Context, fn func()) {
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	onMain := h.onMain
	h.mu.Unlock()
	if onMain == nil {
		fn()
		return
	}
	done := make(chan struct{})
	var claimed atomic.Bool
	onMain(func() {
		if !claimed.CompareAndSwap(false, true) {
			return
		}
		defer close(done)
		if ctx.Err() == nil {
			fn()
		}
	})
	select {
	case <-done:
	case <-ctx.Done():
		if !claimed.CompareAndSwap(false, true) {
			<-done
		}
	}
}

type recoveryChecker interface {
	PendingRecovery(key string) bool
}

func (h *Host) isPendingRecovery(docKey string) bool {
	if rc, ok := h.docs.(recoveryChecker); ok {
		return rc.PendingRecovery(docKey)
	}
	return false
}

func artID(s string) art.ID { return art.ID(s) }

func (h *Host) ToolState() ToolState {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.toolState
}

func (h *Host) SetToolState(st ToolState) ToolState {
	h.mu.Lock()
	defer h.mu.Unlock()
	st.Revision = h.toolState.Revision + 1
	h.toolState = st
	return h.toolState
}

func toolStateEqual(a, b ToolState) bool {
	return a.Tool == b.Tool &&
		a.Primary == b.Primary &&
		a.Secondary == b.Secondary &&
		a.Size == b.Size &&
		a.Round == b.Round &&
		a.Filled == b.Filled &&
		a.PixelPerfect == b.PixelPerfect &&
		a.MirrorX == b.MirrorX &&
		a.MirrorY == b.MirrorY &&
		a.Onion == b.Onion
}

func (h *Host) SyncToolStateFromNative(docKey string) ToolState {
	tp, ok := h.docs.(ToolStateProvider)
	if !ok || tp == nil {
		return h.ToolState()
	}
	native, found := tp.ReadToolState(docKey)
	if !found {
		return h.ToolState()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.toolState.Revision == 0 || !toolStateEqual(h.toolState, native) {
		native.Revision = h.toolState.Revision + 1
		h.toolState = native
	}
	return h.toolState
}

func (h *Host) SetToolStateForDoc(docKey string, st ToolState) ToolState {
	if tp, ok := h.docs.(ToolStateProvider); ok && tp != nil {
		_ = tp.WriteToolState(docKey, st)
	}
	return h.SetToolState(st)
}
