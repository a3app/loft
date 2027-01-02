# Running loft

**English** · [Русский](guide_ru.md) · [中文](guide_zh.md)

This guide covers version 1.0.77 of the reference implementation of loft/1.0.

See the [protocol specification](protocol.md) for message formats and the [architecture overview](architecture.md) for the roles of the client and node.

---

## 1. Build

Install Go 1.26.0 or later. Run the build commands from the repository root.

```bash
make test
make node
make client    # dist/clients/go/loft
make probe     # dist/clients/go/loft-probe
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg  (Applications symlink)
make macos-dmgs BUMP=0  # both arm64 and x86_64 DMGs (CI)
make android   # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios       # dist/clients/iOS/loft.app (macOS) + iphonesimulator/loft.app
make windows   # dist/clients/Windows/x64 and x86
make dist      # node tarballs/.deb + CLI archives
```

```bash
go test ./...
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o loft-node ./server/cmd/loft-node
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft ./clients/go/cmd/loft
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft-probe ./clients/go/cmd/loft-probe
```

`loft`, `loft-bench` and `loft-node` accept `--version`. Use `loft-front -h` or `loft-probe -h` to list the helper’s or probe’s options.

`make client` builds `dist/clients/go/loft`. `make probe` builds `loft-probe`. The macOS app also needs `loft-front`:

```bash
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft-front ./clients/go/cmd/loft-core
```

---

## 2. Node roles

The **controller** manages member keys, address leases, ACLs and the key used to sign the roster and address lists. It MAY accept member connections on port 443.

A **relay** terminates the external TLS connection and forwards the decrypted traffic to the controller over a trunk connection. The relay’s IP address can change. The controller maintains member identities and overlay IP addresses.

Set `role` to `controller` (default), `relay` or `replica` for a standby controller. All three use `loft-node`.

---

## 3. Overlay network

Save the network configuration in `{dir}/network.conf`. The node also accepts the legacy file `{dir}/network.yaml` and requires one of these files to start.

```
network home
name home
enable
ipif overlay 10.8.0.0/24
  gateway 10.8.0.1
  pool 10.8.0.10 10.8.0.220
  mtu 1280
  peers hub
  p2p enable
  dns enable
  dns 10.8.0.1
  dns upstream https://1.1.1.1/dns-query
  dns upstream https://8.8.8.8/dns-query
  listen 0.0.0.0 443 front ws
create member alice
config member alice multi enable 4
config member alice key_sha256 <hex>
enable member alice
ip access-list overlay
  permit tcp host 10.8.0.2 host 10.8.0.5 eq 22
```

The client reads `dns.servers` from Status. If the list is empty it uses the overlay gateway. To leave system DNS unchanged, use `dns disable` in `network.conf` or set `dns.enabled` to `false` in a legacy `network.yaml`.

The Go client's built-in TUN resolver sends gateway queries through the Loft session. It tries Cloudflare (`1.1.1.1`) first, then Google (`8.8.8.8`) on timeout, connection failure, SERVFAIL or REFUSED. The backup takes priority for 30 seconds. Both providers may see the requested names. The node reaches them over UDP or TCP on port 53. Without a session the client never sends these requests over the physical interface. Other DNS addresses in the profile are used as configured.

Queries that reach the node's gateway on port 53 use `dns.upstream`. The node supports DNS-over-HTTPS (`https://`), DNS-over-TLS (`tls://`, port 853), and UDP/53 with TCP retry for truncated replies. The `quic://` scheme is reserved. An empty list defaults to Cloudflare and Google over HTTPS. Explicit lists never gain extra public resolvers. NXDOMAIN and successful empty replies are final.

A member key consists of `lt_` plus 48 hex characters (24 bytes). `network.conf` stores SHA-256. The node stores the plaintext key in `{dir}/members.keys` (mode 0600), because HMAC and HKDF cannot run from the hash. An operator can re-read that file to emit client YAML again. Old configs may still carry `keep_keys`; the node ignores it.

For a manual setup, generate a separate key for each member. Replace `<hex>` above with the 64 hex digits from the second command. Store the key itself as `alice: lt_…` in `{dir}/members.keys` and set `token` in Alice’s client profile to the same value.

```bash
MEMBER_KEY="lt_$(openssl rand -hex 24)"
printf '%s' "$MEMBER_KEY" | openssl dgst -sha256
```

**Reloading the configuration.** Run `systemctl reload loft-node` (SIGHUP) to reread `network.conf` and `members.keys` while the node is running. The node disconnects members whose entries were removed, disabled or changed. Unaffected members stay connected. A change to settings negotiated during Hello makes all clients reconnect. These settings include the CIDR range, gateway, MTU, peers, p2p, DNS, routes, VLANs, session timers and, when p2p is enabled, access rules. If a file fails to load, the node logs the error and keeps the previous configuration. Changes to `node.conf`, the certificate or the token require a restart.

**Exit channels.** By default members leave through the server's own route. `egress.conf` next to `network.conf` (written by loft-panel) sends them elsewhere:

```
channel wg-nl dev wg-nl check ping probe 1.1.1.1 every 10 fails 3
channel wg-fi dev wg-fi
channel px socks5 192.0.2.40:1080 user u pass "p w" udp proxy check tcp probe example.com:443
channel web http 192.0.2.41:3128 tls
channel office sstp vpn.example.org:443 user office pass x auth mschapv2
prio main wg-nl wg-fi px then direct limit wg-fi 50/10
prio both wg-nl wg-fi then direct multi
prio work office then block
rule member bob via work
rule tag staff via main
rule list blocked via main
default via main
```

The node checks rules in order and uses `default` if none match. Each rule selects a priority list, `direct` or `block`. The node tries the channels in list order and uses the `then` action if none are available. It skips channels marked `off`, channels without an interface, and channels that failed a connection attempt in the last 20 seconds or failed a health check.

**Health checks.** Use `check ping` for kernel interfaces, `check tcp` for a TCP connection or `check tls` to include the TLS handshake. With `check auto`, a successful HTTPS request to any of ya.ru, nic.ru or google.com is sufficient. The `every` setting specifies the interval in seconds (10 by default). After `fails` consecutive failures (3 by default), the node marks the channel unavailable. One successful check restores it. The `direct check KIND …` directive checks the host’s default route. While this check fails, priority lists skip `direct`.

