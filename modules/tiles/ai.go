package tiles

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/modules/navigation/ai"
)

type VisionSensor = ai.VisionSensor
type NoiseEvent = ai.NoiseEvent
type BTStatus = ai.BTStatus
type Blackboard = ai.Blackboard
type BTContext = ai.BTContext
type BTNode = ai.BTNode
type BTSequence = ai.BTSequence
type BTSelector = ai.BTSelector
type BTCondition = ai.BTCondition
type BTAction = ai.BTAction

const (
	BTFailure = ai.BTFailure
	BTSuccess = ai.BTSuccess
	BTRunning = ai.BTRunning
)

func NewBlackboard() *Blackboard { return ai.NewBlackboard() }

func SteerSeek(pos, target mathx.Vec2, maxSpeed float32) mathx.Vec2 {
	return ai.SteerSeek(pos, target, maxSpeed)
}
func SteerFlee(pos, threat mathx.Vec2, maxSpeed float32) mathx.Vec2 {
	return ai.SteerFlee(pos, threat, maxSpeed)
}
func SteerArrive(pos, target mathx.Vec2, maxSpeed, slowRadius, stopRadius float32) mathx.Vec2 {
	return ai.SteerArrive(pos, target, maxSpeed, slowRadius, stopRadius)
}
func SteerWander(currentDir mathx.Vec2, random *rng.Source, jitter, maxSpeed float32) mathx.Vec2 {
	return ai.SteerWander(currentDir, random, jitter, maxSpeed)
}
func CanHear(listenerPos mathx.Vec2, hearingMultiplier float32, ev NoiseEvent) bool {
	return ai.CanHear(listenerPos, hearingMultiplier, ev)
}
