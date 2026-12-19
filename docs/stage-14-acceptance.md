# Game UI acceptance / Приёмка игрового интерфейса

Record the tree, command, device, backend, locale, input and observed result for each run. Keep the exported games and screenshots outside the source tree. A skipped case needs a separate run.

Для каждого прогона запишите дерево Git, команду, устройство, способ отрисовки, язык, ввод и результат. Храните экспортированные игры и снимки вне дерева исходников. Пропущенные случаи проверьте отдельно.

## Screen lifecycle / Жизненный цикл экрана

Run from a clean checkout with the native dependencies prepared. The editor tests create temporary projects. For manual tests, copy the example with its .meta files first.

Используйте чистую копию с подготовленными нативными зависимостями. Тесты редактора создают временные проекты. Перед ручной проверкой скопируйте пример вместе с файлами .meta.

```sh
make test-gameui
go test -count=1 ./app/export -run TestScreenExportRequiresCurrentSourceGraph
go test -race ./format/uidoc ./modules/gameui/... ./modules/input/...
make depcheck
make test-wasm
```

| ID | Exercise / Действие | Observe / Результат |
|---|---|---|
| A01 | Create a game screen in Assets, edit a button, save and reopen twice. / Создайте игровой экран, измените кнопку и дважды сохраните и откройте файл. | The same IDs, text and actions survive. / ID, текст и действия сохраняются. |
| A02 | Run TestBranchIdentity and TestScreenDocumentLifecycle. / Проверьте копирование ветки и отмену правки. | A copy keeps its internal focus links. Removing a referenced target reports the sources. Undo restores the previous bytes. / Внутренние ссылки ведут к копиям. При удалении видны входящие ссылки. Отмена восстанавливает прежние байты. |
| A03 | Run TestBoundedExpansion and TestStagedReloadAndIndependentRoots. / Проверьте повторное размещение и два корня. | Separate hit targets and drafts for the two owners. / У каждого игрока свои цели нажатия и черновики. |
| A04 | Break the included source after a successful import, then introduce an include cycle. / Испортьте вложенный файл после успешного импорта, затем создайте цикл. | Release export rejects both revisions. / Экспорт с профилем release отклоняет оба варианта. |
| A05 | Run TestGameUIScreenWorkingAssetInPlay and the staged reload tests. / Проверьте Play с несохранённым документом и перезагрузку. | Play uses the edited action. An invalid candidate preserves the previous tree. Stop releases the screen. / Play использует изменённое действие. При ошибке остаётся рабочее дерево. Stop освобождает экран. |
| A06 | Check the platform graphs, then run the example, Try and both exports. / Проверьте зависимости, пример, Try и обе сборки. | The packaged game starts from its output directory with the checkout unavailable. / Игра запускается из каталога поставки без доступа к исходникам. |

## Signal Station

Open the copy of `examples/ui-coop`. In Assets open `console.aeui`. Change the left button's action to `right` and leave it unsaved. In Play focus the game and press Enter once. The marker moves right. Stop, undo and save. Reopen and verify that the original left button moves the marker back after clicking Right. Press inside a button and release outside it. The marker stays put. TestGameUIScreenAction checks the callback count and Jump input.

Откройте копию `examples/ui-coop`. В списке ресурсов откройте `console.aeui`. Измените действие левой кнопки на `right` и оставьте правку несохранённой. В Play передайте фокус игре и нажмите Enter один раз. Маркер переместится вправо. Остановите игру, отмените правку и сохраните файл. Откройте его снова. После нажатия Right левая кнопка должна возвращать маркер назад. Нажмите кнопку и отпустите указатель за её пределами. Маркер должен остаться на месте. TestGameUIScreenAction проверяет число вызовов и действие Jump.

Use a fresh output directory for each export. Serve the web output over loopback HTTP and run both browsers once with WebGL2 and once with WebGL2 disabled. Confirm the actual canvas context before clicking. Use the same built documentation for both Try browser passes.

