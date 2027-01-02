# lab

[English](README.md) · [Русский](README_ru.md) · **中文**

这些测试环境使用 `internal/` 中的包。Go 只允许父目录树中的代码导入 `github.com/a3app/loft/internal/…`，因此测试代码与 loft 位于同一模块中。

命令行工具（`loft`、`loft-front`、`loft-probe`、`loft-bench`）的源码位于 [`clients/go/cmd`](../clients/go/cmd/)。`make client`、`make front`、`make probe` 和 `make bench` 将构建结果写入 `dist/clients/go/`。`.gitignore` 会排除 `go build` 在仓库根目录生成的可执行文件。

| 测试环境 | 用途 |
|--|--|
| [`devstand`](devstand/) | 使用 `make panel-dev` 在本机启动面板和管理服务。测试环境模拟 `systemctl`。 |
| [`innerbench`](innerbench/) | 使用 `go run ./lab/innerbench` 测量本机 CPU 执行各内层 AEAD 算法的 `Seal` 和 `Open` 操作时的总吞吐量（MB/s）。 |

内部性能测试环境保存在本机的 `../loft-research/stands`，不包含在本仓库中。
