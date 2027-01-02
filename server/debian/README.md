# loft-node on Debian

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

loft-node 1.0.77 · [Protocol 1.0](../../docs/protocol.md) · [Deployment guide](../../docs/guide.md)

This directory contains the POSIX installation script, systemd unit, sysctl settings, node configuration and packaging files for the Debian `.deb` package.

---

## 1. Installed files

| Path | Role |
|------|------|
| `/usr/local/bin/loft-node` | Executable installed from the archive |
| `/usr/bin/loft-node` | Executable installed from the `.deb` package |
| `/etc/loft/node.conf` | Node role, transports, decoy site, advertised address and metrics |
| `/etc/loft/loft.env` | `LOFT_TOKEN` (mode 0640, group `loft`) |
| `/etc/loft/tls/fullchain.pem` | public certificate |
| `/etc/loft/tls/privkey.pem` | private key |
| `/var/lib/loft/network.conf` | Overlay subnet in CIDR notation, members and peers |
| `/var/lib/loft/members.keys` | plaintext member keys (mode 0600), issued by the operator |
| `/var/lib/loft/controller.seed` | Ed25519 seed, written on first start |
| `/etc/systemd/system/loft-node.service` | systemd unit from the archive. The `.deb` installs it in `/lib/systemd/system/`. |
| `/etc/sysctl.d/99-loft.conf` | UDP buffers for QUIC |
| `/etc/sysctl.d/99-loft-ping.conf` | If necessary, the installer extends `ping_group_range` to include the `loft` group so members can use ping through the node. It preserves any wider range. |

The service runs as `loft` and uses `CAP_NET_BIND_SERVICE` to bind TCP and UDP port 443. The service command line never includes the token.

On a fresh standalone controller, `install.sh` enables GET, disables shared authentication and issues a key for `operator`. It creates `/root/loft-client.yaml` (0600) only if the file is absent. The panel installer and the `.deb` package skip this step. `LOFT_TOKEN` is the node secret. The controller generates its signing seed independently.

If you still use a shared token, set `auth shared enable` in `node.conf` while `members.keys` is empty. After an upgrade, a node that relied on a shared token rejects clients until you enable shared authentication or issue individual keys.

To enable additional transports, list `ws`, `h2`, `quic` or `h3` in `fronts`.

---

## 2. Install from the archive

Run the build on your development machine.

```bash
make dist-node
```

The build places a tarball, the extracted installer and a `.deb` package in each of `dist/node/linux-amd64/` and `dist/node/linux-arm64/`. It writes checksums to `dist/node/SHA256SUMS`. See [DIST.md](DIST.md) for the file names.

On the Debian host, run these commands in a directory containing one archive for your architecture. The installer checks the executable’s architecture before replacing the installed binary.

```bash
arch=$(dpkg --print-architecture)
workdir=$(mktemp -d)
tar -C "$workdir" -xzf loft-node-*-linux-"$arch".tar.gz
cd "$workdir"/loft-node-*-linux-"$arch"
sudo ./install.sh
```

### Installer options

| Flag | Meaning |
|------|---------|
| `--dry-run` | Show the planned steps without making changes |
| `--unattended`, `-y` | Run without prompting for input |
| `--role=controller` | Install a controller (default) |
| `--role=relay`, `--role=replica` | Relay or standby controller. On first installation, supply `--controller` and `--controller-pub` for either role. |
| `--id=ru1` | ID registered on the controller. Defaults to `hostname -s`, falling back to `relay`. |
| `--relay-key=lt_…` | Required if `/var/lib/loft/relay.key` is missing, unreadable or blank. Supplying a key replaces the saved key. |
| `--advertise=https://host` | Public URL in the roster. By default the installer detects the host, includes the listen port if it differs from 443 and uses the host name or IP address in the self-signed certificate. |
| `--listen=:443` | bind address |
| `--decoy=host:443` | Forward connections to this upstream server. The installer writes `decoy` and `mask` on separate lines. |
| `--mask` | Enable masking with `--decoy`. Otherwise the installer writes `mask disable`. |
| `--cert=` `--key=` | Supply both the PEM certificate chain and its private key, or omit both to reuse the installed pair. The installer generates a self-signed certificate only if both files are absent. It stops if either file is missing from a pair, unreadable or empty, or if the key does not match the certificate. |
| `--peers=hub` | overlay policy (`hub` \| `mesh` \| `vlan`) |
| `--token=lt_…` | Node secret for a new `loft.env`. Generated if omitted. An existing file takes precedence. |
| `--no-firewall` | Leave ufw rules unchanged |
| `--no-sysctl` | Skip sysctl changes |
| `--help` | Show usage and exit |
| `--uninstall` | Remove the service and keep its data |
| `--remove` | Remove the service and delete its data |

To upgrade any role, unpack the new archive and run `sudo ./install.sh --unattended` from its directory. The installer reads the role, listen address and public URL from `node.conf` (or the legacy `node.yaml`), replaces the executable and restarts the service. It reuses the saved relay key. If you specify a different role, the installer stops before making changes.

For a relay or standby controller, the installer checks that the controller address and relay key are present and that the controller’s public key has the expected format. If a check fails, it stops before replacing the executable or writing `loft.env`.

