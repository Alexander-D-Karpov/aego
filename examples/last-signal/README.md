# Last Signal

Open `project.aego` in Aego and open `assets/operator.aedialogue` in Assets. Follow the two replies from **Acknowledge**. The first leads to the `accept` command in `scripts/radio/receiver.aes`. The second ends the call.

1. Open the main scene, start Play and click the Game view.
2. Choose **Answer**, then **Continue**. Save while the replies are visible.
3. Switch between English and Russian. Choose **Not yet** and check that Mira offers to call back.
4. Load the slot and choose **I’ll do it**. Mira confirms the task. The consumed replies disappear.

The **Save** button writes the project's `receiver` slot. The automated scenarios use separate in-memory slots. From the repository root run `aego test examples/last-signal` to replay the three paths with the game UI driver.

# Последний сигнал

Откройте `project.aego` в Aego. В панели ресурсов откройте `assets/operator.aedialogue`. Проследите две ветки от узла **Acknowledge**. Первая вызывает команду `accept` в `scripts/radio/receiver.aes`. Вторая завершает разговор.

1. Откройте главную сцену, запустите игру и щёлкните в окне игры.
2. Выберите **Ответить**, затем **Дальше**. Сохранитесь, пока видны оба ответа.
3. Переключите язык на английский и обратно. Нажмите **Позже** и проверьте, что можно вызвать Миру снова.
4. Загрузите сохранение и выберите **Беру на себя**. Мира подтвердит задание. Кнопки ответа исчезнут.

Кнопка **Сохранить** записывает слот `receiver` этого проекта. Автоматические сценарии используют отдельные слоты в памяти. Для проверки трёх маршрутов через игровой интерфейс выполните `aego test examples/last-signal` из корня репозитория.
