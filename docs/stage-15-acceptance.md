# Story and media checks / Проверки истории и медиа

## First call / Первый вызов

Use a copy of `examples/last-signal` with its metadata. Open the operator graph from Assets. Move a card, undo the move and start Play. Save while the two answers are visible. Answer, load and pick the other response. The operator receives the second response once. Saving over a populated slot must wait for the current write to finish. Check both English and Russian. The graph owns the stable IDs. The scene script owns the radio and answers on behalf of its player.

Скопируйте `examples/last-signal` вместе с метаданными. Откройте граф оператора из Assets. Переместите карточку, отмените действие и запустите Play. Сохранитесь на выборе из двух ответов. Ответьте, загрузите сохранение и выберите второй вариант. Оператор должен получить новый ответ один раз. При перезаписи занятого слота дождитесь окончания текущей записи. Повторите на русском и английском. Граф хранит постоянные ID. Скрипт сцены управляет рацией и отвечает за своего игрока.

```sh
go test -count=1 ./format/dialogue ./asset/importers/dialogue ./modules/narrative/editor
go test -count=1 -tags aego_nonative -run TestDialogue ./tests/integration ./app/export
go test -count=1 -tags aego_gltest -run TestDialogueGraphAndChoicesNative -v ./app/edit
go run ./cmd/aego check examples/last-signal
go run ./cmd/aego test examples/last-signal
```

On Linux use an SDL OpenGL context for the editor test. Verify the test actually ran. After exporting the game for the Web, run `node tools/websmoke/gameui.mjs "$export" "$evidence" last-signal` with the prepared browser dependencies. Each browser runs with WebGL 2 and the Canvas fallback. Touch simulation checks targeting. Keep physical touch acceptance separate.

В Linux тест редактора требует контекста SDL OpenGL. Убедитесь, что тест выполнился. После экспорта для Web запустите `node tools/websmoke/gameui.mjs "$export" "$evidence" last-signal` с подготовленными зависимостями браузеров. В каждом браузере проверяются WebGL 2 и резервный Canvas. Эмуляция нажатия проверяет попадание по кнопке. Физический сенсорный экран проверяется отдельно.

## Relay panel / Панель питания

Run `go test -tags aego_nonative -count=1 -run '^TestDialogueLastSignal' ./tests/integration`. Check both endings and the restored panel in the example README. The crew test connects a simulated pad first and disconnects it at the shared decision. Check the new owner, a single command receipt, two powered relays, seven coins and zero payouts after keeping the gate closed. The browser run uses the other ending. Compare the saved screenshots for the blocked choice, return to work, both relays, unlock, payment and reload.

Запустите команду выше и проверьте оба исхода по инструкции в примере. Тест экипажа первым подключает виртуальный геймпад и отключает его во время общего выбора. Проверьте смену владельца, одну принятую команду, два работающих узла, семь монет и ноль выдач после отказа открыть шлюз. Браузер проходит другую ветку. Сравните снимки недоступного ответа, возврата к работе, двух узлов, открытия, выдачи и повторной загрузки.

## Media compatibility / Совместимость медиа

Run `bash tools/mediaprobe/check.sh` on Linux with FFmpeg, ffprobe, SDL, OpenGL, Go and the prepared browser tools. Keep the directory printed at startup. The script creates an independent 160 × 90, 30 fps, one-second fixture. It checks the exported frame count and the impulse at stereo sample 4800 at 48 kHz. Compare the native and browser files byte for byte. Preserve the separate WebCodecs and MediaRecorder results per browser. This short clip tests format interchange. Long recording, device latency and playback inside exported levels need their own runs.

Запустите `bash tools/mediaprobe/check.sh` в Linux с FFmpeg, ffprobe, SDL, OpenGL, Go и подготовленными браузерами. Сохраните каталог, напечатанный при старте. Скрипт создаёт независимый секундный ролик 160 × 90 с частотой 30 кадров в секунду. Он проверяет число кадров и положение импульса на стереосэмпле 4800 при частоте 48 кГц. Сравните файлы native и браузеров побайтно. Сохраните отдельные результаты WebCodecs и MediaRecorder для каждого браузера. Короткий ролик проверяет обмен файлами. Длинная запись, задержка оборудования и воспроизведение внутри экспортированных уровней требуют отдельных прогонов.

### H03. Monitor output / Экран для видео

After the web release export run `python3 -B tools/ci/story_acceptance.py display`. In both browsers on both renderers the crew starts on a shared screen at DPR 1. The monitor moves to the lower and then left viewport at DPR 2. The runner pauses the simulation, compares two blank frames for stability and then checks every pixel outside the player's viewport against the restored movie frame. The 32 × 18 sample grid must match the decoded picture with a mean absolute error below 12 per 8-bit channel. Skip the shot to test the button and drive the cart. Each run retains the three PNGs.

После сборки релизной веб-версии выполните `python3 -B tools/ci/story_acceptance.py display`. В обоих браузерах и на обоих рендерерах игроки начинают на общем экране при DPR 1. Монитор переходит в нижнюю, затем в левую часть экрана при DPR 2. На паузе проверяются стабильность двух кадров с пустым монитором и неизменность всех пикселей вне области игрока после возврата видео. В 32 × 18 точках средняя абсолютная ошибка относительно декодированной картинки должна быть ниже 12 на 8-битный канал. После нажатия «Пропустить» проверяется управление тележкой. Сохраняются три снимка PNG.

### H04–H06. Seeking and dubbing / Перемотка и дубляж

Pause a movie, seek to 550 ms and switch languages while the frame loads. Resume and switch back twice before the decoder finishes. The 30 fps fixture should keep picture 16 and start the new sound at sample 26400. After the last frame, a language change should wait for Replay. Step back through the variable-rate clip. Check the actual image at 400, 150, 30 and 0 ms. In Last Signal the original movie track stays muted while Mira narrates the log. The text follows the selected language.

