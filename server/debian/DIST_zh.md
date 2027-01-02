# loft-node 包

[English](DIST.md) · [Русский](DIST_ru.md) · **中文**

运行 `make dist-node` 构建支持协议 1.0 的节点软件包。构建脚本从 `VERSION` 文件读取软件版本。

```
dist/node/
  linux-amd64/
    loft-node-<ver>-linux-amd64.tar.gz   可执行文件和 POSIX 安装脚本 install.sh
    loft-node-<ver>-linux-amd64/         解压后的目录（供 make deb 使用）
    loft-node_<ver>_amd64.deb            Debian 包
  linux-arm64/
    … 文件名中的架构改为 arm64 …
  SHA256SUMS
```

## 从压缩包安装

```bash
arch=$(dpkg --print-architecture)
workdir=$(mktemp -d)
tar -C "$workdir" -xzf loft-node-*-linux-"$arch".tar.gz
cd "$workdir"/loft-node-*-linux-"$arch"
sudo ./install.sh
```

首次单独安装控制器时，`install.sh` 会将节点和 `/root/loft-client.yaml` 中的 GET 路径都设为 `/static/v3/build`。新生成的客户端配置会验证通过 `--cert` 和 `--key` 提供的证书或主机上已有的证书。只有本次安装生成了自签名证书时，脚本才会设置 `insecure_skip_verify: true`。

指定 `--decoy` 后，安装脚本会将 `decoy` 和 `mask` 分别写在两行。升级任意角色的节点时，请在新版归档的解压目录中运行 `sudo ./install.sh --unattended`。自动修复内容和已有配置的检查步骤见 [Debian 安装说明](README_zh.md)第 4 节。

## 安装 Debian 软件包

```bash
arch=$(dpkg --print-architecture)
sudo apt install ./loft-node_*_"$arch".deb
```

首次安装后，请配置节点角色并手动启动服务。从 `1.0.69` 升级时，请按 Debian 安装说明第 3 节的步骤操作，以保留服务状态。

安装脚本参数和 systemd 服务配置见 [README_zh.md](README_zh.md)（`server/debian/README_zh.md`）。

推送 `v*` 标签后，GitHub Actions 会将这些文件附加到对应的 GitHub 发布版本。标签中的版本号必须与 `VERSION` 一致。
