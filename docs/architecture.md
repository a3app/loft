# Architecture of the reference node

**English** · [Русский](architecture_ru.md) · [中文](architecture_zh.md)

[Protocol specification](protocol.md) · [Deployment guide](guide.md) · [Code walkthrough](code-tour.md)

This overview describes the Go implementation in release 1.0.76. Other implementations of loft/1.0 MAY organize their code differently.

---

## 1. Overview

The `loft-node` executable can run as a controller, relay or standby controller. The `loft` command-line client provides SOCKS5 and optional TUN support. The macOS menu bar app starts `loft-front`, a helper that manages the same kind of session without the system routing flags. Use `loft-probe` to test ICMP, TCP, UDP, DNS and HTTP through a session. To expose Prometheus metrics at `/metrics`, set `metrics HOST:PORT` on `loft-node` (typically `127.0.0.1:9101`). Metrics are off by default. Shared packages are in `internal/`.

---

## 2. Source tree

```
docs/                 protocol, architecture, guide
  brand/              mark and icons
internal/
  wire/               frames, Hello, Status, roster, lists, fleet, caps, codes
  crypto/             HKDF, ChaCha20-Poly1305, optional AES-256-GCM / AEGIS-128L / HiAE / clear after Status, auth 0x02 + X25519, Ed25519 seed
  identity/           member key lt_ + 48 hex; SHA-256 in network.conf; plaintext in members.keys
  mux/                streams, backpressure, CmdDgram, CmdLeave
  netconf/            network.conf, leases, ACL, VLAN, DNS, session timers
  transport/          fronts, decoy, mask, relay trunk, overlay, p2p, DNS stub, roster fetch
  config/             client.yaml, server.yaml
  ifcfg/              Linux TUN address, link and routes over netlink (no `ip` program); LOFT_NETCFG=ip runs `ip` instead
  cdn/                edge profiles (Yandex, Cloudflare); not caps. Operator: docs/yandex-cdn.md
  version/            program name, semver, protocol range
  metrics/            Prometheus /metrics (loopback)
server/
  cmd/loft-node
  origin/             cover page, GET, WebSocket, HTTP/2 CONNECT, public roster/lists
  configs/            server.yaml, relay.yaml
  debian/             installer, systemd unit, .deb
  panel/              loft-panel web admin (plan and mock: panel/design); HTTP /api: docs/panel-api.yaml
clients/
  go/cmd/loft         CLI: SOCKS5, TUN, kill-switch
  go/cmd/loft-core    session helper (Windows builds loft-core.exe, other platforms build loft-front)
  go/cmd/loft-probe   overlay ICMP/TCP/UDP/DNS/HTTP without rewriting routes
  go/cmd/loft-bench   GET/WS throughput vs the macOS connect path
  go/tools/wsprobe    one-shot GET handshake (manual; not in dist)
  macOS/Sources       Swift 5 + AppKit menu bar; launches loft-front
  macOS/pack          DMG (Applications symlink), sign, entitlements
  macOS/design        UX spec and mock
  macOS/tests         RFC 8439 AEAD vector (make -C clients/macOS test-crypto)
  NDMS/               Entware OpkgTun client (loft-ndms, LAN :8090; Dist ipk)
  MikroTik/           RouterOS 7 container (image + .rsc; SOCKS first; not Dist)
  iOS/                Packet Tunnel (host app and app extension; gomobile xcframework; Apple TV in PLAN phase 6)
  Android/            VpnService (Java app; gomobile AAR; phone + TV flavors)
  Sailfish/           ConnMan overlay (QML host + loft-connman plugin + loft-front; Aurora is the OMP RPM)
  mobile/             shared Go engine for iOS/Android (loft, SSTP, VLESS, Trojan)
lab/
  devstand/           real panel + adm on a laptop (fake systemctl); make panel-dev
```

The `wire` package defines the protocol. The `transport` package implements the supported transports. A `cdn` profile specifies the header order and SNI for a particular CDN edge. It MUST NOT be advertised as a protocol capability.