Остановите ролик на паузе, перейдите к 550 мс и переключите язык во время поиска. Возобновите просмотр и несколько раз смените язык до окончания загрузки. Для контрольного ролика на 30 кадрах в секунду останется кадр с индексом 16, звук начнётся с отсчёта 26400. После финального кадра смена языка ждёт повторного запуска. В ролике с переменной частотой пройдите назад через 400, 150, 30 и 0 мс. Сверьте изображение в каждой точке. В «Последнем сигнале» во время рассказа Миры собственная дорожка ролика заглушена, а текст следует выбранному языку.

### H08–H09. Seeking and recovery / Перемотка и восстановление

When the decoder loses a page, the player shows the prepared poster and reports a failure. Subtitles and choices on the sequence timeline can continue. The browser check interrupts the read for frame 887, reads poster 26 back from the texture, then reopens the movie and reads frame 887. With an invalid source or an unsupported codec, release export blocks the stale import. Replace the source and reimport before exporting.

Если декодер теряет страницу, плеер показывает подготовленную афишу и сообщает об ошибке. Субтитры и выбор ответа на шкале продолжают работать. Браузерный тест обрывает чтение кадра 887, считывает из текстуры афишу 26, открывает ролик заново и проверяет кадр 887. Если исходник испорчен или кодек недоступен, экспорт блокирует устаревший импорт. Замените исходник и повторите импорт перед сборкой.

Run `python3 -B tools/ci/story_acceptance.py pages --cli .cache/bin/aego` after creating the plan. The check replaces the English take in a temporary copy of Last Signal, exports it for the web and runs a test player through the exported loader. Chromium and Firefox open the 2,400-frame index on both WebGL2 and Canvas 2D. Nine seeks compare the visible frame number and the corresponding mono PCM impulse. The HTTP 206 server observes a cancelled transfer and breaks the next one. The HTTP 200 server truncates the first download. After reloading, all seeks use the single complete response.

После создания плана запустите `python3 -B tools/ci/story_acceptance.py pages --cli .cache/bin/aego`. Проверка заменяет английский ролик во временной копии «Последнего сигнала» и запускает тестовый плеер через загрузчик веб-сборки. В Chromium и Firefox с WebGL2 и Canvas 2D скрипт сверяет номер кадра с импульсом звука в девяти позициях десятиминутного ролика. При HTTP 206 сервер фиксирует отмену первого запроса страницы и обрывает второй. При HTTP 200 сервер обрывает первую загрузку. После перезапуска плеер использует один полный ответ для всех перемоток.

### I02 / I09. Counter and stereo timing / Счётчик и синхронизация стереозвука

After exporting both players with the E10 commands, use the same report directory. Each run opens the prepared game and records a separate test source for ten seconds. The player decodes the resulting Matroska file and reads twelve pictures back from its texture in nonsequential order. FFmpeg and ffprobe independently check all 300 frames, the moving bar, orientation, packet times, and 480,000 stereo pairs at 48 kHz. The flashes at 1, 5 and 9 seconds must line up with pulses on both channels. This measures file timing. Audio device latency needs a separate measurement.

После экспорта обеих сборок командами E10 используйте тот же каталог отчёта. При каждом запуске открывается подготовленная игра и записываются десять секунд отдельного тестового сигнала. Проигрыватель декодирует полученный файл Matroska и считывает двенадцать кадров из текстуры вразброс. FFmpeg и ffprobe независимо проверяют все 300 кадров, движение полосы, ориентацию, временные метки и 480 000 пар сэмплов при 48 кГц. Вспышки на 1-й, 5-й и 9-й секундах должны совпадать с импульсами в обоих каналах. Задержку аудиоустройства измеряют отдельно.

```sh
python3 -B tools/ci/story_acceptance.py movie --target host
python3 -B tools/ci/story_acceptance.py movie --target web
```

### C09. Subtitle exchange and editor history

Open the operator graph in Last Signal and select the power request. Add a two-second cue, split it at the midpoint, then move both halves together. Join, Undo, Redo and verify both the times and the stable IDs. Export WebVTT and numbered SRT in both languages to new paths. Keep the SRT ID file. Import the same files. Change the external text to an unknown translation and confirm that import leaves the document untouched.

Откройте граф оператора в «Последнем сигнале» и выберите запрос питания. Добавьте двухсекундную подпись, разделите пополам и сдвиньте обе части вместе. Склейте их, выполните отмену и повтор. Сверьте время и постоянные ID. Экспортируйте WebVTT и SRT для каждого языка в новые файлы. Сохраните таблицу ID для SRT. Загрузите те же файлы. Замените внешний текст отсутствующим переводом и убедитесь, что отказ импорта сохраняет документ.

```sh
go test -race ./core/mediatime ./format/captions ./format/dialogue
go test -tags aego_nonative -run 'Subtitle|StaleCue|Caption|PreviewBoundaries' ./modules/narrative/... ./modules/gameui
GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./format/captions ./core/mediatime
```

The 70,560,000-unit clock exactly represents frames at 24000/1001 and 30000/1001 fps and samples at 44.1, 48 and 96 kHz. For other rates convert absolute boundaries with a 128-bit intermediate. Reject an out-of-range signed result.

В секунде 70 560 000 единиц. Это позволяет точно представить частоты 24000/1001 и 30000/1001 кадров в секунду и сэмплы при 44,1, 48 и 96 кГц. Для остальных частот пересчитываются абсолютные границы с промежуточным произведением в 128 бит. Выход за знаковый диапазон отклоняется.

### D02, D08, D09 and E06–E07. Airlock and platform / Шлюз и платформа

```sh
go test -race ./format/sequence ./modules/narrative
go test -tags aego_nonative ./modules/narrative/editor ./tests/integration -run 'TestSequence|TestDialogueLastSignalPanel'
GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./format/sequence
```

