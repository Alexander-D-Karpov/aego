//go:build !js

package audio

import "go.akarpov.ru/aego/contracts/mixout"

func (m *Module) RecordOutput(capacity int) (mixout.Feed, error) {
	if m.mixer == nil {
		return nil, nil
	}
	tap, err := m.mixer.TapOutput(capacity)
	if err != nil {
		return nil, err
	}
	return tap, nil
}
