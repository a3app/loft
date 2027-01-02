# loft-node packages

**English** · [Русский](DIST_ru.md) · [中文](DIST_zh.md)

Run `make dist-node` to build the node packages for protocol 1.0. The build reads the software version from `VERSION`.

```
dist/node/
  linux-amd64/
    loft-node-<ver>-linux-amd64.tar.gz   POSIX installer (binary + install.sh)
    loft-node-<ver>-linux-amd64/         extracted directory (for make deb)
    loft-node_<ver>_amd64.deb            Debian package
  linux-arm64/
    … same names with arm64 …
  SHA256SUMS
```

## Install from the archive

```bash
arch=$(dpkg --print-architecture)
workdir=$(mktemp -d)
tar -C "$workdir" -xzf loft-node-*-linux-"$arch".tar.gz
cd "$workdir"/loft-node-*-linux-"$arch"
sudo ./install.sh
```

On a new standalone controller, `install.sh` sets both the node’s GET path and the path in `/root/loft-client.yaml` to `/static/v3/build`. The new profile verifies certificates supplied with `--cert` and `--key` or already installed on the host. Only a self-signed certificate generated during this run triggers `insecure_skip_verify: true`.

With `--decoy`, the installer writes `decoy` and `mask` on separate lines. To upgrade any role, run `sudo ./install.sh --unattended` from the new archive. See section 4 of the [Debian instructions](README.md) for automatic repairs and checks on existing profiles.

## Install the Debian package

```bash
arch=$(dpkg --print-architecture)
sudo apt install ./loft-node_*_"$arch".deb
```

On first installation, configure the role and start the service manually. Before upgrading from `1.0.69`, see section 3 of the Debian instructions to preserve the service state.

See [README.md](README.md) (`server/debian/README.md`) for installer options and the systemd unit configuration.

When you push a `v*` tag, GitHub Actions attaches these files to the corresponding GitHub release. The version in the tag must match `VERSION`.