---

## 3. Session

To start a session, the client connects to the node, sends an authentication message and receives Status. The two sides can then exchange multiplexed frames.

```
client.Holder
    Supervise(cfg)                 rotate outbounds and fronts
        Open(target)               get | ws | h2 | quic | h3 | l3
            TLS 1.3 (uTLS)
            auth 0x02 (nonce || eph_c || HMAC)
            Hello MemberCaps (no CapRelay; ExtraCaps on loft-node relay)
            eph_n || AEAD(Status)
            mux Open / Data / Close / Dgram / Leave
```

`Supervise` tries GET first. If the GET handshake returns a nonempty `ticket` in Status, the client uses it as the session ID. The `fronts` field lists the mux endpoints the node accepts, each with a name, path and optional URL. The client uses these paths and SHOULD update the saved profile. It MAY attach `ws`, `h2`, `quic` or `h3` to the session by sending `0x04` with an HMAC computed using the session key. A second `0x02` is unnecessary. GET stays connected while the attached transport carries bulk mux traffic (`CmdFront`). If the attached connection fails, traffic returns to GET with the same key, mux and sequence numbers. Neither `l3` nor `connect` can attach to a GET session.

If there is no GET session to join, `Supervise` tries the configured outbound connections in order (`select: auto`). After the first Status, the client keeps only the transports both sides support. If a connection fails, it tries the next available transport, then the unsigned `replicas`, then the signed roster. Omitting `fronts` advertises GET only. The node must list `ws`, `h2`, `quic`, `h3` and `l3` explicitly to advertise them. With `l3`, the peers exchange IP datagrams directly after HTTP/2 CONNECT. TUN forwards packets without using the mux or the userspace TCP stack.

`WatchPath` checks the default outbound IPv4 address about four times a second. If the address changes on Wi-Fi, LTE or a VPN, the GET client replaces its HTTP/2 sockets and preserves sid, mux and seq without sending `0x02`. If an attached transport disconnects, traffic returns to GET without entering Park. When a standalone `ws`, `h2`, `quic` or `h3` connection has no GET ticket, a path change puts the client in Park. The client reconnects with a new `0x02` and the same `instance_id`. `Holder` keeps SOCKS5 and TUN bound, and the overlay IP address stays the same. If both sides negotiate `hold`, Park preserves mux streams for `gap_hold_ms` (8 seconds by default) so that TCP connections inside the tunnel remain open. The next GET handshake uses `instance_id` to recover the existing mux with a new HTTP session ID. Both `loft` and `loft-front` use this loop.

The client verifies the roster signature with `controller_pub`. With `tofu: true`, it saves the first public key that verifies a signature to `{instanceDir}/controller.pub` and uses it for subsequent checks. If no key is configured and this option is disabled, the client ignores the roster. It can still connect to the endpoints in its configuration.

Inner AEAD nonce is unique per session key (32-bit prefix + 64-bit counter). Park with the same key continues the counter. A new `0x02` derives a new key from X25519; HKDF ikm is the DH secret. After Status a direct front may use no inner AEAD, AES-256-GCM, AEGIS-128L, or HiAE when node `inner` lists that id; `get` stays ChaCha20-Poly1305. Handshake Seal of Status is always ChaCha20-Poly1305. AEGIS-128L is in every build. iOS, Android, and macOS clients compile HiAE only with `-tags hiae`. Inner ids 4, 7, and 8 are reserved.

The client obtains the decoy SNI from Status, the roster or a certificate returned during a probe. Connections through a CDN retain the CDN hostname.

The local SOCKS5 or TUN handler calls `Holder.Open(host:port)` or sends a datagram. On the node, `NetSwitch` resolves overlay destinations. The `dns` field in Status lists resolver IP addresses. The node answers queries at `gateway:53` using the resolvers configured in `dns.upstream` (DoH, DoT or UDP). If Status omits the optional trailing fields `ip6` and `gateway6`, the session supports IPv4 only.