Для каждой сборки выберите новый каталог. Раздайте веб-сборку локально по HTTP. В обоих браузерах проверьте WebGL2 и запуск с отключённым WebGL2. До нажатия проверьте фактический контекст холста. Для обоих браузеров используйте одну сборку документации.

```sh
.cache/bin/aego export examples/ui-coop --target host --release --out "$OUT/host"
.cache/bin/aego export examples/ui-coop --target web --release --out "$OUT/web"
make try-experiment COMPONENT=gameui.UIRoot TRY_ENVIRONMENT=all COMPONENT_TRY_SITE="$OUT/site"
```

## Layout and type / Вёрстка и текст

For A07–A09 run `make test-gameui`. Open Signal Station at 1280×720, 1920×1080, 360×800 and 800×360. Check the greeting, marker and both buttons after each resize. The Arabic greeting uses the project font. Compare a frame before and after WebGL context restoration, then repeat the interaction in Canvas 2D. Check the font notice under `licenses` in both exports. Change a button fill, reset the override and undo twice. The original document must be clean.

Для A07–A09 выполните `make test-gameui`. Откройте Signal Station при 1280×720, 1920×1080, 360×800 и 800×360. При каждой смене размера проверьте приветствие, маркер и обе кнопки. Для арабского текста используется проектный шрифт. Сравните кадры до и после восстановления контекста WebGL и повторите действия в Canvas 2D. Проверьте лицензию шрифта в каталоге `licenses` обеих сборок. Измените заливку кнопки, сбросьте переопределение и дважды отмените действие. Документ должен вернуться к сохранённой версии.

## Controls and input / Управление и ввод

Run `make test-gameui` and `go test ./modules/input`. TestGameUIScreenControllerOnly and TestGameUIScreenTapCancelAndDrop use simulated input on the running station (B01–B04, B13–B14, C01–C04). TestVirtualRowsRebindByKey changes the model during capture (B09). TestTouchReleaseThenMotionAndPopup checks the release point, placement and return focus (B15). TestSubmitWaitsForNeutralPerPlayer checks two action maps and 0, 1 and 4 ticks per frame (part of C05). Hardware tests are separate.

Выполните `make test-gameui` и `go test ./modules/input`. В Signal Station переключите Boost, закройте список внешним нажатием и перенесите батарею. Проверьте, что фокус вернулся в меню, а второй игрок сохранил управление. Автотесты используют программную подачу событий. Для проверки браузеров укажите каталог веб-экспорта и пустой каталог для снимков.

```sh
make test-gameui-web GAMEUI_EXPORT="$OUT/web" GAMEUI_SHOTS="$OUT/shots"
```

### Commands and history / Команды и история

Run `go test ./tests/integration -run 'TestLegacy(Frames|Run)AtRenderCaps|TestGameUIScreen|TestPlatformerPauseOpensSettings' -count=1 -v` and `go test ./modules/gameui ./modules/input ./core/clock ./modules/settings`. In TestGameUIScreenCommandReplay one capture at 60 FPS drives 30, 60 and 144 FPS sessions. Compare action, sequence, player, payload and tick. The state digest covers the station script counters, power, health, inventory and tick 60. It excludes rendering and input sampling. TestGameUIScreenEditorSeekAcrossMenu seeks across two independent pause tokens in the editor timeline. TestGameUIScreenRewindPendingTransfer restores the same pending request twice. TestGameUIScreenSettingsTransaction checks Apply and cancellation with the real settings service. For the Go extension, check and run examples/native-rotator in a fresh copy and move the slider to both sides of zero.

Keep both historical recordings under `tests/integration/testdata`. The version 1 file stores frame input. Check all 900 frames, including the jump on frame 31. The version 2 file `platformer_v2.aeinput` was produced with `recordRun` on 0.13 revision `6d21a603`. Compare the fixed player position, velocity, grounded state and kills every 60 ticks through tick 900 at all three render rates.

Сохраните обе записи из `tests/integration/testdata`. У версии 1 сравните ввод на всех 900 кадрах, включая прыжок на кадре 31. Файл версии 2 `platformer_v2.aeinput` получен через `recordRun` на ревизии 0.13 `6d21a603`. На всех трёх частотах сравните положение, скорость, контакт с землёй и число побед каждые 60 тактов вплоть до такта 900.