**Channel selection.** Older configurations can name a channel directly. Its `fail` chain determines the next action (another channel, `direct` or `block`). With `multi`, the node assigns new TCP connections to available channels in turn. UDP traffic from one member to the same host stays on one channel. The `limit CHANNEL IN/OUT` directive sets a shared limit in Mbit/s for users of that list. IN refers to traffic toward members. A value of 0 removes the limit.

A proxy can use another channel through `via`. The `dev` directive binds the socket to an interface with SO_BINDTODEVICE. The panel configures `ip rule add oif DEV lookup TABLE` and a default route in TABLE. These rules apply to TCP streams and member datagrams. ICMP and DNS queries to the node take the direct route. The node reloads the file on SIGHUP and writes channel status, byte counts and connection counts to `egress-status.json` every 5 seconds.

`LOFT_TOKEN` is the node secret used by mask. Clients authenticate with individual keys from `members.keys`. For compatibility with older single-token networks, `auth shared enable` (`auth_shared: true` in YAML) allows clients to use `LOFT_TOKEN` only when the member key list is empty. As soon as a member key exists, the node stops accepting its own token from clients. New installations use `auth shared disable` and issue a key for `operator`.

Set `member_id` and the corresponding `token` in the client’s YAML file. During the Hello exchange, the node derives `member_id` from the key that passed authentication.

| `peers` | Overlay Open to another member |
|---------|--------------------------------|
| `hub` | Reset `policy_drop`. Internet Open unchanged. Managed CIDR behind a member still splices. |
| `mesh` | Direct TCP if `p2p` allows, otherwise splice through the node. |
| `vlan` | As mesh, same VLAN only. |

**Multiple VLANs on one port**

The existing port `alice` has one untagged segment (✓) and two tagged VLANs (T). In Segments, show the other segments and edit the cells or open the port to edit all memberships together. A dash removes a membership.

```
create vlan 10 name home
config vlan 10 cidr 10.8.10.0/24
create vlan 20 name office
config vlan 20 cidr 10.8.20.0/24
create vlan 30 name devices
config vlan 30 cidr 10.8.30.0/24
config member alice vlan 10
config member alice tagged 20 30
```

With `peers vlan` the node selects the source lease for the destination segment and applies the ACL. A device uses one session. Only its primary address can be static. Additional addresses come from their VLAN pools. If a pool is full, the entire admission fails. ACL groups (`tags`) are independent of `tagged`.

For a tagged-only port replace `config member alice vlan 10` with `config member alice native none`. The lowest tagged VLAN supplies the primary IP, DNS and egress policy. A port with no memberships cannot connect.

Loft routes IPv4 through one TUN. The node supplies addresses and routes, switches traffic centrally with P2P disabled and does not transport Ethernet 802.1Q frames. Upgrade the node and client first. Older clients can use only the untagged segment. Changing memberships reconnects the port.

Optional commands: `create vlan`, `ip route DST VIA|member ID|tag NAME` (next hop is an overlay IP, a member id, or the first live/sticky member with that tag), `ip access-list` (Cisco extended ACL, first match, `permit`/`deny`, `tag NAME` / `group NAME`, `default deny`), `config member ID tags …`, `session` timers (`handshake_ms`, `idle_ms`, `keepalive_ms`, `lease_hold_ms`, `gap_hold_ms`, `ttl_ms`) and `session rate_bps`. `ttl_ms` is the live-session max (0 = off). `lease_hold_ms` is IP hold after disconnect. `rate_bps` is the bulk Data/Dgram cap for a member session, both directions (0 = off). Override with `config member ID rate_bps N`.

The following `session` settings are the defaults. The `_ms` values are milliseconds. The maximum effective `gap_hold_ms` is 600000, and `ttl_ms` is capped at seven days. A zero `ttl_ms` or `rate_bps` disables that limit.

```
session handshake_ms 10000
session idle_ms 120000
session keepalive_ms 15000
session lease_hold_ms 45000
session gap_hold_ms 8000
session reconnect_min_ms 200
session reconnect_max_ms 8000
session reconnect_fast_n 5
session reconnect_fast_for_ms 8000
session ttl_ms 0
session rate_bps 0
```

For this example, start with the network above, change `peers hub` to `peers mesh` and issue `lab` its own member key. Substitute the hash of that key for the new `<hex>`.

```
create member lab
config member lab ipaddress 10.8.0.5
enable member lab
config member lab key_sha256 <hex>
config member lab tags lab db
config member alice tags ops
ip route 192.168.10.0/24 member lab
ip route 10.20.0.0/16 tag lab
ip access-list overlay
  default deny
  permit tcp tag ops tag db eq 5432
  permit ip tag ops 192.168.10.0/24
session ttl_ms 86400000
```

`default deny` still allows DNS access to the overlay gateway. Without this rule, mesh connections between members remain open. The node includes the subnet in Status for all members except the one whose overlay IP matches VIA. That member already has access to the LAN. For a TCP Open to `192.168.10.5:22`, the lab member connects to `192.168.10.5:22`. For an Open to its overlay address, it connects to `127.0.0.1:port`. Direct P2P uses the ACL from the policy field in Status. Older versions of Status omit policy and skip this check.

The client MAY set `p2p: false` to route all connections through the hub. Direct TCP: the client listens, announces `loft.peer:<port>` plus a 32-byte X25519 public key, and Status carries the host the node observed on TLS. The connection is encrypted from its first byte (pair ECDH and fresh keys) and has no fixed bytes. Behind NAT the attempt fails and the same flow uses the node. Through a relay the observed host is the relay. The client re-handshakes at about 80% of `session_ttl_ms`.

---

## 4. Controller

Start with `server/configs/server.yaml`. Set `advertise` and the TLS file paths, prepare the data directory as above and supply the node secret in `LOFT_TOKEN`.

