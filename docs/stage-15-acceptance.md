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
