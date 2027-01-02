# loft server panel

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

Open the [interactive prototype](index.html) in a browser. The standalone file uses Russian. The build includes English and Simplified Chinese. See the [brand assets](../../../docs/brand/) and the [panel installation guide](../README.md).

---

## 1. Overview

Each panel manages one server and has one owner. The panel installs and configures the loft node and the optional components the administrator selects under **Packages**. Panel accounts grant access to the management interface. Network members use an `lt_…` key to connect to loft.

Install the panel with `curl | sh` or the `.deb` package, then complete the five-step wizard in your browser. The last step lets you select packages. All packages are initially unchecked.

The language selector (EN / RU / 中文) appears in the header, on the sign-in screen, in the mobile menu and in the setup wizard. Your choice applies to the current browser. Set the panel’s default language in **Settings**.

Russian is the source language. `en.js` and `zh.js` contain the English and Simplified Chinese translations. `i18n.js` updates text on the current page. The translation test fails if either translation is missing.

## 2. Page layout

| Element | Layout and behavior |
|------|------|
| Top bar | 64 px high, with an Ink background and a logo from `docs/brand/svg`. Includes search (⌘K or Ctrl+K), the language selector and the account menu (login and role) with **My account** and **Sign out**. |
| Help | The question mark next to the title and **Help** in the mobile menu open a side panel with common tasks, troubleshooting tips and a link to the relevant guide. |
| Menu | 264 px wide, or 72 px when collapsed. At widths of 599 px or less, ☰ opens a full-screen menu. |
| Page | Padding is 0 at the top and 56 px at the bottom. Side padding is 32 px, 24 px at widths up to 959 px and 16 px on phones. The title uses 28 px type with 36 px line height (20/28 on phones), followed by a help button and a description. |
| Blocks | Each section contains a title, description, buttons and a table. Buttons are 40 px high with a 4 px corner radius and 16 px between them. |
| Tables | Rows are 48 px high. The first column stays fixed as the table scrolls horizontally. |
| Edit dialog | Centered, 500 px wide. On phones the dialog fills the screen and the action bar stays at the bottom. |
| Fields | Labels sit on the field border. |

The palette includes Ink `#1A1714`, Stone `#B7A99A`, Copper `#C67B3A`, Lamp `#E8B84A`, Snow `#F3EDE4`, Paper `#E8DFD2`, Mute `#8A7E72`. The interface uses Avenir Next. VLANs use Copper, Lamp, Stone and four additional muted colors.

## 3. Menu

| Group | Screens |
|-------|---------|
| Status | Overview |
| Internet | Adapters, External channels, Connection priorities (access policies · applying policies) |
| loft network | loft node, Members, Segments |
| Domains and mail | Domains (zones, records, certificates, DNS providers), Mail (with the mail server package) |
| Management | Packages, Users (list · roles · sessions · log), System (guard, backups, Linux accounts), Settings |

The panel hides pages and checkboxes that require a package until that package is installed.

## 4. Network segments and ports

The panel represents a loft network as a managed switch. Each member corresponds to an access port in exactly one segment. Each segment acts as a bridge with its own subnet, gateway, DHCP pool, DNS settings and `peers` policy. Segment subnets must not overlap.

The VLAN ID is a bridge setting. The default segment is untagged (ID 0) and displays “Not used”. Other segments have unique VLAN IDs from 1 to 4094 (`create vlan N`). Changing an ID updates `config member … vlan` and `rule vlan`. A VLAN without a CIDR provides only layer 2 isolation within the default network.

Open `#segments/<id>` to view a segment. ID 0 opens the default segment. The port menu controls membership. Tagged mode is unavailable because the node does not support VLAN trunks. In **Applying policies**, you can assign an internet access policy to an entire segment (`rule vlan N`). The panel uses `netconf.Network` and stores the entire configuration in `network.conf`.

| Tab | Contents |
|-----|------|
| Segments | Select a named tab to view port membership, VLAN ID and IP settings. Use **+** to add a segment. |
| Access rules | The VLAN access matrix shows the combined effect of ACLs and `peers`. Cells show any protocol, port or host restrictions. Use ↑ and ↓ to reorder ACL rules. The editor previews the resulting configuration line. |
| Network settings | Overlay network ID, MTU (1280 by default), peer-to-peer settings, the node’s upstream DNS server, session timers and routes |
| Config | Edits to `network.conf` update the switch diagram and vice versa. A parse error shows the line number and the node’s message. Apply remains unavailable until the error is fixed. |

