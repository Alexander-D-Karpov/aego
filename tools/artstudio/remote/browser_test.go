package remote

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	art "go.akarpov.ru/aego/modules/art/document"
)

// AEGO_REMOTE_BROWSER opts into the prepared Chromium and Firefox installations.
func TestTabletBrowserDrawUndoSave(t *testing.T) {
	if os.Getenv("AEGO_REMOTE_BROWSER") != "1" {
		t.Skip("set AEGO_REMOTE_BROWSER=1 to run the browser fixture")
	}
	for _, browser := range []string{"chromium", "firefox"} {
		t.Run(browser, func(t *testing.T) {
			docs, _, s := setupDirtyDesktopDoc(t)
			edit, err := s.Document.Begin(s.Document.Revision(), "Animation fixture")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := edit.AddFrame(s.Frame, 500); err != nil {
				t.Fatal(err)
			}
			change, err := edit.Prepare()
			if err != nil {
				t.Fatal(err)
			}
			if err := change.Apply(); err != nil {
				t.Fatal(err)
			}
			saves := 0
			var serial sync.Mutex
			h := NewHost(docs, func(_ string, _ *art.Snapshot, b []byte) error {
				saves++
				return os.WriteFile(filepath.Join(t.TempDir(), "tablet.aeart"), b, 0600)
			})
			h.SetMainThread(func(fn func()) { serial.Lock(); defer serial.Unlock(); fn() })
			h.SetPairApproval(func(context.Context, string) (Permissions, bool) {
				return Permissions{CanDraw: true, CanSave: true}, true
			})
			srv := httptest.NewServer(h.Handler())
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "../../websmoke/remote-art.mjs", browser, srv.URL+"/#nonce="+h.IssuePairingNonce())
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("tablet UI: %v\n%s", err, out)
			}
			serial.Lock()
			defer serial.Unlock()
			if saves != 1 || s.Info().Dirty || s.Info().Undo != 1 {
				t.Fatalf("saves=%d state=%+v", saves, s.Info())
			}
		})
	}
}
