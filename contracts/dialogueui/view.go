// Package dialogueui identifies the active dialogue surface for a player or shared screen.
package dialogueui

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/uidoc"
)

const ServiceID = "dialogue.presenter"

// View lends the current immutable template for synchronous role validation.
type View interface {
	DialogueScreen(owner ids.NodeID, screen ids.AssetID, player int) (*uidoc.Template, error)
}
