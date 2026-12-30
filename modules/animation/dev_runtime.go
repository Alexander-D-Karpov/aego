//go:build aego_runtime || (js && !aego_scenario)

package animation

import "go.akarpov.ru/aego/engine/module"

func registerDev(*module.Registry) {}
