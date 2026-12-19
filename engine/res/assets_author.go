//go:build !aego_runtime && !aego_playground && !aego_try

package res

import "embed"

//go:embed shaders
//go:embed fonts
//go:embed docs
//go:embed all:templates
//go:embed icons/*.png icons/*.json
var files embed.FS
