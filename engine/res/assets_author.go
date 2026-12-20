//go:build !aego_runtime && !aego_playground && !aego_try

package res

import "embed"

//go:embed shaders
//go:embed fonts
//go:embed docs
//go:embed all:templates
//go:embed icons/*.png icons/*.json
//go:embed icons/src/view.recording.svg icons/src/view.capture.svg icons/src/anim.record.svg icons/src/play.pause.svg
//go:embed icons/src/play.start.svg icons/src/play.stop.svg icons/src/ui.close.svg icons/src/file.download.svg
var files embed.FS
