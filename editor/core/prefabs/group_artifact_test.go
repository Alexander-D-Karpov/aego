package prefabs

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestPrefabArtifactMatchesTextAndAESC(t *testing.T) {
	src := []byte(`prefab version=1 { node "10000000000000000000000000000001" name="Original" {} }`)
	doc, err := aetext.Parse(src, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	expected := aetext.Write(doc)
	binary := aetext.EncodeAESC(doc)
	for _, data := range [][]byte{expected, binary} {
		if !prefabArtifactMatchesSource(data, expected, "fixture") {
			t.Fatal("matching prefab artifact was rejected")
		}
	}
	changed, err := aetext.Parse([]byte(`prefab version=1 { node "10000000000000000000000000000001" name="Changed" {} }`), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	corrupt := bytes.Clone(binary)
	corrupt[len(corrupt)-1] ^= 1
	for _, data := range [][]byte{aetext.Write(changed), aetext.EncodeAESC(changed), corrupt} {
		if prefabArtifactMatchesSource(data, expected, "fixture") {
			t.Fatal("changed or corrupt prefab artifact was accepted")
		}
	}
}
