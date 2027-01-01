# Running loft

**English** · [Русский](guide_ru.md) · [中文](guide_zh.md)

Software 1.0.70. Protocol 1.0 (loft/1.0). Spec: [protocol.md](protocol.md). Layout: [architecture.md](architecture.md).

A reference implementation is described.

---

## 1. Build

Go 1.24 or newer, from the repository root:

```bash
make test
make node
make client    # dist/clients/go/loft
make probe     # dist/clients/go/loft-probe
make macos     # dist/clients/macOS/Loft.app
make macos-dmg # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg  (Applications symlink)
make macos-dmgs # both arm64 and x86_64 DMGs (CI)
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

`--version` prints program name, semver, and protocol range.

`make client` is `dist/clients/go/loft`. `make probe` is `loft-probe`. The macOS app also needs `loft-front`:

```bash
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft-front ./clients/go/cmd/loft-core
```

---

## 2. Node roles

A **controller** holds keys, leases, ACLs, and the signing key for roster and lists. It MAY listen on 443 for members.

A **relay** terminates public TLS and copies plaintext to the controller on a trunk. Its IP is disposable. Member identity and overlay IP remain on the controller.

Both roles are the same binary. Role is YAML `role: controller` or `role: relay`.

---

## 3. Overlay network

Path: `{dir}/network.conf` (legacy `{dir}/network.yaml` still loads). The node will not start without it.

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

The client receives `dns.servers` in Status and uses the gateway if the list is empty. Setting `enabled: false` leaves the system DNS configuration unchanged.

The Go client's built-in TUN resolver sends gateway queries through the Loft session. It tries Cloudflare (`1.1.1.1`) first, then Google (`8.8.8.8`) on timeout, connection failure, SERVFAIL or REFUSED. The backup takes priority for 30 seconds. Both providers may see the requested names. The node reaches them over UDP or TCP on port 53. Without a session the client never sends these requests over the physical interface. Other DNS addresses in the profile are used as configured.

Queries that reach the node's gateway on port 53 use `dns.upstream`. The node supports DNS-over-HTTPS (`https://`), DNS-over-TLS (`tls://`, port 853), and UDP/53 with TCP retry for truncated replies. The `quic://` scheme is reserved. An empty list defaults to Cloudflare and Google over HTTPS. Explicit lists never gain extra public resolvers. NXDOMAIN and successful empty replies are final.

A member key is `lt_` plus 48 hex characters (24 bytes). `network.conf` stores SHA-256. Plaintext lives in `{dir}/members.keys` (mode 0600), because HMAC and HKDF cannot run from the hash. An operator can re-read that file to emit client YAML again. Old configs may still carry `keep_keys`; the node ignores it.

**Reload.** `systemctl reload loft-node` (SIGHUP) re-reads `network.conf` and `members.keys` without stopping the node. Members whose entry did not change stay connected; a removed, disabled or edited member is dropped and reconnects with the new settings. A change that clients learn at Hello (CIDR, gateway, MTU, peers, p2p, DNS, routes, VLANs, session timers; rules when p2p is on) reconnects everyone, still without a restart. A file that does not load is logged and the running config stays. `node.conf`, the certificate and the token still need a restart.

**Exit channels.** By default members leave through the server's own route. `egress.conf` next to `network.conf` (written by loft-panel) sends them elsewhere:

```
channel wg-nl dev wg-nl check ping probe 1.1.1.1 every 10 fails 3   # a kernel interface (WireGuard, OpenVPN, ZeroTier)
channel wg-fi dev wg-fi
channel px socks5 192.0.2.40:1080 user u pass "p w" udp proxy check tcp probe example.com:443
channel web http 192.0.2.41:3128 tls      # HTTP or HTTPS proxy (CONNECT)
channel office sstp vpn.example.org:443 user office pass x auth mschapv2
prio main wg-nl wg-fi px then direct limit wg-fi 50/10   # a priority list: the first working channel, then direct or block; wg-fi capped at 50/10 Mbit/s
prio both wg-nl wg-fi then direct multi  # multipath: new connections take the working channels in turn
prio work office then block
rule member bob via work
rule tag staff via main
rule list blocked via main                # a list from node.conf lists
default via main
```

