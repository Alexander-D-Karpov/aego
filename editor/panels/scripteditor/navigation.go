package scripteditor

import (
	"path"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
)

type navigationAction uint8

const (
	navDefinition navigationAction = iota
	navDocs
	navUsages
	navReferences
	navReport
)

// At most one current request may follow an asynchronous language-service result.
type codeNavigation struct {
	panel         *Panel
	request       panelRequest
	action        navigationAction
	rev, stop     uint64
	offset, frame int
	start         float64
}

func (h *Host) stopPosition() (uint64, int) {
	if s := h.debug.session; s != nil && s.Waiting() {
		return s.Stopped().ID, s.Selected
	}
	return 0, 0
}

func (n *codeNavigation) current(h *Host) bool {
	p := n.panel
	stop, frame := h.stopPosition()
	return p == h.active && stop == n.stop && frame == n.frame && p.requestCurrent(n.request) &&
		p.doc.Code.Rev() == n.rev && p.cursor() == n.offset && h.dock.Focused() == p.ID()
}

func (h *Host) cancelNavigation() {
	if n := h.pendingNavigation; n != nil {
		if n.panel.noteAt == n.start {
			n.panel.note = ""
		}
		h.pendingNavigation = nil
	}
}

func (p *Panel) waitForCode(action navigationAction, now float64) bool {
	h := p.host
	if h == nil {
		return false
	}
	h.cancelNavigation()
	if p.synced() || p.doc.ReadOnly || path.Ext(p.doc.Path) != ".aes" || h.lang == nil || h.dock == nil || h.active != p {
		return false
	}
	owner := p
	if p.clone {
		owner = h.panels[p.doc.Path]
	}
	if owner == nil || owner.foreignSource() {
		return false
	}
	stop, frame := h.stopPosition()
	h.pendingNavigation = &codeNavigation{panel: p, request: p.request(), action: action, rev: p.doc.Code.Rev(), stop: stop, offset: p.doc.Code.Cursor(), frame: frame, start: now}
	p.flash(now, i18n.Tr("editor.scripteditor.jump_pending", "Finding the target… Esc to cancel"))
	if owner.sentRev != p.doc.Code.Rev() || owner.waiting || owner.askedAt == 0 || now-owner.askedAt > 1 {
		owner.ask(now)
	}
	return true
}

func (p *Panel) finishNavigation(ui *core.Context) {
	h := p.host
	n := h.pendingNavigation
	if n == nil || n.panel != p {
		return
	}
	if !n.current(h) || ui.KeyPressed(input.KeyEscape) || p.doc.Code.Cursor() != n.offset {
		h.cancelNavigation()
		return
	}
	if !p.synced() {
		return
	}
	h.cancelNavigation()
	switch n.action {
	case navDefinition:
		p.definition(ui)
	case navDocs:
		p.docsAt()
	case navUsages:
		p.usages(ui)
	case navReferences, navReport:
		p.navigateAsset(n.action == navReport)
	}
}
