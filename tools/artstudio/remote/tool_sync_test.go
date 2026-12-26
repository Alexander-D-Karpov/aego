package remote

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	art "go.akarpov.ru/aego/modules/art/document"
	"go.akarpov.ru/aego/tools/artstudio/host"
)

type syncTestProvider struct {
	*host.Documents
	native ToolState
}

func (p *syncTestProvider) ReadToolState(string) (ToolState, bool) {
	return p.native, true
}

func (p *syncTestProvider) WriteToolState(_ string, st ToolState) bool {
	p.native = st
	return true
}

func TestToolStateBidirectionalSync(t *testing.T) {
	docs := host.New()
	doc, err := art.New(32, 32, art.RGBA, art.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	key, err := docs.Open(doc, "sync.aeart", true)
	if err != nil {
		t.Fatal(err)
	}
	_ = docs.Select(key)

	prov := &syncTestProvider{
		Documents: docs,
		native: ToolState{
			Tool:      "pencil",
			Primary:   "#123456",
			Secondary: "#abcdef",
			Size:      4,
		},
	}
	h := NewHost(prov, nil)
	nonce := h.IssuePairingNonce()
	dev, err := h.PairDevice(nonce, "Android Tablet", Permissions{CanDraw: true, CanSave: true})
	if err != nil {
		t.Fatal(err)
	}
	handler := h.Handler()

	// 1. Native -> Web via /api/art/state
	req := httptest.NewRequest(http.MethodGet, "/api/art/state", nil)
	req.Header.Set("X-Session-ID", dev.Token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("state status=%d body=%s", rec.Code, rec.Body.String())
	}
	var stResp struct {
		OK        bool      `json:"ok"`
		ToolState ToolState `json:"toolState"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stResp); err != nil {
		t.Fatal(err)
	}
	if !stResp.OK || stResp.ToolState.Primary != "#123456" || stResp.ToolState.Secondary != "#abcdef" || stResp.ToolState.Size != 4 {
		t.Fatalf("native->web toolState mismatch: %+v", stResp.ToolState)
	}

	// 2. Web -> Native via /api/art/tool
	session, _ := prov.Session(key)
	body, _ := json.Marshal(map[string]any{
		"documentGeneration": session.Generation(),
		"sessionId":          dev.Token,
		"documentKey":        key,
		"toolState": ToolState{
			Tool:      "eraser",
			Primary:   "#ff00aa",
			Secondary: "#00ff88",
			Size:      10,
			Round:     true,
		},
	})
	req2 := httptest.NewRequest(http.MethodPost, "/api/art/tool", bytes.NewReader(body))
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("tool status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if prov.native.Primary != "#ff00aa" || prov.native.Secondary != "#00ff88" || prov.native.Tool != "eraser" || prov.native.Size != 10 || !prov.native.Round {
		t.Fatalf("web->native toolState mismatch: %+v", prov.native)
	}
}
