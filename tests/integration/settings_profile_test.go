//go:build !js

package integration

import (
	"bytes"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

func profileFixture(t *testing.T, current, extension, live bool, key string, value int64) func(string) *edit.Session {
	doc, _ := settingsExample(t, current)
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(k, home)
	}
	doc.Override("desktop", key, aetext.Int(value))
	if !live {
		if err := doc.Save(); err != nil {
			t.Fatal(err)
		}
		var err error
		if doc, err = project.Load(doc.Root); err != nil {
			t.Fatal(err)
		}
	}
	return func(profile string) *edit.Session {
		t.Helper()
		e, err := edit.Open(doc, edit.Config{Profile: profile, Headless: true, NoWatch: true, Logger: log.Nop()}, displayOptions{extension})
		if err != nil {
			t.Fatal(err)
		}
		e.Step()
		if rel, err := filepath.Rel(home, e.ProfilePath); err != nil || !filepath.IsLocal(rel) {
			e.Close()
			t.Fatal("profile outside test directory")
		}
		return e
	}
}

func TestSettingsTransfer(t *testing.T) { settingsVariants(t, checkTransfer) }

func checkTransfer(t *testing.T, name string, current, extension, live bool) {
	id := "display.frameLimit"
	if extension {
		id = "screen.rate"
	}
	open := profileFixture(t, current, extension, live, id, 45)
	var data []byte
	with := func(profile string, f func(*settings.Store, settings.Key)) {
		t.Helper()
		e := open(profile)
		defer e.Close()
		f(e.Settings, e.Settings.Key(id))
	}
	with("source", func(s *settings.Store, k settings.Key) {
		d := s.Edit()
		if err := d.Set(k, sdk.SettingIntValue(60)); err != nil {
			t.Fatal(err)
		}
		if err := d.Set(s.Key("screen.local"), sdk.SettingStringValue("/private/session?token=DO_NOT_SHARE")); err != nil {
			t.Fatal(err)
		}
		if err := d.Apply(); err != nil {
			t.Fatal(err)
		}
		if err := s.Override(k, sdk.SettingIntValue(89)); err != nil || s.Int(k) != 89 {
			t.Fatal(err)
		}
		var err error
		data, err = s.ExportPreferences()
		if err != nil {
			t.Fatal(err)
		}
		doc, err := aetext.Parse(data, "preferences")
		if err != nil || len(doc.Fields) != 1 || doc.Fields[0].Name != id || doc.Fields[0].Value.Int != 60 || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("DO_NOT_SHARE")) {
			t.Fatal("preferences must contain only the explicit, portable value")
		}
	})
	t.Logf("transfer %s/export checked", name)
	with("existing", func(s *settings.Store, k settings.Key) {
		d, err := s.ImportPreferences(data)
		if err != nil || !d.Changed(k) || d.Value(k).I != 60 || s.Int(k) != 45 || s.Dirty() {
			t.Fatal("preview", err)
		}
		if err := d.Apply(); err != nil || s.Int(k) != 60 || s.Dirty() {
			t.Fatal("apply", err)
		}
	})
	t.Logf("transfer %s/import checked", name)
	// Change the project default after the player has made a choice.
	check := func(profile string, want int64, layer settings.Layer) {
		with(profile, func(s *settings.Store, k settings.Key) {
			v := s.ProjectValues()
			v[k] = sdk.SettingIntValue(75)
			if err := s.SetProject(v); err != nil || s.Source(k) != layer || s.Int(k) != want || s.Dirty() {
				t.Fatal("player value", err, s.Int(k), s.Source(k))
			}
		})
	}
	check("new", 75, settings.LayerProject)
	t.Logf("transfer %s/new-player checked", name)
	check("existing", 60, settings.LayerUser)
	t.Logf("transfer %s/existing-player checked", name)
}