Повторите запись на частотах 30, 60 и 144 кадра в секунду. Сверьте действия, порядок, игрока, параметры и такты. Хеш состояния станции на такте 60 учитывает счётчики скрипта, мощность, прочность и содержимое слотов. В редакторе войдите в меню груза по P, откройте и закройте F10, продолжите игру и перемотайте историю к обеим паузам. После закрытия настроек груз всё ещё виден. Отдельно проверьте отмену и подтверждение громкости. Для примера на Go в чистой копии запустите examples/native-rotator и переведите скорость через ноль.

### Screen authoring and inspection / Редактирование и проверка экранов

Run `go test ./modules/gameui/... ./tests/integration -run 'TestGameUIScreen|TestCanvas|TestDirtyInclusion|TestPreviewIsolated|TestStableUI|TestInspectCovered|TestAddressed'`. The negative fixture in `tests/integration/testdata/ui/blocked.ui.json` expects a covered button to accept a click. The test requires the same failure twice and then corrects only the assertion in memory. Both runs must report step 2, a modal hit, focus and event history. The failure log excludes text from editable widgets.

Проверьте сцену станции в Play. Откройте настройки, освободите ввод, включите UI в окне игры и выберите кнопку под диалогом. Перейдите из списка попаданий к исходному элементу. Проверьте ссылку на документ и идентификатор кнопки. Внесите правку на вкладке экрана после Stop, запустите проверку экспорта. Несохранённый экран должен попасть в список. Отмена не меняет файл.

### Game language / Локализация игры

Run `go test ./engine/i18n ./format/locales ./format/locindex ./modules/settings ./modules/gameui/... ./tests/integration -run 'TestGame|TestLanguage|TestExchange|TestTranslations|TestUses' -count=1`. In Signal Station, compare the EN and РУС badge sizes, the translated menu and the next announcement. Keep an input draft while switching the language from the driver. Check the first clip still plays once. Use an isolated audio sink.

Проверьте открытый каталог в Play до сохранения и после отмены и повтора. Экспортируйте PO, измените формулу и убедитесь, что импорт остановлен. Для проверки конфликта измените один перевод в таблице и во внешней копии. Включите удлинение и направление справа налево. Проверьте ID проблемного элемента и повторите после исправления ширины.

The example includes two synthetic station announcements rendered with eSpeak (English and Russian) and language badges typeset with DejaVu Sans Mono Bold. Обе реплики примера синтезированы в eSpeak, для значков использован DejaVu Sans Mono Bold.

### Games and Try / Игры и Try

Run `go test ./tests/integration -run 'Test(GameUI|Platformer|Topdown)' -count=1` with an isolated profile and dummy audio. In platformer-stable use Pause, Settings and Back. Check the selected button, resume, save, cross the portal, load and check that there is one player and one HUD. In topdown toggle the objective with M, travel through all four regions and check the label after a save and reload. Try the two-controller and practice modes separately in ui-coop. Use `aego scene run --project examples/ui-coop --ui relay --frames 200 --json` for the scripted route.

Откройте Try для `gameui.UIRoot` на обоих языках. Выберите эксперимент, сравните показания до и после, сбросьте пример. Измените масштаб в инспекторе, скачайте исходный и текущий проекты, распакуйте в разные каталоги и проверьте каждый через `aego check`. Сверьте масштаб после повторного открытия. Для отдельного прогона используйте `make try-experiment COMPONENT=gameui.UIRoot TRY_ENVIRONMENT=all`. Отрицательные примеры лежат в `modules/gameui/testdata/broken`. Проверьте их через `go test ./modules/gameui -run TestScreenAuthoringDiagnostics`.

### Starter and migration / Новый и старый проект

`go test ./cmd/aego -run '^TestNewGameUIScreenGuide$'` creates a fresh 2D project through the public command catalog, assigns both screens and runs a nine-step fixture on its new IDs. In an external directory repeat the terminal recipe in **Game screens and button actions**. Export with both profiles. In a 1280×720 desktop window click Pause, check the focus outline, press Enter and compare with the first frame.