```bash
export LOFT_TOKEN
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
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
| `--version` | Show program and protocol versions and exit. |

| Field | Meaning |
|-------|---------|
| `listen` | With `-c` the default is `:443`. Without `-c` the node uses the first network listener or `127.0.0.1:7643` if none is configured. `-listen` overrides either value. |
| `metrics` | Prometheus listen address, for example `127.0.0.1:9101`. Metrics are available at `/metrics` on this listener only. Omit the field or set it to `off` to disable metrics (the default). |
| `cert` `key` | The node’s TLS certificate and private key. With decoy and mask enabled, the client sees an end-entity certificate with the target site’s identifying details. |
| `token` | Node secret. The node reads `LOFT_TOKEN` only if `token` is empty. Member keys are stored in `members.keys`. |
| `get_path` `ws_path` `h2_path` `h3_path` | GET defaults to `/static/v3/build`, WebSocket to `/api/v1/sync`, and both HTTP/2 and HTTP/3 to `/api/v1/tunnel`. |
| `get_h2` | All GET requests share a limit across 1–4 HTTP/2 connections. The default is 1 on `plain` and 4 on `tight`. In YAML, 0 also selects the default. In `node.conf`, omit the directive to use the default. |
| `get_inflight` | Concurrent GET limit for direct connections without a CDN, 1–96, default 8. For high RTT links try `get_inflight 96` in node.conf and `inflight: 96` on the client outbound. Compare `-get-inflight 48` and `-get-inflight 96` in loft-bench. Larger windows increase server load. Reduce the limit if latency rises or HTTP 429 occurs. Ignored for `tight` and named CDN profiles. |
| `get_down` | Maximum GET response body size in bytes (`get_down` in Status). The node reads at most this much data from the mux per request. The range is 16 KiB to 1 MiB. The default is 262144 bytes (256 KiB). |
| `pad_max` | Maximum concurrent padding GET requests while idle (`pad_max` in Status, byte 6 of CmdTune). The range is 1–16 and the default is 8. The limit cannot exceed `inflight`. The client can use fewer requests. |
| `fronts` | Empty = `get`. List `ws`, `h2`, `quic`, `h3` to opt in. `connect` is mux-off HTTP CONNECT splice; off unless listed. `l3` is HTTP/2 CONNECT then IP datagrams; off unless listed |
| `inner` | Extra data ciphers the node may confirm: `clear`, `aes`, `aegis`, `hiae`. Empty = ChaCha20-Poly1305 only. ChaCha20-Poly1305 stays allowed and cannot be disabled. `get` never confirms `clear`, `aes`, `aegis`, or `hiae`. A restart applies it. SIGHUP does not re-read `node.conf`. The same options appear on the panel’s Node page. |
| `cc` | Congestion control clients may ask for: `bbr`, `fixed` (`off` or empty = every session stays on the system default). The client requests an algorithm and the node decides whether to allow it. Only sessions over QUIC switch (`quic`, `h3`, or `l3` over HTTP/3); TCP fronts keep the kernel's default. Not through a relay, not on `get`. A restart applies it. |
| `cc_max_up_mbps`, `cc_max_down_mbps` (`node.conf` → `cc_max UP DOWN`) | Maximum upload and download rates for `fixed`, in Mbit/s, from the client’s perspective. A value of `0` removes the limit for that direction. |
| `edge` | GET profile, `plain` or `tight` (0 or 1 in Status). The `tight` profile limits cookies to 16 KiB and allows 16 concurrent requests with a 6-second timeout. It is intended for CDNs and reverse proxies that drop bursts of large HEADERS frames. The default is `plain`. |
| `decoy` | `host:port` list. First entry is the node identity. Empty = off |
| `decoy_proxy` | With `true`, each forwarded TCP connection begins with a PROXY v1 line containing the client address. Use this only with a server you control that accepts PROXY headers, such as nginx with `listen … proxy_protocol`. Disabled by default. UDP is unaffected. |
| `mask` | In mask mode the node presents an ECDSA certificate based on the target site during the handshake. Probes still reach the origin. |
| `role` | `controller` (default), `relay` or `replica` |
| `advertise` | Public URL of this front in the roster |
| `roster_path` | Public GET, default `/static/v3/manifest.json` |
| `auth_shared` | Defaults to `false`. Set `true` (`auth shared enable` in `node.conf`) to accept the node secret when `members.keys` is empty. |
| `relays` | For each relay, set `id` and `key_sha256` and store the matching key in `{dir}/relays.keys` (0600). Optional fields are `url`, `decoy`, `fronts`, `weight`, `path`, `mask_pub`, `drain`, `replica` and `auto_promote`. |
| `lists` | Name → addresses. A leading `.` or `*.` is a suffix; a CIDR is kind 3; any other string is an exact domain |
| `lists_path` | Public GET, default `/static/v3/lists.json` |
| `canary` | Defaults to `fat_hello: true`, `split_hello: false` and `pad: 0` (0–2048 bytes). |
| `cover_dir` | Static site root. Empty = built-in page |
| `replicas` | Unsigned extra `host:port` for failover |
| `quic_alpn` | Default `h3` |
| `controller_key` | Path to the signing seed (default `{dir}/controller.seed`) |
| `trace` | Session log path. Empty disables logging. |
| `cdn` | With `cdn: yandex` and no explicit `edge`, the node selects `tight`. |
| `cdn_peers` | CDN source networks in CIDR notation (`cdn_peer` in `node.conf`) |

On first startup or when you run `-print-pub`, the controller generates a random signing seed and stores it in `{dir}/controller.seed`. The seed is independent of the token. Give the public key to clients as `controller_pub`. To replace the key without reissuing clients: `loft-node -dir {dir} -roll-key 30` (or the panel, Access → Change key), then restart; clients and relays that pin the old key follow a signed hand-over for 30 days (protocol §10.4).

The roster includes `advertise` and relays that send heartbeats and are not draining. If the controller misses three heartbeats (about 30 seconds) or the `ctl` stream closes, it removes the relay and increments the roster serial number.

Paths SHOULD look like assets or APIs of an ordinary site. The reference implementation uses `/static/v3/build`, `/api/v1/sync`, `/api/v1/tunnel`, `/static/v3/manifest.json`, `/static/v3/lists.json`.

---

## 5. Relay

Edit `server/configs/relay.yaml`. Replace the sample addresses and `controller_pub`, supply the relay’s own `LOFT_TOKEN` and TLS files, and place the enabled network configuration and `relay.key` in `/var/lib/loft-relay`.

```bash
./loft-node -c server/configs/relay.yaml -dir /var/lib/loft-relay
```

| Field | Meaning |
|-------|---------|
| `role` | `relay` |
| `id` | Must match `relays[].id` on the controller and the id its key was issued for |
| `controller` | Hub URL: `wss://host/api/v1/sync` or `https://host` |
| `advertise` | URL clients use for this edge |
| `decoy` `mask` | Identity of this IP |
| `controller_pub` | The controller’s public key (64 hex); slices signed by any other key are refused |
| `{dir}/relay.key` | The key the controller issued for this relay (mode 0600). `LOFT_TOKEN` here is this relay’s own secret (mask), not the controller’s |
| `fronts` | Fronts this edge serves |
| `controller_alt` | Additional controller URLs, tried in order |
| `promote_after` | Seconds before automatic promotion (default 300). In `node.conf` the minimum is 60. Only one standby may have `auto_promote` enabled. |
| `cert` `key` | Public TLS of this IP |

