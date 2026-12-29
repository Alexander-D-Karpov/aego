package export

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/app/export/webaudio"
	"go.akarpov.ru/aego/runtime/bundle"
)

const (
	offlinePage       = "offline.html"
	offlineWorker     = "offline.js"
	offlineLimit      = 128 << 20
	offlineFileLimit  = 64 << 20
	offlineBlockLimit = 8192
)

type offlineIdentity struct {
	Project string `json:"project"`
	Code    string `json:"code"`
}

func offlineGame(d *bundle.Data) offlineIdentity {
	id := sha256.Sum256([]byte(d.Game.Module + "\x00" + d.Game.ApplicationID()))
	return offlineIdentity{Project: hex.EncodeToString(id[:]), Code: d.ContentSet().Compatibility}
}

type offlineEntry struct {
	Blocks []content.Block `json:"blocks,omitempty"`
	URL    string          `json:"url"`
	Size   int64           `json:"size"`
	SHA256 string          `json:"sha256"`
}

var installTemplate = template.Must(template.ParseFS(webFS, "web/"+offlinePage))

// The worker can only serve its own subdirectory. The ordinary player keeps streaming.
func (j *job) packOffline(build string) error {
	var entries []offlineEntry
	var total int64
	supported := true
	add := func(name string, versioned bool) error {
		if err := j.ctx().Err(); err != nil {
			return err
		}
		f, err := os.Open(filepath.Join(j.out, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		total += st.Size()
		if total > offlineLimit || st.Size() > offlineFileLimit {
			supported = false
		}
		if !supported {
			return nil
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		if err != nil {
			return err
		}
		if n != st.Size() {
			return fmt.Errorf("offline file changed: %s", name)
		}
		if versioned {
			name += "?v=" + build
		}
		entries = append(entries, offlineEntry{URL: name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))})
		return nil
	}
	for _, name := range []string{webIndex, webExec, webLoader, WebWasm, webaudio.Host, webaudio.Worker, webaudio.Reactor, "data/" + WebFiles, "data/" + bundle.ManifestFile} {
		if err := add(name, name != webIndex); err != nil {
			return err
		}
	}
	if j.icon != nil {
		if err := add(webIcon, false); err != nil {
			return err
		}
	}
	remaining := offlineBlockLimit
	for _, f := range j.files {
		if err := add("data/"+f.Path, false); err != nil {
			return err
		}
		if supported && len(f.Blocks) <= remaining {
			entries[len(entries)-1].Blocks = f.Blocks
			remaining -= len(f.Blocks)
		}
	}
	var revision, catalog string
	if supported {
		list, err := json.Marshal(entries)
		if err != nil {
			return err
		}
		catalog = fmt.Sprintf("%x", sha256.Sum256(list))
		code, err := webFS.ReadFile("web/" + offlineWorker)
		if err != nil {
			return err
		}
		body := append(append([]byte("const files = "), list...), ';', '\n')
		identity, err := json.Marshal(j.offline)
		if err != nil {
			return err
		}
		body = append(body, "const gameIdentity = "...)
		body = append(body, identity...)
		body = append(body, ';', '\n')
		for _, script := range []string{webDelivery, "patch.js"} {
			raw, err := webFS.ReadFile("web/" + script)
			if err != nil {
				return err
			}
			body = append(body, raw...)
			body = append(body, '\n')
		}
		body = append(body, code...)
		revision = fmt.Sprintf("%x", sha256.Sum256(body))
		dir := filepath.Join(j.out, "offline")
		if err = os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		script := append([]byte("const revision = \""+revision+"\";\n"), body...)
		if err = writeFile(filepath.Join(dir, offlineWorker), script, "offline worker"); err != nil {
			return err
		}
	}
	var page bytes.Buffer
	err := installTemplate.Execute(&page, struct {
		Title, Revision, Catalog string
		Bytes                    int64
		Identity                 offlineIdentity
	}{j.webTitle(), revision, catalog, total, j.offline})
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(j.out, offlinePage), page.Bytes(), offlinePage)
}
