//go:build !js

package integration

import (
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/editor/core/projectedit"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/sdk"
)

type displayOptions struct{ extension bool }

func (displayOptions) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "screen", Version: "1.0.0"} }
func (m displayOptions) Register(r *sdk.Registry) error {
	flags := sdk.SettingProject | sdk.SettingUser
	sdk.Setting(r, sdk.SettingDesc{ID: "screen.device", Kind: sdk.SettingInt, Default: sdk.SettingIntValue(1), Flags: flags | sdk.SettingRestart})
	sdk.Setting(r, sdk.SettingDesc{ID: "screen.local", Kind: sdk.SettingString, Default: sdk.SettingStringValue(""), Flags: sdk.SettingUser})
	if m.extension {
		sdk.Setting(r, sdk.SettingDesc{ID: "screen.rate", Kind: sdk.SettingInt, Default: sdk.SettingIntValue(30), Flags: flags | sdk.SettingPortable})
		sdk.Setting(r, sdk.SettingDesc{ID: "screen.external", Kind: sdk.SettingBool, Default: sdk.SettingBoolValue(false), Flags: flags | sdk.SettingConfirm})
	}
	return nil
}

func TestSettingsDisplay(t *testing.T) { settingsVariants(t, checkDisplay) }

func checkDisplay(t *testing.T, name string, current, extension, live bool) {
	const device = "screen.device"
	const before, after = 12, 23
	newProfile := profileFixture(t, current, extension, live, device, before)
	open := func() *edit.Session { return newProfile("display") }
	e := open()
	defer func() {
		if e != nil {
			e.Close()
		}
	}()
	e.Engine.MainWorld().Time.SetPaused(true)
	s := e.Settings
	id, v := "display.window.mode", sdk.SettingEnumValue(int64(platform.Borderless))
	if extension {
		id, v = "screen.external", sdk.SettingBoolValue(true)
	}
	mode := s.Key(id)
	k := s.Key(device)
	if s.Int(k) != before || mode == 0 || s.Int(mode) != 0 {
		t.Fatal("initial settings", s.Int(k), mode, s.Int(mode))
	}
	start := func() {
		t.Helper()
		d := s.Edit()
		if err := d.Set(mode, v); err != nil {
			t.Fatal(err)
		}
		if err := d.Set(k, sdk.SettingIntValue(after)); err != nil {
			t.Fatal(err)
		}
		if err := d.Apply(); err != nil {
			t.Fatal(err)
		}
		if left, ok := s.Pending(); !ok || left != 15 || s.Int(mode) != v.I || s.Int(k) != before {
			t.Fatal("trial", left, ok, s.Int(mode), s.Int(k))
		}
	}
	reverted := func() {
		t.Helper()
		if _, ok := s.Pending(); ok || s.NeedsRestart() || s.Dirty() || s.Int(mode) != 0 || s.Int(k) != before {
			t.Fatal("failed to restore trial")
		}
		if _, err := os.Stat(e.ProfilePath); !os.IsNotExist(err) {
			t.Fatal("saved unconfirmed settings", err)
		}
	}
	hp := e.Engine.Platform().(*headless.Platform)
	for _, kind := range []platform.EventKind{platform.EvWindowFocusLost, platform.EvWindowMinimized} {
		start()
		hp.Push(platform.Event{Kind: kind})
		e.Step()
		reverted()
	}
	t.Logf("display %s/hidden checked", name)
	s.Tick(100)
	start()
	s.Tick(114.999)
	if _, ok := s.Pending(); !ok || s.Int(mode) != v.I {
		t.Fatal("trial ended early")
	}
	s.Tick(115)
	reverted()
	t.Logf("display %s/timeout checked", name)
	start()
	e.Close()
	e = nil
	e = open()
	s = e.Settings
	mode, k = s.Key(id), s.Key(device)
	reverted()
	start()
	if err := s.Keep(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Pending(); ok || s.Dirty() || s.Int(mode) != v.I || s.Int(k) != before || !s.NeedsRestart() {
		t.Fatal("confirmation failed")
	}
	hint := projectedit.SettingHint(s, k, "")
	if !strings.Contains(hint, "Current 12 · After restart 23") {
		t.Fatal(hint)
	}
	t.Logf("display %s/confirm checked", name)
	e.Close()
	e = nil
	e = open()
	s = e.Settings
	if s.Int(s.Key(device)) != after || s.Int(s.Key(id)) != v.I || s.NeedsRestart() {
		t.Fatal("saved settings were not applied")
	}
	t.Logf("display %s/restart checked", name)
}