The relay sets the `relay` capability in Hello when it opens a trunk connection. It then opens the `ctl:1` control stream (enrol, beat) and a `hub:1` or `hub:2` stream for each member.

Configure the host, certificates and DNS separately. The relay registers with the controller by sending an enrol message.

### Standby controller

A standby controller is a relay that stores a copy of the active controller’s state and can take over if it fails. In the panel, select “Standby controller” (`relay … replica` in `node.conf`). Install the relay with `--role replica`. The installation command already includes the controller’s address.

After `enrol_ok`, the controller sends `network.conf`, `members.keys`, `relays.keys`, `controller.seed`, `controller.roll`, `controller.epoch`, `lists.conf`, `node.conf` and the node token. It repeats the transfer whenever any of them changes. The standby saves the copy in `{dir}/standby`. The panel shows when the last copy arrived. Each relay tries the controller addresses in the order listed by its installation command (`controller URL standby-URL …`), starting with the active controller.

If the controller becomes unavailable, run these commands as root on the standby server.

```bash
loft-node -dir /var/lib/loft -c /etc/loft/node.conf -promote
systemctl restart loft-node
```

The standby takes over as controller. It retains the member list, relay keys, controller key and mask secret, so clients and relays can keep using their links. It also keeps its own address, certificate and decoy site. Clients find the new controller through the roster. Relays use their controller lists.

Reinstall the old controller as a standby to prevent both controllers from running at once. Relays check all controller addresses every two minutes. If the old controller starts, the first relay to reach it sends the takeover record. The old controller writes `fenced` to its node directory and stops. It cannot start as a controller again until that file is removed.

**Automatic promotion.** Select “Promote automatically” for the standby (`auto_promote` on its relay line). Each relay reports whether it can reach the controller. It signs and timestamps each report and sends it by HTTPS POST to each standby’s public address. These addresses follow the primary address on the relay’s `controller` line. Reports reuse a connection every 10 seconds (±2 seconds) and require no extra port.

The standby takes over only if it cannot reach the controller for `promote_after` (300 seconds by default) and a majority of relays, at least two, have reported the same failure within the last 30 seconds. A failure confined to the link between the two controllers does not trigger a takeover. The standby writes `promoted` in `{dir}` and exits. systemd restarts it as the controller using the saved copy. Run `loft-node -c /etc/loft/node.conf -dir /var/lib/loft -promote` to persist the change in `node.conf` and `loft.env`.

---

## 6. Client

In `clients/go/configs/client.yaml` set `token` to the member key and replace the example URL and path. For a direct connection remove `cdn: yandex`. For a SOCKS5-only test remove `listen.tun`. Run curl in a second terminal.