Rules match in order, then `default`; each names a priority list (or `direct`, `block`). A list takes its first channel that may carry traffic, then the next, then its `then` step. A channel is skipped while it is `off`, has no interface, failed a connect in the last 20 s, or fails its link check: `check ping` (kernel interfaces), `check tcp`, `check tls` (handshake after the connect) or `check auto` (HTTPS to ya.ru, nic.ru, google.com; any one is enough) sends a probe every `every` seconds (10) and calls the link lost after `fails` failures in a row (3); one success brings it back. `direct check KIND …` is the same probe of the host default route; while it fails, priority lists skip `direct`. A rule may still name a channel; then that channel's `fail` chain (a channel, `direct`, `block`) is the order, as in older files. `multi` turns a list into multipath: each new TCP connection starts one channel further (a member's UDP to one host keeps one way). `limit CHANNEL IN/OUT` caps that channel for everyone who leaves by the list, in Mbit/s (IN towards members, 0 = none). A proxy may go `via` another channel. `dev` binds the socket to the interface (SO_BINDTODEVICE); the system needs a routing rule for it (`ip rule add oif DEV lookup TABLE` with a default route in TABLE), which loft-panel sets up. TCP streams and member datagrams follow the rules; ICMP and DNS queries to the node leave directly. The node re-reads the file on SIGHUP and writes `egress-status.json` (state, bytes, connections) every 5 s.

`LOFT_TOKEN` is the node secret (mask). Clients use per-member keys in `members.keys`. `auth shared enable` (`auth_shared: true` in YAML) accepts `LOFT_TOKEN` as the client secret when the ring is empty — the old one-token overlay. A non-empty ring never mixes the node token, even with that flag on. New installs leave `auth shared disable` and issue an `operator` key.

The client YAML carries `member_id` and that member’s `token`. Hello `member_id` is bound from the matching key, not from the client’s claim.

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

```
config member lab ipaddress 10.8.0.5
config member lab tags lab
config member alice tags ops
ip route 192.168.10.0/24 member lab
ip route 10.20.0.0/16 tag lab
ip access-list overlay
  default deny
  permit tcp tag ops tag db eq 5432
  permit ip tag ops 192.168.10.0/24
session ttl_ms 86400000
```

`default deny` still allows the overlay gateway (DNS). Mesh without that line stays open between members. Status pushes the CIDR to every member except the one whose overlay IP is VIA (that host already has the LAN). TCP Open to `192.168.10.5:22` splices as `192.168.10.5:22` on the lab member; overlay-IP Open still splices as `127.0.0.1:port`. Direct P2P uses the same ACL (Status policy). An old Status without policy skips that check.

The client MAY set `p2p: false` and then uses hub splice only. Direct TCP: the client listens, announces `loft.peer:<port>` plus a 32-byte X25519 pub, and Status carries the host the node observed on TLS. The connection is encrypted from its first byte (pair ECDH and fresh keys) and has no fixed bytes. Behind NAT the attempt fails and the same flow uses the node. Through a relay the observed host is the relay. The client re-handshakes at about 80% of `session_ttl_ms`.

---

## 4. Controller

Example: `server/configs/server.yaml`.

```bash
export LOFT_TOKEN='long-secret'
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
```

| Flag | Meaning |
|------|---------|
| `-c` | YAML: role, decoy, fronts, roster, TLS |
| `-dir` | `network.conf`, `members.keys`, `controller.seed` |
| `-listen` | Override listen address |
| `-cert` `-key` | PEM if omitted from YAML |
| `--version` | Versions |

