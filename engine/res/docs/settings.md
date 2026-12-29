---
id: settings
icon: panel.settings
group: gameplay
title: Settings
order: 8
---
# Settings

One registry holds every option a player or a project can change: window mode, volume, bindings, accessibility. Each setting belongs to a module and has an id `<module>.<path>`, like `display.window.mode` or `audio.bus.music.volume`.

## Where a value comes from

| Layer | Set by | Saved in |
|---|---|---|
| default | the module | code |
| project | Project Settings → Defaults | `project.aego`, block `defaults {}` |
| user | the player, the settings screen, scripts | the player profile |
| session | `settings.Override*` | never saved |

The last layer that has a value wins. A cutscene can lower the music with `OverrideFloat` and `ClearOverride` it afterwards; the player's choice is untouched.

## From a script to a setting

In the code editor, place the caret inside the quotes in `settings.GetInt("display.frameLimit")`. **Ctrl+Space** suggests keys that the selected function accepts. For example, `SetInt` only lists settings that players can change. If a key has been renamed, point at the old name to see its replacement. Press **Ctrl+Space** and confirm the suggestion to update the string. Point at a key to see the value and its source. **F12**, **Ctrl+B** or Ctrl+click takes you to the field. **F1** opens the key’s reference, including its default value, allowed range and a link to this guide. In Project Settings, use F1 after navigating to a field or while pointing at a registry row. Code navigation uses the latest analyzed text, including unsaved changes.

In **Project Settings → Settings Registry**, search by key or by its English or Russian name. Hover over a row to inspect the layers and click it to copy the key. In **Defaults**, setting a value explicitly keeps it in the project, even if it equals the module default. Use the reset arrow to inherit the module value again.

**Apply** writes the changes together. With the panel focused, Undo reverses the whole saved change after any local edits have been undone. Redo restores it. If another tool changed the project, the editor keeps your draft. Compare it with the current settings before reverting. If you edited the file outside Aego, reopen the project before applying again.

## Compare Desktop and Web

Open **Project Settings → Quality**. Choose **Web** under **Edit defaults for**, select **Low** and turn on **Compare defaults**. Compare with **Desktop**. Low sets render scale to 0.65 and caps the pixel ratio at 1. Editing either value switches to Custom and keeps the other value. Use **General** to return to the list of tools.

To ship a specific quality level, select the named build under **Edit defaults for**. Its quality choice takes precedence over the platform and project. Aego applies that quality once, then applies the individual settings saved for the build. Reset quality to inherit the platform choice. The player profile and session can still override these defaults. The selector applies to player defaults on this page. Window titles and other project fields remain shared.

Hover over Reset to check what the layer inherits. Zero, false and an empty list are explicit values. A list replaces the entire inherited list. If an extension is missing, Aego retains its overrides in the project. Enable the extension before exporting that target.

## The player profile

`<user config>/aego/<module>/profiles/<name>/settings.aetext`; `aego run --profile test` and `aego edit --profile test` use another one. Play in the editor shares the profile with the game. A damaged file is kept as `settings.aetext.bad` and the game starts with defaults. Values of modules the game does not load are kept as they are.

### Transfer player choices

In **Project Settings → Persistence**, open **Player profiles**. Change a volume, an accessibility preference, UI scale or the frame limit in the game first. **Copy player profile** puts these explicit choices on the clipboard. On the receiving project, use **Preview from clipboard**, check the list and select **Apply to player**. Other choices stay as they were. If the player changes a setting during review, open the preview again.

To compare configurations on one machine, enter a name and choose **Save current as copy**. Local copies live in `.aego/user/player-presets.aetext`. You can duplicate or rename them without touching game saves. Session overrides, device selection, unknown settings and free text stay out of the transfer.

## The settings screen

F10 in Play and in `aego run` opens it, or `settings.OpenView()` from a script; the game is paused while it is open. Apply sets every changed value at once: if one cannot be applied, none change. Window mode, monitor and resolution ask for confirmation and go back after 15 seconds without it.

