package document

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/editor/core/code"
)

func TestCheckVolatileRecoveryInspectsAllOwnersAndBranches(t *testing.T) {
	var missing *Manager
	if missing.CheckVolatileRecovery() == nil {
		t.Fatal("nil manager accepted a recovery check")
	}
	for _, owner := range []string{"script", "asset source", "asset metadata"} {
		for _, branch := range []string{"dirty", "undo", "redo"} {
			t.Run(owner+"/"+branch, func(t *testing.T) {
				m := newManager(t)
				d := &ScriptDocument{Path: "assets/example.meta", Code: code.New([]byte("saved text\n"))}
				switch owner {
				case "script":
					m.scripts = append(m.scripts, d)
				case "asset source":
					m.assets = append(m.assets, &AssetDocument{Source: d})
				case "asset metadata":
					m.assets = append(m.assets, &AssetDocument{Metadata: d})
				}
				if err := m.CheckVolatileRecovery(); err != nil {
					t.Fatal("clean text was rejected", err)
				}
				d.Code.ReplaceSnapshot([]byte("ordinary dirty text\n"), false)
				if err := m.CheckVolatileRecovery(); err != nil {
					t.Fatal("ordinary dirty text was rejected", err)
				}
				switch branch {
				case "dirty":
					if err := d.Code.AttachVolatile(); err != nil {
						t.Fatal(err)
					}
					if changed, err := d.Code.ReplaceVolatile(d.Code.Rev(), []byte("private edit")); err != nil || !changed {
						t.Fatal("cannot prepare private edit", err)
					}
				default:
					prepareHiddenVolatileHistory(t, d, branch)
				}
				journal, rev, text := d.Code, d.Code.Rev(), bytes.Clone(d.Code.Bytes())
				value, _ := d.Code.Volatile()
				undo, redo := d.Code.CanUndo(), d.Code.CanRedo()
				if err := m.CheckVolatileRecovery(); err == nil {
					t.Fatal("unserializable structured history was accepted")
				}
				after, _ := d.Code.Volatile()
				if d.Code != journal || d.Code.Rev() != rev || d.Code.CanUndo() != undo || d.Code.CanRedo() != redo ||
					!bytes.Equal(d.Code.Bytes(), text) || !bytes.Equal(after, value) {
					t.Fatal("recovery check changed the working journal")
				}
			})
		}
	}
}
