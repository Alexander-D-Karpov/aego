package motion2d

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
)

const ServiceID = "motion2d.receiver"

// Receiver moves a character by a world-space offset on its next motion step, through its collisions; false means the node has no controller.
type Receiver interface {
	AddDisplacement(node scene.NodeHandle, d mathx.Vec2) bool
}

// IntentReceiver accepts navigation/AI desired velocity intents (units/sec) for the current fixed step.
type IntentReceiver interface {
	Receiver
	SetMoveIntent(node scene.NodeHandle, velocity mathx.Vec2) bool
	ClearMoveIntent(node scene.NodeHandle) bool
}

// DropThroughReceiver coordinates one-way platform drop-through with character motion controllers.
type DropThroughReceiver interface {
	RequestDropThrough(node scene.NodeHandle, duration float32) bool
}
