package editor

import (
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/input"
	raw "go.akarpov.ru/aego/platform/input"
)

func Hook(e *ext.Registry) error {
	ed := e.Editor()
	if err := e.SettingsPage(input.ID, NewPage(ed).Draw, i18n.T("i18n.input.players", "Players"), i18n.T("i18n.input.dead_zone", "Dead Zone"), i18n.T("i18n.input.start_stack", "Start Stack"), i18n.T("i18n.input.actions", "Actions"), i18n.T("i18n.input.bindings", "Bindings"), i18n.T("i18n.input.contexts", "Contexts")); err != nil {
		return err
	}
	world := func() *engine.World {
		if ed == nil {
			return nil
		}
		return ed.PlayWorld()
	}
	rawInput := func() *raw.State {
		if ed == nil || ed.Engine == nil {
			return nil
		}
		return ed.Engine.Input()
	}
	if err := e.Panel(workspace.Desc{SettingsGroup: "group/input", Panel: NewDevices(world, rawInput), Near: workspace.Console, Icon: "panel.input_devices"}); err != nil {
		return err
	}
	return e.Panel(workspace.Desc{SettingsGroup: "group/input", Panel: NewFocus(world), Near: workspace.Console, Icon: "panel.input_focus"})
}
