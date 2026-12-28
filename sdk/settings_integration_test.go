package sdk_test

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/sdk"
)

func TestSettingsExtensionRoundTrip(t *testing.T) {
	store := func(mods ...module.Module) *sdk.SettingsStore {
		t.Helper()
		types, err := base.NewTypes()
		if err != nil {
			t.Fatal(err)
		}
		manifest, err := module.Load(types, nil, mods...)
		if err != nil {
			t.Fatal(err)
		}
		s, err := manifest.NewSettings()
		if err != nil {
			t.Fatal(err)
		}
		s.Freeze()
		return s
	}
	input, err := aetext.Parse([]byte("defaults {\n mygame {\n challenge=hard\n future=42\n }\n}\n"), "project.aego")
	if err != nil {
		t.Fatal(err)
	}
	original := aetext.Write(input)
	enabled := store(sdk.Adapt(difficulty{}))
	enabled.LoadProject(input, "project.aego")
	k := enabled.Key("mygame.difficulty")
	if enabled.Version(k) != 2 || enabled.Int(k) != 1 || len(enabled.Diagnostics()) != 0 || !bytes.Equal(aetext.Write(input), original) {
		t.Fatalf("migration: %s %v", aetext.Write(input), enabled.Diagnostics())
	}
	if err := enabled.SetProject(map[sdk.SettingKey]sdk.SettingValue{k: sdk.SettingEnumValue(0)}); err != nil {
		t.Fatal(err)
	}
	disabled := store()
	disabled.LoadProject(enabled.ProjectNode(enabled.ProjectValues()), "project.aego")
	saved := disabled.ProjectNode(disabled.ProjectValues())
	data := aetext.Write(saved)
	for _, word := range []string{"version=2", "difficulty=easy", "future=42"} {
		if !bytes.Contains(data, []byte(word)) {
			t.Fatalf("lost %s: %s", word, data)
		}
	}
	again := store(sdk.Adapt(difficulty{}))
	again.LoadProject(saved, "project.aego")
	if len(again.Diagnostics()) != 0 || !bytes.Equal(aetext.Write(again.ProjectNode(again.ProjectValues())), data) {
		t.Fatalf("restored settings: %s %v", data, again.Diagnostics())
	}
}
