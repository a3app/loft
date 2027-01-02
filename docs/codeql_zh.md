# CodeQL 警报分析

[English](codeql.md) · [Русский](codeql_ru.md) · **中文**

GitHub 使用默认的 CodeQL 查询套件检查 `main` 分支上的 Go 代码。下文说明各协议的要求以及 Loft 的身份验证方式。源码中的 `codeql[<规则>]` 注释标记已有说明的例外情况。请单独审核每条新警报。

抑制警报前，请说明相关的协议要求或信任模型。请勿在 `.github/codeql/codeql-config.yml` 中禁用整条规则。覆盖网络代码中由同一规则触发的新警报应保留，等待审核。

## SSTP MS-CHAPv2（MD4、DES）

`internal/sstp/mschapv2.go`。Windows SSTP 用 MS-CHAPv2 认证（[RFC 2759](https://www.rfc-editor.org/rfc/rfc2759)）。NT 哈希是密码 UTF-16LE 的 MD4。质询响应使用 DES。为了与 Windows 兼容，必须使用这两种算法。收到 Status 后，loft 使用以下算法之一加密覆盖网络流量： ChaCha20-Poly1305、AES-256-GCM 或 AEGIS-128L。

## SSTP CHAP-MD5

`internal/sstp/ppp.go`。PPP CHAP（[RFC 1994](https://www.rfc-editor.org/rfc/rfc1994)）是 MD5(id || 密码 || challenge)。此算法仅用于 Windows SSTP 连接中的 PPP 身份验证。

## Trojan 密码哈希（SHA-224）

`internal/trojan/proto.go`。Trojan 协议传输的标识符为 `hex(SHA224(password))`。该标识符仅用于 Trojan，不参与 loft 成员密钥的派生。

## 下载端点列表时的证书验证

`internal/transport/roster_fetch.go`。下载端点列表时，客户端会跳过 TLS 证书验证，并通过控制器的签名验证 JSON 文件的真实性。覆盖网络的身份验证仍使用 `lt_` 和 `pbk`。

## mask 模式下的证书验证

`internal/transport/mask.go`。客户端根据伪装目标服务器的 TLS 记录长度确定填充长度。此连接跳过证书验证。覆盖网络通过 `lt_` 和 `pbk` 验证身份。

## loft-probe 中的证书验证

`clients/go/cmd/loft-probe/probes.go`。探测工具检查目标服务器能否完成 TLS 握手。结果仅表示服务器是否可达。对于 HTTPS 探测，`-insecure` 标志具有相同的作用。

## loft-probe 不打印 `authKey`

CodeQL 报告 `internal/xtls/reality.go` 中的 `authKey` 可能传入 `printResults`。该字段保存通过 HKDF 派生的 REALITY AEAD 会话密钥。loft-probe 不会读取该字段。`Detail` 中只有往返时间（RTT）、TLS 信息或 HTTP 响应状态码。

## 通过 KeeneticOS API 登录

macOS 安装程序按 KeeneticOS 的要求计算质询响应，其中一步需要使用 MD5。安装程序仅在验证证书后通过 HTTPS 发送响应，拒绝重定向，也不会保存密码或中间哈希值。

## Loft 成员密钥

面板使用 24 个随机字节生成每个成员的密钥。节点通过 SHA-256 在配置中标识该密钥。迁移配置时，请保留生成的密钥，切勿用自行设置的密码替换它。
