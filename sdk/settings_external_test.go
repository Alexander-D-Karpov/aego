package sdk_test

import (
	"fmt"

	"go.akarpov.ru/aego/sdk"
)

type difficulty struct{}

func (difficulty) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "mygame", Version: "2"} }

func (difficulty) Register(r *sdk.Registry) error {
	sdk.Setting(r, sdk.SettingDesc{
		ID: "mygame.difficulty", Kind: sdk.SettingEnum, Category: "Gameplay",
		Flags:   sdk.SettingProject | sdk.SettingUser,
		Former:  []string{"mygame.challenge"},
		Choices: []sdk.SettingChoice{{Name: "easy", Value: sdk.SettingEnumValue(0)}, {Name: "hard", Value: sdk.SettingEnumValue(1)}},
	})
	sdk.SettingsVersion(r, 2, func(block *sdk.SettingsBlock, from, to int) error {
		if from != 1 || to != 2 {
			return fmt.Errorf("unsupported difficulty version %d to %d", from, to)
		}
		for i := range block.Fields {
			if block.Fields[i].Name == "challenge" {
				block.Fields[i].Name = "difficulty"
			}
		}
		return nil
	})
	return nil
}
