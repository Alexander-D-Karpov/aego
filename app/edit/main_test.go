package edit

import (
	"flag"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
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
	var stop func()
	if os.Getenv("AEGO_EDITOR_RACE_PROGRESS") == "1" {
		os.Unsetenv("AEGO_EDITOR_RACE_PROGRESS")
		flag.Parse()
		timeout, err := time.ParseDuration(flag.Lookup("test.timeout").Value.String())
		if err != nil {
			panic(err)
		}
		stop = monitorTests(os.Stderr, 30*time.Second, timeout)
	}
	code := m.Run()
	if stop != nil {
		stop()
	}
	os.RemoveAll(dir)
	os.Exit(code)
}
