package stdlib

import "go.akarpov.ru/aego/script/bind"

const (
	ModMath    = "aego/math"
	ModLog     = "aego/log"
	ModRand    = "aego/rand"
	ModTime    = "aego/time"
	ModCurve   = "aego/curve"
	ModTesting = "aego/testing"
)

// Options configure the script library.
type Options struct {
	Seed    uint64
	Testing bool
}

// Install registers the language library: math, log, rand, time, curve and, with Testing, testing.
func Install(r *bind.Registry, opt Options) {
	InstallBase(r, opt)
	if opt.Testing {
		InstallTesting(r)
	}
}

func InstallBase(r *bind.Registry, opt Options) {
	installMath(r)
	installLog(r)
	installRand(r, opt.Seed)
	installTime(r)
	installCurve(r)
}

func InstallTesting(r *bind.Registry) {
	installTesting(r)
}
