# loft-panel

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

loft-panel is a web interface for configuring a single loft server. Use it to manage the node, networks, members, IP addresses, upstream connections, DNS records, domains, certificates, mail, packages and panel users without editing configuration files manually.

[Interface specification](design/DESIGN.md) · [Interactive prototype](design/index.html) · [HTTP API](../../docs/panel-api.yaml) (`/api/`, OpenAPI 3.1, Bearer tokens with the prefix `lpt_`)

## Features

Use the setup code to create the first owner account.

- Sign in and manage sessions in the panel. The CLI also provides `loft-panel passwd` and `loft-panel users`.
- **Segments** lets you edit `network.conf` in the switch view or the configuration editor. The node reloads the file without restarting. Only affected members reconnect. The panel supports automatic rollback.
- Applying membership changes creates or removes `lt_` keys in `members.keys`. To display a link, QR code or `.loft` file again, the panel reads the key from the node without storing a separate copy.
- The overview shows the current node status.
- The setup wizard walks you through creating the owner account, configuring DNS, obtaining a Let’s Encrypt certificate, adding the first member and installing packages. The panel can create A, AAAA and CAA records through Cloudflare, DigitalOcean or Namecheap. You can also add them manually.
- In **Domains**, manage DNS zones and records, request Let’s Encrypt certificates via HTTP-01 or DNS-01, or upload PEM files. The panel can update records through the provider’s API and verify records you add manually. It updates A and AAAA records when the server’s addresses change.
- In **Packages**, install, upgrade, disable or remove packages and follow each job in the log. The catalog includes the Telegram MTProto proxy, WireGuard, OpenVPN, ZeroTier and fail2ban. The base installation includes the node, nginx and SSTP.
- **loft node** lets you edit node.conf (listening addresses, transports, upstream web servers, masking, paths, relays, CDN ranges, shared token and session logging), manage address lists, rotate the node token and read the service log. The list of connected members comes from the node’s status file.
- **Users** lets you set permissions for each section (no access, view or change), send invitations, manage API tokens (`Authorization: Bearer lpt_…`) and sessions, and review the change log. The panel checks permissions on every request.
- In **Internet**, configure WireGuard, SSTP, OpenVPN, ZeroTier, Xray and proxies (HTTP, HTTPS or SOCKS5). Set exit rules and connection priorities, then assign the default policy (host adapter and all exits), deny access or use a custom policy. The panel reverts changes to server addresses and routes after two minutes unless you confirm them.
- Once you install the mail package, use **Mail** to manage mail domains, mailboxes, DNS records and the certificate for `mail.<domain>`.
- In **System**, configure fail2ban, create encrypted backups and manage Linux accounts.
- **Updates from releases** downloads the node and panel from GitHub Releases and verifies them against SHA256SUMS. If the services fail to start, the panel rolls back the update.

## Source tree

```
server/cmd/loft-panel       web server running under a dedicated unprivileged account
server/cmd/loft-panel-adm   privileged Linux service with a Unix socket and a fixed set of operations
server/panel/web            HTTP: /api, sign-in, embedded UI (ui/index.html + ui/live.js)
server/panel/adm            privileged operations on network.conf, members.keys and systemd services
server/panel/admproto       protocol between the panel and the privileged service
server/panel/catalog        package IDs, apt package names, GitHub binaries, repositories and systemd units
server/panel/auth           Argon2id, sessions, login limits
server/panel/store          users.json, settings.json
server/panel/debian         install.sh, .deb, systemd units, nginx site
lab/devstand                local test environment with a simulated systemctl
server/panel/design         interface specification and prototype
```

`make panel-ui` generates `web/ui/index.html` from `design/index.html`. It adds `live.js`, which loads data from the API for features that have a server implementation. The build also copies `en.js`, `zh.js` and `i18n.js` for the English and Simplified Chinese translations of the Russian interface. Opening the prototype directly from disk displays sample data.

## Install

Install the panel first. If the server does not already have loft-node, the installer uses the copy in the archive’s `node/` directory. On servers already running loft-node, it installs the panel alongside the existing node.

```bash
make dist-panel
```

Copy the archive from `dist/panel/linux-amd64/` to the server. For ARM64, replace `amd64` with `arm64` throughout. Run the following commands on the server.

```bash
tar -xzf loft-panel-*-linux-amd64.tar.gz
cd loft-panel-*-linux-amd64
sudo sh install.sh
```

For a DNS name, run `sudo sh install.sh --host panel.example.net` instead. To use Debian packages, run `make dist-node dist-panel` on the build host and copy both matching `.deb` files to one directory on the server. In that directory run the following command.

```bash
sudo apt install ./loft-node_*_amd64.deb ./loft-panel_*_amd64.deb
```

On a new VPS with nginx, the installer uses a public IPv4 address assigned to a network interface. If the server has several addresses, select one with `--host`. Behind NAT, specify a domain name and forward traffic to the server. Upgrades preserve the address and certificate.

