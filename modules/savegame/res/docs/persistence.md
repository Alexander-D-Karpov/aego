---
id: save
try: PersistGuideOriginal.aescene
try_select: save.Persist
icon: panel.saves
group: gameplay
title: Saving games
order: 6
---
# Saving games

A save holds what you mark as persistent, not the whole scene. Loading a save reloads its scene from the project and then applies the save on top.

In Try it, the Checkpoint script saves after one second and then loads that save every few seconds. The green ball has Persist and comes back to where it was saved; the grey one has not and starts over from the scene file. In Try it saves stay in memory and are gone when the page closes.

| Mark | What is saved |
|---|---|
| `save.Persist` component | the node's transform and enabled flag |
| `sdk.Persist("field", …)` on a component type | those fields of every such component |
| `@persist` on a script field | that field of every script instance |
| `OnSave()` / `OnLoad()` | values the script writes with `save.Put*` |

Besides that a save remembers which scene nodes were destroyed and every object made with `scene.Spawn`: its prefab, parent, pose and persistent data.

    @persist
    var Coins int

    func OnSave() {
      save.PutVec2("checkpoint", lastCheckpoint)
    }

    func OnLoad() {
      lastCheckpoint = save.GetVec2("checkpoint", node.Position())
    }

| Function | |
|---|---|
| `save.Save(slot)` | write the game to a slot at the end of the frame |
| `save.Load(slot)` | reload the saved scene and restore the slot |
| `save.Checkpoint()` | save to the slot `checkpoint` |
| `save.Autosave(seconds)` | save to `autosave` every given number of real seconds |
| `save.RequestWrite(slot)` | schedule the same save and get a temporary integer ticket |
| `save.WriteStatus(ticket)` | read the status of that write |
| `save.Exists(slot)`, `save.Delete(slot)` | check or remove a slot |
| `save.SetGlobalInt(key, v)`, `save.GlobalInt(key, def)` | game-wide progress carried by every save; also Float, Bool, String |

When replacing an existing save, `Exists` can still see the old file. Use `RequestWrite` once and check its ticket in Update. While it reads `pending`, disable Save and Load. On `saved`, Load can use the new file. On `failed` or `cancelled`, offer a retry. The world retains 32 tickets. New requests reuse the oldest completed ticket and fail if all 32 are pending. An unknown ticket, an evicted result, a seek or a new world returns `expired`. Keep tickets out of saved game state. See the radio in `examples/last-signal`.

Slot names use letters, digits, `-` and `_`. Saves live next to the player settings, in `saves/` of the profile.

---
id: save/load
icon: file.open
parent: save
order: 1
title: Loading order
---
# Loading order

Loading a save rebuilds the game in a fixed order. Knowing the order tells you which values a script already has in `Ready` and `OnLoad`.

1. The scene of the save is loaded fresh.
2. Scene nodes the save lists as destroyed are destroyed.
3. Spawned objects are spawned again with their persistent ids.
4. Transforms, component fields and `@persist` fields are restored.
5. Scripts run `Ready`, then `OnLoad`.

Fields restored in step 4 are already set when `Ready` runs. A field that is not marked comes from the scene, as on a fresh start.

References between saved nodes survive: a `NodeRef` to a scene node is saved by its id, a reference into a spawned object by the object's persistent id and the path inside it.

## Loading after an update

In a game with a v3 package manifest, a save records the package generation and a compatibility key. Replacing a portrait or editing dialogue keeps the key. Changing the project module, application ID, start scene, compiled scripts or shaders can change it.

The game checks the key before switching scenes or replacing a slot. If a chapter is missing, install it and retry. If the key differs, restore the previous game build or choose another slot. You can cancel and keep playing. An input recording or world snapshot made with these packages requires the exact generation, even after a visual change.

---
id: save/go
icon: code.brackets
parent: save
order: 2
title: Modules
---
# Modules

A module saves its own state with a section:

    r.SaveSection("mygame.quests", questSection{})

A section has `Version`, `Save(world, w)`, `Load(world, r)` and `Migrate(node, from, to)`, which runs when a save was written by another version of the section. Sections of modules that are not loaded are kept and written back unchanged.

## HUD after a load

Save the number of collected coins on a persistent script. On load, bind the [HUD](ref:game-screens) to the current actor and display that number again. Keep slot contents on the actor and restore them with SetSlot. An element handle expires when its document unmounts. In **examples/topdown**, visit four districts and save. After loading, the district follows the hero's location and the count follows the saved game.