| Field | Meaning |
|-------|---------|
| `listen` | `:443` |
| `metrics` | Prometheus scrape listen. Off unless set. Example `127.0.0.1:9101`, path `/metrics`. `off` or omit disables. Not on the public origin. |
| `cert` `key` | Node certificate. With decoy+mask a loft client is shown a dest-shaped leaf. |
| `token` | Node secret (`LOFT_TOKEN`): mask. Member keys are `members.keys`. |
| `get_path` `ws_path` `h2_path` `h3_path` | Front paths |
| `get_h2` | GET HTTP/2 connections, 1–4 (default 1). Total inflight is shared across them. |
| `get_inflight` | Concurrent GET limit for direct connections without a CDN, 1–96, default 8. For high RTT links try `get_inflight 96` in node.conf and `inflight: 96` on the client outbound. Compare `-get-inflight 48` and `-get-inflight 96` in loft-bench. Larger windows increase server load. Reduce the limit if latency rises or HTTP 429 occurs. Ignored for `tight` and named CDN profiles. |
| `get_down` | GET response body cap in bytes (Status `get_down`). Default 262144 (256 KiB). Floor 16 KiB, ceiling 1 MiB. The node Pulls at most this much mux into one GET. Omitted = 256 KiB. |
| `pad_max` | Ceiling on idle pad GETs in flight (Status `pad_max`, CmdTune 6th byte). Default 8. 1–16, clamped to `inflight`. Client may use fewer. Omitted = 8. |
| `fronts` | Empty = `get`. List `ws`, `h2`, `quic`, `h3` to opt in. `connect` is mux-off HTTP CONNECT splice; off unless listed. `l3` is HTTP/2 CONNECT then IP datagrams; off unless listed |
| `inner` | Extra data ciphers the node may confirm: `clear`, `aes`, `aegis`, `hiae`. Empty = ChaCha20-Poly1305 only. ChaCha20-Poly1305 stays allowed and cannot be disabled. `get` never confirms `clear`, `aes`, `aegis`, or `hiae`. A restart applies it. SIGHUP does not re-read `node.conf`. The panel Node screen lists the same boxes. |
| `cc` | Congestion control clients may ask for: `bbr`, `fixed` (`off` or empty = every session stays on the system default). Each client decides whether to ask; the node only allows. Only sessions over QUIC switch (`quic`, `h3`, or `l3` over HTTP/3); TCP fronts keep the kernel's default. Not through a relay, not on `get`. A restart applies it. |
| `cc_max UP DOWN` | `fixed` caps in Mbit/s: how fast a client may send and how fast the node sends to it. `0` = no cap. |
| `edge` | GET profile `plain` or `tight` (Status byte 0 or 1). `tight`: Cookie budget 16 KiB, 16 inflight, 6 s trip. For an origin behind a CDN or reverse proxy that drops a fat concurrent HEADERS burst. Default `plain`. |
| `decoy` | `host:port` list. First entry is the node identity. Empty = off |
| `decoy_proxy` | `enable`: each TCP splice starts with a PROXY v1 line carrying the client address. Only for your own web server (nginx `listen … proxy_protocol`); a public site would break. Default off. UDP is not affected |
| `mask` | Dest-shaped ECDSA handshake for loft clients; probes still splice |
| `role` | `controller` |
| `advertise` | Public URL of this front in the roster |
| `roster_path` | Public GET, default `/static/v3/manifest.json` |
| `auth shared` | `enable`: `LOFT_TOKEN` as client secret when `members.keys` is empty. Default `disable`. |
| `relays` | Relays allowed to enrol: id, url, decoy, fronts, weight, path, `key_sha256`. Fields set here override that relay’s url, decoy, fronts, and weight. The relay keys themselves are in `{dir}/relays.keys` (id → key, mode 0600) |
| `lists` | Name → addresses. A leading `.` or `*.` is a suffix; a CIDR is kind 3; any other string is an exact domain |
| `lists_path` | Public GET, default `/static/v3/lists.json` |
| `canary` | Path canary: `fat_hello`, `split_hello`, `pad` |
| `cover_dir` | Static site root. Empty = built-in page |
| `replicas` | Unsigned extra `host:port` for failover |
| `quic_alpn` | Default `h3` |

Signing seed: `{dir}/controller.seed`, random, made on first start (or by `-print-pub`) and not derived from the token. Give the public key to clients as `controller_pub`. To replace the key without reissuing clients: `loft-node -dir {dir} -roll-key 30` (or the panel, Access → Change key), then restart; clients and relays that pin the old key follow a signed hand-over for 30 days (protocol §10.4).

Live roster = `advertise` plus heartbeating relays that are not drain. Three missed beats (~30 s) or a dead `ctl` stream drop the relay and increment serial.

Paths SHOULD look like assets or APIs of an ordinary site. Defaults in this tree: `/static/v3/build`, `/api/v1/sync`, `/api/v1/tunnel`, `/static/v3/manifest.json`, `/static/v3/lists.json`.

---

## 5. Relay

Example: `server/configs/relay.yaml`.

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
| `cert` `key` | Public TLS of this IP |

The relay opens a trunk with Hello cap `relay`, then `ctl:1` (enrol, beat) and, per member, `hub:1` or `hub:2`.

Certificates, DNS, and the machine itself are provisioned out of band. Enrol is how the controller learns that the edge is live.

### Standby controller

