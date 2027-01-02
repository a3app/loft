# loft-node

[English](README.md) · [Русский](README_ru.md) · **中文**

同一个 `loft-node` 程序可用作控制器（`controller`）、中继节点（`relay`）或备用控制器（`replica`）。在 YAML 或命令格式的 `node.conf` 文件中设置 `role`。

[部署指南](../docs/guide_zh.md) · [协议规范](../docs/protocol_zh.md) · [系统架构](../docs/architecture_zh.md)

在仓库根目录运行 `make node`。启动前请准备好网络配置和 TLS 文件，将环境变量 `LOFT_TOKEN` 设为节点密钥，并替换示例地址。在中继节点上设置 `controller_pub`，将中继密钥保存到 `{dir}/relay.key`。以下两条启动命令任选其一。

```bash
make node
./loft-node --version
# 每台主机选择一种角色。
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
./loft-node -c server/configs/relay.yaml -dir /var/lib/loft-relay
```

| 参数 | 含义 |
|------|---------|
| `-c` | 节点配置支持 YAML 和命令格式。不指定 `-c` 时，节点以控制器身份启动。 |
| `-dir` | 数据目录（默认 `/var/lib/loft`）。目录中必须有已启用网络的 `network.conf` 或旧版 `network.yaml`。 |
| `-listen` `-cert` `-key` | 覆盖配置中的监听地址、证书路径和私钥路径 |
| `-trace` | 会话日志路径。非空参数会覆盖配置中的 `trace`。两者都为空时关闭日志。 |
| `-print-pub` | 输出控制器公钥后退出。种子文件不存在时会自动创建。 |
| `-roll-key DAYS` | 轮换 `{dir}/controller.seed` 中的密钥。用正整数指定过渡天数。完成后重启节点。 |
| `-promote`、`-env` | 在已收到状态副本的 `replica` 节点上以 root 身份使用 `-promote -c /etc/loft/node.conf`。`-env` 默认为 `/etc/loft/loft.env`。完成后重启服务。 |
| `--version` | 程序和协议版本 |

`server/origin` 实现 HTTPS 源站服务，提供默认页面、公开端点列表和路由列表，处理 GET、WebSocket 和 HTTP/2 CONNECT 请求。CDN 配置位于 `internal/cdn`。

控制器管理成员密钥、地址租约和 Ed25519 种子。中继节点终止外部 TLS 连接，通过中继链路（`hub:1` / `hub:2`、`ctl:1`）转发解密后的流量。控制器负责验证成员身份。

有关安装步骤、systemd 配置和 `.deb` 软件包，请参阅 [Debian 部署指南](debian/README_zh.md)。

```bash
make dist-node
# 将 dist/node/linux-amd64/loft-node-*-linux-amd64.tar.gz 复制到服务器，解压并进入解压后的目录。
sudo ./install.sh
```
