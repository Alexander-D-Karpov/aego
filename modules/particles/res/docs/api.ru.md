---
id: aego/particles
summary: Включает и выключает декоративные частицы в текущем PlayWorld.
---

Сравните один и тот же маршрут с частицами и без них.

Вызовите `particles.PreviewReducedMotion(true)`, чтобы проверить режим Hide или Reduce в текущем мире. Значение false возвращает пользовательскую настройку. Предпросмотр действует до уничтожения мира.

## Example

```aes check
package demo

import "aego/particles"

script Effects {
    func Ready() {
        particles.SetEnabled(true)
    }
}
```
