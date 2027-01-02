# loft-node

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

The same `loft-node` executable runs as a controller (`controller`), a relay (`relay`) or a standby controller (`replica`). Set `role` in YAML or in the command-based `node.conf` file.

[Deployment guide](../docs/guide.md) · [Protocol specification](../docs/protocol.md) · [Architecture](../docs/architecture.md)

Run `make node` at the repository root. Before starting either role, prepare the network file and TLS files, then set the `LOFT_TOKEN` environment variable to the node secret. Replace the sample addresses. On a relay, set `controller_pub` and save the relay key in `{dir}/relay.key`. The two startup commands below are alternatives.

```bash
make node
./loft-node --version
# Choose one role per host.
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
./loft-node -c server/configs/relay.yaml -dir /var/lib/loft-relay
```

| Flag | Meaning |
|------|---------|
| `-c` | Node configuration in YAML or command format. Without `-c`, the node starts as a controller. |
| `-dir` | Data directory (default `/var/lib/loft`). Must contain an enabled `network.conf` or legacy `network.yaml`. |
| `-listen` `-cert` `-key` | Override the configured listen address, certificate path and private key path |
| `-trace` | Session log path. A nonempty flag overrides `trace` in the configuration. Logging is off if both are empty. |
| `-print-pub` | Print the controller’s public key and exit. Creates the seed if missing. |
| `-roll-key DAYS` | Rotate the key in `{dir}/controller.seed`. A positive number of days sets the transition period. Restart the node afterwards. |
| `-promote`, `-env` | As root, use `-promote -c /etc/loft/node.conf` on a `replica` that has received a state snapshot. `-env` defaults to `/etc/loft/loft.env`. Restart the service afterwards. |
| `--version` | Program and protocol versions |

`server/origin` implements the HTTPS origin. It serves the default page, public roster and lists, and handles GET, WebSocket and HTTP/2 CONNECT requests. CDN profiles are in `internal/cdn`.

The controller manages member keys, address leases and the Ed25519 seed. A relay terminates external TLS connections and forwards the decrypted traffic over a trunk (`hub:1` / `hub:2`, `ctl:1`). The controller authenticates members.

For installation instructions, systemd configuration and `.deb` packages, see the [Debian guide](debian/README.md).

```bash
make dist-node
# Copy dist/node/linux-amd64/loft-node-*-linux-amd64.tar.gz to the host, extract it and open the extracted directory.
sudo ./install.sh
```
