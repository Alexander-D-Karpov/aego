//go:build aego_try && !aego_runtime && !aego_playground

package res

import "embed"

// Try receives the article and prepared scene from the page and uses the real Inspector assets.
//
//go:embed shaders fonts icons/*.png icons/*.json
var files embed.FS
