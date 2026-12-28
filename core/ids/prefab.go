package ids

import (
	"io/fs"
	"strings"
	"unicode"
)

// PrefabDirectory is a project-relative name in the imported index, never an OS path.
func PrefabDirectory(dir string) bool {
	return len(dir) <= 512 && dir != "." && fs.ValidPath(dir) && !strings.ContainsAny(dir, "\\:,?*[]") && strings.IndexFunc(dir, unicode.IsControl) < 0 && strings.TrimSpace(dir) == dir
}

func PrefabPath(name string) bool {
	return PrefabDirectory(name) && strings.HasSuffix(name, ".aeprefab")
}