Для миграции сохраните отдельную копию проекта 0.13, настроек и слотов игры. Сначала проверьте копию без изменения исходников, затем откройте её в редакторе, сохраните, переоткройте и повторите сохранение. Сравните изменения. Для отката откройте сохранённую копию в старом редакторе. В `tests/integration/testdata/platformer-0.13` лежат файлы, записанные версией 0.13.0 из `6d21a603`. В `TestGameUIPlatformerLegacySave` ожидаются 2 HP, одна победа, X = −2 и громкость 0,375. Старый проект без экрана сохраняет прежний ввод.

Use `xvfb-run -a node tools/websmoke/gameui.mjs /path/to/web /path/to/shots radio` to check the recipe on both engines and backends. Replace `radio` with `classic` for the unmodified 0.13 starter. The test exercises a 960×540 viewport with simulated touch. The web toolbar occupies the top 48 CSS pixels. Keep hardware evidence separate.

The historical platformer and site measurements use isolated copies with the exact pre-HUD player script. The pre-HUD website input digest covers all 157 tracked source files. The current website has its own capture and workload. Keep all three comparisons and the original Stage 12 fixture when reviewing a visual change.

Для проверки инструкции в обоих браузерах и с обоими способами отрисовки запустите команду выше. Параметр `classic` выбирает исходный проект 0.13. Касание эмулируется. В браузере под кнопки управления зарезервированы верхние 48 CSS-пикселей. Снимки прежнего платформера и сайта строятся из отдельной копии с исходным скриптом героя. Проверка сверяет все 157 файлов. Сравнивайте новый HUD с отдельной записью текущего сайта, сохраняя два прежних замера и исходный пример Stage 12.

## Evidence and release checks / Протокол проверки

[The case inventory](../tools/ci/gameui_cases.tsv) maps A01–H13 to exact tests, actions and expected observations. Run the commands below in a clean, disposable Linux clone. Use the supported Go toolchain, pinned SDL, shader validator, Xvfb, Chromium and Playwright Firefox. Keep desktop audio on a dummy sink. Set a private user profile for exports and games. Reuse a prepared CI image only after its dependency check succeeds. Capture stdout, stderr, start and end time, hardware, graphics driver, cold and warm cache conditions and any skipped subtests.

[Таблица сценариев](../tools/ci/gameui_cases.tsv) связывает A01–H13 с тестами, действиями и результатами. Запускайте команды в отдельной чистой копии на Linux. Нужны штатная версия Go, SDL, проверка шейдеров, Xvfb, Chromium и Firefox из Playwright. Изолируйте профиль пользователя и используйте виртуальный звуковой выход. Для подготовленного CI сначала проверьте зависимости образа. Сохраните оба потока вывода, время начала и окончания, конфигурацию машины, драйвер, состояние кэшей и пропуски.

```sh
export SDL_AUDIODRIVER=dummy SDL_AUDIO_DRIVER=dummy LIBGL_ALWAYS_SOFTWARE=1
out="$PWD/.cache/stage14/$(git rev-parse HEAD)"
report() { python3 -B tools/ci/gameui_acceptance.py "$out" "$@"; }
report plan
make ci-plan BASE=origin/master
make ci-fast
make bootstrap
report go headless
report go editor
SDL_VIDEODRIVER=offscreen AEGO_SCREEN_SHOTS="$out/editor" report go gl33
make ci-full
report verify --partial
```

The plan identifies each required run before capture. A Go row passes only if its test stream contains the run and pass events without skipped or failing children. For an external observation, choose the exact key from `summary.jsonl`. Record the actual command or an identified protocol with the tested revision, device, steps and observations. For example, after inspecting the release log and screenshots use the following command with the variables set to the measured facts.

План создаётся до испытаний. Для Go учитываются фактический запуск, завершение и пропуски дочерних тестов. Для внешнего наблюдения выберите точный ключ из `summary.jsonl`. Приложите команду или протокол с указанием ревизии, устройства, действий и результата. Например, после просмотра кадров и журнала release укажите измеренные данные в переменных.

