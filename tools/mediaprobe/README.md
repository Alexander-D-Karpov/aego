# Movie interoperability probe

Run `SDL_VIDEODRIVER=offscreen LIBGL_ALWAYS_SOFTWARE=1 bash tools/mediaprobe/check.sh` from a prepared Linux checkout with SDL, a GL 3.3 context, the web test dependencies, Chromium, Playwright Firefox, FFmpeg and ffprobe. The test prints a fresh output directory under `.cache`. It runs on loopback. No microphone or desktop capture is involved.

The generated one-second fixture is 160 by 90 pixels at 30 fps with stereo PCM at 48 kHz. It has one impulse at frame 4800 in each channel. The Go path checks reverse seeks and writes a new finite Matroska segment. FFmpeg independently reads the resulting streams. The native test also checks the GPU texture and software mixer. The Web probe loads the same bytes in both browsers and compares the output with native. Its separate WebCodecs and MediaRecorder measurements depend on browser capabilities. The audio check observes samples before the output device.

# Проверка совместимости видео

Из корня подготовленной сборки Linux запустите `SDL_VIDEODRIVER=offscreen LIBGL_ALWAYS_SOFTWARE=1 bash tools/mediaprobe/check.sh`. Понадобятся SDL, контекст GL 3.3, зависимости веб-тестов, Chromium, Firefox для Playwright, FFmpeg и ffprobe. Путь к новому каталогу результатов в `.cache` появится в начале вывода. Веб-сервер доступен только локально. Микрофон и рабочий стол не записываются.

В секундном ролике 30 кадров размером 160 на 90 пикселей. В каждом канале стереодорожки PCM с частотой 48 кГц есть импульс на сэмпле 4800. Программа на Go проверяет переходы по кадрам в обратном порядке и создаёт новый файл Matroska. Его независимо читает FFmpeg. В нативном тесте дополнительно проверяются текстура и микшер. В обоих браузерах тот же исходный ролик проходит через Go/WASM, а результат сверяется с нативным файлом. Возможности WebCodecs и MediaRecorder измеряются отдельно. Звук проверяется до передачи устройству вывода.
