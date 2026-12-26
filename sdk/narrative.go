package sdk

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/modules/narrative"
)

type (
	Narrative         = narrative.Service
	DialogueParameter = narrative.Parameter
	DialogueTrial     = narrative.Trial
	DialogueStep      = narrative.RouteStep
	DialoguePrompt    = narrative.Prompt
	DialoguePreview   = narrative.PreviewState
	SequenceBinding   = narrative.Binding
	DialogueRef       = asset.Ref[asset.Dialogue]
	SequenceRef       = asset.Ref[asset.Sequence]
	VideoRef          = asset.Ref[asset.Video]
)

func DialogueBool(name string, v bool) DialogueParameter { return narrative.BoolParameter(name, v) }
func DialogueInt(name string, v int64) DialogueParameter { return narrative.IntParameter(name, v) }
func DialogueFloat(name string, v float32) DialogueParameter {
	return narrative.FloatParameter(name, v)
}
func DialogueText(name string, v string) DialogueParameter { return narrative.TextParameter(name, v) }

// PreviewDialogue evaluates a source graph without running callbacks or changing the game.
func PreviewDialogue(source []byte, path string, trial DialogueTrial, steps []DialogueStep) (DialoguePreview, int, error) {
	return narrative.Preview(source, path, trial, steps)
}

// ScriptNarrative gets the same service from a native script binding.
func ScriptNarrative(ctx *ScriptCtx) *Narrative {
	if ctx == nil {
		return nil
	}
	return narrative.Of(ctx.World)
}

// NarrativeOf returns the current world's dialogue, sequence and movie service.
func NarrativeOf(ctx *Context) *Narrative {
	if ctx == nil {
		return nil
	}
	return narrative.Of(ctx.World)
}