A standby is a relay that keeps a copy of the controller's state and can take its place. Mark the relay "Standby controller" in the panel (`relay … replica` in `node.conf`) and install it with `--role replica`; its install command already lists the controller. After `enrol_ok` the controller sends it `network.conf`, `members.keys`, `relays.keys`, `controller.seed`, `controller.roll`, `lists.conf`, `node.conf` and the node token, and sends them again when any of them changes; the standby keeps them in `{dir}/standby`, and the panel shows when it last got them. Every relay's install lists the standbys after the controller (`controller URL standby-URL …`), so relays try them in that order.

To take over when the controller is gone, on the standby as root:

```bash
loft-node -dir /var/lib/loft -c /etc/loft/node.conf -promote
systemctl restart loft-node
```

The standby becomes the controller with the same members, relay keys, controller key and mask secret, so clients and relays need no new links; its own address, certificate and decoy stay. Clients find it through the roster, relays through their controller list. The old controller must not come back as a controller next to it: reinstall it as a standby of the new one. If it is started anyway, the first relay that reaches it (relays try every controller address every two minutes) shows it the takeover; it stops, writes `fenced` in its node directory and does not start as a controller again until that file is removed.

**Automatic promotion.** Tick "Promote automatically" for the standby (`auto_promote` on its relay line). Relays are then witnesses: about every 10 s each relay sends each standby a report, signed with its relay key and dated, saying whether it reaches the controller (an HTTPS POST inside TLS to the standby's own public address, the standbys being the later addresses in the relay's `controller` line; one connection is kept and reports go every 10 s give or take 2 s, so no extra port is needed). The standby takes over when it has not reached the controller for `promote_after` (300 s by default) and more than half of the relays, at least two, report the same in the last 30 s, so a broken link between the standby and the controller alone does not promote it. It writes `promoted` into `{dir}` and exits; systemd restarts it as the controller from its copy. `loft-node -promote` afterwards makes that permanent in `node.conf` and `loft.env`.

---

## 6. Client

Binary `loft`. Example `clients/go/configs/client.yaml`.

```bash
./dist/clients/go/loft -c clients/go/configs/client.yaml
ALL_PROXY=socks5://127.0.0.1:1080 curl https://example.com
```

Local listeners: SOCKS5 (`127.0.0.1:1080` in `client.yaml` and the GUI). CLI `loft` / `loft-front` without an explicit port bind `127.0.0.1:18080` so they can sit beside the open client. TUN if `tun: auto`. `-if en0` (or a local/gateway IPv4) pins front sockets to that path; same flag on `loft-front`, `loft-probe`, `loft-bench`. `loft-front` / `loft-bench` `-h2-max-age` is YAML `h2_max_age_ms` (0 = keep until error).

Wi-Fi / LTE / VPN path change: SOCKS and TUN stay up, overlay IP stays, the helper process stays. GET replaces HTTP/2 from the new egress; sid and mux stay. Other fronts Park; resume is a fresh `0x02` and the same `instance_id`. With cap `hold`, Parked mux streams stay for `gap_hold_ms` (default 8 s) and inner TCP stays up. Leave still tears the session.

Client YAML `pause: starlink` skips sending mux Data around the known 15 s LEO handover windows. Control frames still go. This is local; it is not a protocol field.

### Overlay egress probe

`loft-probe` checks ICMP, TCP, UDP, DNS, HTTP, and HTTPS through loft without rewriting system routes and without opening utun. Use it when ping works and sites do not, or when default-route is off.

```bash
make probe
./dist/clients/go/loft-probe                                          # icmp + tcp + dns + http/https
./dist/clients/go/loft-probe 8.8.8.8                                  # ICMP echo via the overlay
./dist/clients/go/loft-probe -proto tcp 1.1.1.1:443
./dist/clients/go/loft-probe -proto http https://ifconfig.me/ip       # public IP as the node sees it
./dist/clients/go/loft-probe -via socks -proto tcp example.com:443    # live loft SOCKS, no extra session
./dist/clients/go/loft-probe -c "$HOME/Library/Application Support/loft/profiles/example.yaml" 8.8.8.8
./dist/clients/go/loft-probe -if en0 -c "$HOME/Library/Application Support/loft/profiles/example.yaml" 8.8.8.8
```

