# Station relay / Реле станции

Run `go test ./tests/integration -run '^TestDialogueProjectSDK$'` from the repository root. The test registers this Go extension in a temporary project and loads the dialogue and receiver together. Compare the disconnected and powered preview paths with Play. A charged relay turns the switch once. A second response with the same token has no effect. The waiting coroutine reads the result after completion.

Из корня репозитория выполните `go test ./tests/integration -run '^TestDialogueProjectSDK$'`. Тест подключает расширение на Go во временном проекте и загружает диалог вместе со скриптом приёмника. Сравните ветки предпросмотра с отключённым и заряженным реле с запуском в Play. Заряженное реле поворачивает переключатель один раз. Повторный ответ с тем же токеном ничего не меняет. Корутина получает результат после завершения разговора.

## Screening / Показ

Run `go test ./tests/integration -run '^TestDialogueScreening$'`. Player 0 launches the movie from a dialogue action. The linked marker asks player 1 to confirm. The test covers both a reply and cancellation, using the three screening files in a temporary project.

Команда `go test ./tests/integration -run '^TestDialogueScreening$'` запускает три файла screening во временном проекте. Игрок 0 включает фильм из действия графа. Маркер ждёт подтверждения игрока 1. Тест проверяет ответ и отмену.
