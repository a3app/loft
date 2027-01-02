# loft-wintun-check

[English](README.md) · [Русский](README_ru.md) · **中文**

检查 Wintun 驱动能否在 Windows 7 SP1（x86 和 x64）上工作。[`../`](../) 中的客户端使用同一份 0.14.1 驱动。见 [`../design/DESIGN_zh.md`](../design/DESIGN_zh.md) §10。

工具安装 Wintun 0.14.1 并创建地址为 `10.255.0.1/24` 的 `LoftTest` 适配器。为验证双向通信，工具向 `10.255.0.2` 发送 ping 请求并通过适配器响应。测试结束后，工具会删除适配器和驱动程序。日志保存在可执行文件所在目录的 `loft-wintun-check.txt` 中，包含 Wintun 自身的日志。控制台以俄语显示消息。

## 构建

```
make GO=~/sdk/go1.20.14/bin/go zip
make GO=/path/to/go-win7/bin/go GOROOT=/path/to/go-win7 zip
```

模块独立（`go 1.20`），官方 Go 1.20.14 和为 Windows 7 打补丁的 Go 都能构建。`wintun.dll` 不在 git 中：`make` 从 wintun.net 下载 `wintun-0.14.1.zip` 并校验 SHA-256。

## 运行

1. 解压 `x86`（32 位 Windows）或 `x64`（64 位 Windows）；exe 与 `wintun.dll` 放在一起。
2. 运行 `loft-wintun-check.exe` 并同意管理员提示。
3. 等待结果行出现后按 Enter，发回 `loft-wintun-check.txt`。

若无法创建适配器，请检查更新 KB4474419（SHA-2 代码签名）。缺少该更新时 Windows 7 会拒绝驱动签名。
