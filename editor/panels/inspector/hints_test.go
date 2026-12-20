package inspector

import (
	"slices"
	"testing"
)

func TestChoicesKeepStableName(t *testing.T) {
	for _, names := range [][]string{nil, {"hall", "small", "tunnel"}, {"small", "", "hall"}} {
		for _, id := range []string{"", "small", "unknown"} {
			opts, i := namedChoices(names, id)
			if opts[0] != "—" || (i == 0) != (id == "") || i > 0 && opts[i] != id || slices.Contains(opts, "") {
				t.Fatal(id, names, opts, i)
			}
		}
	}
}