The panel parser and renderer mirror `ParseCommands`, `RenderCommands` and `ParseACLLine` in `internal/netconf`. Output must round-trip through the Go code unchanged.

The panel keeps changes in a draft and shows a count of changed lines. **What changed** displays those lines in context. **Apply** reloads the network configuration without restarting the node. **Cancel** discards the draft.

## 5. loft node

**Main** shows the node role, version, start time, services listening on TCP and UDP port 443 and the number of member keys. It also provides restart controls and the service log. The role, client address (`advertise`) and certificate from **Domains** are read-only here. Change them in the wizard.

The listening address (`listen`) and transports are configurable. GET is enabled by default. Enable `ws`, `h2`, `quic` and `h3` individually. GET settings include `get_h2`, `get_down` and `pad_max`. If a web server shares UDP port 443 with the node, marked loft QUIC packets go to the node and other packets go to the web server.

**Masking** lists the upstream web servers (`decoy`), starting with the panel’s server. This tab also contains handshake masking (`mask`), the `pbk` key, the site directory and request paths.

**Relays and CDN** controls admission (`enrol`), relay weights, transports and retirement (`relays[]`), and CDN ranges (`cdn_peers`). The node reports relay status, connections and response times. A button fetches Cloudflare address ranges.

**Lists** manages named lists of domains, domain suffixes and subnets. You can create, import and edit lists. Clients receive signed lists, and egress rules can reference them.

**Access** shows the controller key and shared token settings. You can rotate the node token and configure session logging (`trace`).

With `decoy` enabled, QUIC and HTTP/3 remain available. The node advertises them as `quic_mark` and `h3_mark`. When masking is enabled, the member’s `loft://` link includes the `pbk` query parameter.

The panel keeps edits in a draft. **Apply** restarts the node, except when only relay settings change. Every five seconds the node reports which devices are online. **Members** shows the online count, total device count and last activity. **Segments** marks active ports.

## 6. Internet

**Addresses and routes.** The address table identifies primary, panel-managed and channel addresses. It shows the interface, gateway, listening services and PTR record. The route table shows the destination, next hop, interface and source (system, panel or channel). The panel manages only addresses and routes it created.

Changes take effect immediately. Confirm them within two minutes or the server reverts them, even if the panel is unavailable. Rebooting also discards unconfirmed changes. The panel saves its settings in `/etc/loft-panel/net.json` and applies them at boot.

**External channels.** Available sections depend on the installed packages. SSTP and proxies are built in. Each row has an on/off switch, a display name, the system name, a status (up, connecting, down, disabled or awaiting authorization) and a delete button. Display names can contain up to 40 characters and appear only in the panel. The panel assigns a permanent system name using the next available number (`wg0`, `ovpn0`, `zt0`, `sstp0`, `px0` or `xr0`).

| Section | Table | Dialog |
|---------|-------|--------|
| WireGuard (package) | Connection, address, peer, bytes sent and received, peer endpoint and latest handshake | Enter or generate a key pair, set the tunnel address and listening port, or import a `.conf` file. Each peer has a name, public and preshared keys, an endpoint, allowed subnets and a keepalive interval. Advanced settings include MTU and connectivity checks. |
| VPN connections | Connection, VPN type, server, bytes sent and received, address | SSTP settings include the server, credentials, authentication method (Auto, MS-CHAP v2 or PAP) and an option to skip certificate verification. For OpenVPN, paste the configuration or upload an `.ovpn` file and enter credentials. Imported routes exclude the default route. |
| ZeroTier (package) | Connection, network name and ID, local ID, IP address, bytes sent and received | Enter the 16-digit hexadecimal network ID and follow the authorization prompt. Advanced settings control whether the network supplies addresses and routes. |
| Proxies | Connection, type, address, login, bytes sent and received, upstream connection | Choose HTTP, HTTPS or SOCKS5, specify a host and port, and enter credentials if required. Advanced settings select the upstream connection and how to handle UDP (direct, via SOCKS5 or blocked). |
| Xray (package) | Connection, server, upstream connection, bytes sent and received | The panel parses `vless://`, `trojan://` and `ss://` links. The upstream connection can use WireGuard, OpenVPN, ZeroTier or a proxy. |

