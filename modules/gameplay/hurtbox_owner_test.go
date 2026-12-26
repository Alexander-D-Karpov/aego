package gameplay

import (
	"testing"

	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
)

func TestHurtboxValidatorChecksExplicitOwnerAndFallback(t *testing.T) {
	types := scene.NewTypes(schema.NewRegistry())
	if err := scene.RegisterComponent[Health](types, schema.Name(NameHealth)); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	parent := sc.Create(sc.Root(), "Body")
	hit := sc.Create(parent, "Arm")
	target := sc.Create(sc.Root(), "Partner")
	sc.Flush()
	c := Hurtbox2D{Health: scene.RefTo(sc, target)}
	ctx := module.ValidateContext{Scene: sc, Node: hit}
	if got := validateHurt(ctx, &c); len(got) != 1 || got[0].Code != CodeNoHealth {
		t.Fatalf("missing Health on explicit owner: %+v", got)
	}
	scene.Add[Health](sc, parent)
	if got := validateHurt(ctx, &c); len(got) != 0 {
		t.Fatalf("usable ancestor rejected: %+v", got)
	}
	scene.Add[Health](sc, target)
	if h, ok := c.healthOwner(sc, hit); !ok || h != target {
		t.Fatal("explicit owner must take precedence over the ancestor")
	}
}
