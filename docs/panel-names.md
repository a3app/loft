# Free subdomains for nodes

**English** · [Русский](panel-names_ru.md) · [中文](panel-names_zh.md)

You can skip this service if you use an IP address or your own domain. In the examples, `n.example.org` is a dedicated zone that the operator manages. Replace it with your own zone before enabling the service. Keep the main website’s domain outside this zone and make sure its cookies do not apply to the zone.

## Obtain or release a subdomain

1. Install the panel on a clean server with a static public IPv4 address. Open TCP ports 80 and 443. The panel first requests an IP address certificate. Wait until your browser trusts the certificate, then create the local owner account.
2. In the wizard, choose **Server address → Free subdomain → Get subdomain**. Each IP address can have one active name per zone. In standalone mode the registry assigns a random name such as `a73d3ff179ea7b028a37.n.example.org`. In Slim mode, reserve the name during installation. Zone policy determines whether guests may obtain random names and registered users may choose their own.
3. Click **Use subdomain**. The wizard checks DNS and requests a certificate on the node. If the record is unavailable, wait for DNS propagation and retry. The node stays reachable by IP until its certificate is issued. Continue signing in to the panel by IP after the switch.
4. Before deleting the VPS, reopen the wizard in Settings and click **Release subdomain**. If the name is active, the wizard switches the node back to its IP address first. Confirm the release and update client profiles. If the service is unavailable, retry later.

The panel checks leases every minute. It renews active and pending names approximately every six hours. In Slim, guest leases last 30 days from the last successful renewal. Registered users get 90 days by default. Changes to lease terms apply to names issued after the change. Standalone leases last 30 days.

The registry stops publishing the DNS record after 48 hours without renewal. Until the lease expires, the same panel can restore the record by renewing from the original IP with the original key. For leases shorter than two days, publication ends when the lease expires. Before issuance the installer reserves a name for 24 hours, or 30 minutes in demo mode.

The registry checks expirations at startup and once a minute thereafter. Cached DNS replies can return the old address until the record’s TTL expires. Released names are retired permanently. Update client profiles to use the new address.

If you lose access to the VPS or lose the key, wait for the old lease to expire before obtaining a new name. The hosting provider may reassign the IP before the lease ends. Release the name before giving up the address. Moving a name to another VPS or recovering a manually chosen name requires separate proof of ownership.

## When the certificate quota is exhausted

If Let’s Encrypt rate-limits a request, the wizard shows the name, current IP and next retry time. Finish installation and use the IP address for new profiles for now. You can close the wizard. Track the request on the **Domains** card in **Overview**.

