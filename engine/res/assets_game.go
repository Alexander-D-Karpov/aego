//go:build aego_runtime || aego_playground

package res

import "embed"

//go:embed shaders fonts/debug.* fonts/ui-[0-9]*
var files embed.FS