```bash
./dist/clients/go/loft -c clients/go/configs/client.yaml
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

Local listeners: SOCKS5 (`127.0.0.1:1080` in `client.yaml` and the GUI). CLI `loft` / `loft-front` without an explicit port bind `127.0.0.1:18080` so they can run alongside the desktop client. Set `tun: auto` to enable TUN. `-if en0` (or a local/gateway IPv4) pins front sockets to that path; same flag on `loft-front`, `loft-probe`, `loft-bench`. `loft-front` / `loft-bench` `-h2-max-age` is YAML `h2_max_age_ms` (0 = keep until error).

When the network changes (Wi-Fi, LTE or VPN), the client keeps SOCKS and TUN available, retains its overlay IP address and leaves the helper process running. GET opens a new HTTP/2 connection over the new route and keeps the same sid and mux session. Other transports enter the Park state. The client resumes the session with a new `0x02` message and the original `instance_id`. With `hold` enabled, the node preserves mux streams and their TCP connections for `gap_hold_ms` (8 seconds by default). A Leave message ends the session immediately.

The `pause: starlink` setting in the client YAML pauses mux Data frames during predicted low Earth orbit satellite handovers, which occur every 15 seconds. Control frames continue to flow. This setting is local to the client.

### Overlay egress probe

`loft-probe` checks ICMP, TCP, UDP, DNS, HTTP, and HTTPS through loft without rewriting system routes and without opening utun. Use it when ping works and sites do not, or when default-route is off.

```bash
make probe
./dist/clients/go/loft-probe                                          # icmp + tcp + dns + http/https
./dist/clients/go/loft-probe 8.8.8.8                                  # ICMP echo via the overlay
./dist/clients/go/loft-probe -proto tcp 1.1.1.1:443
./dist/clients/go/loft-probe -proto https https://example.com/        # HTTPS status and round-trip time
./dist/clients/go/loft-probe -via socks -proto tcp example.com:443    # live loft SOCKS, no extra session
./dist/clients/go/loft-probe -c "$PROFILE" 8.8.8.8
./dist/clients/go/loft-probe -if en0 -c "$PROFILE" 8.8.8.8
```

HTTP and HTTPS probes show the host, port, status code and round-trip time. The request includes the path and query, but the output omits both, along with credentials, fragments and response content. Use `-bytes N` to read up to N bytes or `-upload N` to send N bytes and measure throughput.

`-via auto` (default) tries an SSTP profile first, then mux, then SOCKS5. `-via mux` opens a separate GET, WS, H2, QUIC, H3 or L3 session and supports ICMP. `-via socks` skips ICMP and connects to `127.0.0.1:1080` by default. For the CLI default, add `-socks 127.0.0.1:18080`. Set `PROFILE` to the path of an existing YAML profile. The SSTP client requires TLS 1.2 or later, even when certificate verification is disabled.

| Field | Meaning |
|-------|---------|
| `token` | Required member key |
| `member_id` | Member identifier associated with the key |
| `edge` | Optional URL to try first for GET |
| `pause` | Empty by default. `starlink` enables scheduled pauses. |
| `instance_id` | Optional instance ID. If omitted, `loft` persists it beside the profile, replacing the extension (`client.yaml` → `client.instance`). |
| `select` | `auto` (default) tries all configured outbounds. A name or type selects the first match. |
| `fronts` | Extra filter. Empty = outbound types (stock is GET) |
| `inner` | Requested data cipher: `clear`, `aes`, `aegis`, or `hiae`. Empty or `chacha` omits the Hello byte (ChaCha20-Poly1305). The node confirms that id or the session stays on ChaCha20-Poly1305. `get` stays ChaCha20-Poly1305. `loft-front -inner` is this field. iOS, Android, and macOS clients include HiAE only when built with `-tags hiae` (`HIAE=1`). AEGIS-128L is in every build. |
| `cc` | The client can request `off` (default), `bbr` or `fixed` for a direct QUIC connection (`quic`, `h3` or `l3` over HTTP/3). The node reports the mode both sides will use. If the requested mode is unavailable, the default applies. TCP uses the kernel default. Leave `off` selected on networks that flag unusual traffic patterns. |
| `cc_up_mbps`, `cc_down_mbps` | For `fixed`: how fast this client sends and how fast it can receive, Mbit/s. Set them to the real line speed: fixed rate does not slow down on loss. `0` leaves that direction on the default. |
| `disorder` | Experimental in 1.0.77 and off by default. The start of the outer ClientHello to the node is sent with IP TTL 1 and resent by the kernel with the normal TTL, so a DPI box that does not keep reordered segments misses the server name. TCP fronts only; adds about 200 ms to each new connection; may hurt where only listed names pass. Replaces `split_hello` on that connection. loft-front: `-disorder`. |
| `l3_shape` | Experimental in 1.0.77 and off by default. Asks the node to shape the `l3` front against "TLS inside TLS" detection: the start of each TCP flow is corked up to 12 ms and padded to a size step, and the first data of a flow from the other side is answered at once with padding. The node must confirm support in Status (capability bit 48). loft-front: `-l3-shape`. |
| `bootstrap` | URL of the roster fetched before authentication. Use HTTPS with a trusted certificate. The client rejects redirects for both the roster and address lists. HTTP requires a previously pinned controller key. |
| `controller_pub` | The controller’s 32-byte Ed25519 public key. The Go client accepts 64 hex digits, standard Base64 or unpadded Base64url. It uses the key to verify the roster and address lists. |
| `tofu` | Off by default. If `controller_pub` is empty, `true` pins the first key that verifies a signature. A downloaded manifest can establish this pin only over verified HTTPS. An invalid `controller_pub` disables this fallback. |
| `outbounds` | At least one entry, each with `type` and `url`. |
| `use` | List name → `direct` \| `via` \| `drop` |
| `default` | Action when no list matches (default `via`) |
| `p2p` | `false` disables direct overlay attempts. Direct TCP is encrypted (pair ECDH) |
| `lists_url` | Override GET for address lists |
| `listen.socks5` | An omitted or empty address selects `127.0.0.1:18080` in `loft`. Set `"off"` to disable SOCKS5. |
| `listen.tun` | Empty = off; `auto` creates utun |
| `listen.tun_addr` | Prefix for the TUN; the address is the overlay IP from Status |
| `listen.kill_switch` | Keep the system default route disabled after TUN disconnects |
| `listen.http` | LAN operator page (MikroTik `:8090`) |
| `listen.http_pass` | Optional password for that page |
| `listen.bind` | Same as `-if`; CLI `-if` wins |
| `listen.uplink` | RouterOS WAN name for container egress (`ether1`, `lte1`) |
| `listen.gateway` | `nat` (default) or `route` to preserve LAN source addresses |

To compare these experimental options with them off, use `loft-bench` (run `loft-bench -serve 0.0.0.0:9474` on the node first; for `l3` pass `-origin <node address>:9474`, since the node does not forward `l3` to its own loopback):

Enable `h2` and `l3` on the node. Set `MEMBER_KEY` to a valid member key and replace the two example addresses with the node and test origin addresses.

```
make bench
./dist/clients/go/loft-bench -url https://node.example:443 -token "$MEMBER_KEY" -type h2,l3 -origin 203.0.113.5:9474 \
  -disorder -l3-shape -ab 10 -csv run.csv     # 10 rounds, off and on alternating
./dist/clients/go/loft-bench -url https://node.example:443 -token "$MEMBER_KEY" -type h2,l3 -origin 203.0.113.5:9474 \
  -disorder -l3-shape -soak 10m