Allow incoming traffic on TCP ports 80 and 443 in both the server and hosting provider firewalls. Before entering the setup code, check that your browser trusts the certificate at `https://<IP>/`. The panel requests a [160-hour IP address certificate](https://letsencrypt.org/docs/profiles/) using HTTP-01. If the first attempt fails, it retries after 15 minutes. It checks the certificate hourly and starts renewal 72 hours before it expires. Keep port 80 open. To check for errors, run `journalctl -u loft-panel -u loft-panel-adm -f`.

In the wizard, choose an IP address or your own domain for client connections. If the [subdomain service](../../docs/panel-names.md) is configured, you can also request a randomly generated name. The panel remains accessible by IP unless you assign it a separate hostname. To change addresses or release a name, reopen the wizard in Settings. Update any profiles that refer to a name you release.

If Let’s Encrypt limits certificate requests for a free subdomain, finish setup using the IP address. The panel saves the next retry time and switches the node to the subdomain when the certificate is ready. Existing profiles that use the IP address continue to work.

Both installation methods create the `loft-panel` user, route web requests to nginx on 127.0.0.1:8443 and start the panel services. Read the owner code with `sudo cat /var/lib/loft-panel/setup.code`. Rerun the installer to upgrade. Use `--uninstall` to keep data or `--remove` to delete it.

## Build and run locally

```bash
make panel          # loft-panel (host) and loft-panel-adm (Linux)
make panel-dev      # http://127.0.0.1:8091, setup code 000000-000000
go test ./server/panel/...
```

## Ports

```
:443  loft-node ── loft client ──▶ overlay
          └─ everything else ──▶ nginx 127.0.0.1:8443 ──▶ panel 127.0.0.1:8091, webmail
:80   nginx (ACME HTTP-01)
:4433 VLESS + REALITY / Vision (TCP)
:4434 Trojan + TLS (TCP)
:4435 SSTP + TLS (TCP, Accel-PPP)
:8388 Shadowsocks 2022 (TCP, UDP)
:8448 Telegram MTProto proxy (when the package is installed)
```

### SSTP server

Install **SSTP server** in Packages. Installation requires Linux with PPP and nftables, a TLS certificate for the node name, package repositories and access to GitHub. The installer verifies the SHA-256 digest of Accel-PPP 1.15.0 before building the server and Loft module together. Allow inbound TCP on 4435. The outbound SSTP client is a separate component.

Enable SSTP on a member card. **Show key → SSTP** provides a QR code, URI, `.loft` file and manual credentials. Clients must support port 4435, TLS and MS-CHAPv2. Each account permits one concurrent SSTP connection. The switch identifies the account, so issue separate accounts for separate devices.

Loft assigns IPv4 and DNS from the primary untagged segment. Tagged-only ports cannot use SSTP. Segment ACLs apply in both directions. TCP streams relayed by Loft arrive from the segment gateway. The device firewall must allow the destination port. Reissuing the key changes the SSTP credentials and device selector. Update any device-specific mappings. ACL changes terminate SSTP sessions to apply the new rules.

### VLESS, Trojan and Shadowsocks members

Install the server component and enable its protocol on the member card. Use **Show key** for the link and QR code. Allow only the required public ports in the firewall. Trojan uses the node TLS certificate. Shadowsocks clients must support two-key SS-2022 profiles.

Xray sends authenticated flows to the node on loopback at `127.0.0.1:18094`. On the first request the node checks admission, leases an IP and applies the member’s VLANs, ACL and egress policy. A new connection follows a segment change. Reissuing the member key also rotates the protocol links.

Each member and protocol pair occupies one session until 30 seconds after the last flow closes. These proxies carry TCP and UDP and cannot distinguish devices sharing one link. Use a Loft client for incoming port forwarding and ICMP.

## Security and recovery

- The privileged service checks the caller’s UID with `SO_PEERCRED` and accepts requests only from the panel account. The Unix socket has mode 0660. The service limits request size and rejects unknown operations and JSON fields.
- The panel validates `network.conf` with the node’s parser before writing it. It replaces the file atomically, calls `fsync` and preserves the previous version as `network.conf.prev`.
- Each change request must include the SHA-256 hash of the file the editor opened. This prevents one administrator from overwriting another’s changes.
- When you apply changes, the panel sends SIGHUP to the node. If the service unit has no ExecReload directive, the panel restarts the node. If `loft-node` is still inactive a few seconds later, the panel restores `network.conf` and `members.keys` and reloads the configuration.
- For package operations, the browser sends only package IDs. The catalog supplies apt package names, repositories, embedded signing keys, SHA-256 checksums for GitHub archives, systemd units and data directories. The privileged service uses `systemd-run` to run one job at a time in the transient `loft-panel-job` unit. The job runs outside the service’s sandbox and continues if either service restarts. The files `job.json` and `job.log` are in `/var/lib/loft-panel-adm`.
- The panel installs only the release found during the latest update check. It verifies downloads against `SHA256SUMS`. If either the node or the panel fails to start, the installer restores the previous binaries for an archive installation or reinstalls the previous `.deb` packages. By default, the panel checks for updates and notifies the administrator.
- Creating the first owner account requires the setup code in `/var/lib/loft-panel/setup.code`.
- Browser sessions use a cookie with HttpOnly and SameSite=Strict, plus Secure over HTTPS. Requests also carry a CSRF token in a header. The panel returns HTTP 421 for unknown `Host` values.
- Five failed sign-in attempts within ten minutes block the client address for 24 hours. With `decoy_proxy enable`, the node passes the client address to nginx. Otherwise all requests appear to come from 127.0.0.1. In that case the panel delays sign-in attempts for the affected account by up to 30 seconds and leaves the shared address unblocked.

## Features that depend on the node

| Node capability | Panel features |
|-----|--------|
| Status API for leases, sessions, relays and traffic | Online indicators, last activity and traffic counters |
| Multiple networks on one node | Adding a second network in Segments |
