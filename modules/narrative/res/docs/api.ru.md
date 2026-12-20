---
id: aego/dialogue
summary: Предложите игроку выбор и обработайте ответ.
---

Создайте граф диалога в **Ресурсах**. В начальном графе два ответа, `yes` и `no`. Перетаскивайте узлы мышью, меняйте масштаб колёсиком и перемещайте граф средней кнопкой. Положение узлов не влияет на порядок ответов.

1. Добавьте три кнопки на [игровой экран](ref:game-screens).
2. Назначьте им действия `talk`, `yes` и `no`.
3. Добавьте этот скрипт на узел с корнем интерфейса.
4. Укажите граф в поле **Graph**.
5. Запустите игру, нажмите первую кнопку и выберите ответ.

```aes check
package demo

import "aego/dialogue"

script Radio {
    @export var Graph AssetRef<Dialogue>
    @persist var session int
    @persist var accepted bool
    var offer int

    func OnUIAction(action string, player int) {
        if action == "talk" && session == 0 {
            session = dialogue.Start(Graph, "start", player)
            return
        }
        if action == "yes" || action == "no" {
            dialogue.Choose(session, offer, player, action)
        }
    }

    func OnDialogue(run int, token int, phase string, point string) {
        if run != session || token != dialogue.Token(run) { return }
        if phase == "choice" { offer = token }
        if phase == "end" { accepted = dialogue.Result(run) == "accept" }
    }
}
```

Первый ответ меняет `accepted` на true. После второго ответа остаётся false. Перезапустите игру, чтобы попробовать другую ветку.

## Ответы

Функция Start принимает имя точки входа и номер локального игрока от 0 до 3. Храните полученный ID запуска на узле, который начал разговор. Обработчик OnDialogue получает новый токен для каждого вопроса. Храните его вместе с кнопками, чтобы запоздалое нажатие не выбрало ответ на следующий вопрос.

Проверяйте текущий шаг через Phase. Для реплики переведите ключ из Text через [ui.Translate](ref:aego/ui) и вызовите Advance для продолжения. Для выбора узнайте число ответов через Count и прочитайте ChoiceID и ChoiceText для каждого индекса с нуля. Передайте в Choose ID ответа и номер ответившего игрока.

## Команды и сохранения

Узел действия вызывает OnDialogueCommand с ID запуска, токеном, командой и аргументом. Один раз вызовите Resolve с true при успехе или с false для перехода к ветке ошибки. Функция Cancel закрывает диалог без выполнения ожидающей команды.

Используйте [сохранения игры](ref:aego/save) для продолжения разговора. Пометьте ID запуска атрибутом `@persist`. После загрузки вопрос получает новый токен. Если вы измените команду или цель перехода, прежнее сохранение может стать несовместимым.
