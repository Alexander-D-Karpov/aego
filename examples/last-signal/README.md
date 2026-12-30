# Last Signal

Open `project.aego` in Aego and open `assets/operator.aedialogue` in Assets. Follow the two replies from **Acknowledge**. The first leads to the `accept` command in `scripts/radio/receiver.aes`. The second ends the call.

1. Open the main scene, start Play and click the Game view.
2. Choose **Answer**. Press **Show full line** during typing or wait for the complete sentence. Press **Continue** separately to see the replies. Save while both are visible.
3. Switch between English and Russian. Choose **Not yet** and check that Mira offers to call back.
4. Load the slot and choose **I’ll do it**. Mira confirms the task. The consumed replies disappear.

### Debug a recorded game

Open **Last Signal** and find `save.SetGlobalInt("arrivals", receipt + 1)` in `scripts/radio/receiver.aes`. Click the gutter to set a breakpoint. Open `tests/scenarios/radio-reward.scenario.json` in Code and choose **… → Debug Scenario**. The recording answers the radio call and skips the sequence. When Code returns to the script, inspect `receipt` in Watch. It starts at zero. Step over the write, then continue. The test checks for one arrival and twelve coins at tick 400.

With no active breakpoint, the debugger stops at the first script statement. **… → Stop Scenario** ends the run. The game uses a snapshot of the open files and temporary save slots. Start a new run to test an edit made during a stop.

To try the other ending, move the breakpoint to `sequence.Choose(film, sequence.Token(film), "seal")` and run `tests/scenarios/radio-sealed.scenario.json`. The gate stays closed. At tick 400 the status is `Sealed`, with seven coins and no reward.

From the repository root, run `go test ./tests/storyreplay -run '^TestAirlockIncident$' -v` to trace a duplicate payment in a temporary copy. The test steps over a wait in the payment coroutine and replays the same report after restoring the original script. Run `make web-airlock-check` to verify that both saves survive a chapter update and an interrupted download in Chromium and Firefox.

## Mira’s portrait

Answer the call. Mira looks worried, then listens while you decide. In **Call Mira**, ask about the relay location and compare her expression with **What happened?** The portrait disappears at the end of the call. The original four expressions in `assets/mira.png` were generated with OpenAI's built-in image generator for this example. The sheet is included under the example license. The neutral portrait uses `assets/listen.aeanim`. Its two root sprite frames show a short blink. Reduced motion keeps the static image.

## Listen to the operator

Switch languages while Mira is speaking. The language button updates your game settings, so loading a save keeps your current language. The line updates and **Replay** shows the language of the original recording. Press **Replay** to hear the current translation. Open **Recordings** in the operator graph to inspect the takes or audition an interval in **Subtitles**.

