package project

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestBuildPresetRoundTrip(t *testing.T) {
	root := t.TempDir()
	p, err := Create(root, "Night", false)
	if err != nil {
		t.Fatal(err)
	}
	game := p.BuildRevision()
	before := p.Revision()
	b := BuildPreset{Mode: "release", Target: "web", StartMuted: true, TrimPrefabs: true, PrefabFolders: "prefabs/rooms, prefabs/饰品", MaxBytes: 130 << 20}.Duplicate("Night web")
	c := b.Duplicate("Копия")
	c.Stored = true
	p.Builds = []BuildPreset{b, c}
	if b.ID == c.ID || p.BuildRevision() != game || p.Revision() == before {
		t.Fatal("unstable preset identity")
	}
	if err = p.Save(); err != nil {
		t.Fatal(err)
	}
	back, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Builds) != 2 || len(back.Extra) != 0 || back.Revision() != p.Revision() {
		t.Fatalf("%+v", back)
	}
	if byName, ok := back.BuildPreset("копия"); !ok || byName != c {
		t.Fatal(byName)
	}
	if byID, ok := back.BuildPreset(b.ID); !ok || byID != b {
		t.Fatal(byID)
	}
	back.Clone().Builds[0].Name = "changed"
	if back.Builds[0] != b {
		t.Fatal("alias")
	}
	for _, bad := range []BuildPreset{b, b.Duplicate("night WEB"), b.Duplicate("../local"), b.Duplicate(strings.Repeat("a", 130))} {
		if ValidateBuilds([]BuildPreset{b, bad}) == nil {
			t.Fatal(bad)
		}
	}
	data := p.Encode()
	for _, r := range [][2]string{{"version=1\n    name=", "version=2\n    name="}, {"startMuted=true", "startMuted=1"}, {"maxBytes=", "badField="}, {"target=\"web\"", "target=\"linux\""}} {
		broken := bytes.Replace(data, []byte(r[0]), []byte(r[1]), 1)
		if bytes.Equal(broken, data) {
			t.Fatalf("fixture %v %s", r, data)
		}
		if err = os.WriteFile(p.FilePath(), broken, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err = Load(root); err == nil {
			t.Fatal(r)
		}
	}
}
