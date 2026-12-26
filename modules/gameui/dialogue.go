package gameui

import (
	"fmt"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

func (h *Host) DialogueScreen(owner ids.NodeID, screen ids.AssetID, player int) (*uidoc.Template, error) {
	if h == nil || h.scene == nil {
		return nil, fmt.Errorf("no UI host")
	}
	node := h.scene.Handle(owner)
	if !h.scene.IsAlive(node) || !h.scene.EffectiveEnabled(node) {
		return nil, fmt.Errorf("inactive owner %s", owner.String())
	}
	root, found := scene.Get[UIRoot](h.scene, node)
	if !found || !root.Visible || root.Document.ID != screen || root.validate() != nil {
		return nil, fmt.Errorf("expected visible UIRoot for %s on %s", screen.String(), owner.String())
	}
	if root.Player != -1 && int(root.Player) != player {
		return nil, fmt.Errorf("screen belongs to player %d, requested %d", root.Player, player)
	}
	if h.depth == 0 {
		h.assets = h.scene.Resolver()
		h.sync(node, root)
		h.sortScreens()
	}
	s, ok := h.arena.Get(h.roots[node])
	if !ok || s.mounted != screen || s.template == nil || s.root.Player != root.Player {
		return nil, fmt.Errorf("screen %s is not mounted", screen.String())
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.template, nil
}
