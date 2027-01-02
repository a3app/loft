# loft · фирменный стиль

[English](README.md) · **Русский** · [中文](README_zh.md)

Сборка и запуск: [docs/guide_ru.md](../guide_ru.md). Протокол: [docs/protocol_ru.md](../protocol_ru.md).

В основе знака — буква L с крышей и окном. Когда соединение установлено, в окне загорается свет.

Для статичного знака и иконок в трее используем сплошную заливку. Лёгкое свечение окна допускается на иконке приложения и в анимациях.

## Палитра

| Токен | Hex | Где |
|-------|-----|-----|
| Ink | `#1A1714` | фон значка приложения, знак на светлом фоне |
| Stone | `#B7A99A` | буква L на тёмной иконке |
| Copper | `#C67B3A` | коробка установщика Windows |
| Lamp | `#E8B84A` | окно при активном подключении |
| Lamp hi | `#F3D27A` | блик окна на иконке приложения |
| Snow | `#F3EDE4` | знак и значок области уведомлений на тёмном фоне |
| Paper | `#E8DFD2` | поля, превью |
| Mute | `#8A7E72` | подписи |

## Шрифт

Avenir Next — гуманистический гротеск, разработанный Адрианом Фрутигером и Акирой Кобаяси (Linotype, 2004). Круглая строчная «o» повторяет форму окна в знаке.

| Роль | Начертание | Правило |
|------|------------|---------|
| Надпись и композиция логотипа | Demi 600 | строчные `loft`, трекинг −0.04em |
| Слоган | Regular 400 | *Loft Overlay For TLS*, каждое слово с прописной буквы, трекинг −0.02em |
| Заголовки UI | Demi 600 | с прописной буквы, трекинг −0.02em |
| Кнопки, вкладки | Medium 500 | строчные и прописные буквы по правилам языка, кроме коротких статусов |
| Текст, документация | Regular 400 | межстрочный интервал 1,45 |
| Код, ключи `lt_…` | SF Mono / Menlo / Consolas | никогда не Avenir |

Ultra Light, Heavy и курсив в композиции логотипа не использовать.

Стек: `"Avenir Next", Avenir, "Helvetica Neue", "Segoe UI", ui-sans-serif, system-ui, sans-serif`.

В macOS шрифт Avenir Next входит в стандартный набор и поддерживает кириллицу. Чтобы надпись выглядела так же в Windows, установите шрифт или переведите текст в кривые SVG.

## Анимации

[Открыть галерею](https://a3app.github.io/loft/brand/animations/?lang=ru) можно и локально через [animations/index.html](animations/index.html). Каждый SVG работает самостоятельно. Если в системе включено уменьшение движения, сразу виден готовый знак.

- **[Короткие линии](animations/short-lines.svg)** — анимация загрузки панели. Цикл длится 2,58 секунды. Панель открывается сразу по готовности, даже в середине цикла.
- Ещё четыре эскиза — [Одним штрихом](animations/one-stroke.svg), [Архитектурный штрих](animations/blueprint.svg), [Контакт](animations/contact.svg) и [Один байт](animations/one-byte.svg).

## Файлы

| Файл | Назначение |
|------|------------|
| `svg/loft-mark.svg` | протокол, сайт |
| `svg/loft-lockup.svg` | знак + слово *loft* |
| `svg/loft-lockup-readme.svg` / `png/loft-lockup-readme.png` | README: кадрированная версия логотипа для социальных сетей + *Loft Overlay For TLS* |
| `png/type-specimen.png` | таблица шрифта |
| `svg/loft-og.svg` / `png/github-social-preview.png` | GitHub social preview 1280×640. Settings → General → Social preview |
| `png/a3-github-avatar.png` | аватар профиля GitHub для a3app (A³, 2048×2048). Settings → Profile picture |
| `svg/a3-mark.svg` | авторский знак A³, текст набран шрифтом Avenir Next |
| `svg/a3-heart.svg` | пиксельное сердце 7×6, лампа loft |
| `svg/a3-colophon.svg` | `Made with love` + сердце + `by A³` |
| `png/a3-colophon.png` | эскиз подписи в окне «О программе» |
| `svg/loft-icon.svg` | иконка приложения (тёмная) |
| `svg/loft-icon-light.svg` | иконка на светлом |
| `svg/loft-favicon.svg` | 32px |
| `svg/loft-menubar-template.svg` | шаблон macOS `NSStatusItem` |
| `app/loft.icns` | пакет приложения для macOS |
| `windows/loft.ico` | приложение Windows: `loft.exe`, установщик, ярлыки. 16–256 px, 16 из пиксельной сетки |
| `windows/loft-setup.ico` | установщик `loft-windows-*-setup.exe`: медная коробка, на лицевой стороне знак со светящимся окном |
| `windows/loft-service.ico` | служба `loft-service.exe`: иконка приложения + шестерёнка цвета Lamp на круглом значке Ink |
| `windows/loft-core.ico` | `loft-core.exe`: иконка приложения + стрелки ⇄ цвета Lamp на круглом значке Ink |
| `windows/loft-file.ico` | файлы `.loft` в Проводнике: бумажный лист со светящимся окном |
| `windows/loft-tray{,-off,-err}.ico` | значки области уведомлений Windows: подключено, отключено, ошибка (окно `#E24B4B`) |
| `windows/loft-tray-light{,-off,-err}.ico` | то же с силуэтом цвета Ink для светлой панели задач |
| `windows/store/` | ресурсы MSIX: `Square44x44Logo` (targetsize + unplated), `Square71x71`, `Square150x150`, `Wide310x150`, `Square310x310`, `StoreLogo`, `SplashScreen`, масштаб 100–400 |
| `tray/loft-tray-16.png` | область уведомлений Windows, подключено |
| `tray/loft-tray-off-16.png` | область уведомлений Windows, отключено |
| `tray/loft-tray{,-light}{,-off,-err}-{16,20,24,32}.png` | все состояния трея для 100 / 125 / 150 / 200 %, их читает `tray.c` |
| `menubar/loftTemplate.png` (`@2x` `@3x`) | строка меню macOS, подключено |
| `menubar/loftTemplate-off-*.png` | строка меню macOS, отключено |

## Правила

1. Крыша закрывает только вертикальный штрих буквы L. Горизонтальный штрих выступает вправо.
2. При размере ≤16px используется сетка `PIX16` из `generate.py`. Не уменьшать с 1024.
3. Для строки меню macOS используется чёрное изображение-шаблон с альфа-каналом. Цвет значка определяет система.
4. В трее Windows на тёмной панели задач используется **snow + lamp**, на светлой — **ink + lamp** (`loft-tray-light*`). В Windows 7 и на панелях задач без настройки темы используется медный контур с индикатором состояния.
5. Подключено: лампа горит. Отключено: то же L, окно погашено (macOS: без выреза).
6. Слово *loft* — строчными, Avenir Next Demi, трекинг −0.04em.
7. Слоган — рекурсивная аббревиатура *Loft Overlay For TLS* (LOFT). Каждое слово начинается с прописной буквы. Название в логотипе пишется строчными буквами `loft`.
8. Подпись автора остаётся на английском. Между «Made with love» и «by A³» ставится сердце размером 7 × 6 пикселей цвета Lamp. A³ — знак автора.

Чтобы пересобрать изображения, выполните `python3 generate.py` в каталоге `docs/brand`. Для сборки только набора Windows выполните `python3 generate.py windows`. В этом случае Chrome не нужен.
