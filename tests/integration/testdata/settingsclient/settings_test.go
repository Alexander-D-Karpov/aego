package settingsclient

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/sdk"
)

type options struct{}

func (options) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "relay", Version: "1.0.0"} }
func (options) Register(r *sdk.Registry) error {
	sdk.Setting(r, sdk.SettingDesc{ID: "relay.delay", Kind: sdk.SettingInt, Default: sdk.SettingIntValue(12), Flags: sdk.SettingUser})
	sdk.Setting(r, sdk.SettingDesc{ID: "relay.port", Kind: sdk.SettingInt, Default: sdk.SettingIntValue(9000), Flags: sdk.SettingProject})
	return nil
}

func TestProfile(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := module.Load(types, nil, sdk.Adapt(options{}))
	if err != nil {
		t.Fatal(err)
	}
	store := func() *sdk.SettingsStore {
		t.Helper()
		s, err := manifest.NewSettings()
		if err != nil {
			t.Fatal(err)
		}
		s.Freeze()
		return s
	}
	s := store()
	delay, port := s.Key("relay.delay"), s.Key("relay.port")
	var saved []byte
	writes := 0
	s.SetPersist(func(data []byte) error { saved = bytes.Clone(data); writes++; return nil })
	if s.Int(delay) != 12 || s.Int(port) != 9000 || s.Begin().Set(port, sdk.SettingIntValue(9001)) == nil ||
		s.SetProject(map[sdk.SettingKey]sdk.SettingValue{delay: sdk.SettingIntValue(1)}) == nil {
		t.Fatal("incorrect defaults or permissions")
	}
	t.Log("settings client sdk/read checked")
	original := s.Revision()
	cancel := s.Begin()
	if err := cancel.Set(delay, sdk.SettingIntValue(30)); err != nil {
		t.Fatal(err)
	}
	cancel.Revert()
	if !cancel.Done() || cancel.Len() != 0 || s.Revision() != original || s.Int(delay) != 12 || writes != 0 {
		t.Fatal("reverted transaction applied")
	}
	t.Log("settings client sdk/cancel checked")
	first, second := s.Begin(), s.Begin()
	if err := second.Set(delay, sdk.SettingIntValue(56)); err != nil {
		t.Fatal(err)
	}
	if err := first.Set(delay, sdk.SettingIntValue(45)); err != nil {
		t.Fatal(err)
	}
	if err := first.ApplyProfile(); err != nil {
		t.Fatal(err)
	}
	reopened := store()
	if err := reopened.LoadProfile(saved, "preferences"); err != nil || reopened.Int(delay) != 45 || s.Revision() == original || writes != 1 || bytes.Contains(saved, []byte("port")) {
		t.Fatal("profile save", err, string(saved))
	}
	t.Log("settings client sdk/write checked")
	applied := s.Revision()
	if err := second.ApplyProfile(); !errs.Has(err, errs.RevisionConflict) || writes != 1 || s.Int(delay) != 45 || s.Revision() != applied {
		t.Fatal("second edit replaced first", err)
	}
	t.Log("settings client sdk/stale checked")
}