```

`-ab` prints, per front and setting: failures, handshake time and first-byte time on a new connection (median and 95th percentile), download and upload speed, and for `l3_shape` the padding sent in percent of the client's packet bytes. `-soak` prints average speed, transfer errors, unexpected session terminations, reconnect time and stalls (a second or more without bytes). The CSV has one line per sample.

Each entry in `outbounds` accepts `name`, `type` (`get`, `ws`, `h2`, `quic`, `h3` or `l3`), `url`, `path`, `sni`, `cdn` (`yandex`, `cloudflare` or empty), `fingerprint`, `decoy`, `header_budget`, `inflight`, `h2_max_age_ms`, `insecure_skip_verify`, `mux` and `mask_pub`.

The `fingerprint` field selects the TLS ClientHello format. The client uses uTLS with `chrome` by default. The other browser profiles are `firefox`, `edge`, `360` and `qq`. The `go` setting uses Go’s standard cipher list, which JA3/JA4 filters can distinguish from a browser’s. On a filtered path the protocol requires a browser-compatible format. The choice of library is independent of the protocol.

`header_budget` limits the encoded Cookie value. The Go client defaults to 16384 bytes (16 KiB). The sample `client.yaml` sets 12288 bytes and `inflight: 4`. A `tight` response preserves the smaller header budget.

For a direct `plain` connection, `inflight` defaults to 8 and can reach 96 if both ends allow it. `loft-bench -get-inflight` defaults to 48. When Status selects `tight`, the client starts with 16 concurrent requests and applies any lower limit from Status.

With `h2_max_age_ms` set to 0 (the default), the client reuses the HTTP/2 connection for GET requests until an error occurs. A positive value sets the maximum connection lifetime in milliseconds, with a minimum of 15 seconds and a maximum of 1 hour. When the client replaces the TCP connection, it keeps the mux session and the GET session ID.

The client sends data in the `session=` cookie. The first GET request carries the `0x02` tag and includes the session ID in the path.

The client sends overlay ICMP packets in CmdDgram messages to `dst:1`. The node answers echo requests for the gateway and sends echo requests to external destinations on the client’s behalf.

The node supplies the server name (SNI) for the decoy site. Connections through a CDN use the CDN hostname.

The [Yandex Cloud CDN guide](yandex-cdn.md) explains how to set up an origin group and a CDN resource, disable caching and configure the 16 KiB limit for GET requests.

`bootstrap` MUST point to a host with a valid certificate or to a CDN. If a GET request to the decoy IP lacks the session HMAC, the node forwards it to the origin.

To fetch the roster, the client sends `GET /static/v3/manifest.json`. The response has the form `{"v":1,"p":"<base64url>"}` and contains no member key. After the handshake, the client updates the roster from Status messages. If the connection fails, the client tries the configured transports first, then the unsigned `replicas` entries and finally the endpoints in the roster.

### Address lists

The controller publishes named address lists. The client uses each list’s name to select an action.

```yaml
# server.yaml
lists:
  banks: [example-bank.test, .bank.example]
  video: [youtube.com]
  ads: [ads.example]
```

```yaml
# client.yaml
default: via
use:
  banks: direct
  video: via
  ads: drop
```

If a host matches multiple lists, the client applies the first matching action in this order — drop, direct, via. SOCKS checks the hostname, and TUN checks the destination IP against CIDR ranges. The client downloads the lists with `GET /static/v3/lists.json`. Status contains the serial number and hash.

Administrators choose the list names. The protocol treats each name as an opaque string.

---

## 7. Decoy

The node handles loft ClientHello messages with a valid `session_id`. It forwards unauthenticated TCP connections to the origin specified by `decoy:`, regardless of SNI. This includes plaintext connections and malformed ClientHello messages. The node forwards UDP traffic on the same port to the same origin, except for loft QUIC connections whose Initial packet carries the loft marker. This lets clients from this release onward use the quic and h3 transports behind a decoy.

With `mask: true`, the node presents an ECDSA leaf certificate with the target site’s identity to loft clients. It still forwards probes to the origin. The `cdn_peers` list specifies which CIDR blocks can access the origin using the node’s own SNI without a session ID. If nginx runs on the same host as the node and serves as the origin, `decoy_proxy enable` passes the client’s actual IP address to nginx for logging, rate limiting and panel login protection.

`session_id` is 32 bytes. sid v3 is HKDF under ECDH with the node X25519 (`mask_pub` / share-URI `pbk`). sid v2 (fallback) is HKDF under the member key. A stolen member key marks v2 hellos only.

With mask on, a hello whose SNI is the decoy name is admitted only as sid v3 (`mask_pub` / `pbk`); sid v2 is spliced to the origin. If the ClientHello offers X25519MLKEM768 (group `0x11EC`), mask selects that group ([RFC 10024](https://www.rfc-editor.org/rfc/rfc10024), Post-Quantum Traditional (PQ/T) Hybrid Key Agreement Mechanisms for TLS 1.3). The end-entity certificate is outside the public CA trust chain. A repeat of the same `client_random` within 10 minutes is spliced as a probe. On a mask node a QUIC Initial is admitted only with the v3 mark.

Replace the example hostnames in the YAML file with the names of the origin servers for your deployment. The sites must be reachable over the intended network path and support TLS forwarding by the node. The protocol does not prescribe hostnames.

---

## 8. Out of band

Provisioning virtual machines, configuring DNS, obtaining publicly trusted certificates and updating binaries are outside the scope of the protocol. The protocol carries enrol, beat, slice and drain messages, the roster and address lists.

A typical deployment:

1. Issue a certificate for the public name (or terminate TLS on a CDN).
2. Prepare `network.conf` and `members.keys` in the data directory, set the node secret and run the controller with `-c` and `-dir`.
3. Publish `controller_pub` and the `bootstrap` URL on a host that does not forward these requests to a decoy site.
4. For each relay, set the registered `id` and `controller_pub` and install the key issued for that ID in `{dir}/relay.key`.
5. Give members a key and a `client.yaml` (or a `.loft` file).

---

## 9. Troubleshooting

| Symptom | Check |
|---------|--------|
| `token is required` | Set `token` in the client YAML to the member key. The client does not read `LOFT_TOKEN`. |
| `LOFT_TOKEN or member keys required` | The node found neither a node secret nor active member keys. Check `token`, `LOFT_TOKEN` and the member records under `-dir`. |
| `network disabled` | `enable` in `network.conf` |
| TLS handshake stalls | Check the decoy SNI, mask settings, certificate and `session_id`. |
| The manifest request returns HTML | Check whether the bootstrap request reached a decoy address without a session HMAC. |
| Relay `enrol_no id` | id missing from `relays:`, drained, or not the id the relay key was issued for |
| `auth_already_online` | another instance holds the key; enable `multi` or stop the other |
| `auth_limit` | `multi_limit` |
| `policy_drop` | overlay Open under `peers: hub`, or an ACL drop |
| SOCKS works but TUN passes no traffic | Check `tun: auto`, the client’s permissions and the list of excluded outbound hosts. |
| The default route is missing after TUN disconnects | Check `kill_switch`. Restore the routes or reconnect. |
| GET ping times are about one second | When idle, the client sends GET requests at intervals of `keepalive/2` (at least one second). Reconnect to resume polling after Dgram. |
| Upload stalls or TLS reports a bad record | Check the GET `inflight` setting. The default for `plain` changed from 1 to 8. |

---

## 10. Debian

See the [Debian installation instructions](../server/debian/README.md) for all options and the upgrade checklist.

Build with `make dist-node`. Copy the archive from `dist/node/linux-amd64/` or `dist/node/linux-arm64/` to the Debian host. Run these commands there with one archive for the target architecture in the current directory.

```bash
arch=$(dpkg --print-architecture)
workdir=$(mktemp -d)
tar -C "$workdir" -xzf loft-node-*-linux-"$arch".tar.gz
cd "$workdir"/loft-node-*-linux-"$arch"
sudo ./install.sh --unattended
```

On the relay host, set `RELAY_KEY` to the key issued for `ru1` and `CONTROLLER_PUB` to the controller’s Ed25519 public key (64 hex digits). Replace both example addresses.

The default controller accepts GET. Use `https://controller.example` for both `relay` and `replica`. Use `wss://controller.example/api/v1/sync` only if `fronts` includes `ws` and `ws_path` matches. The relay must trust the controller’s TLS certificate. For a private CA, install its certificate on each relay and standby.

