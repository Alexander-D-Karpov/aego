//go:build aego_try && !aego_runtime && !aego_playground

package res

import "embed"

// Try uses the 14 px monospace face in both themes. Keep both pixel densities.
//
//go:embed shaders fonts/debug.* fonts/ui-[0-9]* fonts/ui-mono-14@* icons/*.png icons/*.json
var files embed.FS
