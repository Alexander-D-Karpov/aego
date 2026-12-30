//go:build aego_export_smoke && linux

package export

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func hideGameWindow(ctx context.Context, pid int) error {
	search, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	out, err := exec.CommandContext(search, "xdotool", "search", "--sync", "--onlyvisible", "--pid", strconv.Itoa(pid)).Output()
	if err != nil {
		return err
	}
	id := strings.Fields(string(out))[0]
	for _, op := range []string{"windowunmap", "windowmap"} {
		time.Sleep(220 * time.Millisecond)
		if err := exec.CommandContext(search, "xdotool", op, "--sync", id).Run(); err != nil {
			return err
		}
	}
	return nil
}