TestAirlockSkipMatrix covers both decisions at 481 positions plus ticks bordering every clip and marker. TestSequenceNestedBindingUnload destroys one character while two requests wait, rejects an old token after loading and checks the surviving request. For the web export use `node tools/websmoke/gameui.mjs WEB_ROOT SCREENSHOT_DIR last-signal`. A server with range support leaves the platform unloaded. Disconnect before skipping, check the balance at 12, reconnect and select Retry. With a complete archive, stay offline. Save and reload on the platform. Check the rail, the reward and the return call.

TestAirlockSkipMatrix проверяет оба решения в 481 позиции и на соседних тиках около всех клипов и маркеров. TestSequenceNestedBindingUnload удаляет одного персонажа во время двух запросов, отклоняет устаревшее подтверждение после загрузки и проверяет оставшийся запрос. Для web используйте `node tools/websmoke/gameui.mjs WEB_ROOT SCREENSHOT_DIR last-signal`. При загрузке пакета частями отключите сеть до пропуска. Должны остаться 12 монет. Восстановите сеть и нажмите кнопку повтора. С полным архивом оставьте сеть отключённой. Сохраните игру и загрузите её на платформе. Проверьте рельс, награду и обратный звонок.

## G01. A two-second loop / Двухсекундная петля

Work on a copy of `examples/platformer-stable/assets/audio/glorious-morning.ogg` with its metadata. Zoom near 1:41 and enter frames 4410000 and 4498200. The end is exclusive. Preview the seam, fade in and undo, then redo and add a beat at the start. Choose the music bus, save and reopen. The source must be byte-identical. Run `go test -count=1 -v -run TestGloriousMorning ./modules/audio/editor` to compare both sides of the seam, the envelope and playback through AudioSource2D at 101 and 103 seconds. Listen on an actual device separately.

Работайте с копией `examples/platformer-stable/assets/audio/glorious-morning.ogg` и её метаданных. Приблизьте шкалу около 1:41 и задайте кадры 4410000 и 4498200. Конечный кадр исключён. Прослушайте стык, примените плавное нарастание громкости, отмените его и верните. Поставьте маркер доли в начале, выберите музыкальную шину, сохраните и откройте файл заново. Исходник должен совпасть побайтово. Команда выше проверяет обе стороны стыка, огибающую и звук из AudioSource2D на 101-й и 103-й секундах. Отдельно прослушайте результат на устройстве.

## F10. Mixer load / Нагрузка на микшер

```sh
out=$(mktemp -d)
AEGO_MIXER_MEASURE=1 AEGO_MIXER_REPORT="$out" go test -count=1 -v -run '^TestMixerLoad$' ./modules/audio
```

The direct mixer and the worker's remote mixer run in the test process. Each mixes 32 spatial sources, four music stems and one voice for two listeners in overlapping zones. After 120 warm-up blocks the test checks callback allocations, then measures three sets of 600 stereo blocks at 48 kHz. The output queue holds three blocks in reserve. The reader consumes 512 frames per deadline and counts short reads. Inspect `mix-direct.json` and `mix-remote.json` for individual durations in nanoseconds, sampled heap peaks and missing frames. The matrix recalculates p50, p95, p99, maximum and spare time. Browser message delivery and physical output latency need separate measurements.

В тестовом процессе работают локальный микшер и микшер аудиоворкера. Каждый обрабатывает 32 пространственных источника, четыре музыкальные партии и голос для двух слушателей в пересекающихся зонах. После 120 блоков прогрева тест проверяет аллокации и замеряет три серии по 600 стереоблоков на 48 кГц. В очереди есть запас на три блока. Читатель забирает 512 кадров в каждый срок и считает недостачи. В файлах `mix-direct.json` и `mix-remote.json` сохранены длительности в наносекундах, наблюдаемые пики размера кучи и данные о потерях. Матрица пересчитывает p50, p95, p99, максимум и запас времени. Доставку сообщений в браузере и задержку устройства вывода проверяют отдельно.

## Recording and story tools / Запись и команды истории

```sh
go test -count=1 ./format/capture ./format/matroska ./modules/audio/core/mix ./render/recording
go test -count=1 -tags aego_gltest -run 'Test(GameRecording|SequenceRecording|SequencePreview)Native' -v ./app/edit
go test -count=1 -run 'TestStory' -v ./tests/integration
go test -count=1 -tags aego_gltest -run 'TestStoryAgentTakeAndMix|TestAgentRunScreenshots' -v ./tests/integration
AEGO_RECORDING_ONLY=1 node tools/websmoke/gameui.mjs "$export" "$evidence" last-signal
```

Once the host release is ready, run `python3 -B tools/ci/story_acceptance.py performance` with the same report directory on Linux. The game records one minute at 720p30 and runs again with the same render frame count and capture disabled. The offline source writes a numbered minute with a flash and a stereo impulse every second. FFprobe checks the packet clocks. FFmpeg decodes every counter and both audio channels. The report includes peak process memory, dropped frames, time per stage and hashes of the release and recordings. Allow at least 300 MiB for outputs.

После экспорта игры для Linux выполните `python3 -B tools/ci/story_acceptance.py performance` с тем же каталогом отчёта. Игра записывает минуту в 720p30 и запускается повторно с тем же числом отрисованных кадров при выключенной записи. При покадровом экспорте тестовый источник выводит минуту с номерами кадров, вспышкой и стереоимпульсом каждую секунду. FFprobe проверяет метки пакетов. FFmpeg декодирует все номера и оба канала звука. Отчёт содержит пиковую память процесса, число пропусков, время операций и хеши сборки и записей. Оставьте для результатов хотя бы 300 МиБ.

