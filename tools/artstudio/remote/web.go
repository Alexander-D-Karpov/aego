package remote

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"aego/art"
	studioweb "aego/tools/artstudio/web"
)

//go:embed client/index.html client/remote.css client/remote.js client/js/*.js client/icons/*.svg
var clientFS embed.FS

var (
	clientVersion string
	renderedIndex []byte
)

func init() {
	h := sha256.New()
	_ = fs.WalkDir(clientFS, "client", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := clientFS.ReadFile(p); err == nil {
			h.Write([]byte(p))
			h.Write(b)
		}
		return nil
	})
	if b, err := studioweb.FS.ReadFile("aego.png"); err == nil {
		h.Write(b)
	}
	clientVersion = hex.EncodeToString(h.Sum(nil))[:12]
	if raw, err := clientFS.ReadFile("client/index.html"); err == nil {
		renderedIndex = bytes.ReplaceAll(raw, []byte("{{VERSION}}"), []byte(clientVersion))
	}
}

type DocTab struct {
	Key             string `json:"key"`
	Name            string `json:"name"`
	Dirty           bool   `json:"dirty"`
	PendingRecovery bool   `json:"pendingRecovery,omitempty"`
}

type documentLister interface {
	ListDocuments() []DocTab
}

// Devices returns a snapshot of all paired devices ordered by name and token.
func (h *Host) Devices() []*DeviceSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*DeviceSession, 0, len(h.devices))
	for _, dev := range h.devices {
		cp := *dev
		out = append(out, &cp)
	}
	slices.SortFunc(out, func(a, b *DeviceSession) int {
		if a.DeviceName != b.DeviceName {
			return strings.Compare(a.DeviceName, b.DeviceName)
		}
		return strings.Compare(a.Token, b.Token)
	})
	return out
}

