//go:build !aego_scriptdebug && (aego_runtime || aego_try || aego_playground)

package player

import (
	"errors"
	"flag"

	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/script/bytecode"
)

func scriptDecoder(profile string, step bool) (decoder, error) {
	if profile == bundle.Debug || step {
		return nil, errors.New("script debugging requires a Debug player")
	}
	return bytecode.Decode, nil
}
func stepFlag(*flag.FlagSet) *bool { return nil }
func attachSteps(*Player)          {}
