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