The panel saves the name and next retry time in `settings.json`. It uses the `Retry-After` header in the [Let’s Encrypt response](https://letsencrypt.org/docs/rate-limits/) or retries after an hour if the header is absent. Restarting the panel or reopening the wizard does not change the schedule. A temporary DNS failure also triggers a background check after an hour.

Before switching, the panel confirms that the DNS record points to the server’s IP and the lease is valid. It restarts the node once to apply the address and certificate. Active connections may briefly drop. New profiles use the subdomain. For existing IP-based profiles the node retains the IP certificate and its private key. The key is stored in `/etc/loft/tls/privkey.pem.ip` (owner root, group loft, mode 0640). Renewal updates the file. Each VPS has its own private key.

To cancel, choose **IP address** and confirm, enter your own domain or release the subdomain. If you choose IP access, the unused reservation will lapse automatically. Lease expiration leaves the node address unchanged.

## Deploy the registry

Run one registry instance on a separate trusted server. It runs without root privileges, listens on `127.0.0.1:8097` and atomically updates a restricted hosts file. An authoritative DNS server publishes the records. Nodes do not need DNS zone credentials.

```sh
go build -o loft-panel-names ./server/cmd/loft-panel-names
./loft-panel-names -zone n.example.org -hosts /var/lib/loft-names/leases.hosts
```

Create the directory beforehand. Only the service should be able to write to it. Give the DNS server read access through a shared group and set the file mode to 0640. Back up the file along with the retired names. Deleting it loses all registry entries. Never serve it as a static web resource.

Delegate the zone to authoritative DNS servers. Define SOA, NS and the address of `names.n.example.org` in the base zone file. Do not create a wildcard record (`*`). Synchronize dynamic records across all authoritative servers. This CoreDNS example uses the [hosts](https://coredns.io/plugins/hosts/) and [file](https://coredns.io/plugins/file/) plugins.

```text
n.example.org:53 {
    hosts /var/lib/loft-names/leases.hosts n.example.org {
        ttl 60
        reload 5s
        no_reverse
        fallthrough
    }
    file /etc/coredns/n.example.org.zone n.example.org
}
```

Install a trusted TLS certificate for `names.n.example.org`. The nginx example uses [proxy_set_header](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_set_header) on an existing HTTPS server. Requests must come directly from the VPS. Overwrite X-Real-IP with the TCP peer address. Do not trust client-supplied headers or allow untrusted local users to reach port 8097.

```nginx
# http
limit_req_zone $binary_remote_addr zone=loft_names:10m rate=6r/m;

# server names.n.example.org, HTTPS
location = /v1/lease {
    limit_req zone=loft_names burst=4 nodelay;
    client_max_body_size 1k;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_pass http://127.0.0.1:8097;
}
```

The panel gets the key from the Slim installer or generates it in standalone mode. It stores the key in `/var/lib/loft-panel/subdomain.json` with mode 0600. The service compares the source address with the claimed IP and keeps only the key hash. Keep Authorization out of logs. The registry issues at most two new names per IP per day. Restarting the registry resets this counter. Repeating an accepted request does not count against the limit.

## Apply the Slim site’s allocation policy

For a managed zone, run the registry on the same trusted host as Slim. In this example Slim listens on `127.0.0.1:8080`. Use a separate port and registry file for each additional domain.

```sh
./loft-panel-names -zone n.example.org -port 8097 -slim-port 8080 -hosts /var/lib/loft-names/leases.hosts
```

Pass `-names-zones n.example.org:8097` to Slim to specify the zone and registry port. Enable the zone under **Subdomains**. Reserve every name already in use by static DNS records. Without `-slim-port` the registry runs independently of the site’s rules. Do not run a second standalone registry for this zone or expose Slim’s local endpoints or SSH installer publicly.

After verifying the VPS, the Slim wizard reserves the name for a day and sends the secret key to the panel over SSH. On the first request, the registry checks the claimed IP against the source address and sends only the IP, zone and key hash to the local Slim service. Slim rechecks the policy and reservation. If Slim is unavailable or allocation is disabled, the registry rejects new requests. Existing names can still be renewed or released while the site is down. Reserve a new name if you need another one after release. Back up the Slim database and the registry.

## Manage leases in Slim

Under **Subdomains → Issued subdomains**, an owner or operator can suspend publication and renewals, restore an unexpired lease or end it permanently. The registry checks the name, IP, key hash, status and expiration. Refresh the list after renewal before acting again. A blocked name stays bound to its IP until the original lease expires and is then retired. Removing the DNS record does not revoke the certificate or reconfigure the VPS. The panel remains accessible by IP.

Slim sends `POST /internal/names/leases` to `127.0.0.1` on the zone’s port. This handler requires `-slim-port` and rejects proxied requests. Do not expose it through nginx. Both processes must run on the same trusted server. The UI receives neither keys nor hashes. The list includes only names reserved through this Slim site. Previously issued standalone names without reservations are not imported.

Make a protected backup of the registry file before upgrading. The registry reads older entries without an issue date. In the new format, the first issue time follows the expiration time in Unix seconds. Blocked entries carry the comment `# blocked`. Ended leases retain the reason and time of termination. Unknown dates on legacy entries appear blank. Older registry versions cannot read the new format.

### Name retention and DNS publication

The registry stores the lease term in `days=N` and reports expiration to the panel in `leaseUntil`. For compatibility, `until` in the public response still reports the DNS publication deadline. In the management API, `until` is the lease expiration. Entries marked `# offline` remain assigned but unpublished. The new version reads older files and applies a 30-day term at the first successful renewal of a record without a term. Update the panel to support recovery after long outages.

Slim’s **Reserved names** tab lets you prevent allocation in one or all zones. Service names are always excluded. Reserving a name neither creates a DNS record nor revokes an existing lease. Reserve all names in the static zone before enabling allocation.

### Block a site account

In Slim’s **Site users**, you can block an account and its subdomains in every connected zone. The service tracks account blocks separately from blocks on individual names. Unblocking the account leaves name-specific blocks in effect. Released and expired names cannot be recovered. Renewal preserves the original issue date.

Before upgrading, make protected backups of the Slim database and registry file. Upgrade both services together. The file uses `# member-blocked` and `# both-blocked` comments. An optional account revision after the expiration and issue times prevents delayed requests from overriding newer decisions. Keep both backups consistent. When connectivity returns, Slim retries unconfirmed operations. Check the management panel for pending changes.

## Enable the service in the wizard

For a standalone registry, configure the zone and HTTPS first. Pass the trusted zone name to the installer on the new VPS. In Slim mode, the wizard supplies the zone along with the reservation key.

```sh
sudo sh install.sh --names-zone n.example.org
```

If the panel already uses an IP address, update the node, panel and privileged helper together. Set `PANEL_NAMES_ZONE=n.example.org` in `/etc/loft-panel/panel.env`. Refresh the nginx site configuration so HTTP-01 works before the address changes, even with the default Debian site enabled. For this zone, nginx accepts only ACME validation requests on port 80. Each node gets a separate certificate for its fully qualified domain name.

```sh
sudo loft-panel-adm nginx-site && sudo systemctl reload nginx
sudo systemctl restart loft-panel
```

The service URL is `https://names.n.example.org/v1/lease`. Leaving `PANEL_NAMES_ZONE` empty hides the subdomain option in the wizard. Release any active name before disabling the zone.

Before going live, check creation, renewal and removal on every DNS server. Check IP access to the panel after removal. Configure automatic startup and monitoring for the registry. If it stops, DNS may keep serving entries from the last file beyond lease expiration. Set up alerts and a way to remove stale records promptly from every server.

For a pilot, account for [Let’s Encrypt rate limits](https://letsencrypt.org/docs/rate-limits/). A registered domain shares a quota of 50 new certificates per 7 days across its subdomains. Creating a child zone does not increase it. Arrange a higher limit and protections against bulk registration before a large rollout. Never distribute a shared wildcard certificate’s private key to users.