```bash
sudo ./install.sh --role=relay --id=ru1 \
  --controller=https://controller.example \
  --relay-key="$RELAY_KEY" \
  --controller-pub="$CONTROLLER_PUB" \
  --advertise=https://203.0.113.10
```

Run `make dist-node` to build the Debian packages. See section 3 of the [Debian instructions](../server/debian/README.md) for role setup and upgrades on `amd64` and `arm64`.

On a fresh standalone controller, `install.sh` enables GET, disables shared authentication and issues a key for `operator`. It creates `/root/loft-client.yaml` (0600) only if the file is absent. The panel installer and the `.deb` package skip this step. `LOFT_TOKEN` is the node secret. The controller generates its signing seed independently.

On a fresh install, the node’s `get_path` and the client’s `outbounds[0].path` both default to `/static/v3/build`. With `--decoy`, the installer writes `decoy` and `mask` on separate lines in `node.conf`. Add `--mask` to enable masking.

To use your own certificate, pass both `--cert` and `--key` and set `--advertise` to an HTTPS URL that matches the certificate. New profiles verify supplied and previously installed certificates (`insecure_skip_verify: false`). The installer sets `insecure_skip_verify: true` only when it generates a self-signed certificate during the same run.

To upgrade a controller, relay or standby, run `sudo ./install.sh --unattended` from the new archive. The installer reads the saved role and corrects the GET path in an unmodified legacy profile. Check any copies already imported on clients.

---

## 11. Panel HTTP API

The loft-panel HTTP API uses JSON and the `/api/` prefix. See the [OpenAPI 3.1 specification](panel-api.yaml) and the `Handler()` function in `server/panel/web/web.go` for the routes.

For scripts, send `Authorization: Bearer lpt_…`. Obtain a token under My account → API token or with `POST /api/me/token`. POST requests using a bearer token do not require a CSRF token. Browser sessions use the `loft_panel` cookie. For POST requests in a browser session, set `X-CSRF-Token` to the `me.csrf` value from `GET /api/state`. Unknown JSON fields result in HTTP 400. A node restart returns HTTP 202 and `{"job":"<id>"}`. Poll `GET /api/jobs/{id}` for progress. Set `PANEL_TOKEN` to the full token, including `lpt_`. Run the example on the panel host.

```bash
curl -sS -H "Authorization: Bearer $PANEL_TOKEN" http://127.0.0.1:8091/api/network
```

---

### Forwarding traffic to a network member

As the panel owner, open **Internet → Forwarding → Add rule**. Select the node’s inbound IPv4 address, the service and the destination. Check both addresses at the bottom of the form. You can turn a rule off without deleting its settings.

| Task | Service and public endpoint | Destination | Access |
| --- | --- | --- | --- |
| Open a NAS in a browser | HTTPS, `nas.example.org`, port 443 | NAS, HTTP on port 5000 | Sign in to loft |
| Share a website with colleagues | HTTPS, `team.example.org`, same port 443 | Server, port 8080 | Selected users and roles |
| Keep the certificate on the device | TLS passthrough, `box.example.org`, port 443 | Device, port 443 | By IP address or public |
| Connect to a remote desktop | RDP, port 13389 | Work PC, port 3389 | Allowed IP addresses only |
| Forward a range of ports | TCP + UDP, ports 9000–9003 | Internal IP, starting at port 8000 | Allowed IP addresses only |

The last rule maps ports 9000–9003 to ports 8000–8003. A rule can cover up to 64 ports. The list supports up to 128 rules and 512 combinations of address, transport and port.

**Destination.** If the port permits multiple devices, select a specific device even when only one is online. In Network segments a port shows a count when two or more devices are connected. Click it to see the platform, address and last ten characters of each device ID. Assign a different external port to each RDP destination.

Update the node and panel first, then connect each device with an updated client. Existing shared-port rules require a device selection. A rule shows “Waiting for device” while the target is offline and follows its new IP when it returns. The client stores a private key in a `*.device` file beside its instance file. Keep this key on that installation. If the key is lost, select the new installation in the rule.

On a single-device port, selecting the member is sufficient. To enter an address manually, use the member’s reserved IP or an address on a subnet with an explicit route through the member. The default route does not qualify. In mux mode, the local service must listen on `127.0.0.1` or all addresses. Update the client to use UDP over mux. In L3 mode, the service receives traffic on the TUN address. For a subnet behind the client, enable packet forwarding and configure a return route to the loft gateway. **Other IP protocol** requires L3, a protocol number and a single allowed source address.

