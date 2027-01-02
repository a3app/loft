# Debian 上的 loft-node

[English](README.md) · [Русский](README_ru.md) · **中文**

loft-node 1.0.74 · [协议 1.0](../../docs/protocol_zh.md) · [部署指南](../../docs/guide_zh.md)

本目录包含 POSIX 安装脚本、systemd 服务单元、sysctl 参数、节点配置和 Debian `.deb` 软件包的构建文件。

---

## 1. 文件安装位置

| 路径 | 作用 |
|------|------|
| `/usr/local/bin/loft-node` | 从压缩包安装的可执行文件 |
| `/usr/bin/loft-node` | 从 `.deb` 软件包安装的可执行文件 |
| `/etc/loft/node.conf` | 节点角色、传输方式、伪装站点、对外公布的地址和指标 |
| `/etc/loft/loft.env` | `LOFT_TOKEN`（权限为 0640，所属组为 `loft`） |
| `/etc/loft/tls/fullchain.pem` | 公网证书 |
| `/etc/loft/tls/privkey.pem` | 私钥 |
| `/var/lib/loft/network.conf` | 覆盖网络子网（CIDR 格式）、成员和对等节点 |
| `/var/lib/loft/members.keys` | 由管理员签发的成员密钥，以明文保存，文件权限为 0600 |
| `/var/lib/loft/controller.seed` | 首次启动时写入的 Ed25519 种子 |
| `/etc/systemd/system/loft-node.service` | 通过压缩包安装的 systemd 单元。`.deb` 包将其安装到 `/lib/systemd/system/`。 |
| `/etc/sysctl.d/99-loft.conf` | QUIC 使用的 UDP 缓冲区大小 |
| `/etc/sysctl.d/99-loft-ping.conf` | 如有需要，安装脚本会扩大 `ping_group_range` 的范围，使其包含 `loft` 组，以便成员通过节点执行 ping。原有范围不会缩小。 |

服务以 `loft` 用户身份运行，凭借 `CAP_NET_BIND_SERVICE` 权限监听 TCP 和 UDP 的 443 端口。服务启动命令中不包含令牌。

首次单独安装控制器时，`install.sh` 会启用 GET、禁用共享密钥认证并为 `operator` 签发密钥。仅当 `/root/loft-client.yaml` 不存在时，脚本才会创建该文件并设置权限为 0600。通过面板或 `.deb` 包安装时不会创建此文件。`LOFT_TOKEN` 保存节点密钥。控制器会单独生成签名密钥的种子。

如果仍需使用共享令牌，请在 `members.keys` 为空时将 `auth shared enable` 写入 `node.conf`。升级后，原先使用共享令牌的节点会拒绝客户端连接，直到管理员启用共享令牌认证或为成员签发独立密钥。

如需启用其他传输方式，请在 `fronts` 中列出所需的 `ws`、`h2`、`quic` 或 `h3`。

---

## 2. 从压缩包安装

在构建主机上运行以下命令。

```bash
make dist-node
```

构建完成后，`dist/node/linux-amd64/` 和 `dist/node/linux-arm64/` 目录中分别包含对应架构的压缩包、解压后的安装文件和 `.deb` 软件包。校验和保存在 `dist/node/SHA256SUMS` 中。文件名见 [DIST_zh.md](DIST_zh.md)。

在 Debian 主机上，进入仅包含一个适用于本机架构的压缩包的目录，然后运行以下命令。安装脚本会在替换可执行文件前检查其架构。

```bash
arch=$(dpkg --print-architecture)
workdir=$(mktemp -d)
tar -C "$workdir" -xzf loft-node-*-linux-"$arch".tar.gz
cd "$workdir"/loft-node-*-linux-"$arch"
sudo ./install.sh
```

### 安装参数

