package integration

import (
	"os"
	"runtime"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/project"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "--tool" && os.Args[2] == "test" && (os.Args[3] == "--scenario" || os.Args[3] == "--reproduce") {
		p, e := project.Load(".")
		if e != nil {
			panic(e)
		}
		os.Exit(run.Tool(p, os.Args[2:], os.Stdout, os.Stderr))
	}
	dir, err := os.MkdirTemp("", "aego-config-")
	if err != nil {
		panic(err)
	}
	switch runtime.GOOS {
	case "darwin":
		os.Setenv("HOME", dir)
	case "windows":
		os.Setenv("AppData", dir)
	default:
		os.Setenv("XDG_CONFIG_HOME", dir)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
