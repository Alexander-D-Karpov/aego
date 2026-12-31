package systems

import "go.akarpov.ru/aego/core/mathx"

// ForgetPoses makes the next Sync work out every collider's relative pose again.
func (m *Sim) ForgetPoses() {
	for _, sh := range m.shapes {
		sh.at = [2]mathx.Mat3{}
	}
}