| 参数 | 含义 |
|------|---------|
| `--dry-run` | 显示安装步骤，不执行任何更改 |
| `--unattended`, `-y` | 以非交互模式安装 |
| `--role=controller` | 安装控制器（默认） |
| `--role=relay`、`--role=replica` | 中继节点或备用控制器。首次安装这两种节点时，都要指定 `--controller` 和 `--controller-pub`。 |
| `--id=ru1` | 控制器上登记的 ID。默认取 `hostname -s` 的结果，失败时使用 `relay`。 |
| `--relay-key=lt_…` | 如果 `/var/lib/loft/relay.key` 不存在、无法读取或不含密钥，则必须指定此选项。指定后会覆盖已保存的密钥。 |
| `--advertise=https://host` | 节点列表中的公开 URL。默认情况下，脚本会自动检测主机地址。若监听端口不是 443，URL 中还会包含端口号。自签名证书使用相同的主机名或 IP 地址。 |
| `--listen=:443` | 绑定地址 |
| `--decoy=host:443` | 接收转发连接的源站地址。安装脚本将 `decoy` 和 `mask` 分别写在两行。 |
| `--mask` | 与 `--decoy` 一起使用时启用伪装。其他情况下，安装脚本写入 `mask disable`。 |
| `--cert=` `--key=` | 同时指定 PEM 格式的证书链和私钥，或省略这两个选项以沿用现有证书和私钥。只有两个文件都不存在时，脚本才会生成自签名证书和私钥。如果只缺少其中一个文件、文件为空或无法读取，或私钥与证书不匹配，脚本会报错退出。 |
| `--peers=hub` | 覆盖网络策略（`hub` \| `mesh` \| `vlan`） |
| `--token=lt_…` | 新建 `loft.env` 时使用的节点密钥。省略时自动生成。已有文件优先。 |
| `--no-firewall` | 保留现有 ufw 规则 |
| `--no-sysctl` | 跳过 sysctl 设置 |
| `--help` | 显示帮助并退出 |
| `--uninstall` | 卸载服务，保留数据 |
| `--remove` | 卸载服务并删除数据 |

升级任意角色的节点时，解压新版归档文件，在解压目录中运行 `sudo ./install.sh --unattended`。安装脚本从 `node.conf` 或旧版 `node.yaml` 读取角色、监听地址和公开 URL，替换可执行文件并重启服务。脚本会沿用已保存的中继密钥。如果指定的角色与已有配置不符，脚本会在修改文件前退出。

对于中继节点和备用控制器，安装脚本会检查是否已指定控制器地址、是否有中继密钥，以及控制器公钥的格式是否正确。如果检查失败，脚本会在替换可执行文件和写入 `loft.env` 之前退出。

服务重启后，安装脚本会检查指定的 TCP 端口是否由 loft-node 进程监听。检查失败时，脚本会报错退出。请运行 `journalctl -u loft-node` 查看日志。

安装脚本支持 Debian 12、13 和 Ubuntu 22.04、24.04、26.04。在 Debian 10、11 及 Ubuntu 16、18、20 上，脚本会停止安装。在其他基于 Debian 的发行版上，脚本会要求确认后再继续。

---

## 3. Debian 包

```bash
make dist-node            # 为 amd64 和 arm64 构建压缩包和 .deb 软件包
make deb                  # 仅构建 amd64 的 .deb 软件包，需先运行 dist-debian
make deb ARCH=arm64
```

### 首次安装

在目标服务器上切换到软件包所在的目录。该目录下只保留一个适用于本机架构的软件包版本。

```bash
arch=$(dpkg --print-architecture)
sudo apt install ./loft-node_*_"$arch".deb
```

`postinst` 会创建服务账户、节点密钥、自签名证书和初始配置。服务不会自动启动。请先编辑 `/etc/loft/node.conf`。

- 对于 `controller`，请检查 `advertise` 地址，并按[指南](../../docs/guide_zh.md)给成员 `operator` 签发密钥。将密钥的哈希值写入 `/var/lib/loft/network.conf`，将密钥本身写入 `/var/lib/loft/members.keys`。用该密钥配置客户端。软件包不会生成 `/root/loft-client.yaml`。
- 对于 `relay` 和 `replica`，请以 `/usr/share/loft-node/relay.conf` 为模板，设置 `role`、`id`、`advertise`、`controller` 和 `controller_pub`。在控制器上注册节点，将签发的密钥保存到 `/var/lib/loft/relay.key`（属主和属组为 `loft:loft`，权限为 `0600`），并确保节点信任控制器的 TLS 证书。

```bash
sudo systemctl enable --now loft-node
systemctl is-active loft-node
```

### 升级