**I01–I05.** Capture a game frame with each camera and UI selection. Compare the first and last frame of each movie. The ten-second fixture expects 300 pictures and 480,000 audio frames per channel. Test a fractional rate and a nonzero start separately. Pause capture and check that the game tick still advances. Resume recording, pause Play, maximize and restore Game View. The recording clock keeps advancing while the game stays on the same tick. Check every decoded image for visible content and the original dimensions. Check muted output and a video without an audio track. Run `python3 -B tools/ci/story_acceptance.py tabs` after the web export. This opens Chromium and Firefox in a private Xvfb display, switches to a second tab for at least two seconds and checks a WebM from each browser on WebGL2 and Canvas 2D. The test checks both ends of the stereo mix and records the actual frame count. Browser recording can drop pictures on software renderers.

Run `python3 -B tools/ci/story_acceptance.py films` against the same export. The test saves a PNG, a recording with game sound, a muted recording and a video without an audio track. It then records the airlock scene. After closing the recording panel, the first click should open the gate. In the downloaded movie, the station windows should go dark while the sun and caption stay visible. Check the mixer peak and the decoded frame count for each browser and renderer.

**I06–I10.** Run the overload, cancellation and device-error cases. Export the airlock with both answers, then omit the answer and check that the destination is untouched. Inspect the file independently with FFprobe and FFmpeg. Compare live memory, duration, missed frames and missing samples at 720p30 against the same input without capture. Keep audio device and graphics backend in the report. `TestPressurePreservesEnd` feeds the same four seconds to a blocked writer and to the offline exporter. Compare the timestamps, picture content and audio length for all retained frames. `TotalReadback` and `MaxReadback` include fitting the image. `TotalEncode` and `MaxEncode` measure JPEG encoding per picture in nanoseconds. Concurrent workers can spend more time in total than the elapsed duration.

**J04.** In the editor, leave an unsaved change to the incoming call. Replace an answer with a conditional choice. Try a stale edit, then undo and redo once. Save, reopen and compare the revision in the agent, CLI and MCP. Check both the equality of the two airlock endings and the expected reward. Request a frame and a clip before saving. Check that the working edit remains dirty.

**I01–I05.** Снимите игровой кадр с разными камерами и слоями UI. Сравните первый и последний кадр каждого ролика. У десятисекундного образца ожидаются 300 изображений и 480 000 звуковых кадров на канал. Отдельно проверьте дробную частоту и ненулевое начало. Приостановите запись и проверьте, что игра продолжает считать тики. Возобновите запись, поставьте игру на паузу, разверните и восстановите Game View. Часы записи должны продолжать идти при остановленном игровом тике. Проверьте содержимое и исходные размеры каждого декодированного кадра, заглушённый звук и видео без аудиодорожки. После веб-экспорта выполните `python3 -B tools/ci/story_acceptance.py tabs`. В отдельном дисплее Xvfb программа открывает Chromium и Firefox с WebGL2 и Canvas 2D, переключается на вторую вкладку как минимум на две секунды и проверяет WebM каждого прогона. Проверка охватывает начало и конец аудиозаписи. С программным рендерингом браузер может пропускать кадры. В отчёте указано фактическое число кадров.

На том же экспорте выполните `python3 -B tools/ci/story_acceptance.py films`. Тест сохраняет PNG, ролик со звуком игры, запись с заглушённым микшером и видео без аудиодорожки. Затем он записывает сцену у шлюза. После закрытия панели записи шлюз должен открыться с первого клика. В скачанном ролике свет в окнах станции гаснет, а солнце и субтитры остаются видны. Сверьте пиковый уровень звука и число декодированных кадров для каждого браузера и рендерера.

**I06–I10.** Проверьте перегрузку, отмену и ошибку устройства. Экспортируйте шлюз с каждым ответом, затем без ответа. В последнем случае целевой файл должен остаться прежним. Откройте запись через FFprobe и FFmpeg. Сравните память, длительность, потери кадров и звука при 720p30 и без записи на одинаковом вводе. Запишите в отчёт аудиоустройство и графический бэкенд. `TestPressurePreservesEnd` подаёт одинаковые четыре секунды на заблокированную запись и в покадровый экспорт. Сравните метки времени, содержимое оставшихся кадров и длину аудио. `TotalReadback` и `MaxReadback` учитывают подгонку изображения. `TotalEncode` и `MaxEncode` показывают суммарное и максимальное время сжатия кадров в JPEG в наносекундах. При параллельной работе сумма может превысить длительность записи.

**J04.** Оставьте в редакторе несохранённое изменение входящего звонка. Замените ответ условным. Передайте старую ревизию, затем отмените правку и повторите её одним действием. Сохраните и откройте снова. Сравните ревизии у агента, в CLI и MCP. Проверьте совпадение двух финалов шлюза и ожидаемую награду. До сохранения запросите кадр и фрагмент видео. Убедитесь, что правка осталась в открытом документе.

## H10 and J07. Linux player / Игра для Linux

Run these commands after `plan`. Reuse any existing export from this run by skipping its `export` command. Install FFmpeg and FFprobe for the independent decoding checks.

Выполните команды после `plan`. Если в этом прогоне уже собрали один из профилей, пропустите соответствующую команду `export`. Для независимого декодирования нужны FFmpeg и FFprobe.

```sh
for profile in development release
do
  python3 -B tools/ci/story_acceptance.py export --target host --profile "$profile" || exit 1
  python3 -B tools/ci/story_acceptance.py desktop --profile "$profile" || exit 1
done
```

The check copies the distribution to a temporary home outside the checkout, verifies every file and runs the shipped executable with an empty cache. It records 17 seconds at 12 fps. Open `desktop-*/movie.mkv` to see the operator, solar flare, open gate and yard call. The check measures the decoded image, stereo samples and timestamps. SDL uses an offscreen window and dummy audio. Confirm speaker output separately on a physical device.

Проверка копирует сборку во временный домашний каталог вне рабочей копии, сверяет все файлы и запускает игру с пустым кэшем. Игра записывает 17 секунд при 12 кадрах в секунду. В `desktop-*/movie.mkv` видны оператор, солнечная вспышка, открытый шлюз и обратный вызов во дворе. Проверка измеряет содержимое декодированных кадров, стереосэмплы и временные метки. SDL использует закадровое окно и виртуальный аудиовыход. Звук на динамиках проверяется отдельно на реальном устройстве.