func (h *Host) handlePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(body) > 4096 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		Nonce      string `json:"nonce"`
		DeviceName string `json:"deviceName"`
		DeviceID   string `json:"deviceId"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	reject := func(status int, msg string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
	}
	if !h.consumeNonce(req.Nonce) {
		reject(http.StatusUnauthorized, "invalid or expired pairing code")
		return
	}
	h.mu.Lock()
	approve := h.approve
	h.mu.Unlock()
	if approve == nil {
		reject(http.StatusForbidden, "desktop approval unavailable")
		return
	}
	perms, ok := approve(r.Context(), req.DeviceName)
	if !ok || r.Context().Err() != nil {
		reject(http.StatusForbidden, "pairing was not approved")
		return
	}
	var dev *DeviceSession
	h.runSync(r.Context(), func() {
		if r.Context().Err() == nil {
			dev = h.registerDevice(req.DeviceName, req.DeviceID, perms)
		}
	})
	if dev == nil {
		reject(http.StatusForbidden, "pairing cancelled")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"sessionId":  dev.Token,
		"deviceName": dev.DeviceName,
		"mode":       dev.Mode,
	})
}

func (h *Host) handleSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		SessionID          string   `json:"sessionId"`
		DocumentGeneration string   `json:"documentGeneration"`
		DocumentKey        string   `json:"documentKey"`
		Layer              string   `json:"layer"`
		Frame              string   `json:"frame"`
		Mode               ViewMode `json:"mode"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	var selectionErr error
	h.runSync(r.Context(), func() {
		h.mu.Lock()
		dev := h.devices[req.SessionID]
		valid := dev != nil && !dev.Revoked
		draw := valid && dev.Permissions.CanDraw
		h.mu.Unlock()
		if !valid {
			selectionErr = errors.New("unknown or revoked session")
			return
		}
		if req.Layer == "" && req.Frame == "" {
			mode := req.Mode
			if mode == "" {
				mode = ModePin
			}
			if mode != ModePin && mode != ModeFollow {
				selectionErr = errors.New("invalid view mode")
				return
			}
			selectionErr = h.SetViewMode(req.SessionID, mode, req.DocumentKey)
			return
		}
		if !draw {
			selectionErr = errors.New("drawing permission required to change the desktop selection")
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		key, session, _, err := h.resolveTargetDocLocked(dev, MutatingCommand{DocumentKey: req.DocumentKey, DocumentGeneration: req.DocumentGeneration})
		if err != nil {
			selectionErr = err
			return
		}
		if lease := h.leases[key]; lease != nil {
			selectionErr = errors.New("selection is locked during a stroke")
			return
		}
		selectionErr = session.Select(artID(req.Layer), artID(req.Frame), "")
	})
	if selectionErr != nil {
		http.Error(w, selectionErr.Error(), http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (h *Host) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tok := r.Header.Get("X-Session-ID")
	w.Header().Set("Cache-Control", "no-store")
	h.mu.Lock()
	generation := h.serverGen
	w.Header().Set("X-Art-Generation", generation)
	if expected := r.Header.Get("X-Art-Generation"); expected != "" && expected != generation {
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "state": StateServerRestarted})
		return
	}
	dev, ok := h.devices[tok]
	if !ok {
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "state": StateDisconnected, "error": "unknown session"})
		return
	}
	if dev.Revoked {
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "state": StateRevoked, "error": "device revoked"})
		return
	}
	perms := dev.Permissions
	mode := dev.Mode
	pinnedKey := dev.PinnedKey
	pinnedGeneration := dev.PinnedGeneration
	h.mu.Unlock()
	wantOnion := r.URL.Query().Get("onion") == "1"

	var (
		framePNG    bytes.Buffer
		frameStatus int
		unchanged   bool
		empty       bool
		stateCode   = StateConnected
		respMap     map[string]any
		tabs        []DocTab
	)
	h.runSync(r.Context(), func() {
		if h.docs == nil {
			empty = true
			return
		}
		if lister, ok := h.docs.(documentLister); ok {
			tabs = lister.ListDocuments()
		}
		targetKey := h.docs.Active()
		if mode == ModePin && pinnedKey != "" {
			targetKey = pinnedKey
		}
		if targetKey == "" {
			empty = true
			return
		}
		session, err := h.docs.Session(targetKey)
		if err != nil || session == nil || mode == ModePin && session.Generation() != pinnedGeneration {
			empty = true
			stateCode = StateDocumentClosed
			return
		}
		info := session.Info()
		query := r.URL.Query()
		if fid := art.ID(query.Get("frame")); fid != "" {
			if query.Get("documentGeneration") != session.Generation() || query.Get("revision") != strconv.FormatUint(info.Document.Revision, 10) || query.Get("channel") != string(session.Channel) {
				frameStatus = http.StatusConflict
				return
			}
			frameStatus = http.StatusNotFound
			for _, f := range info.Document.Frames {
				if f.ID != fid {
					continue
				}
				im, err := session.Preview(fid, false, false)
				if err != nil || im == nil {
					return
				}
				if query.Get("thumbnail") == "1" {
					w, h := im.Bounds().Dx(), im.Bounds().Dy()
					scale := max(1, (max(w, h)+63)/64)
					thumb := image.NewNRGBA(image.Rect(0, 0, (w+scale-1)/scale, (h+scale-1)/scale))
					for y := range thumb.Bounds().Dy() {
						for x := range thumb.Bounds().Dx() {
							thumb.SetNRGBA(x, y, im.NRGBAAt(im.Rect.Min.X+x*scale, im.Rect.Min.Y+y*scale))
						}
					}
					im = thumb
				}
				frameStatus = http.StatusInternalServerError
				if png.Encode(&framePNG, im) == nil {
					frameStatus = http.StatusOK
				}
				return
			}
			return
		}
		pendingRec := h.isPendingRecovery(targetKey)
		errMsg := ""
		if pendingRec {
			errMsg = "Recover or discard unsaved drawing in Aego Editor before editing."
		}
		respMap = map[string]any{
			"ok":                 true,
			"state":              StateConnected,
			"mode":               mode,
			"tabs":               tabs,
			"permissions":        perms,
			"documentKey":        targetKey,
			"documentId":         info.Document.ID,
			"documentGeneration": session.Generation(),
			"revision":           DecimalRevision(info.Document.Revision),
			"width":              info.Document.Canvas.Width,
			"height":             info.Document.Canvas.Height,
			"layer":              info.Layer,
			"frame":              info.Frame,
			"channel":            info.Channel,
			"layers":             info.Document.Layers,
			"frames":             info.Document.Frames,
			"palette":            info.Document.Palette,
			"dirty":              info.Dirty,
			"undoCount":          info.Undo,
			"redoCount":          info.Redo,
			"pendingRecovery":    pendingRec,
			"error":              errMsg,
			"toolState":          h.SyncToolStateFromNative(targetKey),
		}
		// The editor's document and tool revisions are captured on the same thread
		// as its pixels. Polling an idle drawing skips all frame composition.
		if !info.Gesture {
			key, _ := json.Marshal(respMap)
			digest := sha256.New()
			digest.Write(key)
			if wantOnion {
				digest.Write([]byte("onion"))
			}
			etag := `"` + hex.EncodeToString(digest.Sum(nil)) + `"`
			w.Header().Set("ETag", etag)
			if etag == r.Header.Get("If-None-Match") {
				unchanged = true
				return
			}
		}
		encodeFrame := func(fid art.ID) string {
			im, _ := session.Preview(fid, false, false)
			if im == nil {
				return ""
			}
			var buf bytes.Buffer
			if png.Encode(&buf, im) != nil {
				return ""
			}
			return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
		}
		pngB64 := encodeFrame(session.Frame)
		var prevPngB64, nextPngB64 string
		if wantOnion && len(info.Document.Frames) > 1 {
			for idx, f := range info.Document.Frames {
				if f.ID == session.Frame {
					if idx > 0 {
						prevPngB64 = encodeFrame(info.Document.Frames[idx-1].ID)
					}
					if idx+1 < len(info.Document.Frames) {
						nextPngB64 = encodeFrame(info.Document.Frames[idx+1].ID)
					}
					break
				}
			}
		}
		respMap["png"] = pngB64
		respMap["prevPng"], respMap["nextPng"] = prevPngB64, nextPngB64
	})
	w.Header().Set("Content-Type", "application/json")
	if frameStatus != 0 {
		if frameStatus != http.StatusOK {
			http.Error(w, http.StatusText(frameStatus), frameStatus)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(framePNG.Bytes())
		return
	}
	if unchanged {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if empty || respMap == nil {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    true,
			"empty": true,
			"mode":  mode,
			"tabs":  tabs,
			"state": stateCode,
		})
		return
	}
	_ = json.NewEncoder(w).Encode(respMap)
}

