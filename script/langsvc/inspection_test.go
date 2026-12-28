package langsvc

import (
	"strings"
	"testing"
	"testing/fstest"

	"go.akarpov.ru/aego/script/workspace"
)

func TestInspectionPathScope(t *testing.T) {
	const path = "scripts/game/main.aes"
	const src = `package game
script Mover {
    var Speed float = 1
    func Update(dt float) {
        speed := Speed
        if dt > 0 {
            speed := dt
            Speed = speed
        }
        Speed = speed + dt
    }
}
script Other {
    var Speed float = 7
    func Update(dt float) {
        Speed = dt
    }
}
`
	ws, err := workspace.Open(workspace.Config{FS: fstest.MapFS{path: &fstest.MapFile{Data: []byte(src)}}})
	if err != nil {
		t.Fatal(err)
	}
	snap := New(ws, nil).Refresh()
	file, ok := ws.FileID(path)
	if !ok || snap.Errors() != 0 {
		t.Fatal("script invalid", ok, snap.Errors())
	}
	inner, outer := strings.Index(src, "Speed = speed"), strings.Index(src, "Speed = speed +")
	field, foreign := strings.Index(src, "Speed float"), strings.LastIndex(src, "Speed float")
	for _, tc := range []struct {
		stop, cursor int
		want         string
	}{
		{inner, inner + 8, "speed"}, {inner, outer + 8, ""},
		{outer, inner + 8, ""}, {outer, outer + 8, "speed"},
		{inner, field, "self.Speed"}, {outer, inner, "self.Speed"},
		{inner, foreign, ""}, {outer, strings.LastIndex(src, "dt"), ""},
		{inner, strings.Index(src, "dt >"), "dt"},
		{outer, strings.Index(src, "Update"), ""},
	} {
		if got := InspectionPath(snap, file, uint32(tc.stop), uint32(tc.cursor)); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}
