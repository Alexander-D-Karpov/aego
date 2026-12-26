package ext

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
)

// DocumentHandler registers an extension-owned asset route without Asset Browser type knowledge; disabling the extension removes it and leaves the read-only fallback.
func (r *Registry) DocumentHandler(h document.Handler) error {
	ed := r.deps.Editor
	if ed == nil || ed.Docs == nil {
		return fmt.Errorf("document handler needs a document manager")
	}
	owner := r.ext()
	open := h.Open
	if open != nil {
		h.Open = func(d *document.AssetDocument) (err error) {
			defer func() {
				if rec := recover(); rec != nil {
					r.Disable(owner, fmt.Sprint(rec))
					err = fmt.Errorf("document handler %s panicked: %v", h.ID, rec)
				}
			}()
			return open(d)
		}
	}
	if err := ed.Docs.Handlers().Register(h); err != nil {
		return err
	}
	r.own(owner).documents = append(r.own(owner).documents, h.ID)
	return nil
}

// ShowPanel activates a registered presentation in the existing workspace. The handler's document identity stays in DocumentManager.
func (r *Registry) ShowPanel(id string) {
	if r.deps.Workspace != nil {
		r.deps.Workspace.Show(id)
	}
}

// DocumentPanelFactory captures the owner at registration and reuses tabs; the factory must use asset-derived IDs and keep model/view state in AssetDocument.
func (r *Registry) DocumentPanelFactory(factory func(*document.AssetDocument) workspace.Panel) func(*document.AssetDocument) error {
	owner := r.ext()
	return func(d *document.AssetDocument) error {
		if reason, off := r.disabled[owner]; off {
			return fmt.Errorf("document extension is disabled: %s", reason)
		}
		if factory == nil || r.deps.Workspace == nil {
			return fmt.Errorf("document panel requires a workspace and factory")
		}
		ed := r.deps.Editor
		if d == nil || ed == nil || ed.Docs == nil || ed.Docs.AssetDocument(d.Asset) != d {
			return fmt.Errorf("document panel needs the current asset document")
		}
		manager, assetID := ed.Docs, d.Asset
		current := func() bool { return ed.Docs == manager && d.Asset == assetID && manager.AssetDocument(assetID) == d }
		p := factory(d)
		if p == nil {
			return fmt.Errorf("document panel factory returned no panel")
		}
		id := p.ID()
		if !current() {
			return fmt.Errorf("asset document changed while opening its panel")
		}
		if previous, ok := r.deps.Workspace.Panel(id); ok {
			// A callback may reopen the AssetID while its old panel still exists.
			var previousDocument *document.AssetDocument
			if view, ok := previous.(interface {
				Document() *document.AssetDocument
			}); ok {
				previousDocument = view.Document()
			}
			if !current() {
				return fmt.Errorf("asset document changed while opening its panel")
			}
			if previousDocument != nil && previousDocument != d {
				if err := r.deps.Workspace.ReplacePanel(id, r.wrapPanel(p, owner)); err != nil {
					return err
				}
				r.forgetPanel(id)
				r.own(owner).panels = append(r.own(owner).panels, id)
			}
		} else {
			if err := r.deps.Workspace.Register(workspace.Desc{Panel: r.wrapPanel(p, owner), Slot: workspace.SlotCenter, Hidden: true, Icon: d.Icon, Order: extOrder}); err != nil {
				return err
			}
			r.own(owner).panels = append(r.own(owner).panels, id)
		}
		r.deps.Workspace.Focus(id)
		return nil
	}
}

func (r *Registry) ClosePanel(id string) {
	if r.deps.Workspace != nil {
		r.deps.Workspace.Unregister(id)
	}
	r.forgetPanel(id)
}

// CloseDocumentPanel removes only d's presentation, not a reopened document with the same ID.
func (r *Registry) CloseDocumentPanel(id string, d *document.AssetDocument) {
	if d == nil || r.deps.Workspace == nil {
		return
	}
	w := r.deps.Workspace
	panel, ok := w.Panel(id)
	if !ok {
		return
	}
	switch old := panel.(type) {
	case *safeClosingPanel:
		if old.Document() != d {
			return
		}
		if current, ok := w.Panel(id); !ok || current != old {
			return
		}
	case *safePanel:
		if old.Document() != d {
			return
		}
		if current, ok := w.Panel(id); !ok || current != old {
			return
		}
	default:
		return
	}
	r.ClosePanel(id)
}

func (r *Registry) forgetPanel(id string) {
	for _, own := range r.owned {
		if i := slices.Index(own.panels, id); i >= 0 {
			own.panels = slices.Delete(own.panels, i, i+1)
		}
	}
}

func (r *Registry) wrapPanel(p workspace.Panel, owner string) workspace.Panel {
	s := &safePanel{p: p, ext: owner, reg: r}
	if _, ok := p.(workspace.Closer); ok {
		return &safeClosingPanel{safePanel: s}
	}
	return s
}
