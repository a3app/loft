# Security Policy

**English** · [Русский](#политика-безопасности) · [中文](#安全策略)

Report vulnerabilities in the loft protocol or reference implementation privately. This includes flaws that could let someone bypass isolation, hijack a session or execute code. Do not post vulnerability details in a public issue.

[Submit a private vulnerability report on GitHub](https://github.com/a3app/loft/security/advisories/new)

## Supported versions

The current release, **1.0.76**, implements **loft/1.0**. The [`VERSION`](VERSION) file records the software version.

| | Security updates |
|--|--|
| Latest [GitHub Release](https://github.com/a3app/loft/releases/latest) | yes |
| Older `1.0.x` tags | no; install the latest |
| Untagged `main` | no dedicated backport |

We also accept reports about flaws in the loft/1.0 specification, even when both the node and clients implement it correctly.

## How to report

1. Open the [private reporting form](https://github.com/a3app/loft/security/advisories/new).
2. Identify the affected component, such as the node, `loft-front`, the macOS app, `loft-priv`, an import URI or the wire protocol.
3. Include steps to reproduce the issue or a proof of concept tested on **your own** node or client. Do not test against other users’ endpoints or a public CDN.
4. State whether you already had a valid `lt_` member token. A leaked token grants access as that member. Using it alone does not demonstrate a vulnerability.

The maintainer aims to acknowledge reports within a week. For confirmed vulnerabilities, the maintainer publishes a patch release and a security advisory. If the report is declined, you will receive a brief explanation. One person maintains the project, so response times are estimates.

## In scope

- Access to the overlay, the ability to read multiplexed traffic or the injection of frames **without** a valid member token
- Authentication of an unauthorised user through a forged TLS ClientHello or session ID
- Recovering keys from ChaCha20-Poly1305, HKDF, or X25519 as used on the wire
- Remote code execution in loft-node, loft-front, the macOS app, or the setuid helper loft-priv
- Privileges granted to loft-priv beyond those needed to configure routes and TUN
- Disclosure of an `lt_` token, a node’s X25519 key or unencrypted overlay traffic to a third party
- A way to distinguish a session that imitates the destination’s TLS traffic from ordinary HTTPS **without** a member token
- Unexpected code execution or writes outside the configuration directory when importing a share link, a `.loft` file or YAML

## Out of scope

- Connections reset by an intermediary, a mismatch between the decoy and the origin, or a block on port 443
- Configuration mistakes such as publishing a token, leaving debugging enabled or choosing an unsuitable SNI
- Ordinary authentication with a stolen `lt_` token
- Denial of service against a public origin or CDN
- Bugs that already require local admin on the member host
- Feature requests and minor build or packaging issues

[Protocol specification](docs/protocol.md)

---

# Политика безопасности

[English](#security-policy) · **Русский** · [中文](#安全策略)

Сообщайте об уязвимостях протокола loft и эталонной реализации через закрытую форму GitHub. Это касается, в частности, ошибок, которые позволяют нарушить изоляцию участников, перехватить сеанс или выполнить произвольный код. Не публикуйте подробности в открытых задачах.

[Отправить конфиденциальный отчёт на GitHub](https://github.com/a3app/loft/security/advisories/new)

## Поддерживаемые версии

Текущий выпуск **1.0.76** поддерживает протокол **loft/1.0**. Версия программы указана в файле [`VERSION`](VERSION).

| | Обновления безопасности |
|--|--|
| Последний [выпуск на GitHub](https://github.com/a3app/loft/releases/latest) | да |
| Старые теги `1.0.x` | нет, обновитесь до последнего выпуска |
| `main` без тега | исправления отдельно не переносятся |

Мы также рассматриваем ошибки в спецификации loft/1.0, даже если и узел, и клиенты точно следуют ей.

## Как сообщить

1. Откройте [форму для конфиденциальных сообщений](https://github.com/a3app/loft/security/advisories/new).
2. Укажите, какой компонент затронут, например узел, `loft-front`, приложение для macOS, `loft-priv`, обработчик ссылок импорта или сетевой протокол.
3. Опишите, как воспроизвести ошибку, или приложите демонстрационный пример, проверенный на **собственном** узле или клиенте. Не проводите проверку на чужих узлах или публичной CDN.
4. Уточните, был ли у вас действующий ключ участника `lt_`. Сам по себе доступ по чужому действующему ключу не свидетельствует об уязвимости.

Проект поддерживает один разработчик. Обычно он подтверждает получение отчёта в течение недели, но точный срок ответа не гарантирован. Если уязвимость подтвердится, разработчик выпустит исправление и опубликует бюллетень безопасности. Если отчёт будет отклонён, вы получите краткое объяснение.

## Какие сообщения рассматриваем

- Доступ к оверлейной сети, чтение трафика mux или внедрение кадров **без** действующего ключа участника
- Подделка TLS ClientHello или sid, которая позволяет постороннему пройти аутентификацию
- Восстановление ключей из-за ошибок в применении ChaCha20-Poly1305, HKDF или X25519 в протоколе
- Удалённое выполнение кода в loft-node, loft-front, приложении для macOS или вспомогательной программе loft-priv с правами setuid
- Получение программой loft-priv полномочий сверх необходимых для настройки маршрутов и TUN
- Раскрытие ключа `lt_`, ключа X25519 узла или незашифрованных данных оверлейной сети третьим лицам
- Возможность отличить сеанс с имитацией TLS целевого сайта от обычного HTTPS **без** ключа участника
- Выполнение постороннего кода или запись за пределами каталога конфигурации при импорте ссылки, файла `.loft` или YAML

## Что не входит в область рассмотрения

- Разрыв соединения посредником, несовпадение сайта маскировки с исходным сайтом или блокировка порта 443
- Ошибки настройки, включая публикацию ключа, включённый режим отладки и неудачный выбор SNI
- Аутентификация с помощью похищенного действующего ключа `lt_`
- Отказ в обслуживании публичного исходного сервера или CDN
- Ошибки, для воспроизведения которых уже нужны права локального администратора на устройстве участника
- Запросы новых функций и незначительные проблемы со сборкой или упаковкой

[Спецификация протокола](docs/protocol_ru.md)

---

# 安全策略

[English](#security-policy) · [Русский](#политика-безопасности) · **中文**

如果发现 loft 协议或参考实现存在安全漏洞，请通过 GitHub 私下报告。这包括可能导致隔离失效、会话劫持或任意代码执行的问题。请勿在公开的 issue 中披露漏洞细节。

[通过 GitHub 提交保密漏洞报告](https://github.com/a3app/loft/security/advisories/new)

## 支持的版本

当前版本 **1.0.76** 使用 **loft/1.0** 协议。软件版本号见 [`VERSION`](VERSION)。

| | 安全更新 |
|--|--|
| 最新 [GitHub Release](https://github.com/a3app/loft/releases/latest) | 支持 |
| 更早的 `1.0.x` 标签 | 不支持，请更新至最新版本 |
| 未发布的 `main` | 不单独移植修复补丁 |

即使节点和客户端均严格遵循 loft/1.0 规范，规范本身存在的安全问题也在受理范围内。

## 如何报告漏洞

1. 打开[漏洞报告表单](https://github.com/a3app/loft/security/advisories/new)。
2. 指明受影响的组件，例如节点、`loft-front`、macOS 应用、`loft-priv`、分享链接或通信协议。
3. 提供复现步骤或在**您自己的**节点或客户端上验证过的示例。请勿在他人的节点或公共 CDN 上测试。
4. 说明测试时是否已经持有有效的 `lt_` 成员令牌。仅凭泄露的有效令牌获得访问权限不足以证明存在漏洞。

项目由一人维护，通常会在一周内确认收到报告，具体时间无法保证。漏洞确认后，维护者会发布修复版本和安全公告。如果报告未被采纳，维护者会简要说明原因。

## 受理范围

- **没有**有效成员令牌即可加入覆盖网络、读取 mux 数据或注入数据帧
- 伪造 TLS ClientHello 或 sid，使未经授权的用户通过身份验证
- 因协议中 ChaCha20-Poly1305、HKDF 或 X25519 的使用方式而导致密钥可被恢复
- 在 loft-node、loft-front、macOS 应用或设置了 setuid 位的辅助程序 loft-priv 中远程执行代码
- loft-priv 获得超出文档所述路由和 TUN 配置范围的权限
- `lt_` 令牌、节点 X25519 密钥或覆盖网络明文泄露给第三方
- 无需成员令牌即可区分模拟目标站点 TLS 的会话和普通 HTTPS 流量
- 导入分享链接、`.loft` 文件或 YAML 配置时执行非预期代码或写入配置目录以外的位置

## 不受理的情况

- 中间设备断开连接、伪装站点与源站不匹配或 443 端口被封锁
- 配置失误，例如公开令牌、未关闭调试模式或 SNI 选择不当
- 使用被盗的有效 `lt_` 令牌以对应成员的身份登录
- 针对公共源站或 CDN 的拒绝服务攻击
- 需要事先获得成员设备本地管理员权限才能复现的问题
- 功能请求以及轻微的构建或打包问题

[通信协议规范](docs/protocol_zh.md)