## H10, I09, J09. Native CI / Нативный CI

Every GitHub Native job exports Last Signal in release mode to a temporary folder outside the checkout. The job starts the shipped binary with a fresh home, then runs the open route on the packaged data in both languages. Check the gate, the single reward, three music sections, subtitle and decoded PCM. The native player writes a ten-second Matroska file and checks twelve seeks after reopening it. These tests use a headless runtime and CPU decoding. GL texture reads, speakers and physical input have separate checks.

Каждое задание GitHub Native экспортирует «Последний сигнал» в режиме release во временную папку вне репозитория. Сначала запускается поставляемый файл с новым домашним каталогом. Затем плеер проходит маршрут открытия шлюза на обоих языках из пакета. Проверьте шлюз, единственную награду, три части музыки, субтитры и декодированный PCM. Плеер записывает десять секунд в Matroska и после повторного открытия проверяет двенадцать переходов по времени. Исполнение идёт без окна с декодированием на CPU. Для чтения текстур GL, динамиков и физических устройств есть отдельные проверки.

```sh
report=".cache/stage15/$(git rev-parse HEAD | cut -c1-12)"
python3 -B tools/ci/story_platform.py .cache/bin/aego "$report/linux-amd64"
python3 -B tools/ci/story_acceptance.py platform --proof "$report/linux-amd64"
```

Run the second command on the machine with FFmpeg and FFprobe after J10 planning. Replace the proof path with the extracted `story` folder from the corresponding `native-logs-*` artifact. Keep each operating system and architecture separate. CI stores only logs and the digest of the reopened recording. The importer checks the revision, platform, archive, notices and playback metrics. It runs FFmpeg on the local recording only if its SHA-256 matches the native file. A mismatch stops verification.

После создания плана J10 выполните вторую команду на машине с FFmpeg и FFprobe. Укажите папку `story` из соответствующего архива `native-logs-*`. Разделяйте результаты по системе и архитектуре. CI сохраняет только журналы и хеш повторно открытой записи. Импорт проверяет ревизию, платформу, пакет, лицензии и измерения плеера. FFmpeg декодирует локальную запись только при совпадении SHA-256 с файлом целевой системы. При расхождении проверка завершается ошибкой.

## C10, H07, H10 and J07. Audio and video recovery / Восстановление звука и видео

Run `plan` once, then export each profile once. Reuse the release player for the other browser checks. Pass `--cli` to `export` if the local CLI lives outside the default location.

Один раз выполните `plan`, затем соберите каждый профиль. Для остальных браузерных проверок используйте тот же релизный плеер. Если CLI лежит в другом каталоге, укажите путь через `export --cli`.

```sh
python3 -B tools/ci/story_acceptance.py export --target web --profile development
python3 -B tools/ci/story_acceptance.py recovery --profile development
python3 -B tools/ci/story_acceptance.py export --target web
python3 -B tools/ci/story_acceptance.py recovery
```

In Chromium and Firefox the first **Enable sound** click starts the mixer. Save during the subtitled recording. Wait for the blackout, load the save and check that the lights return. Each renderer also plays the story through the final call with Web Audio disabled. These checks simulate a hidden tab and restore a lost WebGL context where applicable. The separate `tabs` check switches real tabs. Browser output is muted, so confirm audibility separately on a device.

В Chromium и Firefox первое нажатие **Enable sound** запускает микшер. Сохранитесь во время записи с субтитрами. Дождитесь отключения света, загрузите сохранение и проверьте, что окна снова светятся. На каждом рендерере игра также проходит до финального вызова с отключённым Web Audio. Проверка имитирует скрытие вкладки и восстанавливает потерянный контекст WebGL. Отдельная команда `tabs` переключает настоящие вкладки. Звуковой выход браузера заглушён, поэтому слышимость нужно проверить отдельно на устройстве.

In the release WebGL2 run without audio, the test server truncates the first archive response while preserving its HTTP 206 range. The player must fetch the same range again, receive the full body and reach the final call. The archive log records the interval and both byte counts. A second short body or a mismatched interval fails startup.

В релизном прогоне WebGL2 без звука сервер обрезает первый ответ архива, сохраняя верный диапазон HTTP 206. Игра должна повторить запрос того же диапазона, получить все байты и дойти до последнего вызова. В журнале сохраняются границы и размер обоих ответов. Повторно обрезанный ответ или несовпадение границ прерывает запуск.

## Browser inventory / Состав браузерной сборки

The component viewer loads the game and control catalogs. The desktop editor also includes command, script and panel text. Run the checks below after adding shared controls. To reproduce the eight monospaced atlases, use JetBrainsMonoNerdFont-Regular.ttf (3.5.1-2, SHA-256 `1c680e8cde9fcf8b88a5605ce8d1fb94dd3fb15841f7ca7bf4c55664855e5611`). The shared character set uses the JetBrains Mono glyphs. See the [font license](../tools/gendocs/site/static/fonts/JetBrains-Mono-OFL.txt).

Просмотрщик компонентов загружает тексты игровых настроек и общих элементов управления. Настольный редактор дополнительно загружает тексты команд, скриптов и панелей. После изменения общих виджетов выполните проверки ниже. Для воспроизведения восьми моноширинных атласов используйте указанный выше файл JetBrains Mono и сверьте контрольную сумму.

```sh
go test -count=1 -tags aego_nonative ./tools/i18n ./render/text
go run -tags aego_nonative ./tools/i18n -strict check
make playground-graph-check
(cd tools/genfont && go run -mod=readonly . -mono "$MONO_FONT")
```

## Diagnostic cases / Диагностические примеры

