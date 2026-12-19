package sdk

import (
	"aego/modules/gameui"
)

type (
	GameUI        = gameui.Host
	UIRoot        = gameui.UIRoot
	UIElement     = gameui.ElementRef
	UIEvent       = gameui.UIEvent
	UIEventKind   = gameui.EventKind
	UIEventPhase  = gameui.EventPhase
	UIChoice      = gameui.Choice
	UIElementInfo = gameui.ElementInfo
)

const (
	UICapture          = gameui.Capture
	UIAtTarget         = gameui.AtTarget
	UIBubble           = gameui.Bubble
	UIUnhandled        = gameui.Unhandled
	UIActivated        = gameui.Activate
	UIChanged          = gameui.Change
	UICommitted        = gameui.Commit
	UIApplied          = gameui.Applied
	UIDropRequested    = gameui.DropRequest
	UIRejected         = gameui.Rejected
	UIClosed           = gameui.Closed
	UITransitionEnd    = gameui.TransitionEnd
	UITransitionCancel = gameui.TransitionCancel
)

func GameUIOf(ctx *Context) *GameUI {
	if ctx == nil || ctx.World == nil {
		return nil
	}
	return gameui.Of(ctx.World)
}
