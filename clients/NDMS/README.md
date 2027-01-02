# loft · KeeneticOS

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

The Entware client creates an **OpkgTun** interface for each connection. In KeeneticOS, use these interfaces to set connection priorities and routing policies. The settings page is available on the local network and uses your Keenetic administrator session.

Protocol: [docs/protocol.md](../../docs/protocol.md). Integration: [docs/ndms.md](../../docs/ndms.md). Plan: [PLAN.md](PLAN.md). UX: [design/DESIGN.md](design/DESIGN.md). Prototype: [design/index.html](design/index.html). Installer mock: [design/install.html](design/install.html).

`loft-ndms` serves the local web interface. For each enabled connection, it starts a child process with the `-session` flag. The interface in `clients/go/lanui` is for MikroTik.

## Scope

| On the router | Role |
|---------------|------|
| loft (get / ws / h2 / quic / h3 / l3) | loft overlay. One OpkgTun per connection. |
| VLESS, Trojan | Separate connections, each with its own OpkgTun. |
| SSTP, WireGuard, OpenVPN, IPsec, OpenConnect | Provided by KeeneticOS. |

NDM manages the default route. Before `interface OpkgTunN up`, the client pins each endpoint to the ISP interface with `ip route <ipv4>/32 <gateway> <ISP>`. For a directly connected link such as PPP, it omits `<gateway>`.

## Build

KeeneticOS **5.0+** (OpkgTun in policies). Components: OPKG, TUN/TAP. Entware on NAND or USB EXT4.

```bash
make -C clients/NDMS test
make -C clients/NDMS ipk       # aarch64: Giga, Peak, Hopper
make -C clients/NDMS ipk-all   # aarch64, armv7 soft-float, mipsel soft-float
make -C clients/NDMS dist      # the three ipk and .sha256 under dist/ndms/
```

Install the package on the router with `opkg install ./loft-ndms-<version>-<arch>.ipk`, substituting the downloaded filename. Open `http://<lan>:8090/`. In `/opt/etc/loft/client.yaml` the sample sets `keenetic.check_updates: true` for checks every six hours. If omitted, `check_updates` and each connection’s `enabled` flag default to `false`.

`prerm` removes OpkgTun0…OpkgTun15 only during uninstallation. Upgrades stop the process but preserve the interfaces and their connection priorities.

Dist publishes `loft-ndms-<version>-{aarch64,armv7,mipsel}.ipk` and a matching `.sha256` checksum file for each architecture. The panel installs a newer `.ipk` only if the latest `a3app/loft` release includes both files.

## Layout

```
clients/NDMS/
  cmd/loft-ndms   parent and -session child
  web/index.html      LAN page (the page that ships)
  pack/               S99loft, prerm, postinst, sample, mkipk
  design/             UX spec and the mock
```

## Setup wizard for Mac

The wizard’s interface is in Russian. Build it from the repository root with `make -C clients/NDMS/macOS`. Open `dist/ndms/wizard/Loft Keenetic.app`. The ad hoc signed app includes all three packages for the current version. It requires macOS 10.13 or later on Intel and macOS 11 or later on Apple Silicon.

Allow local network access. The wizard spends 7 seconds collecting Bonjour announcements for HTTP, HTTPS and SSH with names containing Keenetic, Netcraze, KN- or NC-, UPnP gateway replies and the Mac’s gateway addresses. It lists each IPv4 address once. Device names are hints. Verify the router’s address. If the device does not advertise any services or the network blocks multicast, choose **Ввести адрес вручную** (enter an address manually).

### Using the web interface

Use this method for NDMS 5 with OPKG support and internal storage. Enter the router’s local IPv4 address or domain name. The wizard uses HTTPS with certificate validation for a domain and HTTP for a private IPv4 address without a URL scheme. Check the address, click **Войти и установить** (sign in and install) and sign in to the router’s web interface as an administrator in the same window. No separate SSH login is required.

If Loft already responds, the wizard offers to open the panel. For a new installation, it checks the CPU and the storage assigned to OPKG. If no storage is selected, it downloads Entware for MIPSEL or ARM64. Install Entware beforehand on ARMv7. The wizard leaves any existing OPKG storage assignment unchanged. If it cannot identify the platform, use SSH.

The wizard transfers the archive through the built-in file manager, remounts OPKG storage and checks the Loft version through the web interface. Entware services stop temporarily. The existing `client.yaml` is preserved. Extracting the archive directly does not register an installation in Entware’s package database. On a new Entware system, change the default password the first time you sign in locally.

### Using SSH

1. Keep port 222 unless you changed it in Entware. Click **Подключиться** (connect).
2. If Entware responds, enter the root password in the wizard. Verify the host key fingerprint on first login. The wizard remembers the device key for this address.
3. If Entware is unavailable, check the port. Enter the Keenetic administrator credentials to prepare the router. Confirm component installation only if a temporary internet outage is acceptable. Wait for the router to reboot. For a new Entware installation, choose an EXT4 USB drive. If the router does not report its platform, the wizard prompts you to select it. Verify the platform before proceeding. ARMv7 requires an existing Entware installation.
4. After the compatibility check, click **Установить Loft** (install Loft). An update can interrupt active Loft connections. Once Loft starts, click **Настроить Loft** (configure Loft). If prompted, sign in to Keenetic and click **Вернуться в Loft** (return to Loft) in the same window.

The administrator and Entware passwords may differ. The app does not save them to disk. Run `make -C clients/NDMS/macOS test` for local tests without a router.