The eight WAV files in `assets/voice` contain original dialogue from `assets/radio.aeloc`. They were synthesized offline with [eSpeak NG 1.52.0](https://github.com/espeak-ng/espeak-ng/tree/1.52.0) using the built-in en-us and ru formant voices. The WAV recordings are provided under the same license as this example. To regenerate them in an engine checkout, run `python3 tools/mediaprobe/last_signal_voice.py`. Players need only the prepared clips.

Choose **Not yet**, then open **Log**. Read your answer and Mira’s request. Scroll with the arrow keys or mouse wheel. Press Escape or **Close** to return to the same prompt. Switch languages to reread the text. **Call back** starts a fresh conversation.

## View the station recording

Press **Save** as the station image appears below the header. Wait for the lights to go out, then choose **Load**. The recording and Mira’s caption resume from the saved position. Skip to the platform and check that the reward was paid once.

Open both relays and choose **Open**. From 2.5 to 5.5 seconds the station camera shows a solar flare and the two relay banks going dark. Mira’s report uses the current language. The order to unlock the gate has already run. Skipping the recording preserves the reward.

Double-click `assets/archive.en.mkv` or `assets/archive.ru.mkv` to step through the 72 frames or change the poster. In `airlock.aesequence`, **Security** targets the **Feed** image on the receiver. **Log** uses the same interval. **Report** plays the localized voice on the radio bus. **Blackout** mutes the embedded voice so you hear Mira only once. Solo **Beacon** and select **Chime** to see the music fade under her line. Both MKV files contain original artwork generated in Go and the matching storm take from `assets/voice`. They share this example’s license. Run `go run ./tools/mediaprobe/archive` from the repository root to rebuild both files.

## Export the airlock shot

Open `scenes/main.aescene`, stop Play, then open `assets/airlock.aesequence`. Choose **Export range**. For a quick test enter `480x270` and `4` FPS. Keep **Sequence shots**, captions and audio enabled. Leave HUD excluded.

| Role | Scene path |
| --- | --- |
| Handle | `/Airlock/Handle` |
| Operator | `/Airlock/Operator` |
| Bridge | `/Airlock` |
| HUD | `/Receiver` |
| Console | `/Airlock/Handle` |

For **question** choose `open`. Include the prepared request **enter**, enter `7` for **coins** and `0` for **rewardCount**. Under **Enable node** set **gateOpen** to `!/Airlock/Door`. Leave the other initial values and node conditions empty. Click **Apply**. Watch the lever tilt, then look for the station footage and the bright opening at the end. Change **question** to `seal` and export again. The door stays closed. A missing answer stops export before it creates a file.

The project enables recording in **Project Settings → Window**. In the web build, open the camera button and click **Record**. Use **Finish**, then **Save WEBM** to download. On desktop, run the exported executable with `--record airlock.mkv --record-seconds 30` to record 30 seconds of live gameplay. Use a fresh filename each time.

## Set the reading pace

In the first conversation, press **Enter** or **A** on a gamepad to confirm the focused option. The prompt follows the last device you used and your `UISubmit` binding. You can also click or tap the buttons directly.

While a line appears, **Show full line** reveals the rest immediately. A separate **Continue** command advances the conversation. **Manual** switches to **Auto**, which advances finished lines and always stops at a choice. Opening **Log** blocks automatic continuation until the dialog closes. After you accept the job, switch on a relay and open **Log** again. Your reply and Mira's request are still there, including after a save and reload.

Select **Reading** and open **Accessibility** to change dialogue speed, the reading pause or automatic advance. Set the speed to zero for instant text. These settings belong to the player profile. Change `MinLineMs` on the Receiver script to vary the minimum window for the example's recordings. It defaults to four seconds. Replaying a take restarts this window. The caller waits for both the window and the pause after full reveal. Input recording stores the actual tick of each continuation, independently of the audio driver.

## Listen for the relay

Open `assets/music/station.aedata` to audition the score. Restore one relay to bring up the synchronized beacon. Opening the airlock starts the alarm. The reward queues a calmer section on the bar, even if you skip the scene. All four loops were synthesized for this example at 120 BPM in 4/4. Each mono WAV contains two bars at 48 kHz.

## Night watch

After opening the airlock, choose **Night watch** on the platform. Mira counted two lights. Select **Back to the platform** to leave the recording or **Keep listening** to hear her reply. Return to the platform, save and load. **Listen again** replays the recording without changing the reward.

If a save contains an unfinished **Night watch** conversation, loading it resumes at the current line. If your build lacks this chapter, install the edition that includes it and retry. The base game keeps the original save intact.

To try a small update, export a Release with **Packages by level**. Open the scene in `scenes/night-watch.aescene`. In Code, place the cursor on the `Log` declaration in `scripts/radio/watch.aes` and choose **… → Show Asset in Build Report**. The dialogue belongs to the optional scene. In the dialogue editor, change the text key of **The reply** from `radio.watchReply` to `radio.watchReplyAlt` and save. Export again to a different folder. Run `aego content diff build1/data build2/data` using the two data folders. The dialogue is the only changed asset. Install the new version and listen for the night train.

## Restore power

Switch on **Relay A** twice. The counter stays at **1 / 2**. Choose **Call Mira**. **Open airlock** is disabled until both relays are on. Ask **What happened?** and continue. That question disappears. **Where?** stays available.

Return to work and save. Use **Test outage** and **Restart repair** to reset the circuit, then load to recover the first relay. Turn on B and call Mira again. During the short approach shot, choose **Skip scene** or wait for the question. Both paths pause with the airlock still closed. The opening sequence starts only after you answer. **Keep sealed** ends the mission with 7 coins. **Open airlock** switches to the airlock camera. The lever moves and the door opens two seconds into the eight-second sequence. Press **Stop** after the door opens, then **Continue** to resume the repair. You can also save and load during playback.

**Skip scene** applies the remaining actions and waits for the east platform to load. The crew receives five coins at six seconds, once per attempt. Move the cart with A and D or the left stick, save, load and call Mira from the platform. The balance stays at 12.

For **Local co-op** pair a keyboard or touch screen with a gamepad. Before anyone is ready, tap once to join the first seat and again to confirm. Reclaiming a reserved seat takes an extra tap. Join and confirm with Enter and Space or Start and A. Use A and B on the keyboard or X and Y on the pad. The relays, mission and coins belong to the crew. The radio operator decides for the crew. Disconnect the operator’s gamepad at the decision and confirm with the remaining player.

To adjust the reward in Play, edit the `pay` marker in `assets/airlock.aesequence`. To test the equivalent condition in the dialogue editor, open `assets/relays.aedialogue` and try the `finish` entry in the route tester with `status=Opening`, `gateOpen=true` and `rewardCount=0`. Set the count to 1 and repeat. The guard routes the claim to **No change**. **A offline?** and **B offline?** control which signals count. Change the tests there to require a particular activation order.

The **Save** button writes the project's `receiver` slot. The automated scenarios use separate in-memory slots. From the repository root run `aego test examples/last-signal` to replay the six scenarios with the game UI driver.

# Последний сигнал

Откройте `project.aego` в Aego. В панели ресурсов откройте `assets/operator.aedialogue`. Проследите две ветки от узла **Acknowledge**. Первая вызывает команду `accept` в `scripts/radio/receiver.aes`. Вторая завершает разговор.

1. Откройте главную сцену, запустите игру и щёлкните в окне игры.
2. Выберите **Ответить**. Во время печати нажмите **Показать целиком** или дождитесь полной фразы. Отдельно нажмите **Дальше**, чтобы увидеть варианты. Сохранитесь, пока видны оба ответа.
3. Переключите язык на английский и обратно. Нажмите **Позже** и проверьте, что можно вызвать Миру снова.
4. Загрузите сохранение и выберите **Беру на себя**. Мира подтвердит задание. Кнопки ответа исчезнут.

### Отладка записи

В `scripts/radio/receiver.aes` найдите `save.SetGlobalInt("arrivals", receipt + 1)` и щёлкните слева от строки. Откройте `tests/scenarios/radio-reward.scenario.json` и выберите **… → Отладить сценарий**. Когда выполнение остановится, проверьте `receipt` в окне наблюдения. До записи значение равно нулю. Выполните шаг с обходом и продолжите игру. На такте 400 сценарий проверит, что игрок прибыл один раз и у него 12 монет.

Для другой концовки перенесите точку останова на `sequence.Choose(film, sequence.Token(film), "seal")` и запустите `tests/scenarios/radio-sealed.scenario.json`. Шлюз останется закрытым. На такте 400 статус будет `Sealed`, у игрока останется 7 монет без награды.

Если нет активных точек останова, отладчик остановится на первом операторе. Чтобы проверить правку, выберите **… → Остановить сценарий** и запустите запись заново. Для каждого запуска редактор создаёт снимок открытых файлов и временные слоты сохранений.

Из корня репозитория запустите `go test ./tests/storyreplay -run '^TestAirlockIncident$' -v`. Тест воспроизведёт двойную выплату во временной копии, пройдёт шаг через ожидание в корутине и повторит запись после восстановления скрипта. Команда `make web-airlock-check` проверит оба сохранения после обновления главы и обрыва загрузки в Chromium и Firefox.

## Портрет Миры

Ответьте на вызов. У Миры тревожное выражение лица. Когда появятся ответы, она будет слушать. Позвоните Мире снова, спросите о расположении ретрансляторов и сравните её реакцию с ответом на вопрос о происшествии. При завершении разговора портрет исчезнет. Четыре выражения лица в `assets/mira.png` созданы для этого примера встроенным генератором изображений OpenAI. На атлас распространяется лицензия примера. Клип `assets/listen.aeanim` чередует два кадра нейтрального портрета для моргания. При снижении движения изображение остаётся неподвижным.

## Голос оператора

Смените язык, пока Мира говорит. Кнопка меняет язык в настройках игры. При загрузке сохранения остаётся текущий язык. Текст обновится, а кнопка **Ещё раз** покажет язык начатой записи. Нажмите её, чтобы услышать текущий перевод. На вкладке **Озвучка** графа оператора можно выбрать дубль, а в **Субтитрах** прослушать фрагмент записи.

Восемь WAV в `assets/voice` содержат оригинальные реплики из `assets/radio.aeloc`. Для синтеза использованы встроенные формантные голоса en-us и ru программы [eSpeak NG 1.52.0](https://github.com/espeak-ng/espeak-ng/tree/1.52.0). Записи распространяются на условиях лицензии примера. Для пересборки из репозитория движка выполните `python3 tools/mediaprobe/last_signal_voice.py`. Игра использует готовые клипы.

Выберите **Позже**, затем откройте **Историю**. Перечитайте свой ответ и просьбу Миры. Прокручивайте список стрелками или колёсиком мыши. Нажмите Escape или **Закрыть**, чтобы вернуться к тому же вопросу. Смените язык для просмотра перевода. Повторный вызов начинает новую историю.

## Запись с камеры станции

Нажмите «Сохранить», как только под заголовком появится станция. Дождитесь отключения света и нажмите «Загрузить». Видео и субтитры Миры продолжатся с сохранённой позиции. Пропустите оставшуюся часть сцены и проверьте, что награда начислена один раз.

Включите оба ретранслятора и выберите «Открыть». С 2,5 до 5,5 секунды на записи видна солнечная вспышка. По очереди гаснут две группы огней. Мира объясняет причину аварии на выбранном языке. К началу записи шлюз уже разблокирован. При пропуске награда сохраняется.

Дважды щёлкните по `assets/archive.ru.mkv` или `assets/archive.en.mkv`, чтобы пролистать 72 кадра или выбрать афишу. В `airlock.aesequence` дорожка **Security** выводит видео на элемент **Feed** приёмника. У дорожки титров **Log** те же границы. Дорожка **Report** воспроизводит голос Миры на выбранном языке через шину `radio`. У клипа **Blackout** выключен встроенный звук, чтобы реплика звучала один раз. Оставьте **Beacon** в режиме соло и выберите **Chime**, чтобы увидеть, как меняется громкость музыки во время реплики. Рисунок создан программно на Go. В звуковую дорожку вошла соответствующая реплика из `assets/voice`. Лицензия примера распространяется на обе записи. Команда `go run ./tools/mediaprobe/archive` из корня репозитория пересоберёт оба файла.

## Экспорт сцены шлюза

Откройте `scenes/main.aescene`, остановите игру и откройте `assets/airlock.aesequence`. Выберите **Экспорт диапазона**. Для быстрой проверки задайте `480x270` и `4` кадра в секунду. Оставьте режим **Кадры последовательности**, звук и субтитры включёнными. Оставьте HUD выключенным.

| Роль | Путь к узлу |
| --- | --- |
| Handle | `/Airlock/Handle` |
| Operator | `/Airlock/Operator` |
| Bridge | `/Airlock` |
| HUD | `/Receiver` |
| Console | `/Airlock/Handle` |

Для **question** выберите `open`. Включите подготовленный запрос **enter**. Укажите начальные значения `7` для **coins** и `0` для **rewardCount**. В группе **Включить узел** укажите для **gateOpen** путь `!/Airlock/Door`. Остальные начальные значения и условия видимости оставьте пустыми. Нажмите **Применить**. Рычаг повернётся, появится запись с камеры, а в конце станет виден освещённый проём. Повторите с ответом `seal`. Дверь останется закрытой. Без ответа экспорт остановится до создания файла.

В примере разрешена запись в настройках окна проекта. В браузере нажмите на значок камеры, затем **Записать**. Выберите **Завершить** и **Сохранить WEBM**. На компьютере запустите собранную игру с аргументами `--record airlock.mkv --record-seconds 30`, чтобы записать 30 секунд игры. Каждый раз указывайте новое имя файла.

## Настройка чтения

В первом разговоре подтвердите выделенный вариант клавишей **Enter** или кнопкой **A** на геймпаде. Подсказка учитывает последнее устройство ввода и назначение `UISubmit`. Кнопки также доступны мышью и касанием.

Пока строка печатается, нажмите **Показать целиком**. Для перехода нажмите **Дальше** отдельно. Нажмите **Вручную**, чтобы перейти в режим **Авто**. Реплики продолжатся после паузы. На вопрос всегда отвечает игрок. Открытое окно **История** блокирует автоматическое продолжение. Примите задание, включите реле и откройте **Историю** снова. Ваш ответ и просьба Миры сохраняются и после загрузки игры.

Нажмите **Чтение** и откройте настройки доступности. В профиле игрока сохраняются скорость печати, пауза для чтения и автопереход. Укажите нулевую скорость для мгновенного показа. Параметр `MinLineMs` скрипта Receiver задаёт минимальное время для записи. В примере это четыре секунды. При повторном прослушивании отсчёт начинается заново. Скрипт ждёт и окончания этого окна, и завершения паузы после раскрытия текста. В записи ввода сохраняется фактический такт перехода независимо от аудиодрайвера.

## Услышать сигнал реле

Откройте `assets/music/station.aedata`, чтобы прослушать музыку. Починка первого реле добавит синхронную дорожку маяка. Открытие шлюза включит тревогу. После награды спокойная секция вступит на границе такта, в том числе при пропуске сцены. Четыре петли синтезированы специально для примера при 120 BPM, размер 4/4. В каждом монофайле WAV два такта при 48 кГц.

## Ночная вахта

Откройте шлюз и выберите «Ночная вахта» на платформе. Мира заметила два огня. Вернитесь на платформу сразу или дослушайте запись. Сохраните игру и загрузите её. Кнопка «Слушать снова» повторит запись. Награду за шлюз вы получите только один раз.

Если игра сохранена посреди разговора в «Ночной вахте», после загрузки он продолжится с той же реплики. Если в сборке нет этой главы, установите версию с главой и повторите загрузку. Базовая игра оставит сохранение без изменений.

Для небольшого обновления экспортируйте Release с настройкой «Пакеты по уровням». Откройте сцену `scenes/night-watch.aescene`. В редакторе кода поставьте курсор на объявление `Log` в `scripts/radio/watch.aes` и выберите «… → Показать ресурс в отчёте о сборке». Диалог входит в пакет дополнительной сцены. В редакторе диалога замените ключ текста реплики **The reply** с `radio.watchReply` на `radio.watchReplyAlt` и сохраните. Экспортируйте игру в другую папку. Выполните `aego content diff build1/data build2/data`, подставив пути к двум папкам данных. Изменится только диалог. Установите обновление и послушайте, что Мира расскажет о ночном поезде.

## Восстановление питания

Дважды нажмите **Узел A**. Счётчик останется на **1 / 2**. Нажмите **Связь**. До включения обоих узлов ответ **Открыть шлюз** недоступен. Спросите **Что случилось?** и продолжите. Этот вопрос исчезнет, а **Где узлы?** можно задавать повторно.

Вернитесь к работе и сохранитесь. Нажмите **Сбой сети**, затем **Начать заново**. Оба узла отключатся. Загрузите сохранение, чтобы вернуть первый узел. Включите B и вызовите Миру. Пропустите вступление или досмотрите его до конца. Игра дождётся ответа, пока шлюз закрыт. Ответ **Не открывать** завершает задание с 7 монетами. Ответ **Открыть шлюз** переключает камеру на дверь. Рычаг поворачивается, через две секунды дверь открывается. Нажмите **Стоп** после открытия двери, затем **Продолжить**. Во время воспроизведения можно сохраниться и загрузить игру.

Кнопка **Пропустить** применяет оставшиеся действия и ждёт загрузки восточной платформы. На шестой секунде команда получает пять монет один раз за попытку. Подвигайте вагонетку клавишами A и D или левым стиком, сохранитесь, загрузите игру и вызовите Миру с платформы. Баланс останется равным 12.

Для режима **Играть вдвоём** используйте клавиатуру или сенсорный экран вместе с геймпадом. До подтверждения готовности можно занять первое место касанием. Коснитесь экрана снова для подтверждения. Если место зарезервировано, потребуется дополнительное касание. Войдите в игру и подтвердите готовность через Enter и Пробел либо Start и A. Включайте узлы кнопками A и B на клавиатуре либо X и Y на геймпаде. Питание, задание и монеты общие. За команду отвечает игрок у рации. Если отключить его геймпад во время выбора, ответит оставшийся игрок.

Чтобы изменить награду в игре, укажите сумму в маркере `pay` файла `assets/airlock.aesequence`. Для проверки условия в редакторе диалогов откройте `assets/relays.aedialogue`. Проверьте вход `finish` в тестовом режиме с `status=Opening`, `gateOpen=true` и `rewardCount=0`. Поставьте счётчик в 1 и повторите. Условие направит повторную заявку к **No change**. Правила зачёта сигналов находятся в **A offline?** и **B offline?**. Измените эти условия, чтобы задать порядок включения узлов.

Кнопка **Сохранить** записывает слот `receiver` этого проекта. Автоматические сценарии используют отдельные слоты в памяти. Для проверки шести сценариев через игровой интерфейс выполните `aego test examples/last-signal` из корня репозитория.

## Yard radio / Радиосвязь на станции

Open `scenes/yard.aescene` and play the current scene with subtitles enabled. Hold Left or Right or use the left stick during the opening six seconds. The radio message follows the cart and the caption stays at the bottom. Edit the notice in `assets/cart.aeui` and the lower caption frame in `assets/subtitles.aeui`. The main project still starts at the receiver.

Откройте `scenes/yard.aescene` и запустите текущую сцену с включёнными субтитрами. В первые шесть секунд удерживайте стрелку влево или вправо либо отклоните левый стик. Реплика перемещается вместе с тележкой, а субтитры остаются внизу. Уведомление редактируется в `assets/cart.aeui`, нижняя область субтитров в `assets/subtitles.aeui`. При запуске всего проекта первым открывается приёмник.
