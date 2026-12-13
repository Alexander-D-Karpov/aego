# Stage 13 acceptance / Приёмка Stage 13

Record the commit, platform, command and result with each CI artifact. A skipped test still needs verification.
Для каждого прогона сохраняйте коммит, платформу, команду и результат. Пропущенные тесты требуют отдельной проверки.

| ID | Scenario / Сценарий | Evidence / Проверка |
| --- | --- | --- |
| T01–02 | Fixed ticks and input / Физические тики и ввод | `core/clock`, `modules/input` |
| T03–08 | Tile identity, transforms, sorting and Undo / ID тайлов, преобразования, сортировка и отмена | `modules/tiles`, `tests/gl`, `TestTerrainLineHistoryAcrossNegativeChunkBoundary` |
| T09–14 | IntGrid, import conflicts and collision seams / IntGrid, конфликты импорта и стыки коллизий | `modules/tiles`, `editor/shell`, `TestTileChainMovingBodyCrossesChunkBoundary` |
| T15 | Nested prefab edits / Вложенные префабы | `TestPrefabEditorFlow`, `TestApplyNearestThroughAddedPrefabPlacement`, `scene/mutate` |
| T16–21 | Visits, streaming, rewind and resource lifetime / Повторные посещения, стриминг, перемотка и выгрузка | `TestTopdownVisitedRegionsThroughGameSlot`, `TestEditorSeekWhileRegionFileIsOpen`, `TestReleasedLevelHandlesDropArchive` |
| T22–24 | Navigation, AI and generation / Навигация, ИИ и генерация | `navigation/...`, `core/noise`, `modules/noise`, `TestNoiseMaskSceneHistoryAndReopen`, `make test-wasm` |
| T25–26 | Runtime export and package validation / Экспорт и проверка пакетов | `make export-smoke`, `TestTopdownReleaseRunsWithoutSources`, `vfs/pakfs` |
| T27–29 | Remote drawing, shared Undo and Save / Удалённое рисование, общая история и сохранение | `tools/artstudio/remote`, Android stylus, iPad Pencil |
| T30 | Games, Try, languages and publication / Игры, Try, языки и публикация | `make ci`, `make component-try`, [deployment checks](../deploy/README.md) |

## Playthroughs / Игровые сценарии

- **[Platformer](../examples/platformer-stable/)** — Enter the cavern, walk and jump, check camera tracking and return through the portal. Verify one persistent player after loading a save.
  Войдите в пещеру, проверьте движение, прыжок и камеру. Вернитесь через портал. После загрузки сохранения должен остаться один игрок.
- **[Top-down](../examples/topdown/)** — Cross all four regions, change a tile, unload the region and restore the change from a save. Check both grid and mesh paths.
  Посетите четыре региона, измените тайл, выгрузите регион и восстановите правку из сохранения. Проверьте маршруты по сетке и навигационной сетке полигонов.

## Release checklist / Перед выпуском

- Compare native and WASM samples, biome IDs and chunk borders for the same seed.
  Сравните значения шума, ID биомов и границы чанков в native и WASM при одинаковом seed.
- Verify every component from the current registry on native, Chromium and Firefox. Check both published languages and project downloads.
  Проверьте все компоненты текущего реестра в native, Chromium и Firefox, обе языковые версии сайта и скачивание проектов.
- Test pressure, sleep, reconnect and shared history on physical tablets. Record browser automation separately.
  Проверьте нажим пера, сон, переподключение и общую историю на планшетах. Результаты браузерных тестов сохраните отдельно.
- Verify the packaged games, Studio manifest, website and release files against the same commit.
  Сверьте сборки игр, манифест Studio, сайт и файлы релиза с одним коммитом.