`-via mux` opens its own GET/WS session (covers ICMP). `-via socks` uses a live SOCKS5 (GUI `127.0.0.1:1080`, debug CLI `127.0.0.1:18080`; TCP/UDP/HTTP; ICMP skipped). `-via auto` prefers a profile, then live SOCKS.

| Field | Meaning |
|-------|---------|
| `token` | Member key |
| `instance_id` | Overlay instance. Empty: `{config}.instance` next to the YAML, created on first run |
| `select` | `auto` or an outbound name |
| `fronts` | Extra filter. Empty = outbound types (stock is GET) |
| `inner` | Data-cipher ask: `clear`, `aes`, `aegis`, or `hiae`. Empty or `chacha` omits the Hello byte (ChaCha20-Poly1305). The node confirms that id or the session stays on ChaCha20-Poly1305. `get` stays ChaCha20-Poly1305. `loft-front -inner` is this field. iOS, Android, and macOS clients include HiAE only when built with `-tags hiae` (`HIAE=1`). AEGIS-128L is in every build. |
| `cc` | Congestion control ask: `off` (default), `bbr`, `fixed`. Applies only on `quic` and `h3`; TCP fronts keep the default. Leave it off on a network that singles out unusual traffic. The node answers with what both sides use; a node that does not allow it keeps the default. |
| `cc_up_mbps`, `cc_down_mbps` | For `fixed`: how fast this client sends and how fast it can receive, Mbit/s. Set them to the real line speed: fixed rate does not slow down on loss. `0` leaves that direction on the default. |
| `disorder` | Experimental (branch `experimentos`), off by default. The start of the outer ClientHello to the node is sent with IP TTL 1 and resent by the kernel with the normal TTL, so a DPI box that does not keep reordered segments misses the server name. TCP fronts only; adds about 200 ms to each new connection; may hurt where only listed names pass. Replaces `split_hello` on that connection. loft-front: `-disorder`. |
| `l3_shape` | Experimental (branch `experimentos`), off by default. Asks the node to shape the `l3` front against "TLS inside TLS" detection: the start of each TCP flow is corked up to 12 ms and padded to a size step, and the first data of a flow from the other side is answered at once with padding. Needs a node from the same branch (Status capability bit 48). loft-front: `-l3-shape`. |
| `bootstrap` | HTTPS URL of the roster manifest, before auth |
| `controller_pub` | 32-byte Ed25519 (64 hex). Required to accept a roster and address lists |
| `tofu` | `true` pins the first valid signer when `controller_pub` is empty (default off) |
| `outbounds` | `type`, `url`, `path`, `cdn`, `fingerprint` |
| `use` | List name → `direct` \| `via` \| `drop` |
| `default` | Action when no list matches (default `via`) |
| `p2p` | `false` disables direct overlay attempts. Direct TCP is encrypted (pair ECDH) |
| `lists_url` | Override GET for address lists |
| `listen.socks5` | Bind address |
| `listen.tun` | Empty = off; `auto` creates utun |
| `listen.tun_addr` | Prefix for the TUN; the address is the overlay IP from Status |
| `listen.kill_switch` | Hold native default when TUN dies |
| `listen.http` | LAN operator page (MikroTik `:8090`) |
| `listen.http_pass` | Optional password for that page |
| `listen.bind` | Same as `-if`; CLI `-if` wins |
| `listen.uplink` | RouterOS WAN name for container egress (`ether1`, `lte1`) |

To compare these experimental options with them off, use `loft-bench` (run `loft-bench -serve 0.0.0.0:9474` on the node first; for `l3` pass `-origin <node address>:9474`, since the node does not forward `l3` to its own loopback):

```
loft-bench -url https://node.example:443 -token lt_… -type h2,l3 -origin 203.0.113.5:9474 \
  -disorder -l3-shape -ab 10 -csv run.csv     # 10 rounds, off and on alternating
loft-bench … -disorder -l3-shape -soak 10m    # 10 min off, 10 min on, in alternating slices
```

`-ab` prints, per front and setting: failures, handshake time and first-byte time on a new connection (median and 95th percentile), download and upload speed, and for `l3_shape` the padding sent in percent of the client's packet bytes. `-soak` prints average speed, transfer errors, session deaths, reconnect time and stalls (a second or more without bytes). The CSV has one line per sample.

Outbound fields: `name`, `type` (`get` \| `ws` \| `h2` \| `quic` \| `h3`), `url`, `path`, `cdn` (`yandex` \| `cloudflare` \| empty), `fingerprint` (`chrome` \| `firefox` \| `go`), `header_budget`, `inflight`, `h2_max_age_ms`, `insecure_skip_verify`.

