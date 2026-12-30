//go:build aego_export_smoke && darwin

package export

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"time"
)

// Target only the spawned bundle. NSRunningApplication does not need UI scripting permissions.
func hideGameWindow(ctx context.Context, pid int) error {
	ctx, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	const script = `
 ObjC.import("AppKit")
 function run(args) {
   const pid=Number(args[0])
   const app=$.NSRunningApplication.runningApplicationWithProcessIdentifier(pid)
   function until(test) {
     for(let i=0;i<80;i++){
       if(test())return
       delay(0.05)
     }
     throw Error("game visibility did not change")
   }
   until(()=>app.finishedLaunching && !app.hidden)
   delay(0.2)
   app.hide
   until(()=>app.hidden)
   delay(0.22)
   app.unhide
   until(()=>!app.hidden)
 }
`
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", script, strconv.Itoa(pid)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("game window: %w %s", err, out)
	}
	return nil
}
