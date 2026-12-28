package settings

import (
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
)

func TestScriptKeyAccess(t *testing.T) {
	for _, field := range []struct {
		name string
		kind schema.Kind
	}{
		{"Int", schema.KindInt64}, {"Float", schema.KindFloat64}, {"String", schema.KindString}, {"Bool", schema.KindBool}, {"Int", schema.KindEnum},
	} {
		for _, flags := range []es.Flags{es.Project, es.Project | es.User} {
			d := &es.Desc{Kind: field.kind, Flags: flags}
			for _, fn := range []string{"Reset", "Set" + field.name} {
				if acceptsSetting(fn, d) != flags.Has(es.User) {
					t.Errorf("%s %s %v", fn, field.kind, flags)
				}
			}
			for _, fn := range []string{"Get" + field.name, "Override" + field.name, "ClearOverride"} {
				if !acceptsSetting(fn, d) {
					t.Errorf("%s %s %v", fn, field.kind, flags)
				}
			}
		}
	}
}