`fingerprint` `chrome` is a uTLS Chrome ClientHello. `firefox` is the other browser shape. `go` is the stock Go cipher list; JA3/JA4 filters already mark it as a non-browser. The protocol requires the browser shape on a path that filters browsers. It does not require uTLS.

Omitted `header_budget` is 16 KiB of HTTP header (the Yandex CDN profile pins the same 16 KiB). Omitted `inflight` is 8 (`plain`; protocol range 1–16; `tight` is 16). Omitted `h2_max_age_ms` is 0: keep the GET HTTP/2 connection until error. A positive value (floor 15 s, cap 1 h) replaces that TCP; mux and GET session id stay. GET uplink is Cookie `session=`; the first GET is tag `0x02` with the session id already in the path. Overlay ICMP is CmdDgram to `dst:1`; the node answers the gateway and emits internet echo.

The client does not choose decoy SNI. The node advertises it. A CDN front keeps the CDN hostname.

Yandex Cloud CDN (origin group, resource, cache off, 16 KiB GET): [yandex-cdn_ru.md](yandex-cdn_ru.md).

`bootstrap` MUST be a host with a real certificate or a CDN. GET to a decoy IP without session HMAC is spliced to the origin.

Roster: `GET /static/v3/manifest.json` → `{"v":1,"p":"<base64url>"}`. No member key in the file. After handshake, Status updates the roster. On failure the client tries fronts, unsigned `replicas`, then the roster.

### Address lists

The controller publishes named sets. The client maps names to actions:

```yaml
# server.yaml
lists:
  banks: [example-bank.test, .bank.example]
  video: [youtube.com]
  ads: [ads.example]

# client.yaml
default: via
use:
  banks: direct
  video: via
  ads: drop
```

If a host matches several mapped lists: drop, then direct, then via. SOCKS matches hostname. TUN matches IP (CIDR). Fetch: `GET /static/v3/lists.json`. Status carries serial and hash.

List names are operator vocabulary. The protocol treats them as opaque strings.

---

## 7. Decoy

Unauthorized TCP (any SNI, broken hello, plaintext) is spliced to `decoy:`. UDP on the same port is spliced to the same origin, except loft QUIC whose Initial carries the loft mark: the quic and h3 fronts keep working behind the decoy (clients from this release on). A loft ClientHello (valid `session_id`) is handled by the node. With `mask: true` that path presents a dest-shaped ECDSA leaf; probes still see the origin. `cdn_peers` lists CIDRs allowed to pull origin on own SNI without sid. When the origin is this host's nginx, `decoy_proxy enable` lets it see the real client address (logs, limits, the panel's login guard).

`session_id` is 32 bytes. sid v3 is HKDF under ECDH with the node X25519 (`mask_pub` / share-URI `pbk`). sid v2 (fallback) is HKDF under the member key. A stolen member key marks v2 hellos only.

