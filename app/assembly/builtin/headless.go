package builtin

import "aego/app/assembly"

func Headless() assembly.Catalog {
	return assembly.Catalog{core(), dataEntry(), inputEntry(), tilesEntry(), noiseEntry(), scriptEntry(), physicsEntry(), debugEntry(), displayEntry(), audioEntry(), accessibilityEntry(), settingsEntry(), tweenEntry(), cameraEntry(), spawnEntry(), narrativeEntry(), savegameEntry(), uiEntry()}
}
