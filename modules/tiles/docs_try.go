//go:build aego_try && !aego_runtime

package tiles

import "embed"

//go:embed res/docs/try/Tilemap2D.assets/imports
var docFiles embed.FS