Select **Use for internet egress** to make a channel available in egress rules. **Internet availability check (Ping Check)** supports ICMP ping, a TLS handshake on a TCP port, a TCP connection or automatic HTTPS checks against ya.ru, nic.ru and google.com. You can disable the check or set its target, interval and failure threshold. WireGuard, OpenVPN and ZeroTier can accept incoming connections on the channel’s external IP address. Saved passwords and keys are hidden.

**Adapters** (`#adapters`, also available at `#addrs`) lists the host’s network interfaces, addresses and routes. You can enable **Internet availability check (Ping Check)** on the interface with the default route. If the check fails, the panel skips the direct route (`direct`) until connectivity returns. Choose **Save** or **Cancel** to finish editing.

**External channels** (`#channels`) groups WireGuard, VPN, ZeroTier, proxy and Xray connections. It also contains address list rules and inbound settings.

### Connection priorities

Under **Internet**, open **Connection priorities**. The two tabs, **Internet access policies** (`#iface-priorities`) and **Applying policies** (`#iface-priorities/use`), share the same list of policies on the left. The older address `#prio` still works.

Two built-in policies appear above the operator’s policies and cannot be deleted. **Default policy** applies to members without an explicit assignment. It includes the host’s default route interface and all channels enabled for internet egress. New channels appear at the end. **No internet access** has no channels and blocks internet access.

**Editing a policy.** The default and custom policies list the host adapter and eligible channels. Each row shows the display name, system name, type, status indicator and upload and download limits in Mbit/s. A dash means no limit. In failover mode, the active channel is marked “now”. The pencil opens **Speed limit**. Set each direction to 1–500 Mbit/s or turn the limit off. The limit is shared by all members using the policy.

Drag rows to set the order and select **Use** to include a connection. Confirm with **Save** or discard changes with **Cancel**. The options **Add new connections automatically** and **If none of them works** take effect immediately. The latter lets you choose between a direct connection and blocking traffic.

**Channel selection.** Failover uses the first working channel and switches to the next one on failure. Multipath assigns new connections to working channels in turn. Both modes skip channels that are disabled, disconnected or failing their connectivity checks.

**Applying policies.** Drag a member or tag from the right onto a policy on the left. A member rule takes precedence over a tag rule. Drop the item on **Default policy** to remove the assignment. Address list rules remain under **External channels**.

**Egress rules** match a member, a tag or an address list from `node.conf`. Each rule selects a policy, sends traffic directly or blocks it. The panel evaluates rules from top to bottom. Use the arrows to reorder them. Unmatched traffic uses **Default policy**. Each row ends with the channel order and a link to **Connection priorities**. The server’s own traffic, ICMP and DNS queries to the node always use the direct route.

**Inbound via channel** shows the channel, external address, address within the channel and listening services.

Each channel managed by the kernel has its own routing table and `oif` rule. Only node sockets bound to the channel use that table. The server’s default route stays unchanged. WireGuard subnets go into the main routing table. The node reloads `egress.conf` without restarting and handles SSTP and proxies directly. Xray runs as a separate service with a local SOCKS listener for each channel.

## 7. Packages

The package table shows status, version, ports, disk usage and available actions. You can install, configure, update, enable, disable or remove a package. Tools without a service, such as WireGuard, OpenVPN and SSTP, show “Installed” without an on/off switch. Removal requires confirmation and offers an option to delete data.

The base group includes the node, web server and panel. These components provide access to the panel and cannot be disabled or removed. Other groups cover protocol servers, VPN clients, mail (server, Rspamd and webmail) and protection (Guard and fail2ban). The protocol server group includes the Telegram MTProto proxy. Support for VLESS, Trojan and Shadowsocks through Xray-core is planned.

The MTProto package installs the version of 9seconds/mtg specified in the catalog, which also contains the SHA-256 checksum. The proxy listens on TCP port 8448 because loft-node uses port 443. The settings dialog provides a `tg://proxy` link for Telegram.

**Running now** shows the current job log. After success, **Last job** keeps the log visible for ten minutes. After failure, the log stays visible until the next job.

