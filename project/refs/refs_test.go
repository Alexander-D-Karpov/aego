package refs

import (
	"bytes"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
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

func TestPresetStartupReferences(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Game", false)
	if err != nil {
		t.Fatal(err)
	}
	a, b := ids.NewAssetID(), ids.NewAssetID()
	p.MainScene = a
	source := project.BuildPreset{Mode: "release", Target: "host", Application: project.BuildApplication{MainScene: a.String()}}.Duplicate("Beta")
	other := source.Duplicate("Production")
	other.Application.MainScene = b.String()
	p.Builds = []project.BuildPreset{source, other}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	hits := Find(p, nil, a)
	if len(hits) != 1 || len(hits[0].Places) != 2 || hits[0].Places[1].Owner != "Beta" {
		t.Fatal(hits)
	}
	if hits := Find(p, nil, b); len(hits) != 1 || len(hits[0].Places) != 1 || hits[0].Places[0].Owner != "Production" {
		t.Fatal(hits)
	}
	for _, target := range []ids.AssetID{b, {}} {
		edit := p.PlanStartupEdit(a, target)
		if err := edit.Apply(p, false); err != nil {
			t.Fatal(err)
		}
		if len(Find(p, nil, a)) != 0 || p.MainScene != target || p.Builds[1] != other {
			t.Fatal(p.Builds)
		}
		if err := edit.Apply(p, true); err != nil {
			t.Fatal(err)
		}
		doc, err := project.Load(p.Root)
		if err != nil || doc.MainScene != a || doc.Builds[0] != source || doc.Builds[1] != other {
			t.Fatal(err, doc)
		}
	}
	stale := p.PlanStartupEdit(a, b)
	p.Builds[0].Application.MainScene = ""
	if err := stale.Apply(p, false); err != project.ErrChanged || p.MainScene != a {
		t.Fatal("partial stale change", err)
	}
}
