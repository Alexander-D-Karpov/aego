package shell

import (
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/favorites"
	"go.akarpov.ru/aego/editor/core/workspace"
	agentpanel "go.akarpov.ru/aego/editor/panels/agent"
	animpanel "go.akarpov.ru/aego/editor/panels/animation"
	favpanel "go.akarpov.ru/aego/editor/panels/favorites"
	"go.akarpov.ru/aego/editor/panels/navigation"
	"go.akarpov.ru/aego/editor/panels/remoteart"
	"go.akarpov.ru/aego/editor/panels/scenes"
	"go.akarpov.ru/aego/editor/panels/undohistory"
)

func (a *App) panelCatalog() []workspace.Desc {
	descs := []workspace.Desc{
		{Panel: a.hierarchy, Slot: workspace.SlotLeft, Order: 100, Icon: "panel.hierarchy"},
		{SettingsGroup: "group/resources", Panel: a.assetsPanel, Slot: workspace.SlotBrowser, Order: 110, Icon: "panel.assets"},
		{Panel: scenes.New(scenes.Deps{
			Delete: a.assetsPanel.ConfirmDelete,
			Assets: func() []pipeline.AssetInfo {
				if a.opt.Pipeline == nil {
					return nil
				}
				return a.opt.Pipeline.Assets()
			},
			Previews: a.thumbs,
			Files:    a.files,
			Docs:     a.ctx,
			Notices:  a.ctx,
			Project:  a.opt.Project,
			Reveal: func(rel string) {
				if a.ctx.RevealPath != nil {
					a.ctx.RevealPath(rel)
				}
			},
		}), Near: workspace.Assets, Order: 112},
		{Panel: favpanel.New(favpanel.Deps{Store: a.favs, Notices: a.ctx, Env: favorites.Env{Pipeline: a.opt.Pipeline, Docs: a.ctx, Selection: a.ctx, Commands: a.ctx.Commands, Nav: a.ctx, ShowHierarchy: func() { a.ws.Show(workspace.Hierarchy) }}}), Near: workspace.Assets, Order: 113, Icon: "panel.favorites"},
		{Panel: a.sceneView, Slot: workspace.SlotCenter, Order: 120},
		{Panel: a.gameView, Slot: workspace.SlotCenter, Order: 130, Icon: "panel.game"},
		{Panel: a.inspectorPanel, Slot: workspace.SlotRight, Order: 140, Icon: "panel.inspector"},
		{SettingsGroup: "group/diagnostics", Panel: a.consolePanel, Slot: workspace.SlotBottom, Order: 150, Icon: "panel.console"},
		{SettingsGroup: "group/diagnostics", Panel: a.problemsPanel, Slot: workspace.SlotBottom, Order: 160, Icon: "panel.problems"},
		{SettingsGroup: "group/diagnostics", Panel: a.profiler, Slot: workspace.SlotBottom, Order: 170, Icon: "panel.profiler"},
		{Panel: a.eventsPanel, Slot: workspace.SlotBottom, Order: 175, Icon: "panel.events"},
		{SettingsGroup: "group/diagnostics", Panel: a.watchPanel, Slot: workspace.SlotBottom, Order: 176, Icon: "panel.watch"},
		{SettingsGroup: "group/navigation", Panel: a.newNavigationPanel(), Slot: workspace.SlotBottom, Order: 177, Icon: navigation.Icon},
		{Panel: a.newAnimPanel(animpanel.Deps{
			Thumbs: a.thumbs,
			AssetRev: func() uint64 {
				if a.opt.Pipeline == nil {
					return 0
				}
				return a.opt.Pipeline.Revision()
			},
			Anim:      a.ctx.Anim,
			Docs:      a.ctx,
			Selection: a.ctx,
			Notices:   a.ctx,
			Files:     a.ctx.AnimFiles,
			EditSourceArt: func(id ids.AssetID) error {
				if a.ctx.EditSourceArt != nil {
					return a.ctx.EditSourceArt(id)
				}
				return nil
			},
			CanEditSourceArt: func(id ids.AssetID) bool {
				return a.ctx.CanEditSourceArt != nil && a.ctx.CanEditSourceArt(id)
			},
			PathOf: func(id ids.AssetID) (string, bool) {
				if a.opt.Pipeline == nil {
					return "", false
				}
				return a.opt.Pipeline.PathOf(id)
			},
			Events: a.animEvents,
		}), Slot: workspace.SlotBottom, Order: 178, Icon: "anim.key"},
		{Panel: a.newAnimator(), Slot: workspace.SlotBottom, Order: 179, Icon: "anim.graph"},
		{Panel: a.settings, Near: workspace.Inspector, Order: 200, Icon: "panel.settings"},
		{Panel: a.docs, Near: workspace.Scene, Order: 210, Icon: "help.book"},
		{SettingsGroup: "group/localization", Panel: a.tablePanel, Near: workspace.Scene, Order: 215, Icon: "panel.table"},
		{Panel: a.welcome, Near: workspace.Inspector, Order: 220, Icon: "panel.welcome"},
		{Panel: a.keymap, Near: workspace.Inspector, Order: 230, Icon: "panel.keymap"},
		{Panel: undohistory.New(undohistory.Deps{History: a.ctx.History, Notices: a.ctx}), Near: workspace.Inspector, Order: 232, Icon: "panel.history"},
		{SettingsGroup: "group/diagnostics", Panel: a.crashesPanel, Near: workspace.Console, Order: 240, Icon: "panel.crashes"},
		{SettingsGroup: "group/persistence", Panel: a.savesPanel, Near: workspace.Console, Order: 245, Icon: "panel.saves"},
		{SettingsGroup: "group/resources", Panel: a.refsPanel, Near: workspace.Console, Order: 250, Icon: "panel.references"},
		{Panel: a.missing, Near: workspace.Console, Order: 251, Icon: "status.warning"},
		{Panel: a.taskPanel, Near: workspace.Console, Order: 252, Icon: "panel.tasks"},
		{SettingsGroup: "group/resources", Panel: a.healthP, Near: workspace.Console, Order: 253, Icon: "panel.health"},
		{Panel: a.diffPanel, Near: workspace.Scene, Order: 216, Icon: "panel.diff"},
		{Panel: a.newRemoteArtPanel(), Near: "art.layers", Order: 510, Icon: remoteart.Icon},
	}
	if a.exportP != nil {
		descs = append(descs, workspace.Desc{SettingsGroup: "group/export", Panel: a.exportP, Near: workspace.Console, Order: 254, Icon: "file.export"})
	}
	if a.agentP != nil {
		descs = append(descs, workspace.Desc{SettingsGroup: "group/integrations", Panel: a.agentP, Near: workspace.Inspector, Order: 205, Icon: agentpanel.Icon})
	}
	return descs
}

func (a *App) registerPanels() error {
	for _, d := range a.opt.Panels {
		if err := a.ws.Register(d); err != nil {
			return err
		}
	}
	for _, d := range a.panelCatalog() {
		if a.ws.Has(d.Panel.ID()) {
			continue
		}
		if err := a.ws.Register(d); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) newRemoteArtPanel() *remoteart.Panel {
	if a.remoteArt != nil {
		return a.remoteArt
	}
	p := remoteart.New(editorArtProvider{app: a})
	a.remoteArt = p
	if a.eng != nil {
		p.SetMainThread(func(fn func()) { a.eng.Jobs().OnMain(fn) })
	}
	return p
}