**Updates from releases** lets you select a GitHub Releases channel, schedule an update window and choose an update mode. The default is to check and notify. When a new release is available, **Update to X** appears. The panel verifies downloads against `SHA256SUMS` and supports rollback. The option to update packages alongside the panel applies to Xray when available.

## 8. Panel screens

### Sign-in and setup

The full-screen sign-in form (`#login`) includes a username, password, language selector and **Remember me**. With this option enabled, inactivity does not end the session. The cookie expires at the session lifetime configured in **Settings**. **Can’t log in** displays the password reset command `sudo loft-panel passwd admin`.

The setup wizard (`#setup`) starts with the administrator account. In **Domain and DNS**, choose Cloudflare, DigitalOcean, Namecheap or manual configuration. The table previews the proposed records. **Now** shows whether each record already exists, differs or is missing. The zone and registration expiry appear under the name.

The certificate step tracks Let’s Encrypt issuance using DNS-01 or HTTP-01. The first member receives a QR code and a `loft://` link. The final step offers optional packages. Select the mail server to see antispam and webmail. If you select any packages, the panel opens **Packages** to show installation progress. Reopen the wizard from **Settings**.

### Domains and certificates

**Domains** (`#domains`) lists DNS zones and certificates. Select a zone to open `#domains/<zone>`. You can bookmark this page and return to it after signing in. The **← Domains** link returns to the list. The page shows the DNS provider or manual mode, registration expiry, records, **Zone settings** and certificates for names in the zone.

When adding a domain, select a suggested zone or enter its name. Choose a saved provider account or manual DNS management. You can create A and AAAA records for the server names and a CAA record immediately. Mail records are managed under **Mail**. Removing a zone requires confirmation and leaves the provider’s records intact.

**DNS records.** The panel marks records it created and updates them when the server IP changes. For manual zones, **Check records** fills the **Check** column with the result for each record (present, missing or different). With nine or more records, you can search by name, type or value and filter by type.

The name and type of an existing record are fixed. MX and SRV records have a priority. TTL options are automatic, five minutes, one hour and one day. A and AAAA records can track changes to the server IP.

**Certificates.** Select **Issue certificate**, enter the names, choose HTTP-01 or DNS-01 and select where the certificate will be used (node, panel or mail if installed). You also choose the destination when uploading a PEM file. After issuance the destination is fixed. **Issue again** requests a replacement. Node and panel certificates cannot be deleted.

**DNS providers** lists saved provider connections. You can remove a connection or use **Check and add** to verify a new one. Namecheap also requires the API username. The panel shows which server IP to add to the provider’s allowlist.

### Mail

Enter a mail domain or select a suggested zone from **Domains**. Each domain uses `mail.<domain>` for MX, IMAP, SMTP and webmail. You can turn off mail delivery without deleting mailboxes. The panel generates the DKIM key. The selector is under **More**. You can also configure a catch-all address. When deleting the domain, choose whether to erase its messages.

The mailbox list shows the owner, quota usage, forwarding and status, along with aliases and the catch-all address. The mailbox dialog controls quota, forwarding copies, send-only mode and account status. It also provides client settings and a password generator. The password appears only once after saving.

The DNS table shows MX, A and AAAA records for the mail host, SPF records for the domain and host, DKIM, DMARC and PTR. In provider-managed zones, **Create missing** replaces an external MX record, such as a registrar’s forwarding service, with `mail.<domain>`. Existing SPF and DMARC records remain unchanged.

Use **Issue** to request a certificate for `mail.<domain>`. The page also shows service status, the queue, statistics for the last 24 hours and mail client settings. If Postfix or Dovecot rejects the new configuration, the panel restores the previous files and displays the error with an **Apply again** button.

### Package selection

Start with all packages or the current selection. Browse groups or search by name. Each row shows the package status and a checkbox. Base packages are locked. Antispam and webmail appear under the mail server. The footer counts the packages to install and remove. The option to delete data appears only when removing packages.

### System

**Protection** appears after you install Guard (fail2ban). It always monitors failed panel sign-ins. Monitoring for SSH and mail is optional. Requests for common scanner targets such as `/wp-login.php` or `/.env` trigger a ban on the first attempt. Bans apply to all ports. The panel uses the same thresholds for its sign-in limits.

The allowlist indicates whether it includes your address. Manual bans require a reason and last 24 hours, seven days or indefinitely. You cannot ban your own address, a loopback address or an allowlisted address. The table shows the reason and time remaining. Choose **Remove** to lift a ban.

