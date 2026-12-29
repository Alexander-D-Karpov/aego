package ids

import "strings"

// ApplicationID accepts portable, dot-separated names for platform bundles and user data directories.
func ApplicationID(name string) bool {
	first, _, dotted := strings.Cut(name, ".")
	if len(name) > 253 || !dotted {
		return false
	}
	// Windows treats the first label as a device name even with a dotted suffix.
	switch first {
	case "con", "prn", "aux", "nul":
		return false
	}
	if len(first) == 4 && (first[:3] == "com" || first[:3] == "lpt") && first[3] >= '1' && first[3] <= '9' {
		return false
	}
	for part := range strings.SplitSeq(name, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] < 'a' || part[0] > 'z' || part[len(part)-1] == '-' {
			return false
		}
		for _, ch := range part {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}