After restarting the service, the installer checks that the loft-node process is listening on the configured TCP port. If the check fails, the installer exits with an error. Run `journalctl -u loft-node` to inspect the logs.

The installer supports Debian 12 and 13 and Ubuntu 22.04, 24.04 and 26.04. It refuses to run on Debian 10 or 11 and Ubuntu 16, 18 or 20. On other Debian-based distributions, it asks for confirmation.

---

## 3. Debian package

```bash
make dist-node            # tarball + .deb for amd64 and arm64
make deb                  # amd64 .deb only, needs dist-debian first
make deb ARCH=arm64
```

### First installation

Run the following command on the target machine in a directory containing a single version of the package for its architecture.

```bash
arch=$(dpkg --print-architecture)
sudo apt install ./loft-node_*_"$arch".deb
```

`postinst` creates the service account, node secret, self-signed certificate and default configuration. It leaves the service stopped. Configure `/etc/loft/node.conf` before starting it.

- For `controller`, check `advertise` and issue a key to `operator` as described in the [guide](../../docs/guide.md). Store the hash in `/var/lib/loft/network.conf` and the key in `/var/lib/loft/members.keys`. Prepare a client profile with that key. The package does not generate `/root/loft-client.yaml`.
- For `relay` and `replica`, use `/usr/share/loft-node/relay.conf` as a template. Set `role`, `id`, `advertise`, `controller` and `controller_pub`. Register the node on the controller, install the issued key in `/var/lib/loft/relay.key` (`loft:loft`, `0600`) and make sure the node trusts the controller’s TLS certificate.

```bash
sudo systemctl enable --now loft-node
systemctl is-active loft-node
```

### Upgrades

To upgrade from a package whose `prerm` stops and disables the service (including `1.0.69`), use [upgrade-deb.sh](upgrade-deb.sh) from the new source tree. Put the new package in the repository root and run the command there. The script records the running and enabled states separately before invoking APT, then restores them after a successful upgrade.

```bash
arch=$(dpkg --print-architecture)
sudo ./server/debian/upgrade-deb.sh ./loft-node_*_"$arch".deb
```

For subsequent upgrades, repeat the `apt install` command above with the new file. Only a running service is restarted. The package preserves the role, configuration, keys and certificates. If only `node.yaml` exists, the service reads it through a `node.conf` symlink. If one TLS file is missing, restore the pair and run `sudo dpkg --configure loft-node`.

`apt purge loft-node` deletes `/etc/loft` and `/var/lib/loft`.

---

## 4. After installation

On a new standalone controller, `get_path` in `/etc/loft/node.conf` and `outbounds[0].path` in `/root/loft-client.yaml` both default to `/static/v3/build`. If only the profile is missing, the installer uses the node’s configured GET path.

A new profile verifies the TLS certificate (`insecure_skip_verify: false`) when you supply the certificate or the installer reuses one. The installer sets `insecure_skip_verify: true` only when it generates a self-signed certificate during the same run.

Copy `/root/loft-client.yaml` securely to the client and run `loft -c ./loft-client.yaml` there. In a second terminal, test the connection with `curl --proxy socks5h://127.0.0.1:1080 https://example.com`. On Linux the client selects the physical interface with the preferred default route. If the node is on another network, specify its interface, for example `loft -if enp0s3 -c ./loft-client.yaml`.

**After an upgrade**, check any profiles you have already distributed. The installer only updates the local `/root/loft-client.yaml` if it exactly matches the old template with `/static/js` and the node uses a different path. It leaves edited profiles alone.

- Match `outbounds[0].path` to `get_path`. Keep `/static/js` only if the node also uses it.
- The installer splits malformed lines such as `decoy host:443mask enable` into separate `decoy` and `mask` directives. If you edit `node.conf` yourself, run `sudo systemctl restart loft-node` afterwards.
- Make sure the client trusts the certificate and the hostname matches. Set `insecure_skip_verify: false` in each existing client profile, including any copies you imported.

The installer restricts `/var/log/loft-install.log` to root (0600) and omits command-line arguments. Older logs and their copies may contain values passed with `--token` or `--relay-key`. Replace any keys that other users could read.

```bash
journalctl -u loft-node -f
loft-node --version
sudo -u loft loft-node -dir /var/lib/loft -print-pub
```

Allow traffic to the host on 443/tcp and 443/udp through all upstream firewalls. QUIC and HTTP/3 use UDP.

---

## 5. Relay installation

On the relay host, set `RELAY_KEY` to the key issued for `ru1` and `CONTROLLER_PUB` to the controller’s Ed25519 public key (64 hex digits). Replace both example addresses.

The default controller accepts GET. Use `https://controller.example` for both `relay` and `replica`. Use `wss://controller.example/api/v1/sync` only if `fronts` includes `ws` and `ws_path` matches. The relay must trust the controller’s TLS certificate. For a private CA, install its certificate on each relay and standby.

```bash
sudo ./install.sh --role=relay \
  --id=ru1 \
  --controller=https://controller.example \
  --relay-key="$RELAY_KEY" \
  --controller-pub="$CONTROLLER_PUB" \
  --advertise=https://203.0.113.10
```

If you manage the controller in YAML, register the same `id` and `key_sha256` under `relays` and store the matching key in `{dir}/relays.keys`.
