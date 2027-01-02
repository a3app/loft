# Code tour

**English** · [Русский](code-tour_ru.md) · [中文](code-tour_zh.md)

Follow a browser connection from the client to the destination server. The examples below link each step to its source file. See [architecture.md](architecture.md) for the directory layout and [protocol.md](protocol.md) for the protocol specification.

---

## 1. Where to start

Start with these five files.

1. `internal/mux/mux.go` implements the multiplexer. It assigns each application connection a stream and splits the stream into frames for transmission.
2. `internal/crypto/box.go` — the `0x02` handshake (`MakeAuth`) and frame encryption (`Seal` / `Open`).
3. `internal/transport/dial.go` — how the client selects a transport, connects and reconnects (`StartSelected`, `Supervise`).
4. `internal/transport/get.go` implements the GET transport, which carries data in HTTP GET requests and responses through a CDN.
5. The `proxyStream` function in `internal/transport/hub.go` forwards each stream to another overlay member or opens an internet connection.

The other files in `internal/transport` implement WebSocket, HTTP/2, QUIC, HTTP/3 and L3, along with the decoy and mask modes.

---

## 2. One connection, end to end

Example: the `loft` client runs on a laptop and a browser opens `https://example.com`.

### On the client

1. **Start.** `clients/go/cmd/loft/main.go` reads `client.yaml` (`internal/config`) and calls `transport.SuperviseOn`, which keeps the connection alive for the life of the program.
2. **Front choice.** `StartSelected` (`dial.go`) tries the fronts from the config (`get`, `ws`, `h2`, `quic`, `h3`, `l3`) and takes the first available transport.
3. **TLS.** `tls.go` opens TLS 1.3 with a browser-like ClientHello (the uTLS library). To the network this is ordinary HTTPS.
4. **Handshake.** The client sends `0x02` (`crypto.MakeAuth`): a random nonce, an ephemeral X25519 key, and an HMAC that proves it knows the member key. Hello follows (`wire`, `newClientHello` in `dial.go`): version, capabilities, `instance_id`.
5. **Node response.** The node returns Status with the overlay address, timers, available transports and a session identifier (`ticket`). Both sides now have a shared key for frame encryption.
6. **Local inbound.** `clients/go/inbound/socks5.go` (or `tun.go` in TUN mode) accepts the browser connection and calls `Dialer.Open("example.com:443")`.
7. **Stream.** `mux.Session.Open` creates a stream with an odd number and queues an Open frame. The browser's bytes follow as Data frames.
8. **Send.** The transport retrieves frames from the mux (`Pull`), encrypts them (`crypto.Seal`), and sends them: in the `Cookie` header of the next GET, or as a binary WebSocket message.

### On the node

1. **Start.** `server/cmd/loft-node/main.go` reads `server.yaml`, `network.conf`, and `members.keys`, builds the HTTP handlers (`server/origin`), and listens on port 443.
2. **Incoming connections.** `decoy.go` checks the first TLS message (ClientHello, parsed by `hellopeek.go`). The node handles loft connections itself and forwards other connections to the configured site (decoy).
3. **Key check.** `GETServer.ServeHTTP` (`get.go`) or `WSSServer` (`wss.go`) extracts `0x02` and checks the HMAC against the member keys (`auth.go`, `internal/identity`). If the key is invalid, the node responds like a web server (HTTP 404 for GET).
4. **Status.** The node leases an overlay address (`internal/netconf`), builds Status (`node.go`), and encrypts it with the session key.
5. **Streams.** `serveMux` (`wss.go`) accepts streams from the mux and calls `proxyStream` (`hub.go`) for each.
6. **Stream routing.** An overlay address is handled by `Overlay.Handle` (`overlay.go`) and forwarded to another member. An internet address goes to `dialOut` (`egress.go`), which opens a TCP connection according to the egress rules (`internal/egress`). The node's own addresses (loopback, link-local, cloud metadata) are refused.
7. **Response.** The site's answer travels the same stream the other way: Data frames are encrypted and reach the client in GET responses or WebSocket messages.

### When the link drops

- `hold.go` preserves a disconnected session for `gap_hold_ms`. If the client reconnects with the same `instance_id` before the timeout, it can reuse the existing streams and TCP connections.
- `holder.go`: on the client, SOCKS5 and TUN keep working while the connection underneath is replaced.
- `path.go`: the client notices a network change (Wi-Fi → LTE) and reconnects without waiting for a timeout.