---

## 4. Node roles

### 4.1 Controller

**Data stored by the controller**

- member keys as SHA-256 in `network.conf`; plaintext in `{dir}/members.keys`. `auth shared enable` accepts `LOFT_TOKEN` as the client secret only when that ring is empty.
- leases and overlay IP
- ACL and VLAN
- Ed25519 seed `{dir}/controller.seed`
- live roster and address lists

The controller MAY accept member connections on port 443. It MUST accept trunk connections from relays.

The controller generates its signing seed on first startup. Clients receive the public key in `controller_pub`. The reference client trusts an unknown signing key on first use only when `tofu: true` is set.

### 4.2 Relay

The relay terminates public TLS connections and opens a single trunk to the controller. It advertises the `relay` capability in Hello. The trunk carries two types of streams.

- `ctl:1` — enrol, beat, slice, drain
- per member — `hub:1` (HTTP/1.1) or `hub:2` (HTTP/2)

After terminating TLS, the relay forwards HTTP traffic to `hub:1` or `hub:2`. The controller handles inner mux encryption and authentication (AEAD), verifies FinishAuth and assigns overlay IP addresses. The relay does not decrypt overlay frames, issue leases or store member keys.

Operators can replace a relay’s IP address. Removing an address from the roster increments the roster serial number. Clients that have already received Status keep their current session until it fails, then fetch the updated roster.

### 4.3 Origin

The `server/origin` HTTPS application handles public requests.

- cover page (`cover_dir`, or a built-in page)
- GET front, WebSocket, HTTP/2 CONNECT
- public roster and lists JSON

The node forwards probes for the decoy site to the configured origin before parsing HTTP, so the `server/origin` handler never sees them.

### 4.4 Debian host

systemd unit, installer, and `.deb`: [server/debian/README.md](../server/debian/README.md). Token in `/etc/loft/loft.env`. Overlay document in `/var/lib/loft`. Process user `loft`, bind 443 with `CAP_NET_BIND_SERVICE`.

---

## 5. Decoy and mask

`transport.WrapDecoy` peeks the TCP ClientHello.

```
Accept
  read ClientHello (or leftover bytes)
  if valid session_id and own SNI
      node certificate (member on advertise, CDN after sid)
  else if own SNI from cdn_peers
      node certificate (CDN origin pull)
  else if session_id = sid v3, or sid v2 while mask is off
      if mask ready → dest-shaped ECDSA leaf + record pad
      else            → loft HTTP handler
  else
      TCP splice to decoy origin (SNI match, else primary)
UDP
  decoy on → datagram splice to dest
  decoy off → loft QUIC/H3
```

The node configuration specifies the forwarding destination. The client discovers it at runtime. The hostnames in the YAML examples are illustrative only.

In mask mode, the node issues an ECDSA P-256 end-entity certificate that copies the origin identity and signs CertificateVerify with `ecdsa_secp256r1_sha256`. The serial number is bound to the ECDH exchange using the node’s X25519 key. When the ClientHello offers X25519MLKEM768 (`0x11EC`), the ServerHello selects that group; the leaf stays outside WebPKI. Own SNI still accepts sid v2 and presents the node certificate. Probes, sid v2 on a decoy SNI, and a TCP `client_random` repeated within 10 minutes are forwarded to the decoy origin. On a mask node a QUIC Initial is admitted only with the v3 mark. Application records MAY follow origin ciphertext lengths.

---

## 6. Overlay fabric

`transport.Overlay` assigns an overlay IP address to each accepted session. For an Open request within the network’s CIDR range, the `peers` setting determines how the node handles the request.

| mode | action |
|------|--------|
| hub | Reset `policy_drop` |
| mesh | splice to the peer’s mux session as Open `127.0.0.1:port` |
| vlan | mesh if VLAN matches |

