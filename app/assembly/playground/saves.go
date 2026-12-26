package playground

import (
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/savegame/save"
)

// UseMemorySaves gives e a save store kept in memory, for runs in a browser page that must not touch the visitor's storage.
func UseMemorySaves(e *engine.Engine) {
	e.SetService(persistence.StoreID, save.NewMemoryStore())
}
