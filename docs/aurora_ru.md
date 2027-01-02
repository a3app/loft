# loft на ОС Аврора

[English](aurora.md) · **Русский** · [中文](aurora_zh.md)

ОС Аврора разработана компанией «Открытая мобильная платформа» (ОМП) на базе Sailfish OS. Клиент для ConnMan: [clients/Sailfish/](../clients/Sailfish/). Интеграция: [sailfish_ru.md](sailfish_ru.md). План: [clients/Sailfish/PLAN.md](../clients/Sailfish/PLAN.md). Макет: [clients/Sailfish/design/index.html](../clients/Sailfish/design/index.html).

Файлы для сборки пакета под ОС Аврора находятся в каталоге [`clients/Sailfish/aurora/`](../clients/Sailfish/aurora/).

| Компонент | ОС Аврора |
|--|--|
| Идентификатор приложения | `app.loft.aurora` |
| SDK | Аврора SDK (`mb2` / Aurora IDE) |
| CMake | `-DLOFT_OS=aurora` (включается и автоматически, если найден `auroraapp`) |
| GUI | общий с Sailfish OS интерфейс на Silica |
| Сеанс | тот же `loft-front` (`linux/arm64`); если glibc отличается, его нужно пересобрать в Aurora Build Engine |

Пакет для Sailfish — `harbour-loft` в [`clients/Sailfish/sailfish/`](../clients/Sailfish/sailfish/). Протокол, mux и тип ConnMan `loft` у них общие.