func (h *Host) serveStaticOrClient(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "." || name == "index.html" {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(renderedIndex)
		return
	}
	setCache := func() {
		if r.URL.Query().Get("v") == clientVersion {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
	}
	switch {
	case name == "aego.png":
		raw, err := studioweb.FS.ReadFile("aego.png")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		setCache()
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(raw)
	case name == "remote.css":
		raw, err := clientFS.ReadFile("client/remote.css")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		setCache()
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(raw)
	case name == "remote.js":
		raw, err := clientFS.ReadFile("client/remote.js")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		setCache()
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write(raw)
	case strings.HasPrefix(name, "js/") && strings.HasSuffix(name, ".js"):
		raw, err := clientFS.ReadFile("client/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(raw)
	case strings.HasPrefix(name, "icons/") && strings.HasSuffix(name, ".svg"):
		raw, err := clientFS.ReadFile("client/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		setCache()
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write(raw)
	default:
		http.NotFound(w, r)
	}
}

func (h *Host) handleTool(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		SessionID          string    `json:"sessionId"`
		DocumentGeneration string    `json:"documentGeneration"`
		DocumentKey        string    `json:"documentKey"`
		ToolState          ToolState `json:"toolState"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	var st ToolState
	var valid bool
	h.runSync(r.Context(), func() {
		h.mu.Lock()
		dev := h.devices[req.SessionID]
		valid = dev != nil && !dev.Revoked && dev.Permissions.CanDraw
		var key string
		if valid {
			var err error
			key, _, _, err = h.resolveTargetDocLocked(dev, MutatingCommand{DocumentKey: req.DocumentKey, DocumentGeneration: req.DocumentGeneration})
			valid = err == nil
		}
		h.mu.Unlock()
		if valid {
			st = h.SetToolStateForDoc(key, req.ToolState)
		}
	})
	if !valid {
		http.Error(w, "drawing permission and an open document required", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "toolState": st})
}