In Problems, hover a row or select it and press F1. The book opens the same reference. “Ask Agent to Fix” prepares a bounded snapshot of the error, including the asset ID and import revision when available. Retry a timed-out transition after the incoming clips are ready. During a failed capture, the previous file must remain intact.

В Problems наведите курсор на сообщение или выберите его и нажмите F1. Значок книги открывает ту же справку. Кнопка разбора с агентом готовит снимок с данными ошибки, ID ресурса и ревизией импорта, если они известны. После тайм-аута перехода загрузите входящие клипы и повторите запрос. При сбое записи сохранённый ранее файл должен остаться целым.

| Case / Случай | Fixture / Образец | Check / Проверка |
|---|---|---|
| DLG001 | `asset/importers/dialogue/testdata` | TestInvalidDialogueSources, TestDuplicateRewardAndStaleSave |
| SEQ001 | `asset/importers/sequence/testdata` | TestInvalidSequenceSources |
| VID001 | `asset/importers/video/testdata` | TestInvalidVideoPackets |
| VID002 | `render/recording/testdata/failures.json` | TestRecordingAbort, TestRecordingFailureRevision |
| AUD008 | `modules/audio/testdata/late-stream.aetext` | TestScoreMissedBoundaryPrefillAndTimeout |
| AUD009 | `audio/mix/testdata/feedback.json` | TestSendFeedback, TestMixerSectionRejectsAmbiguousGraph |
| F1, RU/EN | `editor/panels/problems`, `tests/docs` | TestProblemF1AndAgentSnapshot, TestStoryHelpSearch |

## J03. Existing projects / Существующие проекты

`go test -tags aego_nonative -count=1 ./tests/integration -run 'Test(PlatformerScout|GameUIPlatformer|TopdownRadio|StationRadio|GameUIRelay)'`

- Foundry. Wait for the landing, use E, Escape, F5 and F9. Verify the localized caption, 36 → 56 → 36 zoom, skip and restored movement. Repeat without calling the scout and compare the old replay.
- Districts. Follow the drone lesson in the dialogue reference. Observe the music output, the active room and its send. Save a live conversation, leave the north relay, restore and acknowledge the line. Check that unloading the speaker frees the player.
- Night Watch. Build a new project using the command in the dialogue reference. Use two controllers. Compare the private and crew channels in each layout. Remove the leader during the crew decision. Headless events cover the engine path. Record physical devices and live controller removal separately.

В литейной проверьте подсказку, титр и возврат управления после загрузки, пропуска и смерти. В северном районе сохранитесь во время ответа дрона, уйдите в другой район и загрузите игру. Проверьте посыл на эффект и один активный голос на шине музыки. Для ночной смены соберите копию по справке диалогов. Сравните личный вызов и общий канал во всех раскладках. Отдельно запишите результат на физических контроллерах.

## J04–J05. Editor, CLI, MCP and SDK / Редактор, CLI, MCP и SDK

Run `go test -count=1 ./tests/integration -run '^Test(StoryAgentRevisionAndSave|StoryEditingOnDisk|DialogueProjectSDK|DialogueExamplesInBothLanguages|DialogueScreening)$'`. Keep the live editor open. The CLI and MCP read the same unsaved dialogue, preview the four edits, reject one proposal and apply the next. A stale revision cannot overwrite the batch. Undo preserves the earlier local change. The editor agent compares the normal and skipped timelines against the promised reward, repairs the missing action, and checks Undo and Redo. The dialogue is saved explicitly and reopened. Inspect the GL capture and mixer separately with `TestStoryAgentTakeAndMix`. The headless matrix also checks F1, search, malformed inputs and script snippets.

Выполните команду выше. Во время теста редактор остаётся открытым. CLI и MCP читают один несохранённый разговор и показывают четыре правки. Тест отклоняет первое предложение и применяет второе. Устаревшая ревизия не позволяет затереть изменения. Одна отмена сохраняет предыдущую ручную правку. Встроенный агент проверяет награду при обычном воспроизведении и пропуске, возвращает недостающее действие и проверяет Undo и Redo. Диалог явно сохраняется и открывается повторно. Кадр и микшер проверяет отдельный GL-тест `TestStoryAgentTakeAndMix`. В проверку без GUI также входят F1, поиск, ошибки форматов и компиляция фрагментов скриптов.

## J01. Recreate Beacon / Сборка проекта Beacon

Use the J06 downloads from this checkout. Run the following commands on Linux with SDL3, FFmpeg, Chromium and Firefox. The second command requires the successful downloads run in the same report directory.

Используйте файлы J06 из этой сборки. В Linux понадобятся SDL3, FFmpeg, Chromium и Firefox. Вторая команда берёт исходный ZIP из успешной проверки загрузок в том же каталоге отчёта.

```sh
AEGO_STORY_DOWNLOADS="$PWD/.cache/story-try" python3 -B tools/ci/story_acceptance.py go --mode downloads
python3 -B tools/ci/story_acceptance.py tutorial --cli "$PWD/.cache/bin/aego"
```

Open `tutorial-*/beacon` in the editor. Its new main scene has a different ID from Last Signal and opens the gate at 1.75 seconds. The runner exercises the introduction, skip, co-op, restore and marker boundaries, exports Linux and web builds, records the Linux player and imports the MKV into a temporary copy. Compare `first.png`, `flare.png` and `last.png` with the recording in `movie/`. Check the second language and audible output on your device.

Откройте `tutorial-*/beacon` в редакторе. У главной сцены свой ID. Шлюз открывается через 1,75 секунды. Автопроверка проходит вступление, пропуск, совместную игру, восстановление и границы событий. Затем она собирает игру для Linux и браузера, записывает игру в Linux и импортирует MKV во временную копию. Сравните `first.png`, `flare.png` и `last.png` с записью в `movie/`. На своём устройстве проверьте вторую озвучку и слышимость.

## J06. Interactive lessons / Интерактивные уроки

