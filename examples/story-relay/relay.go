// Package relay adds a power check and a switch to a project's dialogue script.
package relay

import "go.akarpov.ru/aego/sdk"

type Module struct{}

func (Module) Info() sdk.ModuleInfo {
	return sdk.ModuleInfo{ID: "relay", Version: "1", Requires: []string{"narrative"}}
}

func Powered(charge int64) bool { return charge >= 3 }

func (Module) Register(r *sdk.Registry) error {
	m := r.ScriptModule("station/relay")
	sdk.Func1(m, "Powered", func(_ *sdk.ScriptCtx, charge int64) bool { return Powered(charge) }, sdk.ScriptParams("charge"), sdk.ScriptDoc("Powered reports whether the relay has three units of charge."))
	sdk.Func2(m, "Throw", func(c *sdk.ScriptCtx, run, token int64) bool {
		service := sdk.ScriptNarrative(c)
		p, ok := service.Prompt(c.Node, run)
		if !ok || p.Token != token || p.Command != "relay" || p.Argument != "north" {
			return false
		}
		gate := c.Scene.Find(c.Scene.Root(), "Switch")
		if gate.IsZero() {
			service.Resolve(c.Node, run, token, false)
			return false
		}
		if !service.Resolve(c.Node, run, token, true) {
			return false
		}
		c.Scene.SetRotation(gate, 1.5)
		return true
	}, sdk.ScriptParams("run", "token"), sdk.ScriptDoc("Throw turns the switch once for a matching north relay request."))
	return nil
}

func Modules() []sdk.Module { return []sdk.Module{Module{}} }

// Preview supplies the same condition as Play and simulates the selected action output.
func Preview(source []byte, charge int64, connected bool) (sdk.DialoguePreview, error) {
	trial := sdk.DialogueTrial{Entry: "start", Parameters: []sdk.DialogueParameter{sdk.DialogueBool("powered", Powered(charge))}}
	var steps []sdk.DialogueStep
	if Powered(charge) {
		edge := "no"
		if connected {
			edge = "yes"
		}
		steps = []sdk.DialogueStep{{Node: "request", Edge: edge}}
	}
	state, _, err := sdk.PreviewDialogue(source, "relay.aedialogue", trial, steps)
	return state, err
}
