package export

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export/webaudio"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

func TestOfflineCatalog(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit int64
	}{{"verified", 0}, {"large", offlineFileLimit + 1}} {
		t.Run(tc.name, func(t *testing.T) {
			const key = "123456789abc"
			j := job{p: &project.Project{Name: "Offline"}, out: t.TempDir(), files: []webFile{{Path: "chapter.aepak", Range: true}}}
			if err := os.Mkdir(filepath.Join(j.out, "data"), 0755); err != nil {
				t.Fatal(err)
			}
			assets := []string{webIndex, webExec, webLoader, WebWasm, webaudio.Host, webaudio.Worker, webaudio.Reactor, "data/" + WebFiles, "data/" + bundle.ManifestFile, "data/chapter.aepak"}
			for _, name := range assets {
				if err := os.WriteFile(filepath.Join(j.out, name), []byte(name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.limit > 0 {
				if err := os.Truncate(filepath.Join(j.out, "data/chapter.aepak"), tc.limit); err != nil {
					t.Fatal(err)
				}
			}
			if err := j.packOffline(key); err != nil {
				t.Fatal(err)
			}
			page, err := os.ReadFile(filepath.Join(j.out, offlinePage))
			if err != nil {
				t.Fatal(err)
			}
			worker, err := os.ReadFile(filepath.Join(j.out, "offline", offlineWorker))
			if tc.limit > 0 {
				if !os.IsNotExist(err) || !bytes.Contains(page, []byte(`data-revision=""`)) {
					t.Fatal("offered an incomplete offline version", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			first, body, ok := bytes.Cut(worker, []byte("\n"))
			hash := fmt.Sprintf("%x", sha256.Sum256(body))
			if !ok || string(first) != `const revision = "`+hash+`";` || !bytes.Contains(page, []byte(`data-revision="`+hash+`"`)) {
				t.Fatal("installation and worker identities differ")
			}
			list, _, _ := bytes.Cut(body, []byte("\n"))
			raw := bytes.TrimSuffix(bytes.TrimPrefix(list, []byte("const files = ")), []byte(";"))
			if !bytes.Contains(page, []byte(fmt.Sprintf(`data-catalog="%x"`, sha256.Sum256(raw)))) {
				t.Fatal("installer does not identify the rollback catalog")
			}
			var files []offlineEntry
			if err = json.Unmarshal(raw, &files); err != nil || len(files) != len(assets) {
				t.Fatal(err, len(files))
			}
			for i, file := range files {
				name := assets[i]
				url := name
				if name != webIndex && !strings.HasSuffix(name, ".aepak") {
					url += "?v=" + key
				}
				if file.URL != url || file.Size != int64(len(name)) || file.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(name))) {
					t.Fatal(file, name)
				}
			}
			if err = os.Remove(filepath.Join(j.out, webLoader)); err != nil {
				t.Fatal(err)
			}
			if err = j.packOffline(key); err == nil {
				t.Fatal("accepted missing loader")
			}
		})
	}
}
