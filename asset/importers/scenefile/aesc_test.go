package scenefile

import (
	"bytes"
	"fmt"
	"testing"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

func TestImporterProducesAESC(t *testing.T) {
	for _, imp := range []*Importer{NewScene(), NewPrefab()} {
		t.Run(imp.ID(), func(t *testing.T) {
			source := fmt.Sprintf(`%s version=1 {
  node "10000000000000000000000000000001" name="Example" {
    component "test.Unknown" version=1 {
      dependency=asset("00000000000000000000000000000011")
    }
  }
}`, imp.heads[0])
			result, err := imp.Import(&pipeline.ImportContext{Path: "test" + imp.ext, Source: []byte(source)})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Artifacts) != 1 || !aetext.IsAESC(result.Artifacts[0].Data) {
				t.Fatal("importer did not produce an AESC artifact")
			}
			if len(result.Deps) != 1 || result.Deps[0] != (ids.AssetID{Lo: 0x11}) {
				t.Fatalf("dependency changed: %v", result.Deps)
			}
			txt, err := aetext.Parse([]byte(source), "source")
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := aetext.DecodeAESC(result.Artifacts[0].Data, "artifact")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(aetext.Write(txt), aetext.Write(decoded)) {
				t.Fatal("encoded artifact does not match the source document")
			}
			if imp.Version() != 5 {
				t.Fatalf("importer version = %d, want 5", imp.Version())
			}
		})
	}
}