```sh
report record H09/station-release/chromium/webgl2 PASS --executed \
  --command "$command" --actual "$observation" --files "$log" "$frame"
report verify
```

Attach original evidence even for a failure. Use BLOCKED for an unavailable device with an inventory log. Preserve NOT_RUN for pending work. The tool keeps previous attempts, checks the source revision, file digests and all combinations, and reports a completed ID only when every variant passes. The default verifier exits unsuccessfully on incomplete coverage. Archive the whole report directory.

Приложите исходные свидетельства и при ошибке. Для недоступного устройства укажите BLOCKED и приложите список оборудования. Оставляйте NOT_RUN для ожидающих проверок. Инструмент хранит предыдущие попытки, сверяет ревизию, контрольные суммы и набор комбинаций. ID зачтён только после прохождения всех вариантов. Обычный режим проверки возвращает ошибку при неполном покрытии. Сохраните каталог отчёта целиком.

### Platform procedures / Проверка платформ

* **A06, H06–H09.** Run the dependency checks, component Try and exports from the same tree. Build host and web games in both profiles into new directories. Move the outputs away from engine sources, run the native player and serve the web output with `tools/websmoke/gameui.mjs`. Select `station`, `platformer`, `topdown`, `radio` or `classic`. Use a copy to remove a required source and another to damage a package. Verify that each failure names the offending asset. Test the CLI explanation by changing a child ID in a disposable HUD, running `aego check . --explain`, then restoring the ID.
* **C03, E13, H10.** Check visible output, composition, cancelled clicks, language switches offline, restart and player ownership. Run platformer and topdown to exercise HTTP 206 on WebGL2 and the whole-file HTTP 200 response to a range request on forced Canvas. Single-scene exports fetch one complete package. Record DPR, backing size, browser version and context. Compare GL restoration with initial Canvas fallback separately. Visibility events in the station test are synthetic. Capture trusted tab events with the headed release visibility test. Canvas has no GPU timer or bloom.
* **H11.** Run `bash tools/ci/github-cli-smoke.sh` on each desktop runner in an isolated clone. It tests an SDL window, injected keyboard events, shaping, settings and the game driver. For hardware verification, type into the station's call sign using an OS IME, commit one candidate and cancel the next. Join with two physical controllers, open separate menus, unplug one, then reconnect and confirm its seat. On a touchscreen tap, scroll, rotate and cancel a slot drag. Record the device and the resulting owner, text or item. Mark emulated input separately.
* **H12–H13.** Record the 200-element HUD and visible list counters, two and four outputs, 100 open/close cycles, retained resources, native and browser frame distributions, gzip and transfer sizes. Compare signed-off workloads separately. Keep the final local log and each required CI job with its SHA and artifacts.

Соберите каждый проект для компьютера и браузера в обоих профилях. Проверьте запуск вне дерева исходников, отсутствие обязательного файла и повреждение копии пакета. Для GUI001 подмените ID дочернего элемента в копии HUD и проверьте объяснение ошибки после импорта и восстановление после исправления. В браузерах проверьте отмену захвата, композицию текста, языки без сети, восстановление контекста и принадлежность устройств. На платформере и topdown проверьте ответ на запрос диапазона через HTTP 206 для WebGL2 и полный ответ 200 для Canvas. Проекты с одной сценой сразу загружают пакет целиком. Синтетические события видимости дополните переключением настоящих вкладок. В Canvas нет таймера GPU и свечения.

На каждой ОС отделяйте запуск SDL со сгенерированным вводом от проверки устройств. На станции подтвердите один вариант IME и отмените следующий. Подключите два контроллера, откройте личные меню, отключите один контроллер и верните его с подтверждением места. На сенсорном экране проверьте касание, прокрутку, поворот и отмену переноса. Для производительности запишите данные 200 элементов, видимого окна списка, двух и четырёх выходов, 100 циклов открытия, удерживаемых ресурсов, времени кадров, размера gzip и сетевой передачи. Сохраните SHA и результаты каждого обязательного задания CI.
