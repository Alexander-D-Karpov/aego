package refs

import "testing"

func TestLookupFoldersMatchWholeSegments(t *testing.T) {
	var v ScriptLinks
	v.Reset([]ScriptLink{
		{Target: "rooms", File: "a.aes", Offset: 9, Folder: true},
		{Target: "rooms/night/a.aeprefab", File: "a.aes", Offset: 4},
		{Target: "rooms/night", File: "b.aes", Offset: 2, Folder: true},
	})
	if got := v.Uses("rooms2/a.aeprefab"); len(got) != 0 {
		t.Fatal(got)
	}
	got := v.Uses("rooms/night/a.aeprefab")
	if len(got) != 2 || len(got["a.aes"]) != 2 || got["a.aes"][0].Offset != 4 || !got["b.aes"][0].Folder {
		t.Fatal(got)
	}
	v.Reset(nil)
	if len(v.Uses("rooms/night/a.aeprefab")) != 0 {
		t.Fatal("retained stale script links")
	}
}
