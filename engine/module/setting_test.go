package module

import (
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
)

func TestInvalidSettingsPreventPublication(t *testing.T) {
	for _, kind := range []string{"duplicate", "choice", "cycle", "alias", "version"} {
		t.Run(kind, func(t *testing.T) {
			r := newRegistry()
			m := fake{info: Info{ID: "example"}, log: new([]string), reg: func(r *Registry) error {
				a := settings.Desc{ID: "example.master", Kind: schema.KindFloat64}
				b := settings.Desc{ID: "example.secondary", Kind: schema.KindFloat64}
				switch kind {
				case "duplicate":
					b.ID = a.ID
				case "choice":
					b.Choices = []settings.Choice{{Name: "Broken", Value: schema.Bool(true)}}
				case "cycle":
					a.DependsOn = []string{b.ID}
					b.DependsOn = []string{a.ID}
				case "alias":
					b.Former = []string{a.ID}
				case "version":
					r.SettingsVersion(1, nil)
					r.SettingsVersion(2, nil)
				}
				r.Setting(a)
				r.Setting(b)
				return nil
			}}
			if err := r.Add(m); err != nil {
				t.Fatal(err)
			}
			if manifest, err := r.Build(); err == nil || manifest != nil {
				t.Fatalf("published invalid %s: %+v", kind, manifest)
			}
		})
	}
}
