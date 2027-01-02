# CodeQL 代码扫描例外

[English](codeql.md) · [Русский](codeql_ru.md) · **中文**

GitHub CodeQL 在 `main` 分支上运行默认的 Go 查询套件。部分警报涉及外部协议规范要求的实现，或使用其他信任机制验证身份的代码。每个例外都在触发警报的代码上方标有 `codeql[<规则>]` 注释。关闭 GitHub 警报时需注明相同的原因。

抑制警报前，请说明相关的协议要求或信任模型。请勿在 `.github/codeql/codeql-config.yml` 中禁用整条规则。覆盖网络代码中由同一规则触发的新警报应保留，等待审核。

## SSTP MS-CHAPv2（MD4、DES）

`internal/sstp/mschapv2.go`。Windows SSTP 用 MS-CHAPv2 认证（[RFC 2759](https://www.rfc-editor.org/rfc/rfc2759)）。NT 哈希是密码 UTF-16LE 的 MD4。质询响应使用 DES。为了与 Windows 兼容，必须使用这两种算法。收到 Status 后，loft 使用以下算法之一加密覆盖网络流量： ChaCha20-Poly1305、AES-256-GCM 或 AEGIS-128L。

## SSTP CHAP-MD5

`internal/sstp/ppp.go`。PPP CHAP（[RFC 1994](https://www.rfc-editor.org/rfc/rfc1994)）是 MD5(id || 密码 || challenge)。此算法仅用于 Windows SSTP 连接中的 PPP 身份验证。

## SSTP 最低 TLS 1.0

`internal/sstp/client.go`。部分 Windows SSTP 服务器只支持 TLS 1.0 或 1.1。客户端仅在建立 SSTP 连接时将 `MinVersion` 设为 TLS 1.0。覆盖网络的传输方式要求 TLS 1.2 或更高版本。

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
