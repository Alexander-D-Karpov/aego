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

## Условия и время

Условие `visible` скрывает ответ. Условие `enabled` оставляет его на экране и позволяет объяснить запрет через ключ перевода `reason`. Читайте ChoiceReason по тому же индексу, что и ChoiceID. Пустой ключ у показанного ответа означает, что его можно выбрать. Если факт изменился, обновите кнопки при следующем OnDialogue. Старый токен перестаёт действовать. Если доступных ответов нет, граф переходит по `fallback`.

В этом примере игрок может потратить предохранитель, только если он у него есть. Для кнопок подходит общий обработчик из примера выше. Запасная ветвь автоматически ведёт ко второму финалу.

```aetext
dialogue version=1 {
  variables=[{name="station.fuses" type="int" scope="global" default=1}]
  entry id="open" {name="start" next={id="request" to="ask"}}
  choice id="ask" {
    ticks=300 timeout={id="expired" to="off"}
    fallback={id="empty" to="off"}
    option id="yes" {
      text="radio.connect" once=true
      enabled={var="station.fuses" op="ge" value=1}
      reason="radio.noFuse"
      next={id="accept" to="pay"}
    }
    option id="no" {text="radio.ignore" next={id="decline" to="off"}}
  }
  add id="pay" {var="station.fuses" value=-1 next={id="sent" to="on"}}
  end id="on" {result="accept"}
  end id="off" {result="decline"}
}
```

В скрипте этот же факт доступен через `save.GlobalInt("station.fuses", 1)`. У персонального факта первого игрока будет префикс `player.0.`. Переменные разговора сохраняют значения при вызовах. У каждого вызова свои локальные переменные и параметры только для чтения. Целые числа можно преобразовать в числа одинарной точности. При переполнении целого или бесконечной сумме исполнение цепочки остановится до записи фактов.

Ожидание измеряется в фиксированных тиках. В последний тик преимущество у ввода. Узел ожидания события без тайм-аута ждёт до самого события или отмены. Получите ID через Event и передайте Signal номер запуска, токен, игрока и событие. Для переменной `receive` передайте значение через SignalInt, SignalBool, SignalFloat или SignalText. Например, для `event="access" receive="granted"` подходит `dialogue.SignalBool(run, token, player, "access", true)`, если granted — доступная для записи логическая переменная. При устаревшем токене, ошибке типа или другом событии ожидание продолжается. Для проверки маршрутов в Go вызовите `Graph.Explore` с набором фактов, seed и бюджетом состояний. Передайте полученные шаги и соответствующие исходные факты в `Graph.Replay`. Поиск использует изолированное хранилище. Пропущенный при ограниченном поиске путь всё ещё может оказаться достижимым.
