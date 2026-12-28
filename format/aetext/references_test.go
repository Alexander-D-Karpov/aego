package aetext

import "testing"

func TestReplaceOnlyAssetIDs(t *testing.T) {
	const src = `x { a=[asset ( "old" ),asset("old")] n=node("old") s="asset(\"old\")" }`
	const want = `x { a=[asset ( "new" ),asset("new")] n=node("old") s="asset(\"old\")" }`
	got, err := ReplaceAssetIDs([]byte(src), "test", "old", "new")
	if err != nil || string(got) != want {
		t.Fatalf("%s %v", got, err)
	}
}