With mask on, a hello whose SNI is the decoy name is admitted only as sid v3 (`mask_pub` / `pbk`); sid v2 is spliced to the origin. If the ClientHello offers X25519MLKEM768 (group `0x11EC`), mask selects that group ([RFC 10024](https://www.rfc-editor.org/rfc/rfc10024), Post-Quantum Traditional (PQ/T) Hybrid Key Agreement Mechanisms for TLS 1.3). The leaf is still not a public CA chain. A repeat of the same `client_random` within 10 minutes is spliced as a probe. On a mask node a QUIC Initial is admitted only with the v3 mark.

Origin hostnames in example YAML are examples. Choose origins whose public site the path is unwilling to drop, and whose TLS the node can splice. They are not compiled into the protocol.

---

## 8. Out of band

Virtual machines, DNS, public certificates, and binary updates are outside the protocol. The wire carries enrol, beat, slice, drain, roster, and lists.

A typical deployment:

1. Issue a certificate for the public name (or terminate TLS on a CDN).
2. Write `network.conf` and start the controller with `-dir`.
3. Publish `controller_pub` and a `bootstrap` URL on a host that is not a decoy-spliced IP.
4. Start relays with `id` matching `relays:`.
5. Give members a key and a `client.yaml` (or a `.loft` file).

---

## 9. Faults

| Symptom | Check |
|---------|--------|
| `token is required` | `LOFT_TOKEN` or `token:` |
| `network disabled` | `enable` in `network.conf` |
| TLS hangs | decoy SNI, mask, certificate, `session_id` |
| Manifest is foreign HTML | bootstrap hit a decoy IP without HMAC |
| Relay `enrol_no id` | id missing from `relays:`, drained, or not the id the relay key was issued for |
| `auth_already_online` | another instance holds the key; enable `multi` or stop the other |
| `auth_limit` | `multi_limit` |
| `policy_drop` | overlay Open under `peers: hub`, or an ACL drop |
| SOCKS works, TUN silent | `tun: auto`, privileges, excluded outbound hosts |
| Native default gone after TUN death | `kill_switch`; restore routes or reconnect |
| Ping ~1 s on GET | idle GET pace is `keepalive/2` (floor 1 s); reconnect so the client has catching-down after Dgram |
| Upload stalls / TLS bad record | GET `inflight` omitted used to default to 1; omitted is now 8 (`plain`) |

---

## 10. Debian

The node on a Debian host: [server/debian/README.md](../server/debian/README.md).

```bash
make dist-node
# copy dist/node/linux-amd64/loft-node-<version>-linux-amd64.tar.gz to the host
tar -xzf loft-node-*-linux-amd64.tar.gz
cd loft-node-*-linux-amd64
sudo ./install.sh --unattended
```

Relay:

```bash
sudo ./install.sh --role=relay --id=ru1 \
  --controller=wss://controller.example/api/v1/sync \
  --advertise=https://203.0.113.10
```

Debian package: `make dist-node`, then `dpkg -i dist/node/linux-amd64/loft-node_*_amd64.deb`.

The installer creates user `loft`, `/etc/loft/loft.env` (token), a self-signed certificate, systemd unit, and `/root/loft-client.yaml`. Token stays in the environment file. `loft-node -print-pub` prints `controller_pub`.

---

## 11. Panel HTTP API

loft-panel JSON under `/api/`. Machine description: [panel-api.yaml](panel-api.yaml) (OpenAPI 3.1). Route table is `server/panel/web/web.go` `Handler()`.

Scripts use `Authorization: Bearer lpt_…` (Users → token, or `POST /api/me/token`). Bearer POST does not send CSRF. The browser session is cookie `loft_panel`; POST then needs `X-CSRF-Token` equal to `me.csrf` from `GET /api/state`. Unknown JSON fields are 400. A node restart answers 202 `{"job": id}` — poll `GET /api/jobs/{id}`.

```bash
curl -sS -H "Authorization: Bearer lpt_…" http://127.0.0.1:8091/api/network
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

Wire tests cover frames, Hello/Status, roster tamper, lists, fleet. Transport tests cover decoy session_id, roster fetch, overlay policy. Mask on TCP loopback MAY skip on some hosts. `make test` also runs `server/debian/install_os_test.sh`.

---

## 13. GitHub Actions

Push and pull request on `main` run `make test`.

A tag `vX.Y.Z` must match the root `VERSION` file. That tag builds:

- node tarballs and `.deb` (linux amd64, arm64)
- CLI archives (`loft`, `loft-front`, `loft-probe`, `loft-bench` for linux/darwin, amd64/arm64)
- Windows portable and update ZIPs for amd64, 386 and arm64, x64 and x86 installers, and a signed SHA-256 list
- macOS DMGs, ad-hoc signed: `loft-macos-<ver>-arm64.dmg` and `loft-macos-<ver>-amd64.dmg` (`BUMP=0` so CI does not rewrite `clients/macOS/VERSION`). The runner is Apple Silicon; Intel is a Swift/Go cross-compile (`ARCH=x86_64`).

and publishes a GitHub Release. Dist also fetches the tag into [proxy.golang.org](https://proxy.golang.org) and requests [pkg.go.dev](https://pkg.go.dev/github.com/a3app/loft) so the module page follows the release. Asset names are `loft-<product>-<ver>[-<os>]-<arch>.<ext>` (`loft-macos-<ver>-arm64.dmg`, `loft-node_1.0.70_amd64.deb`). Re-running the workflow on the same tag replaces the files. Without a tag, Actions → Dist → Run workflow only uploads artifacts.

Local packages: `make dist`. Local DMG without bumping the macOS marketing version: `make macos-dmg BUMP=0`. Developer ID and notarization stay on a Mac with a keychain; they are not in Actions.