TCP Open requests and overlay ICMP packets pass through `Network.Allow`, which checks tags, CIDR ranges and VLANs (`default deny`). The rule `ip route DST VIA|member ID|tag NAME` specifies a subnet reachable through a member. The node forwards Open `host:port` to that member with the original destination. The `routes` field in Status lists each subnet and its resolved overlay IP, omitting the member specified by VIA. Open requests outside the overlay and these routes are unaffected. Direct P2P connections apply the same checks using `policy` from Status. The session ends after `session ttl_ms`. After disconnection, `lease_hold_ms` determines how long the node reserves the overlay IP.

The receiving client opens a connection to the target in Open. For an overlay IP address, it connects to `127.0.0.1:port`. For a routed destination, it connects to `host:port` through the member’s network stack.

Optional P2P: the client listens, announces `loft.peer:<port>` plus a 32-byte X25519 pub, and Status carries TLS-observed host, port, and pub. Direct TCP runs a sealed handshake (fresh X25519 keys, proof under pairwise ECDH with the peer pub, random padding, no fixed bytes) and carries data under ChaCha20-Poly1305 (`p2pseal.go`), then the same ACL as hub splice when Status carries policy. Failure falls back to hub splice. `p2p: false` on the client skips the listen. The seed is `{instanceDir}/p2p.seed`.

---

## 7. Address lists

The controller publishes named sets. The client maps names to actions (`use:`). If several lists match, the order of precedence is drop, then direct, then via. Default for unmatched destinations is `via`.

SOCKS matches the hostname of the request. TUN matches the destination IP against CIDR entries. Domain kinds do not apply to raw IP sockets.

Lists are fetched when Status `lists_serial` or `lists_hash` is newer than the cache. Signature is the same Ed25519 key as the roster.

---

## 8. Local inbound

| listener | default | notes |
|----------|---------|-------|
| SOCKS5 | `127.0.0.1:1080` (GUI / `client.yaml`); `127.0.0.1:18080` (`loft` / `loft-front` when the port is omitted) | RFC 1928. CONNECT and UDP ASSOCIATE when `dgram` is on. |
| TUN | off; `tun: auto` creates utun | gVisor user stack. UDP via CmdDgram. ICMP echo: self locally; overlay and internet dests as Dgram `:1` (node emits internet echo). Darwin NATs dummy `169.254.8.1` ↔ overlay IP on ICMP. Linux sets the address and routes over netlink, so no `ip` program is needed (`FROM scratch` images); `LOFT_NETCFG=ip` switches to the `ip` program (iproute2 or busybox). |
| kill-switch | `listen.kill_switch` | When the last TUN interface closes, the system default route remains disabled until the user restores it. |

TUN excludes the node and CDN addresses from tunnel routing to prevent a routing loop.

The macOS menu bar app uses Swift 5 and AppKit. See [`clients/macOS/Sources/`](../clients/macOS/Sources/) for the source and [`clients/macOS/design/DESIGN.md`](../clients/macOS/design/DESIGN.md) for the interface specification. The bundled `loft-front` helper (`Contents/MacOS/loft-front`) manages the session and uses the Go client to send Hello over GET, WS, H2, QUIC or H3. The app manages route protection, failover and split routing at the system level using the Go client’s command-line options.

---

## 9. Failover

After a connection failure, the client tries the following options in order.

1. If an attached transport fails while GET remains available, resume data transfer over GET using the same ticket. No new `0x02` message is needed.
2. Try the remaining transports supported by both endpoints on the same outbound connection.
3. Try the next outbound connection in `select: auto` order.
4. Try the unsigned `replicas` entries from Status.
5. Try entries from the signed roster by weight, skipping those in drain mode.

Reconnect timers come from Status: `reconnect_min_ms`, `reconnect_max_ms`, `reconnect_fast_n`, `reconnect_fast_for_ms`. The client retries quickly at first, then uses exponential backoff.

A replica accepts a new `0x02` message. The `instance_id` in Hello preserves the overlay address lease.