**Backups** can run manually or at 04:00 daily or on Sundays. Choose a retention count and storage location. The server keeps the two most recent copies locally. Every backup includes the node and panel. Mail is optional. The panel encrypts each backup using a key tied to the recovery phrase. The server retains only the public key. The phrase appears once. Record it before choosing **Written down**.

**Restore** opens from the backup history, which also shows the outcome of each job. Select a backup from the history, a pre-restore snapshot or an uploaded file. Choose the components to restore and enter the recovery phrase. Only components present in the backup are available. The panel saves the current state before replacing any files.

**Storage** supports S3 (endpoint, bucket, path and keys), SFTP (the server’s key and the saved remote host key) and local directories. **Check access** creates and removes a test file.

**Linux accounts** lists root and users with UID 1000 or higher. Choose no sudo access, sudo with a password or passwordless sudo. You can set a password for sudo (shown once), manage SSH keys, lock accounts temporarily and decide whether to delete the home directory when removing an account. At least one account must retain key-based login and the ability to become root. A note below the table indicates whether sshd accepts password authentication.

### Users and permissions

Assign each user a role and set a password or issue an invitation. The invitation link appears once, expires after 24 hours and opens **Invitation to the panel**. Users can sign in with an API token. The panel shows each token once and lets you issue, replace or revoke it.

For each section, a role grants no access, view access or permission to make changes. The server checks permissions on every request. The menu shows only accessible sections. Administrators can end sessions, revoke tokens and filter the log of panel and API changes by **Who**.

### Overview

Six cards summarize the server. **Node** shows status, role, address, listening ports, transports, handling of other traffic, certificate, version and start time. **Members** counts enabled, online and disabled members. **Network** lists the primary and additional IP addresses, IPv6 and channel addresses.

The remaining cards cover domains, server resources (OS, CPU, memory, disk and traffic over the past day) and recent events. The events card requires access to **Users**. The mobile menu shows the node status at the bottom.

### My account

Open **My account** (`#me`) from the account menu or the mobile menu icon. All roles can access this page, including those without access to **Users**. It shows the login, role, permissions and last sign-in time. Changing the password requires the current password and ends your other sessions.

You can issue, replace or revoke your API token, end a session, end all other sessions or sign out. Copy a new token when it appears. It is shown only once.

### Search and activity log

Open search from the top bar or press ⌘K or Ctrl+K. Results include sections, members, connections, zones, mailboxes, users and packages visible to your role. Use ↑ and ↓ to select an item and Enter to open it in its section.

The log describes each change. Automated actions appear under “system”, including certificate renewal attempts and failures, DNS updates after an IP change, scheduled backups, automatic updates and sign-in blocks.

### Settings

Reopening the wizard starts at **Domain and DNS**. The panel address is read-only here. Change names and certificates in the wizard. Other settings include the default language (English, Russian or Simplified Chinese), server time zone for scheduled updates, inactivity timeout and session lifetime.

For outbound names in `.loft` files, select any combination of host, member and transport. By default the name combines member and transport, as in `bob-get`.

To send email notifications, configure an external SMTP server, port, encryption, sender, recipient and credentials. The password stays hidden after saving. You can send a test email. Notifications cover certificates expiring in 14 days, updates and rollbacks, node startup failures and failed scheduled backups.
### Footer and About loft panel

The **Runs on loft-panel &lt;version&gt;** button in the lower-right corner opens **About loft panel**, which describes the panel, developer, open-source components and version. The credit “Made with love ♥ by A³” stays in English. `/api/state` returns the version only to signed-in users.

## 9. Features that depend on the node

| Node capability | Panel features |
|-----|--------|
| Status API for leases, sessions, relays and traffic | Online indicators, last activity, counters and the port’s **Connections** tab |
| Multiple networks on one node | Adding a second network in Segments |
| Routing through a selected interface | Per-member egress rules |
| Support for routes and tags | Distributing routes to members |
| Proxy support in loft and SSTP clients | **Connect via** for these channels |
| The node assigns a persistent `instance_id`, ignores client-supplied IDs and supports device-specific ACLs. | Stable device labels and per-device access rules. The layer 3 overlay does not carry physical MAC addresses, so the panel identifies devices by `instance_id`. |