旧版软件包（包括 `1.0.69`）的 `prerm` 脚本会停止服务并禁用开机自启。从这些版本升级时，请使用新版源码中的 [upgrade-deb.sh](upgrade-deb.sh)。将新软件包放在仓库根目录下，在该目录中执行以下命令。脚本会在调用 APT 前分别记录服务的运行状态和开机自启设置，升级成功后再恢复这两项设置。

```bash
arch=$(dpkg --print-architecture)
sudo ./server/debian/upgrade-deb.sh ./loft-node_*_"$arch".deb
```

后续升级时，用新软件包再次执行上面的 `apt install` 命令即可。只有正在运行的服务会重启。软件包会保留角色、配置、密钥和证书。如果只有 `node.yaml`，服务会通过符号链接 `node.conf` 读取该文件。如果 TLS 证书或私钥缺失，请先恢复配套的证书和私钥，再执行 `sudo dpkg --configure loft-node`。

`apt purge loft-node` 会删除 `/etc/loft` 和 `/var/lib/loft`。

---

## 4. 安装后配置

首次单独安装控制器时，`/etc/loft/node.conf` 中的 `get_path` 和 `/root/loft-client.yaml` 中的 `outbounds[0].path` 均默认为 `/static/v3/build`。如果只有客户端配置文件缺失，安装脚本会使用节点配置中的 GET 路径。

如果您提供了证书，或安装脚本沿用了已有证书，新生成的客户端配置会启用 TLS 证书验证（`insecure_skip_verify: false`）。只有在本次安装中生成了自签名证书时，脚本才会设置 `insecure_skip_verify: true`。

通过安全通道将 `/root/loft-client.yaml` 复制到客户端设备，在该设备上运行 `loft -c ./loft-client.yaml`。在另一个终端中运行 `curl --proxy socks5h://127.0.0.1:1080 https://example.com` 测试连接。Linux 客户端会选择首选默认路由对应的物理接口。如果需要通过其他接口访问节点，请显式指定接口，例如 `loft -if enp0s3 -c ./loft-client.yaml`。

**升级后**，请检查已分发的客户端配置。仅当本机的 `/root/loft-client.yaml` 与使用 `/static/js` 的旧版模板完全一致，且节点使用其他路径时，安装脚本才会修正该文件。手动修改过的配置会保留。

- 确保 `outbounds[0].path` 与 `get_path` 一致。只有节点也使用 `/static/js` 时才保留该路径。
- 安装脚本会自动拆分误写在同一行的 `decoy` 和 `mask` 指令，例如 `decoy host:443mask enable`。手动修改 `node.conf` 后，请运行 `sudo systemctl restart loft-node`。
- 确认客户端信任证书且主机名与证书匹配，然后在所有已有的客户端配置中设置 `insecure_skip_verify: false`，包括已导入的副本。

安装脚本将 `/var/log/loft-install.log` 的权限设为 0600，并且不记录命令行参数。旧日志及其副本中可能保留了 `--token` 和 `--relay-key` 的值。如果其他用户可能读取过这些密钥，请更换密钥。

```bash
journalctl -u loft-node -f
loft-node --version
sudo -u loft loft-node -dir /var/lib/loft -print-pub
```

请在通往服务器的各级防火墙上放行 443/tcp 和 443/udp。QUIC 和 HTTP/3 使用 UDP。

---

## 5. 安装中继节点

在中继节点上，将 `RELAY_KEY` 设为签发给 `ru1` 的密钥，将 `CONTROLLER_PUB` 设为控制器的 Ed25519 公钥（64 位十六进制数）。请替换示例中的两个地址。

控制器默认使用 GET。为 `relay` 和 `replica` 指定 `https://controller.example`。只有当 `fronts` 包含 `ws` 且路径与 `ws_path` 一致时，才使用 `wss://controller.example/api/v1/sync`。中继节点必须信任控制器的 TLS 证书。如果使用私有 CA，请在每个中继节点和备用控制器上安装该 CA 的证书。

```bash
sudo ./install.sh --role=relay \
  --id=ru1 \
  --controller=https://controller.example \
  --relay-key="$RELAY_KEY" \
  --controller-pub="$CONTROLLER_PUB" \
  --advertise=https://203.0.113.10
```

如果使用 YAML 配置控制器，请在 `relays` 下填写相同的 `id` 和密钥摘要 `key_sha256`，并将对应的密钥保存到 `{dir}/relays.keys`。
