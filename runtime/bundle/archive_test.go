package bundle

import (
	"strings"
	"testing"
)

func TestArchiveNameFormat(t *testing.T) {
	digest := strings.Repeat("0123456789abcdef", 4)
	name := digest + ".aepak"
	if !validArchiveName(name) {
		t.Fatal(name)
	}
	for _, s := range []string{"", digest, name[1:], "0" + name, "../" + name, name + "\n", name + "\x00", strings.ToUpper(digest) + ".aepak", digest + "xaepak", "/" + name[1:], "g" + name[1:]} {
		if validArchiveName(s) {
			t.Errorf("accepted %q", s)
		}
	}
}
