//go:build !aego_runtime && aego_playground && !aego_try

package render2d

import "embed"

// The standalone script playground reads guide snippets. Component Try scenes arrive with their own pages.
//
//go:embed res/docs/*.md res/docs/diagnostics res/docs/*.aes res/docs/*.aescene res/docs/*.aeprefab res/docs/*.meta
var docFiles embed.FS
