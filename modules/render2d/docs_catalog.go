//go:build !aego_runtime && !aego_playground

package render2d

import "embed"

//go:embed res/docs
var docFiles embed.FS
