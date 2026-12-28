package refs

import (
	"bytes"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

func TestTextPlaces(t *testing.T) {
	id := ids.AssetID{Hi: 7, Lo: 9}
	src := "scene version=1 {\n  node \"n1\" name=\"Player\" {\n    component \"engine.SpriteRenderer\" version=1 {\n      sprite = " +
		string(Token(id)) + "\n    }\n  }\n}\n"
	doc, err := aetext.Parse([]byte(src), "x.aescene")
	if err != nil {
		t.Fatal(err)
	}
	got := textPlaces(doc, vAsset, id.String())
	if len(got) != 1 || got[0].Path != "Player" || got[0].Owner != "engine.SpriteRenderer" || got[0].Field != "sprite" {
		t.Fatalf("places = %+v", got)
	}
}

func TestAssetPositions(t *testing.T) {
	a, b := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}
	first, other := string(Token(a)), string(Token(b))
	data := []byte("data title=\"Проверка\" ref=" + first + " {\r\n nested={clips=[" + first + ", " + other + ", // " + first + "\r\nasset(\n\"" + a.String() + "\")] }\n child \"A\" { last=" + first + " }\n}")
	all, err := Links(data, "test.aedata")
	if err != nil || len(all[a]) != 4 || len(all[b]) != 1 {
		t.Fatal(err, all)
	}
	places, err := Places(data, "test.aedata", a)
	if err != nil || !slices.Equal(places, all[a]) {
		t.Fatal(err, places)
	}
	lines := bytes.Split(data, []byte("\n"))
	last := 0
	for i, pl := range places {
		offset := 0
		for _, l := range lines[:pl.Pos.Line-1] {
			offset += len(l) + 1
		}
		offset += pl.Pos.Col - 1
		if offset <= last || aetext.AssetAt(data, offset) != a.String() {
			t.Fatal("wrong reference", i, pl.Pos)
		}
		last = offset
	}
}