**Domains.** Point each name’s A record to the node’s inbound IP address. For a managed zone, you can have loft create the record for a public IPv4 address under **More**. If a record conflicts, loft keeps the existing one. For HTTPS, select an uploaded certificate designated for **Forwarding** or let the panel choose. The panel looks for a matching certificate and requests one through ACME if necessary. It uses DNS-01 for zones with a configured provider. Other names require public access to TCP port 80 for HTTP-01. Records and certificates remain in **Domains** if you delete the rule or a later step fails.

For HTTP-01, at least one A or AAAA record must match a public IP address assigned to a network interface on this server. The panel probes only the matching addresses on TCP port 80. If the server is behind NAT and has no public address on its interfaces, use DNS-01 or upload a certificate.

HTTP selects the site by the Host header. For HTTPS, the node checks that the TLS server name (SNI) matches Host and can redirect HTTP to HTTPS. If the destination uses HTTPS, its certificate must be valid for the public name and trusted by the node. TLS passthrough requires the client to send a visible SNI. Standard RDP requires a separate public port for each PC. To connect by name through **RD Gateway**, the member must already have a gateway configured. The `.rdp` button creates a connection file without a password.

**Signing in to loft.** Use a dedicated hostname for a protected site and select HTTPS with TLS termination on the node. New HTTPS services require panel sign-in by default. Allow all panel users or specify usernames and roles. A match on either is sufficient. Under **More**, you can also restrict access by IP address. Sign-in requires a panel account and a panel domain reachable over HTTPS. The browser returns to the original URL after exchanging a single-use code. The site session lasts up to an hour and the code is valid for one minute. The panel checks the session and permissions on every new request. Existing WebSocket connections may remain open after sign-out or account suspension. Disabling the rule closes them.

If the public HTTPS port of the panel differs from 443, set the port in `/etc/loft-panel/panel.env`, for example `PANEL_HTTPS_PORT=24443`, and save the rule again. This setting changes the port in the sign-in URL. Configure the HTTPS listener separately.

**Verification.** The node reads `forward.json` from the directory containing the file specified by `-c`. On Debian the path is `/etc/loft/forward.json` with permissions `0640 root:loft`. The file contains private keys. HTTP on port 80 uses nginx and the local listener at `127.0.0.1:18092`. SNI allows forwarding to share TCP port 443 with the node. The node occupies UDP port 443. Traffic travels over the member’s session. Web services receive the source IP in `X-Forwarded-For`. Check that the firewall and upstream router allow access to the public port. The panel does not change their settings.

After saving, check the rule’s status. **Waiting for node** means the panel has no recent statistics. **On** confirms that the listener and session are available. Test the application from outside the network as well. Time ranges use the server clock. Enter the expiration date using the browser’s local time. Optional settings include logging, a connection limit and a total bandwidth limit for the rule. When the configuration changes, the node preserves connections for unchanged rules.

---

## 12. Tests

```bash
make test
go test ./internal/wire ./internal/crypto ./internal/mux ./internal/netconf ./internal/transport
```

Protocol tests cover frames, Hello and Status messages, roster tampering, address lists and groups of nodes. Transport tests check how the node handles `session_id` for a decoy site, how the client fetches the roster and how overlay policies apply. On some hosts, the test suite MAY skip the TCP loopback test for mask mode. `make test` also runs `server/debian/install_os_test.sh` and `server/panel/debian/install_test.sh`.

Run `go test ./server/debian` to check the installer on a Unix system. The tests run in a temporary directory without root privileges and load the generated node and client files with the same parsers as loft. They cover GET paths, TLS verification, `decoy` and `mask`, and upgrades.

`make test` runs `go test ./...`, which also discovers Go packages in local directories ignored by Git. If you keep standalone programs under `reports/`, run these commands to check just the project packages and both installers.

```bash
go test ./clients/... ./internal/... ./lab/... ./server/...
sh server/debian/install_os_test.sh
sh server/panel/debian/install_test.sh
```

---

## 13. GitHub Actions

The Test workflow runs `make test` on pushes to `main` and on pull requests regardless of the target branch.

A tag `vX.Y.Z` must match the root `VERSION` file. That tag builds:

- Linux tarballs and `.deb` packages for the node and panel (amd64 and arm64)
- Android and Android TV APKs when both `LOFT_ANDROID_KEYSTORE` and `LOFT_ANDROID_KEYSTORE_PASSWORD` are configured
- MikroTik container images (amd64, arm64 and armv7) and Keenetic Entware packages (aarch64, armv7 and mipsel)
- CLI archives (`loft`, `loft-front`, `loft-probe`, `loft-bench` for linux/darwin, amd64/arm64)
- Windows portable and update ZIPs for amd64, 386 and arm64, x64 and x86 installers, and a signed SHA-256 list
- macOS DMGs, ad-hoc signed: `loft-macos-<ver>-arm64.dmg` and `loft-macos-<ver>-amd64.dmg` (`BUMP=0` so CI does not rewrite `clients/macOS/VERSION`). The runner is Apple Silicon; Intel is a Swift/Go cross-compile (`ARCH=x86_64`).

The workflow publishes these files as a GitHub release. Dist also fetches the tag into [proxy.golang.org](https://proxy.golang.org) and requests [pkg.go.dev](https://pkg.go.dev/github.com/a3app/loft) so the module page follows the release. Asset names are `loft-<product>-<ver>[-<os>]-<arch>.<ext>` (`loft-macos-<ver>-arm64.dmg`, `loft-node_1.0.77_amd64.deb`). Re-running the workflow on the same tag replaces the files. Without a tag, Actions → Dist → Run workflow only uploads artifacts.

For local builds, `make dist` builds the node and CLI packages, and `make dist-panel` builds the panel packages. To build a DMG without changing the macOS app version, run `make macos-dmg BUMP=0`. Developer ID signing and notarization run on a Mac with access to the keychain. The GitHub Actions workflow omits these steps.
