---
id: aego/ui
summary: Управление игровым экраном и связь с данными сцены.
---

Попробуйте станцию в [примере UI Root](ref:gameui.UIRoot). Документ, игрок и выход задаются в сцене. Этот скрипт использует список Manifest из examples/ui-coop. Добавьте его к узлу Console, чтобы наполнить список по ключам. После сортировки Sort сохраняется выбранный ключ.

```aes check
package demo

import "aego/ui"

script Equipment {
    var last int
    var installed string

    func Ready() {
        screen := ui.Open(node)
        choices := ui.Find(screen, "Manifest")
        if ui.Valid(choices) {
            ui.Put(choices, "panel", "Control panel")
            ui.Put(choices, "wire", "Cable")
            ui.Sort(choices)
        }
    }

    func OnUICommand(sender string, player int, action string, key string, value float, checked bool, sequence int, tick int) {
        if sequence <= last { return }
        last = sequence
        if action == "move" { installed = key }
    }
}
```

Open возвращает ссылку на настроенный корень. В Find передайте уникальное имя потомка или ID размещения. Проверяйте Valid после закрытия экрана, смены сцены и замены ресурса. Visible использует последнюю завершённую раскладку. Focus принимает номер игрока от 0 до 3. Close делает ссылки этого экрана недействительными.

По умолчанию поля компонентов и скриптов читаются с узла владельца. Attach задаёт другой узел модели. SetText, SetNumber и SetFlag задают типизированные параметры. Передайте в ApplySettings значение true для применения черновика и false для отмены. Поля привязок описаны в разделе [Игровые экраны](ref:game-screens).

Команда содержит ID размещения, игрока, действие, ключ или подтверждённый текст, число, флаг, порядковый номер и фиксированный такт. Для каждого эффекта выберите один обработчик. OnUIAction передаёт действие и игрока. OnUICommand также передаёт значения на момент подтверждения. Номер команды возрастает в пределах мира.