In the built-in screen, search across tabs by name, setting ID or a phrase from the translated help. Try `display.uiScale`. Each match shows the effective value, its source, the default and any reason the setting is unavailable. Selecting a tab clears the search and keeps pending changes. If you change the game language, the open search updates in that language.

`display.renderScale` draws the game into an offscreen image of window size × scale and stretches it to the window in `aego run`; below 1 it trades sharpness for speed, above 1 it supersamples. The settings screen is drawn at full resolution over that image. The editor's Game View always renders at scale 1.

If the window loses focus or is minimized during a display trial, the previous settings return immediately. The 15-second timer keeps running while the game is paused. Only **Keep** saves the trial, including any other changes in the same submission.

Use `sdk.SettingRestart` for a setting that a module reads at startup. After you save, the settings screen and the tooltip on the key in Code show both the active value and the choice for the next launch. Scripts still read the active value. Restoring that value cancels the pending change. A restart setting must persist and cannot request a live display trial. Session overrides are unavailable for it once the game starts.

## Scripts

    import "aego/settings"

    shake := Strength * settings.GetFloat("accessibility.screenShake")
    settings.SetFloat("audio.bus.music.volume", 0.5)
    settings.Apply()

| Function | |
|---|---|
| `GetBool GetInt GetFloat GetString(id)` | effective value |
| `SetBool SetInt SetFloat SetString(id, v)`, `Reset(id)`, `Apply() bool`, `Revert()` | staged changes |
| `OverrideBool OverrideInt OverrideFloat OverrideString(id, v)`, `ClearOverride(id)`, `ClearOverrides()` | session values |
| `OpenView() CloseView() ViewOpen()`, `NeedsRestart()`, `Save()` | screen and profile |

A script reacts to changes with an event method:

    func OnSettingChanged(id string) {
      if id == "accessibility.reducedMotion" {
        reduced = settings.GetBool(id)
      }
    }

It runs once per changed setting after Apply, Revert, an override or a confirmation timeout, in the same frame for changes made from scripts.

## Go

Import `go.akarpov.ru/aego/sdk`. Inside your module’s `Register`, use the module ID as the prefix for each key.

    sdk.Setting(r, sdk.SettingDesc{
      ID: "mygame.difficulty", Kind: sdk.SettingEnum, Category: "Gameplay",
      Flags: sdk.SettingUser | sdk.SettingProject,
      Former: []string{"mygame.challenge"},
      Choices: []sdk.SettingChoice{{Name: "easy", Value: sdk.SettingEnumValue(0)}, {Name: "hard", Value: sdk.SettingEnumValue(1)}},
    })
    sdk.SettingsVersion(r, 2, func(block *sdk.SettingsBlock, from, to int) error {
      for i := range block.Fields {
        if block.Fields[i].Name == "challenge" {
          block.Fields[i].Name = "difficulty"
        }
      }
      return nil
    })

The migration receives a copy of the module block. Rename only the fields your module owns. Return an error for an unsupported source version to preserve the original data.

A system can read the active value through its `*sdk.Context`.

    st := sdk.Settings(ctx)
    k := st.Key("mygame.difficulty")
    hard := st.Int(k) == 1

Cache the key for the lifetime of this store. Reading its value each frame allocates no memory.

Use `DependsOn` for the keys that control availability. The registry checks missing dependencies and cycles before startup. Add old keys to `Former` for search and register the conversion with `sdk.SettingsVersion`. Use `Keywords` for search terms in both languages. Mark a value with `sdk.SettingPortable` only when it is safe to share. Text, lists, temporary values and display changes that require confirmation cannot be shared.

## Rules for modules

- Camera shake multiplies its strength by `accessibility.screenShake`.
- With `accessibility.reducedMotion` on, cameras, particles and transitions cut large or fast motion.
- A quality option registers `Presets` per preset name; `display.preset` sets them, and a manual change makes the preset Custom.

## Settings inside a scene

Include **Player settings** in a [game screen](ref:game-screens). F10 opens that document when available. The profile stores the language, accessibility and control bindings separately from game saves. To try an occupied binding, select another action's key and review the conflict. Revert discards the draft.
