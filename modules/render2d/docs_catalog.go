//go:build !aego_runtime && !aego_playground && !aego_try

package render2d

import "embed"

//go:embed res/docs
var docFiles embed.FS
