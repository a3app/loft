# Using Yandex Cloud CDN with loft

**English** · [Русский](yandex-cdn_ru.md) · [中文](yandex-cdn_zh.md)

This guide shows how to configure the loft GET transport in the Yandex Cloud console or with the CLI.

In the client YAML, `cdn: yandex` sets the HTTP header size limit and the server name for SNI. The transport remains `get`. The protocol has no separate flag for Yandex.

In this configuration, loft uses **GET only**. In the project’s tests, POST and WebSocket requests returned HTTP 405 and GET requests with a body returned HTTP 413. A single request could carry a Cookie header of about 40 KiB. With 16 such requests in flight, the CDN closed the HTTP/2 connection (GOAWAY `ENHANCE_YOUR_CALM`). The profile therefore limits the header to 16 KiB. The origin must be reachable over IPv4 and respond within 5 seconds.

The screenshots show the Cloud CDN console in the `default` folder. The examples use `loft.example.com` for the origin and `cdn.example.com` for the CDN resource.

---

## Example names

Replace the sample values with your own.

| Role | Value |
|------|----------|
| Origin (node) | `loft.example.com:444`, `advertise https://loft.example.com`, node certificate valid for `loft.example.com` |
| CDN resource | `cdn.example.com` |
| CDN resource CNAME | `cdn.example.com` → `<id>.topology.gslb.yccdn.ru` |
| ACME | `_acme-challenge.cdn.example.com` → `<target>.cm.yandexcloud.net` |
| GET path | `/static/v3/build` by default if `node.conf` does not specify `get_path` |
| Origin group | `loft-origin` |
| Panel | `#loft/node` → **Node certificate** |

Keep tokens and member keys out of the CDN console. The node stores member credentials in `{dir}/members.keys` and the client reads its key from YAML.

---

## 1. Prepare the loft origin

The CDN opens a separate TLS connection to the node, so the node does not receive the HMAC from the client’s ClientHello. Instead, the client sends session data over HTTP. The first GET carries the `0x02` tag in the `session=` cookie and the session ID in the URL path. Subsequent requests carry AEAD-encrypted data in `session=`. The node still sends `X-Session` for older clients.

Use an origin that handles `GET` requests at `get_path` directly. Forwarding those requests to a decoy site prevents the client from connecting.
When `decoy` is enabled, list the CDN’s origin request networks in `cdn_peers` in the node YAML, or use one `cdn_peer` line per CIDR in `node.conf`. Use the node’s own hostname for SNI. The hostname alone does not authorize requests without a session ID.


Merge these fields into the node’s YAML configuration. Set the TLS certificate and key paths for the origin.

```yaml
listen: ":444"
advertise: https://loft.example.com
get_path: /static/v3/build   # Must match the client path
get_h2: 2                   # Two HTTP/2 connections share the request limit. Use 1 for a single connection.
fronts: [get]               # Only get is used on this port
# With decoy/mask enabled, use the advertise host for SNI (loft.example.com).
# Without session_id, only clients in cdn_peers can reach this origin directly.
# Use the same name for Host and SNI. A different SNI can reach the decoy.
```

The node certificate must cover the name the CDN sends to the origin in both Host and SNI, here `loft.example.com`. In the panel, open `#loft/node` → **Node certificate**, select the certificate and key for this name from the pool and click **Save**. The paths in `node.conf` remain `/etc/loft/tls/fullchain.pem` and `privkey.pem`.

A certificate issued only for `other.example.net` will fail verification for `loft.example.com` both at the CDN and on a direct client connection.

Test the origin directly with SNI `loft.example.com`. If `decoy` is enabled, run the test from an allowed address. Otherwise the connection can go to the decoy site.

```bash
curl -sI --max-time 5 --resolve loft.example.com:444:ORIGIN_IPV4 \
  https://loft.example.com:444/static/v3/build
```

Expect the node’s default page or HTTP 404 for a request without a session ID. If you see the decoy site or the request times out, check the origin configuration.

Allow incoming IPv4 connections from the Yandex CDN servers in the origin firewall. The CDN cannot reach an IPv6-only origin.

The client connects to the CDN edge over IPv4 (`tcp4`). The node also uses IPv4 for external traffic. Until the client has an overlay IPv6 address, the local DNS server answers AAAA queries with `NOERROR` and no records. Otherwise Happy Eyeballs may select the node’s own IPv6 address.

