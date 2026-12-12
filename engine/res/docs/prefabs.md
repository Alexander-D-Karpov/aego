---
id: prefabs
icon: file.prefab
group: scenes
title: Prefabs
order: 1
---
# Prefabs

![A prefab instance selected in the Hierarchy: the orange cube marks instances](shots/prefab.png)

A prefab is a reusable piece of a scene stored in an `.aeprefab` file. Every copy in a scene is an instance: it shows the prefab and keeps its own changes, the overrides. When the prefab changes, every instance follows it, and its overrides stay.

Try the [lamp instances](ref:prefabs/example) to see several copies with different overrides.

## Create and place

![Prefab mode: the prefab opens on its own, with a breadcrumb back to the scene](shots/prefab-mode.png)

- Drag a node from the Hierarchy onto a folder in Assets, or use Hierarchy → Prefab → Create Prefab. The node becomes an instance of the new prefab and keeps its node ids, so references to it keep working.
- Drag an `.aeprefab` into the Hierarchy or the Scene View, or use Instantiate in Scene from its context menu.
- Open a prefab with a double click or Prefab → Open Prefab. Close scenes that use it before saving the prefab source.

## Overrides

Any change to an instance is an override: a property, an added or removed component, an added or removed node, the order of children. The position, rotation and scale of the instance root are always the instance's own.

- The Hierarchy marks instance roots with the prefab icon and nodes you added with a plus.
- The Inspector marks overridden properties with a bar on the left and added components with an `added` badge. The Prefab card on top has Apply All, Revert All and Open.
- Right click a property, a component or a node to apply it to the prefab or revert it.

To share a child name, rename the child in one instance, then apply its name from the Inspector. Direct and nested instances in the same scene inherit the change wherever they use that name. Undo restores the previous prefab name and keeps the originating instance’s local rename. If the prefab file changed on disk, Undo reports a conflict and leaves the history step available. Keep all affected open instances in one scene when applying the rename.

Nodes that come from a prefab keep their parent inside an instance. Unpack the instance to move them.

## Nested prefabs and variants

A prefab can contain instances of other prefabs. An edit inside a nested instance can belong to the inner prefab or to the enclosing instance as an override. For example, a Camp can contain a Tower with a Sensor added as an override. To rename the Lens inside every Sensor, apply the name to the nearest prefab. The editor updates Sensor and preserves independent names on other placements. Undo and Redo use the same source and node identities.

To apply a newly placed prefab itself using the `prefab.apply` automation command, select its root and set `level=node` and `nearest=true`. The containing prefab gains the placement. The original scene IDs of the placement and its children survive saving and reopening. In the editor, right-click the newly placed Sensor root in the Hierarchy and choose **Prefab → Apply Node to Tower**. Other Tower instances inherit the placement. Undo restores the original local Sensor, and Redo restores the inherited copies with their recorded IDs. Apply reports a conflict if an affected instance changed outside History. This workflow supports one source file and one affected open scene.

A variant is a prefab whose root is an instance of another prefab: Prefab → Create Variant. It changes what it overrides and follows its base everywhere else.

## Unused overrides

When a prefab loses a node or a component that an instance overrides, the override is kept and listed under Unused overrides in the Prefab card. It does nothing until you remove it. Problems shows it as PFB002.

## Missing prefabs

If the prefab file is gone, the instance loads as an empty node named after it and is saved back unchanged. Problems shows PFB001. Play is not blocked.

## Unpack

- Unpack turns the instance into plain nodes; prefabs nested in it become instances of their own.
- Unpack Completely turns everything into plain nodes.

## Scripts

`scene.Instantiate(prefab, parent)` creates a copy at runtime. The copy has fresh node ids, and references inside it point into the copy.

`node.IsPrefabInstance()` reports whether a node is a prefab copy or lies inside one. `node.PrefabRoot()` returns the root of that copy.