---

## 3. Glossary

| Term | What it is | Where in the code |
|--|--|--|
| **member** | A device or person with an `lt_…` key. The node keeps the key in `members.keys` and its hash in `network.conf`. | `internal/identity`, `transport/auth.go` |
| **node** | A loft server. A controller manages the network. A relay forwards incoming traffic to the controller. | `server/cmd/loft-node` |
| **front** | A way to carry the mux over HTTPS: `get`, `ws`, `h2`, `quic`, `h3`, `l3`, `connect`. These transports share the same inner protocol. | `transport/get.go`, `wss.go`, `h2.go`, `quic.go`, `h3.go`, `l3.go`, `connect.go` |
| **mux** | The multiplexer: many streams in one connection. The client numbers streams with odd numbers, the node with even ones. | `internal/mux` |
| **frame** | One mux unit: Open, Data, Close, Reset, Dgram, Ping, Leave… | `internal/wire/frame.go` |
| **Pull / Puller** | Pull takes the frames that are ready to send out of the mux. The Puller is the component authorized to retrieve those frames. GET has exactly one, so frames leave strictly in order. | `mux.go` (`Pull`), `get.go` (`pump`) |
| **`0x02`** | The client's first message: proof of the member key and an ephemeral key for the shared session key. | `crypto/box.go` (`MakeAuth`) |
| **Hello / Status** | Hello says what the client can do. Status is the node's answer: address, timers, fronts, error codes. | `internal/wire` |
| **sid / ticket** | The GET session identifier. The node sends it in Status as `ticket`; other fronts join the session with it. | `get.go`, `attach.go` |
| **attach (`0x04`)** | Join one more front (for example WebSocket) to a live GET session without a new handshake. | `attach.go`, `attach_client.go` |
| **hold / park** | The node keeps the mux alive after a drop so the client can come back without losing connections. | `hold.go` |
| **instance_id** | A stable identifier for a client installation. The node uses it to recognize a reconnecting client. | `instance.go` |
| **decoy** | A real website behind the node. Everything that is not loft goes there, so a scanner sees an ordinary site. | `decoy.go` |
| **mask** | A mode in which the node presents a certificate with the same identifying characteristics as the decoy site’s certificate. | `mask.go`, `maskcert.go` |
| **overlay** | The members' virtual network: each has its own IP and the node acts as a switch (hub, mesh, VLAN). | `overlay.go`, `internal/netconf` |
| **roster** | A list of available transports and relays signed by the controller. The client uses it to select a fallback connection. | `roster_fetch.go`, `fleet.go` |
| **lists** | Signed sets of domains and subnets. The client uses them to decide what goes through loft and what goes direct. | `lists.go` |
| **egress** | The node's rules for reaching the internet: direct, another interface, SOCKS5, HTTP, or SSTP. | `internal/egress`, `transport/egress.go` |
| **canary** | A check that no middlebox rewrote the TLS handshake. If the handshake changes, the connection fails. | `tls.go`, `node.go` |
| **inner** | Extra frame encryption inside TLS: ChaCha20-Poly1305, AES-256-GCM, AEGIS-128L, HiAE, or none on direct fronts. | `crypto/inner.go`, `crypto/aegis.go`, `crypto/hiae.go`, `transport/inner.go` |
| **ctl:1, hub:1** | Service addresses inside the mux between a relay and the controller: control and traffic forwarding. | `fleet.go`, `relay_ctl.go`, `hub.go` |

---

## 4. Reading further

- **Tests** (`*_test.go`) are in the same directories as the packages they cover. Most start a client and a node in one process and exchange traffic between them.
- **Test vectors** (`internal/crypto/vectors_test.go`, `internal/transport/vectors_test.go`) show the handshake bytes; they are handy for checking your own implementation.
- **`*_darwin.go`, `*_linux.go`, `*_other.go`** contain platform-specific implementations of the same function.
- **`server/panel`** contains the web administration panel. It configures the node through the privileged helper `loft-panel-adm` and runs independently of the protocol implementation.
- **`clients/mobile`** contains the Go engine shared by iOS and Android. The Swift and Java apps provide the platform interfaces.
