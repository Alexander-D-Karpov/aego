# Web performance / Производительность веб-версии

## Measurements to repeat / Что измерить

| Check / Проверка | Target / Цель | Previous observation / Прошлое измерение |
| --- | --- | --- |
| Chromium, SwiftShader, 30 FPS cap | 26–32 FPS | Linux 11.3 FPS, Windows 20.7–22.0 FPS |
| Keyframe capture / Запись ключевого кадра | ≤ 1 ms | Measure on the release build / Измерить на релизной сборке |
| Draw calls per frame / Вызовы отрисовки за кадр | Profile lighting, particles and PostFX / Измерить вклад освещения, частиц и PostFX | Median 3.307 → 18.985 |
| WebGL calls per frame / Вызовы WebGL за кадр | Compare the same scene / Сравнить на одной сцене | Median 52.487 → 250.555 |

## Interpretation / Интерпретация

- Keep the scene, resolution, shadows, PixelSnap and quality settings fixed. Record the renderer, hardware and build ID. Compare software and hardware results separately.
  Сохраните сцену, разрешение, тени, PixelSnap и настройки качества. Запишите рендерер, оборудование и ID сборки. Разделяйте результаты программного и аппаратного рендеринга.
- Direct `make web-smoke` enforces the FPS range. In `make ci`, a low FPS warning applies only to confirmed SwiftShader. A Firefox visibility setup timeout leaves hide/resume unverified.
  Прямой запуск `make web-smoke` проверяет диапазон FPS. В `make ci` низкий FPS допускает предупреждение только при подтверждённом SwiftShader. Тайм-аут подготовки Firefox оставляет скрытие и возврат вкладки непроверенными.
- Compare allocation counts only within the same baseline version. The current probe uses `runtime.ReadMemStats`, which pauses the runtime. Keep the zero unexpected allocations limit and the 24-byte tolerance.
  Сравнивайте аллокации в пределах одной версии эталона. Текущий замер через `runtime.ReadMemStats` приостанавливает выполнение. Сохраняйте лимит в ноль непредусмотренных аллокаций и допуск 24 байта.