The node sends `Cache-Control: private, no-store`, `CDN-Cache-Control: no-store` and `Vary: Cookie` in GET responses. Also disable caching for the CDN resource in step 2 of the wizard.

loft-node handles the CDN’s GET requests directly on `:444`. If nginx already serves other sites on ports 80 and 443, set loft-node and the CDN origin to `:444`. An intermediate nginx proxy may buffer responses, enforce `proxy_read_timeout` or truncate the `Cookie` and `X-Session` headers.

---

## 2. Billing account

Yandex Cloud charges Cloud CDN usage to a **billing account** that holds the payer’s details and links to a balance. Manage folders and CDN resources in the Yandex Cloud console.

Open [Yandex Cloud Billing](https://console.yandex.cloud/billing) → **Account** → **Create account**.

See [Creating a billing account](https://yandex.cloud/ru/docs/billing/operations/create-new-account).

1. Sign in with Yandex ID or Yandex 360.
2. If you have no organization, create one in [Identity Hub](https://console.yandex.cloud). Look for the `default` folder.
3. Open **Yandex Cloud Billing**.
4. On the **Account** tab, click **Create account**. To add another account, click the plus sign next to the current account name.
5. Complete the form.
   - **Account name** identifies the account in the list.
   - **Organization** is the organization where you plan to create the CDN resource.
   - **Account type** can be individual or business (sole proprietor or legal entity). You cannot change it later.
   - **Country** is the payer’s country of residence. All payers under a single Yandex ID use the same currency.
   - **Payment method** can be a bank card or manual top-ups, depending on the account.
6. Check that the cloud appears under **Linked clouds and services** in the billing account. You cannot create a Cloud CDN resource in an inactive, unlinked cloud.

Creating the account requires the organization owner role. Check that Billing shows an active account or a trial. In the [management console](https://console.yandex.cloud), select a folder in the linked cloud.

---

## 3. Origin group

Open `Cloud CDN / Origin groups / Create`. Enter the server details in the **Create origin group** form. You will select the certificate later in the CDN resource settings.

![Origin group form with Server selected and one origin domain field](img/yandex-cdn/01-origin-group.jpg)

| Field | Value |
|----------------|------------|
| **Group name** | `loft-origin` |
| **Origin type** | **Server**. The bucket and L7 load balancer options do not apply here. |
| **Origin domain name** | `loft.example.com:444` |
| **Priority** | **Primary** |

One origin is enough for this configuration. Click **Create**.

To create the group with the CLI, run the following command.

```bash
yc cdn origin-group create --name loft-origin \
  --origin source=loft.example.com:444,enabled=true
```

Save the group identifier (`id`).

See [Creating an origin group](https://yandex.cloud/ru/docs/cdn/operations/origin-groups/create-group).

---

## 4. CDN resource

Open `Cloud CDN / CDN resources / Create`. The wizard opens at **Step 1 of 4 — Basic settings**.

### Step 1. Basic settings and content

Under **Content request**, change the default **From a single origin** to **From an origin group** and select the group you created.

![Step 1. Select From an origin group under Content request](img/yandex-cdn/02-resource-step1.jpg)

| Field | Value |
|----------------|----------------------|
| **Content access** | Enabled |
| **Content request** | **From an origin group**, group `loft-origin` |
| **Origin type** / **Origin domain name** | Leave these fields empty when using a group |
| **Origin protocol** | **HTTPS** |
| **Set SNI manually** | **Enable** and enter `loft.example.com` without a port |
| **Host header** | **Custom value** |
| **Header value** | `loft.example.com` |
| **Domain name** | `cdn.example.com`, the CDN resource domain. You cannot change it after creation. |
| **Labels** | Leave empty |

Enter the Host header and CDN domain at the bottom of the form.

![Origin group loft-origin, HTTPS, Host loft.example.com and CDN domain cdn.example.com](img/yandex-cdn/03-resource-host.png)

The screenshot shows **Set SNI manually** turned off. Turn it on and enter the same name as for Host, `loft.example.com`. Otherwise the CDN may send `cdn.example.com`, which the origin certificate does not cover.

### Step 2. Caching

The default settings enable CDN caching and large file segmentation. GET responses carry encrypted data for one session. Reusing or splitting a response can interrupt the transfer.

![Default caching options. Disable CDN caching, ignoring cookies and large file segmentation](img/yandex-cdn/04-cache-defaults.jpg)

| Field | Value |
|----------------|---------------|
| **CDN caching** | **Off** |
| **Browser caching** | Leave off |
| **Query parameter caching** | **Do not cache** |
| **Ignore cookies** | **Clear** the checkbox |
| **Gzip compression** | Off |
| **Large file segmentation** | **Clear** the checkbox |

Turning off CDN caching hides the origin and one-day cache duration options.

### Step 3. HTTP headers and methods

The client supplies the `Cookie` header. Do not configure it as a static header. Choose **Do not hide** so older clients receive `X-Session` from the node. Newer clients do not require it.

![Leave headers unchanged, allow origin headers and do not add CORS headers](img/yandex-cdn/05-headers.png)

![Allow GET, HEAD and OPTIONS. Disable custom HTTP responses](img/yandex-cdn/06-methods.png)

| Field | Value |
|----------------|---------------|
| **Request headers to origin** → **Add** | Skip |
| **Response headers to client** → **Add** | Skip |
| **Hide origin headers** | **Do not hide** |
| **CORS** / Access-Control-Allow-Origin | **Do not add** |
| **Client request methods** | GET, HEAD, OPTIONS |
| **Custom HTTP response** | Off |

### Step 4. Additional settings

![Step 4. Log export and origin shielding off, Continue button](img/yandex-cdn/07-extra.png)

| Field | Value |
|----------------|---------------|
| **Log export** | Off |
| **Origin shielding** | Off |

Click **Continue**. Allow up to 15 minutes for changes to take effect. Purge the resource cache after changing the caching policy.

If you already have the certificate ID from section 5, you can create the resource with the [CLI](https://yandex.cloud/ru/docs/cli/cli-ref/cdn/cli-ref/resource/create). Check the SNI and other settings in the console afterwards.

```bash
yc cdn resource create cdn.example.com \
  --origin-group-id ORIGIN_GROUP_ID \
  --origin-protocol HTTPS \
  --host-header loft.example.com \
  --disable-cache \
  --cert-manager-ssl-cert-id CERT_ID
```

See [Creating a resource](https://yandex.cloud/ru/docs/cdn/operations/resources/create-resource), [Header settings](https://yandex.cloud/ru/docs/cdn/operations/resources/configure-headers) and [Caching](https://yandex.cloud/ru/docs/cdn/concepts/caching).

---

## 5. DNS and the CDN certificate

Request a Let’s Encrypt certificate for the CDN domain (`cdn.example.com`). The origin (`loft.example.com`) already has its own certificate selected in the loft panel.

Find **Certificate type** in the CDN resource settings.

To request a certificate here, choose **Certificate Manager** and request a Let’s Encrypt certificate for `cdn.example.com`.

Alternatively, open Certificate Manager in the same `default` folder.

1. Click the home icon to the left of `Cloud CDN` in the navigation bar to open the folder home page.
2. Search for `Certificate Manager` at the top of the console.
3. In **Certificate Manager**, select **Add certificate** → **Let’s Encrypt certificate**.
4. Enter `cdn.example.com` in **Domains**, choose DNS validation and add the CNAME record to the domain’s DNS zone.

```
_acme-challenge.cdn.example.com.  CNAME  <target>.cm.yandexcloud.net.
```

Copy the target from the certificate details. Allow time for DNS propagation.

When the certificate status changes to **Issued**, select it in the CDN resource settings. The default certificate for `*.yccdn.cloud.yandex.net` lacks `cdn.example.com` in its SAN field. HTTPS connections may fail hostname verification or reset (RST).

Until the Let’s Encrypt certificate is ready, HTTP-only mode with `url: http://cdn.example.com` is available for temporary testing. This leaves the client-to-CDN connection without TLS. The CDN still uses HTTPS to reach the origin.

After resource creation, the console displays a target such as `….topology.gslb.yccdn.ru`. Use it for the CDN domain’s CNAME record.

```
cdn.example.com.  CNAME  <id>.topology.gslb.yccdn.ru.
```

The client verifies the CDN certificate (`insecure_skip_verify: false`).

See [Adding a Let’s Encrypt certificate](https://yandex.cloud/ru/docs/certificate-manager/operations/managed/cert-create).

---

## 6. Client configuration

Set the outbound `path` to the node’s `get_path` (`/static/v3/build`). For `url` use `https` and the CDN domain without the origin port. Save the example as `cdn-client.yaml` and replace the `token` placeholder with your member key.

```yaml
token: "lt_REPLACE_WITH_MEMBER_KEY"
listen:
  socks5: 127.0.0.1:18080
select: cdn-get
outbounds:
  - name: cdn-get
    type: get
    cdn: yandex
    url: https://cdn.example.com
    path: /static/v3/build
    fingerprint: chrome
    header_budget: 16384
    inflight: 16
    insecure_skip_verify: false
```

The `cdn: yandex` profile in `internal/cdn/yandex.go` limits headers to 16 KiB and concurrent requests to 16. In tests, the CDN used about 10–12 HTTP/1.1 connections to the origin. At 32 concurrent GET requests, time to first byte (TTFB) rose to about 900 ms while throughput remained near 3 Mbit/s. The example sets `header_budget: 16384` explicitly so the limit also applies without the profile.

With `cdn` set, the client automatically uses the CDN hostname (`cdn.example.com`) for SNI.

With `-cdn yandex`, the macOS helper `loft-front` limits headers to 16 KiB and verifies the CDN certificate (`Insecure` is false). Use `loft` with the YAML above or run `loft-bench -cdn yandex` to test the edge.

---

## 7. Verification

First, request the default page through the CDN without a token.

```bash
curl -sI --max-time 8 https://cdn.example.com/
curl -sI --max-time 8 https://cdn.example.com/static/v3/build
```

A request to `/static/v3/build` without a session ID returns the default page or HTTP 404. HTTP 502 and 504 indicate a problem between the CDN and the origin.

Set `MEMBER_KEY` to a valid member key. Use `-live` to test HTTPS through the CDN without starting a separate benchmark server. The default GET path is `/static/v3/build`. If you changed `get_path` on the node, update `-path` as well.

```bash
make bench
./dist/clients/go/loft-bench \
  -cdn yandex \
  -type get \
  -url https://cdn.example.com \
  -path /static/v3/build \
  -live -token "$MEMBER_KEY"
```

The `-cdn yandex` option limits headers to 16 KiB and enables TLS verification. In this mode `loft-bench` skips WebSocket tests.

You can also use the CLI. Start the client, then run curl in a second terminal.

```bash
make client
./dist/clients/go/loft -c cdn-client.yaml
curl --proxy socks5h://127.0.0.1:18080 -sI https://example.com
```

Without an explicit listener, `loft` and `loft-front` use `127.0.0.1:18080` so the GUI can use port `1080`. Section 6 selects `cdn-get` and sets `listen.socks5: 127.0.0.1:18080`. The repository’s sample configuration explicitly selects a different port.

---

## Troubleshooting

| Symptom | What to check |
|---------|----------------|
| GOAWAY `ENHANCE_YOUR_CALM` or packet loss | Check that `header_budget` is at most 16 KiB and the client sets `cdn: yandex`. |
| 413 | Check that the GET has no request body and the client sets `cdn: yandex`. |
| 405 | Use GET. This configuration does not support WebSocket or POST. |
| 502 | Check Host and SNI against the origin certificate. A certificate for `other.example.net` is invalid for `loft.example.com`. Check whether the node forwards CDN requests to the decoy site. |
| 504 or origin timeout (5 seconds) | Compare SNI and Host with `advertise`. A mismatch may send the connection to the decoy. Check the firewall and IPv4 connectivity to the origin. |
| Handshake succeeds but no mux streams open | Check whether the CDN forwards the `Cookie` header. |
| The client receives data from a different session | Disable CDN caching and clear **Ignore cookies**. |
| TLS error on the client | Check DNS propagation for the CNAME and the Let’s Encrypt certificate selection for `cdn.example.com`. The default certificate covers `*.yccdn.cloud.yandex.net`. |
| `loft-bench` returns 404 or opens no streams | Check the node path. For this example, use `-path /static/v3/build`. |

See the Yandex Cloud documentation on [origins](https://yandex.cloud/ru/docs/cdn/concepts/origins) (IPv4, 5 seconds) and [CDN connections to origins](https://yandex.cloud/ru/docs/cdn/concepts/servers-to-origins).

---

## Related files

| File | Purpose |
|------|------|
| `internal/cdn/yandex.go` | GET profile with a 16 KiB header limit and up to 16 concurrent requests |
| `internal/transport/get.go` | `setCDNHeaders`, Cookie and `X-Session` |
| `clients/go/configs/client.yaml` | Sample `cdn-get` outbound with the path `/static/v3/build` |
| `clients/go/cmd/loft-bench` | Test with `-cdn yandex`. Specify a custom path if needed. |
| `docs/img/yandex-cdn/` | Yandex Cloud console screenshots |