The mux `Pull` method processes Open, Ping, Pong, Dgram, Leave and small Data frames (≤ 4 KiB) before bulk Data and Pad frames. This keeps large downloads from delaying ICMP, TCP acknowledgements and Cloudflare latency tests under load. Close and Reset stay in the Data queue so that pending bytes are sent before the stream closes. The queue holds 48 frames. WS prefetches two 48 KiB blocks and sends control frames in a separate 8 KiB message.

The node uses a token bucket to limit bulk `CmdData` and `CmdDgram` traffic in both directions for each member session. The network default is `session rate_bps`. Override it for a member with `config member ID rate_bps`. Set it to 0 to disable the limit. The node reports the limit in the `rate_bps` field of Status. Control frames, small frames and relay trunks are exempt.

---

## 10. Concurrency

One mux session per member instance. Streams are goroutines with a bounded receive buffer. Mux payload is ≤ 16384; `Stream.Write` and `EncodeBatch` split CmdData so a 32 KiB `io.Copy` does not drop the frame.

**Request order.** Direct GET connections with the `plain` profile support up to 96 concurrent requests when both ends opt in. The `tight` limit is 16. The default is 8 for `plain` and 16 for `tight`. Only the client’s send loop pulls outgoing frames from the mux. It assigns each GET a `seq` value in the order it retrieves the frames. The node processes uploads in sequence. Only the next request in sequence can retrieve downstream frames from the mux. This prevents a lost HTTP response from discarding frames the mux has already released, an issue observed with TLS traffic in YouTube and Speedtest.

**Timing.** When idle, the client sends a GET every `keepalive_ms / 2`, with a minimum interval of 1 second and jitter of ±⅓. The batching delay is 15 ms for Open and small Data frames and 80 ms for datagrams, so the same response can include ICMP traffic.

**Headers and connections.** The default `header_budget` is 16 KiB for the encoded Cookie value. That leaves about 12 KiB for mux data with base64url and AEAD, or 13 KiB with Cookie Z85. The Yandex profile fixes the encoded limit at 16 KiB. The `h2_conns` field in Status (node setting `get_h2`, 1–4) allows additional HTTP/2 connections with separate header limits. The concurrency limit applies across all connections. Clients can set `h2_max_age_ms` to replace TCP connections after a specified interval. A value of 0 keeps them open until an error occurs. A change of local egress address also replaces the HTTP/2 connection pool. Both operations preserve the mux and GET session ID without a new `0x02` handshake.

**Response size.** A GET carrying at least 2 KiB of upstream CmdData does not wait for more mux data. The `get_down` field in Status limits the response body to 256 KiB by default, with a maximum of 1 MiB. The `pad_max` field limits concurrent idle padding requests to 8 by default. Byte 6 of CmdTune can lower the limit. When the mux queue builds up, the client increases concurrency gradually from 4. During large uploads in Cookie headers, it reduces concurrency to 4. The response body is a single AEAD record with a Content-Length header.

**Measurements.** With HTTP/1.1 between the CDN and the origin, waiting for a full 1 MiB response occupies the only available origin connection and delays TCP acknowledgements inside the tunnel. In a Yandex test, an extra 15 ms of buffering reduced download speed from 11 to 8.7 Mbit/s and increased latency under load from 139 to 272 ms. The node now reads queued mux data and allows another 3 ms for more data, without waiting for the first frame if the queue is empty. The measured rates were 12.11 / 65.80 Mbit/s, with a ping of 97 ms and latency under load of 157 / 262 ms.

Relay trunks are one mux session per relay process, with many `hub:*` streams.

`Supervise` is a single loop per client process. Multiple YAML profiles (macOS multi) are multiple processes or multiple Holders. They are not cap `multi`. Cap `multi` is several `instance_id` values on one member key.

---

## 11. Deployment and administration

Virtual machines, public DNS, public certificates, and binary updates are outside this protocol. systemd units, the POSIX installer, and the `.deb` live in [`server/debian/`](../server/debian/). The wire carries enrol, beat, slice, drain, roster, and lists. An operator issues per-member keys and writes `network.conf` plus `members.keys`.
