// Package ai provides scene-independent steering, perception and behavior trees.
package ai

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rng"
)

// Steering behaviors.
func SteerSeek(pos, target mathx.Vec2, maxSpeed float32) mathx.Vec2 {
	d := target.Sub(pos)
	if d.LenSq() < 1e-8 {
		return mathx.Vec2{}
	}
	return d.Normalized().Scale(maxSpeed)
}

func SteerFlee(pos, threat mathx.Vec2, maxSpeed float32) mathx.Vec2 {
	return SteerSeek(threat, pos, maxSpeed)
}

func SteerArrive(pos, target mathx.Vec2, maxSpeed, slowRadius, stopRadius float32) mathx.Vec2 {
	d := target.Sub(pos)
	dist := d.Len()
	if dist <= stopRadius {
		return mathx.Vec2{}
	}
	speed := maxSpeed
	if slowRadius > stopRadius && dist < slowRadius {
		speed = maxSpeed * ((dist - stopRadius) / (slowRadius - stopRadius))
	}
	return d.Scale(speed / dist)
}

func SteerWander(currentDir mathx.Vec2, random *rng.Source, jitter, maxSpeed float32) mathx.Vec2 {
	angle := (float32(random.Float64())*2 - 1) * jitter
	nextDir := currentDir.Rotated(angle).Normalized()
	if nextDir == (mathx.Vec2{}) {
		nextDir = mathx.V2(1, 0)
	}
	return nextDir.Scale(maxSpeed)
}

// Perception: vision cone, line of sight and hearing events.
type VisionSensor struct {
	Range      float32
	HalfFOVRad float32
}

func (v VisionSensor) CanSee(eyePos, eyeForward, targetPos mathx.Vec2, losCheck func(a, b mathx.Vec2) bool) bool {
	toTarget := targetPos.Sub(eyePos)
	dist := toTarget.Len()
	if dist > v.Range {
		return false
	}
	if dist > 1e-5 && v.HalfFOVRad > 0 && v.HalfFOVRad < mathx.Pi {
		dir := toTarget.Scale(1 / dist)
		fwd := eyeForward.Normalized()
		if dir.Dot(fwd) < mathx.Cos(v.HalfFOVRad) {
			return false
		}
	}
	if losCheck != nil && !losCheck(eyePos, targetPos) {
		return false
	}
	return true
}

type NoiseEvent struct {
	Origin mathx.Vec2
	Radius float32
	Tag    string
	Tick   uint64
}

func CanHear(listenerPos mathx.Vec2, hearingMultiplier float32, ev NoiseEvent) bool {
	if hearingMultiplier <= 0 {
		return false
	}
	effRadius := ev.Radius * hearingMultiplier
	return listenerPos.Sub(ev.Origin).LenSq() <= effRadius*effRadius
}