Build the site and run `make story-try`. For an existing build follow [the browser commands](../tools/websmoke/README.md). Open the dialogue, sequence, audio and video API pages in both languages. The seven lessons share the Last Signal source download. Each has separate playback and edits. Sound starts on request. For the two music layers, enable the stem before selecting Alarm. Change the quantization to restart at Watch. With sound blocked, confirm that the control allows a second attempt. Open the original and edited archives in separate directories. Inspect the entry scene and the modified resources. The single scene download needs the other project files. Check the PNG and both movies with and without the overlay.

Соберите сайт и выполните `make story-try`. Для готового сайта используйте [команды проверки в браузере](../tools/websmoke/README.md). На двух языках откройте страницы диалогов, монтажа, звука и видео. Семь уроков используют исходники «Последнего сигнала». У каждого своё воспроизведение и свои правки. Включите звук по кнопке. В уроке музыки включите второй слой до выбора тревоги. Измените привязку перехода, чтобы вернуться к дежурству. Заблокируйте звук и проверьте повторное включение. Распакуйте исходный и изменённый архивы в разные каталоги. Сравните сцену и изменённые ресурсы. Если скачать только сцену, понадобятся остальные файлы проекта. Проверьте PNG и обе записи с интерфейсом и без него.

The browser writes results under `<browser>/<locale>/`. For each lesson compare the edited scene against the scene in the downloaded archive. The engine reopens eight projects per browser and locale in temporary profiles. The report checks the screenshot and archive hashes, lesson values before and after Reset, the browser version, the documentation revision and the WASM module. Use a fresh output directory for a new build.

Браузер записывает результаты в `<браузер>/<язык>/`. Для каждого урока сравните изменённую сцену с файлом в скачанном архиве. Движок открывает восемь проектов на каждую комбинацию браузера и языка во временных профилях. Проверка сверяет хеши снимков и архивов, значения до и после сброса, версию браузера, ревизию документации и модуль WASM. Для новой сборки используйте отдельный каталог.

## E03. The approach shot / Вступление

Call Mira after powering both relays. Skip the approach, then save at the unanswered question. Ask for directions and load the save. Both answers should still be available. Return to work, call again and keep the lock sealed. Run the other branch to check the unlock flag and collision at two seconds.

После включения обоих узлов вызовите Миру. Пропустите вступление, сохранитесь на вопросе и спросите дорогу. Загрузите сохранение. Оба ответа должны остаться доступными. Вернитесь к работе, вызовите Миру снова и оставьте шлюз закрытым. На другой ветке проверьте флаг разблокировки и коллизию на второй секунде.

```sh
go test -count=1 ./tests/integration -run '^TestDialogueLastSignalPanel$/^(intro|boundaries)$'
```

## E10. Replaying a call / Повтор разговора

Run the plan and headless checks below first. Build the CLI from this checkout. The reference comes from ordinary pointer presses. The test compares their command track with `tests/storyreplay/testdata/airlock.aeinput`. A streaming wait may add render frames. Skipping the introduction must stop at the choice. The ten applied actions, their order, ticks and eleven state hashes must match. The muted run disables speech and mutes the master bus. It still requires rendered blocks with zero peak.

Сначала создайте план и выполните headless-проверки ниже. Соберите CLI из этой же ревизии. Тест сопоставляет команды от нажатий указателя с записью `tests/storyreplay/testdata/airlock.aeinput`. Ожидание загрузки может добавить кадры отрисовки. Пропуск вступления должен остановиться на выборе. Для десяти действий должны совпасть порядок и тики, для одиннадцати контрольных точек — хеши состояния. В тихом режиме выключены речь и общая шина. Микшер должен обработать блоки с нулевым пиком.

```sh
make cli
for target in host web
do
  python3 -B tools/ci/story_acceptance.py export --target "$target" || break
  python3 -B tools/ci/story_acceptance.py replay --target "$target" || break
done
```

The probes use the exported data with a separate `aego_runtime` build of the player. They step the engine at 30, 60 and 144 simulated frames per second. Record wall-clock performance, physical devices and the unmodified release launcher separately. Web uses a running AudioContext, with browser output muted. Each browser process runs both rendering paths.

Проверки открывают подготовленные данные экспорта в отдельной сборке плеера с тегом `aego_runtime`. Движок получает расчётные интервалы кадров для 30, 60 и 144 FPS. Фактическую скорость, физические устройства и штатный запуск релизной сборки проверяйте отдельно. Браузер использует работающий AudioContext с отключённым выводом на динамики. Оба рендерера проверяются в одном процессе браузера.

## J02. Two players at the airlock / Два игрока у шлюза

Run the same nine routes in English and Russian. First run the headless and nonative checks from J10. Reuse both exports from E10. The tool checks the hashes of the launcher, packages and web resources before loading them.

Пройдите девять маршрутов на русском и английском. Сначала выполните проверки headless и nonative из J10. Используйте обе сборки из E10. Перед загрузкой инструмент сверит хеши плеера, пакетов игры и веб-ресурсов.

```sh
python3 -B tools/ci/story_acceptance.py crew --target host
python3 -B tools/ci/story_acceptance.py crew --target web
```

The probe sends emulated keyboard, pointer and gamepad events to the input system. It changes the language using the on-screen button and tests the handover when the lead controller disconnects. Inspect the saved relay mask and the physical door collision after loading. On a normal crossing the archive must show multiple distinct frames and the localized caption. The mixer must reach Calm and the cart must move in response to D. For Retry, check that the first request failed, the second succeeded and only one reward was paid. Physical device results belong in J09.

Проверка передаёт в систему ввода события эмулированных клавиатуры, указателя и геймпада. Она переключает язык кнопкой на экране и проверяет передачу управления при отключении ведущего. После загрузки сверьте маску ретрансляторов и коллизию двери. При обычном переходе проверьте смену кадров в архивной записи и перевод подписи. Микшер должен перейти к секции Calm, а тележка сдвинуться по нажатию D. В сценарии повтора первый запрос должен завершиться ошибкой, второй успешно, награда выдаётся один раз. Проверку физических устройств фиксируйте в J09.

