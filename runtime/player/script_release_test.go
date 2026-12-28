//go:build !aego_scriptdebug && (aego_runtime || aego_try || aego_playground)

package player

import (
	"flag"
	"testing"

	"go.akarpov.ru/aego/runtime/bundle"
)

func TestNoScriptStepsInPlayer(t *testing.T) {
	fs := flag.NewFlagSet("game", flag.ContinueOnError)
	if stepFlag(fs) != nil || fs.Lookup("script-step") != nil {
		t.Fatal("debug flag in production")
	}
	if _, err := scriptDecoder(bundle.Debug, false); err == nil {
		t.Fatal("accepted debug image")
	}
}
