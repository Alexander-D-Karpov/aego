package shell

import (
	"errors"
	"path"

	"go.akarpov.ru/aego/editor/core/artedit"
	"go.akarpov.ru/aego/editor/core/document"
	art "go.akarpov.ru/aego/modules/art/document"
	"go.akarpov.ru/aego/tools/artstudio/remote"
)

type editorArtProvider struct {
	app *App
}

type remoteArtToolSyncPanel interface {
	RemoteToolState() (tool, primary, secondary string, size int, round, filled, pixelPerfect, mirrorX, mirrorY, onion bool)
	ApplyRemoteToolState(tool, primary, secondary string, size int, round, filled, pixelPerfect, mirrorX, mirrorY, onion bool) bool
}

func (p editorArtProvider) artDocs() []*document.AssetDocument {
	if p.app == nil || p.app.ctx == nil || p.app.ctx.Docs == nil {
		return nil
	}
	var out []*document.AssetDocument
	for _, d := range p.app.ctx.Docs.AssetDocuments() {
		if m, ok := d.Binding.Model.(*artedit.Document); ok && m != nil && m.Session != nil {
			out = append(out, d)
		}
	}
	return out
}

func (p editorArtProvider) Active() string {
	if p.app != nil {
		if d := p.app.focusedAsset(); d != nil {
			if m, ok := d.Binding.Model.(*artedit.Document); ok && m != nil && m.Session != nil {
				return d.Asset.String()
			}
		}
		if p.app.ws != nil {
			if lp, ok := p.app.ws.Panel("art.layers"); ok {
				if owner, ok := lp.(interface {
					Document() *document.AssetDocument
				}); ok {
					if d := owner.Document(); d != nil {
						if m, ok := d.Binding.Model.(*artedit.Document); ok && m != nil && m.Session != nil {
							return d.Asset.String()
						}
					}
				}
			}
		}
	}
	docs := p.artDocs()
	if len(docs) == 0 {
		return ""
	}
	return docs[len(docs)-1].Asset.String()
}

func (p editorArtProvider) findPanel(key string) (any, string) {
	if p.app == nil || p.app.ws == nil {
		return nil, ""
	}
	if key == "" {
		key = p.Active()
	}
	for _, d := range p.artDocs() {
		if d.Asset.String() == key || d.Path == key {
			id := "render2d.art/" + d.Asset.String()
			if panel, ok := p.app.ws.Panel(id); ok {
				return panel, id
			}
		}
	}
	return nil, ""
}

func (p editorArtProvider) SetActive(key string) error {
	_, id := p.findPanel(key)
	if id == "" {
		return errors.New("art: document is not open in the editor")
	}
	p.app.ws.Show(id)
	p.app.ws.Focus(id)
	return nil
}

func (p editorArtProvider) ReadToolState(docKey string) (remote.ToolState, bool) {
	panel, _ := p.findPanel(docKey)
	sp, ok := panel.(remoteArtToolSyncPanel)
	if !ok || sp == nil {
		return remote.ToolState{}, false
	}
	tool, pri, sec, sz, round, filled, pp, mx, my, onion := sp.RemoteToolState()
	return remote.ToolState{
		Tool:         tool,
		Primary:      pri,
		Secondary:    sec,
		Size:         sz,
		Round:        round,
		Filled:       filled,
		PixelPerfect: pp,
		MirrorX:      mx,
		MirrorY:      my,
		Onion:        onion,
	}, true
}

func (p editorArtProvider) WriteToolState(docKey string, st remote.ToolState) bool {
	panel, _ := p.findPanel(docKey)
	sp, ok := panel.(remoteArtToolSyncPanel)
	if !ok || sp == nil {
		return false
	}
	return sp.ApplyRemoteToolState(st.Tool, st.Primary, st.Secondary, st.Size, st.Round, st.Filled, st.PixelPerfect, st.MirrorX, st.MirrorY, st.Onion)
}

func (p editorArtProvider) Session(key string) (*art.Session, error) {
	for _, d := range p.artDocs() {
		if d.Asset.String() == key || d.Path == key {
			m := d.Binding.Model.(*artedit.Document)
			return m.Session, nil
		}
	}
	return nil, errors.New("art: document is not open in the editor")
}

func (p editorArtProvider) PendingRecovery(key string) bool {
	for _, d := range p.artDocs() {
		if d.Asset.String() == key || d.Path == key {
			m := d.Binding.Model.(*artedit.Document)
			return m.PendingRecovery
		}
	}
	return false
}

func (p editorArtProvider) ListDocuments() []remote.DocTab {
	docs := p.artDocs()
	out := make([]remote.DocTab, 0, len(docs))
	for _, d := range docs {
		m := d.Binding.Model.(*artedit.Document)
		name := path.Base(d.Path)
		if name == "" || name == "." {
			name = "Untitled"
		}
		out = append(out, remote.DocTab{
			Key:             d.Asset.String(),
			Name:            name,
			Dirty:           m.Session.Info().Dirty,
			PendingRecovery: m.PendingRecovery,
		})
	}
	return out
}

// SaveRemoteSnapshot runs on the editor thread inside the document command.
func (p editorArtProvider) SaveRemoteSnapshot(key string, snap *art.Snapshot, _ []byte) error {
	for _, d := range p.artDocs() {
		if d.Asset.String() != key && d.Path != key {
			continue
		}
		model := d.Binding.Model.(*artedit.Document)
		info := model.Session.Document.Info()
		if snap == nil || info.ID != snap.Info().ID || info.Revision != snap.Revision() {
			return errors.New("art: the requested save revision changed")
		}
		if model.Draft || model.PendingRecovery {
			return errors.New("art: choose the save destination or resolve recovery in the desktop editor")
		}
		return p.app.ctx.SaveAsset(d)
	}
	return errors.New("art: document is no longer open")
}