## J08. Long runs / Длительные проверки

Use the same clean checkout and report directory as J10. Run the three commands in sequence. Select an available GL 3.3 device for the last run. Record the renderer, CPU, audio driver and any emulation alongside the results.

Используйте ту же чистую копию и каталог отчёта, что в J10. Запускайте команды по очереди. Для последней проверки нужен GL 3.3. Запишите модель CPU, рендерер, аудиодрайвер и сведения об эмуляции.

```sh
for mode in profile race stress
do
  python3 -B tools/ci/story_acceptance.py go --mode "$mode" || exit 1
done
```

* **profile** measures the graph and timeline editors. The offline player mixes two music stems and one video voice at 48 kHz in blocks of 512. Each of 20 intervals switches language and seeks in a 620-second clip. The report includes the raw measurements in `events.jsonl` and a `drift.svg` plot of the largest audio/video clock difference in each interval. The dashed line marks one sample. The decoder may queue one picture and start one more. The PCM reader uses a 16,384-frame ring and a 2,048-frame read block. Device latency requires a separate measurement.
* **race** runs the concurrent ownership and cancellation cases with the Go race detector.
* **stress** repeats the editor Play cycle and the pending movie transitions 100 times each. It also measures idle system allocations with and without a dialogue waiting for input.

* **profile** измеряет редакторы графа и монтажной шкалы. Автономный плеер сводит два музыкальных слоя и звук видео при 48 кГц блоками по 512 кадров. Для каждого из 20 интервалов выбирается другая локализация и точка в 620-секундном ролике. Измерения лежат в `events.jsonl`. График `drift.svg` показывает максимальное расхождение часов в каждом интервале. Пунктир отмечает один сэмпл. Разрешены один готовый кадр и один в обработке. Кольцевой буфер PCM вмещает 16 384 кадра, блок чтения содержит 2048 кадров. Задержку устройства измеряют отдельно.
* **race** проверяет совместную работу и отмену с детектором гонок Go.
* **stress** по 100 раз повторяет запуск игры в редакторе и смену состояния ещё загружаемого видео. Дополнительно измеряет выделение памяти в простое и во время ожидания ответа на реплику.

## J10. Evidence for one tree / Подтверждение одного дерева

Run on a clean checkout containing the integrated UI baseline. Keep evidence outside tracked directories. Use one writer per report. The default folder is `.cache/stage15/<12-digit-revision>/` under this checkout. Pass the same absolute `--dir` to every command to store it elsewhere. A rerun creates another attempt and preserves logs. Each successful collection replaces only the selected rows. Validation requires a full clone with the baseline in its history.

Работайте в чистой копии с принятой базой UI и её историей Git. Записывайте отчёт из одного процесса. По умолчанию данные сохраняются в `.cache/stage15/<первые 12 цифр ревизии>/` в текущей копии. Можно указать один и тот же абсолютный путь через `--dir` во всех командах. При повторном запуске сохраняются журналы и предыдущая попытка. Обновляются только выбранные строки.

```sh
python3 -B tools/ci/test_story_acceptance.py
python3 -B tools/ci/story_acceptance.py plan
for mode in headless nonative wasm docs
do
  python3 -B tools/ci/story_acceptance.py go --mode "$mode" || break
done
python3 -B tools/ci/story_acceptance.py verify --partial
```

Use the SDL environment and the independent MJPEG/PCM fixture from `tools/mediaprobe/check.sh` for `go --mode native` with `AEGO_TEST_MOVIE` pointing to the absolute path of `independent.mkv`. Use `go --mode release` with the host and web export toolchains. After `make story-try`, set `AEGO_STORY_DOWNLOADS` to the full path of `.cache/story-try` for `go --mode downloads`. Attach physical observations separately. A virtual gamepad, software GL or dummy audio must be labelled explicitly.

Для `go --mode native` подготовьте SDL и независимый пример MJPEG/PCM из `tools/mediaprobe/check.sh`. Укажите абсолютный путь к `independent.mkv` в `AEGO_TEST_MOVIE`. Для `go --mode release` нужны средства экспорта для текущей системы и браузера. После `make story-try` передайте `go --mode downloads` полный путь к `.cache/story-try` через `AEGO_STORY_DOWNLOADS`. Физические проверки записываются отдельно. Явно отмечайте виртуальные контроллеры, программный GL и заглушку звука.

For a protocol, put a JSON object inside the report folder and use `record --proof PATH`. Its fields are `source_sha`, `tree_id`, `key` (ID/variant/platform/renderer), `command_or_protocol`, `actual` and `artifacts`. Each artifact has a relative `path` and `sha256`. For PASS include `actual.status`, `executed`, `observed`, `environment`, the measured values in `checks` and the applicable device, backend, browser and media details required by `check_protocol`. For FAIL, BLOCKED or RUNNING include status and reason. Leave unstarted rows at NOT_RUN. Review observations against the procedure. Final `verify` requires every row and file. The synthetic unit test checks the reporting code only.

Сохраните протокол в JSON внутри папки отчёта и выполните `record --proof ПУТЬ`. Нужны `source_sha`, `tree_id`, `key` (ID/вариант/платформа/рендерер), `command_or_protocol`, `actual` и `artifacts`. У каждого артефакта укажите относительный `path` и `sha256`. Для PASS в `actual` укажите `status`, `executed`, `observed`, `environment`, измеренные значения из `checks` и сведения об устройстве, браузере и медиа по `check_protocol`. Для FAIL, BLOCKED и RUNNING укажите статус и причину. Незапущенные строки оставьте в NOT_RUN. Сверьте наблюдения со сценарием. Итоговый `verify` требует все строки и файлы. Синтетический тест проверяет только код отчётности.
