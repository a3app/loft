#include "tunnel.h"
#include <string.h>

static int decimal(const char **at, unsigned max, uint32_t *value) {
    const char *p = *at;
    uint32_t n = 0;
    while (*p >= '0' && *p <= '9') {
        n = n * 10 + (unsigned)(*p++ - '0');
        if (n > max) return 0;
    }
    if (p == *at || (p - *at > 1 && **at == '0')) return 0;
    *at = p;
    *value = n;
    return 1;
}

static int read_ip(const char **at, uint32_t *ip) {
    uint32_t n = 0, byte;
    for (int i = 0; i < 4; i++) {
        if (i && *(*at)++ != '.') return 0;
        if (!decimal(at, 255, &byte)) return 0;
        n = (n << 8) | byte;
    }
    *ip = n;
    return 1;
}

int tc_ipv4(const char *s, uint32_t *ip) {
    return s && read_ip(&s, ip) && !*s;
}

int tc_insert(TunnelConfig *cfg, TunnelRoute r) {
    if (r.prefix > 32 || r.via > TC_SERVER ||
        (r.via == TC_SERVER && (r.prefix != 32 || !r.ip))) return 0;
    r.ip &= r.prefix ? UINT32_MAX << (32 - r.prefix) : 0;
    for (unsigned i = 0; i < cfg->count; i++) {
        TunnelRoute *old = &cfg->routes[i];
        if (old->ip != r.ip || old->prefix != r.prefix) continue;
        /* Never capture a server endpoint in its own tunnel. */
        if (old->via != TC_SERVER) *old = r;
        return 1;
    }
    if (cfg->count >= TC_ROUTES) return 0;
    cfg->routes[cfg->count++] = r;
    return 1;
}

static int parse_route(TunnelRoute *out, const char *s, unsigned via) {
    TunnelRoute r = {0, 32, via};
    if (!s || !read_ip(&s, &r.ip)) return 0;
    if (*s == '/') {
        s++;
        if (!decimal(&s, 32, &r.prefix)) return 0;
    }
    r.ip &= r.prefix ? UINT32_MAX << (32 - r.prefix) : 0;
    *out = r;
    return !*s;
}

int tc_route(TunnelConfig *cfg, const char *s, unsigned via) {
    TunnelRoute r;
    return parse_route(&r, s, via) && tc_insert(cfg, r);
}

int tc_user_route(TunnelRoute *out, const char *cidr) {
    return parse_route(out, cidr, TC_VIA) && out->prefix;
}

/* Validate before ignoring a peer's IPv6 resolver. Malformed tokens must
   never turn an invalid configuration into a successful system-DNS fallback. */
static int ipv6(const char *s) {
    int groups = 0, compressed = 0;
    if (*s == ':') {
        if (s[1] != ':') return 0;
        s += 2;
        compressed = 1;
    }
    while (*s) {
        size_t n = strspn(s, "0123456789abcdefABCDEF");
        if (!n || n > 4) return 0;
        if (s[n] == '.') {
            uint32_t tail;
            if (!tc_ipv4(s, &tail)) return 0;
            groups += 2;
            break;
        }
        groups++;
        s += n;
        if (!*s) break;
        if (*s++ != ':' || !*s) return 0;
        if (*s == ':') {
            if (compressed) return 0;
            compressed = 1;
            s++;
        }
    }
    return compressed ? groups < 8 : groups == 8;
}

int tc_dns_contains(const char *servers, uint32_t ip) {
    while (*servers) {
        uint32_t addr;
        if (!read_ip(&servers, &addr)) return 0;
        if (ip == addr) return 1;
        if (*servers && *servers++ != ',') return 0;
    }
    return 0;
}

int tc_dns(char *out, size_t cap, const char *input) {
    if (!cap || !input) return 0;
    size_t used = 0;
    int skipped = 0;
    out[0] = 0;
    const char *p = input + strspn(input, " \t");
    while (*p) {
        char token[48];
        size_t n = strcspn(p, ", \t");
        if (!n || n >= sizeof token) return 0;
        memcpy(token, p, n);
        token[n] = 0;
        uint32_t addr;
        if (ipv6(token)) skipped++;
        else if (!tc_ipv4(token, &addr) || !addr || addr >= 0xe0000000U) return 0;
        else if (!tc_dns_contains(out, addr)) {
            if (used + !!used + n >= cap) return 0;
            if (used) out[used++] = ',';
            memcpy(out + used, token, n + 1);
            used += n;
        }
        p += n;
        p += strspn(p, " \t");
        if (*p == ',') {
            p++;
            p += strspn(p, " \t");
            if (!*p) return 0;
        }
    }
    return !used && skipped ? -1 : 1;
}

int tc_valid(const TunnelConfig *cfg) {
    if (!cfg->ip || cfg->ip >= 0xe0000000U || cfg->mtu < 576 || cfg->mtu > 65535 ||
        cfg->count > TC_ROUTES || !memchr(cfg->dns, 0, sizeof cfg->dns)) return 0;
    const char *dns = cfg->dns;
    while (*dns) {
        uint32_t ip;
        if (!read_ip(&dns, &ip) || !ip || ip >= 0xe0000000U || ip == cfg->ip) return 0;
        if (*dns && (*dns++ != ',' || !*dns)) return 0;
    }
    TunnelConfig seen = {0};
    for (unsigned i = 0; i < cfg->count; i++) {
        TunnelRoute r = cfg->routes[i];
        if (!tc_insert(&seen, r) || seen.count != i + 1 || seen.routes[i].ip != r.ip) return 0;
    }
    return 1;
}

int tc_owner(uint32_t pid, uint32_t id, uint32_t caller, uint32_t request) {
    return pid && id && pid == caller && id == request;
}

static int contains(const RouteKey *keys, unsigned n, const RouteKey *row) {
    for (unsigned i = 0; i < n; i++)
        if (!memcmp(&keys[i], row, sizeof *row)) return 1;
    return 0;
}

/* Add before removing so a gateway change never drops all exclusions.
   An unowned row may satisfy the request but must never enter the ledger. */
static int reconcile(TunnelState *s, const RouteKey *rows, unsigned n, const TunnelOps *ops) {
    for (unsigned i = 0; i < n; i++) {
        if (contains(s->owned, s->count, &rows[i])) continue;
        if (s->count >= TC_ROUTES * 2) return 0;
        int result = ops->add(&rows[i]);
        if (!result) return 0;
        if (result == 1) s->owned[s->count++] = rows[i];
    }
    int ok = 1;
    for (unsigned i = s->count; i-- > 0;) {
        if (contains(rows, n, &s->owned[i])) continue;
        if (ops->remove(&s->owned[i])) s->owned[i] = s->owned[--s->count];
        else ok = 0; /* retain failed deletions for the next cleanup */
    }
    return ok;
}

static int address(TunnelState *s, uint32_t ip, const TunnelOps *ops) {
    if (s->ip != ip && !ops->address(s->ip, ip)) return 0;
    s->ip = ip;
    return 1;
}

static int mtu(TunnelState *s, uint32_t value, const TunnelOps *ops) {
    if (s->mtu != value && !ops->mtu(value)) return 0;
    s->mtu = value;
    return 1;
}

static int dns(TunnelState *s, const char *value, const TunnelOps *ops) {
    if ((strcmp(s->dns, value) || (*value && ops->dns_matches && !ops->dns_matches(value))) &&
        !ops->dns(value)) return 0;
    strcpy(s->dns, value);
    return 1;
}

int tc_apply(TunnelState *s, const TunnelConfig *cfg, const RouteKey *gw, const TunnelOps *ops) {
    RouteKey rows[TC_ROUTES] = {0};
    if (!tc_valid(cfg) || s->count > TC_ROUTES) return 0;
    unsigned n = 0;
    /* Bypasses first, overlay/split routes next, full tunnel last. */
    for (int pass = 0; pass < 3; pass++) {
        for (unsigned i = 0; i < cfg->count; i++) {
            TunnelRoute r = cfg->routes[i];
            int order = r.via != TC_VIA ? 0 : r.prefix ? 1 : 2;
            if (order != pass) continue;
            if (!order) {
                if (!gw) return 0;
                rows[n] = *gw;
                rows[n].route = r;
                if (ops->select_path && !ops->select_path(&rows[n])) return 0;
                if (!rows[n].index) return 0;
            }
            if (r.via == TC_SERVER) r.via = TC_DIRECT;
            rows[n++].route = r;
        }
    }
    /* Forget rows removed outside Loft. Reacquire ownership only when
       our own Create succeeds, including during transaction rollback. */
    TunnelState before = *s;
    if (ops->exists) {
        for (unsigned i = s->count; i-- > 0;)
            if (!ops->exists(&s->owned[i])) s->owned[i] = s->owned[--s->count];
    }
    if (address(s, cfg->ip, ops) && mtu(s, cfg->mtu, ops) &&
        (!ops->address_ready || ops->address_ready(cfg->ip)) &&
        reconcile(s, rows, n, ops) && (!ops->verify_paths || ops->verify_paths(cfg)) &&
        dns(s, cfg->dns, ops)) return 1;
    int ok = dns(s, before.dns, ops);
    ok &= reconcile(s, before.owned, before.count, ops);
    ok &= mtu(s, before.mtu, ops);
    ok &= address(s, before.ip, ops);
    return ok ? 0 : -1;
}

void tc_interface_removed(TunnelState *s) {
    s->ip = s->mtu = 0;
    for (unsigned i = s->count; i-- > 0;)
        if (s->owned[i].route.via == TC_VIA) s->owned[i] = s->owned[--s->count];
}

int tc_clear(TunnelState *s, const TunnelOps *ops) {
    int ok = reconcile(s, NULL, 0, ops);
    ok &= dns(s, "", ops);
    ok &= mtu(s, 0, ops);
    ok &= address(s, 0, ops);
    return ok;
}

static int overlay_routes(TunnelConfig *cfg, const char *list, RouteTrace trace, void *ctx) {
    while (*list) {
        char cidr[48];
        size_t n = strcspn(list, ",");
        if (n >= sizeof cidr || !n) return 0;
        memcpy(cidr, list, n);
        cidr[n] = 0;
        TunnelRoute r;
        if (!parse_route(&r, cidr, TC_VIA)) return 0;
        /* The desktop preference alone controls the default route. */
        if (r.prefix && !tc_insert(cfg, r)) return 0;
        if (trace) trace(ctx, &r, r.prefix ? "node" : "ignored-default");
        list += n;
        if (*list) list++;
    }
    return 1;
}

/* Match exclusions by network, including more specific entries. */
static int ignored(const LoftRoutes *split, const LoftSet *set, TunnelRoute route) {
    for (int i = 0; i < split->ns; i++) {
        const LoftSet *item = &split->sets[i];
        if (strcmp(item->src, "ignore") || strcmp(item->zone, set->zone)) continue;
        TunnelRoute mask;
        if (tc_user_route(&mask, item->cidr) && mask.prefix <= route.prefix &&
            (route.ip & (UINT32_MAX << (32 - mask.prefix))) == mask.ip) return 1;
    }
    return 0;
}

int tc_policy(TunnelPolicy *policy, const LoftPrefs *prefs, const LoftRoutes *split, RouteTrace trace, void *ctx) {
    TunnelConfig tmp = {0};
    TunnelConfig *cfg = &tmp;
    memset(policy, 0, sizeof *policy);
    policy->defroute = !!prefs->defroute;
    policy->failover = !!prefs->failover;
    if (prefs->split) {
        /* Order is independent of file order for imported vs manual CIDRs. */
        for (int manual = 0; manual <= 1; manual++) {
            for (int i = 0; i < split->ns; i++) {
                const LoftSet *set = &split->sets[i];
                if (!strcmp(set->src, "ignore") || !!strcmp(set->src, "repo") != manual) continue;
                TunnelRoute r;
                if (!tc_user_route(&r, set->cidr)) return 0;
                int zone = 0;
                while (zone < split->nz && strcmp(split->zones[zone].id, set->zone)) zone++;
                if (zone == split->nz) return 0;
                r.via = split->zones[zone].def_via ? TC_VIA : TC_DIRECT;
                if (ignored(split, set, r)) {
                    if (trace) trace(ctx, &r, "ignored");
                    continue;
                }
                if (!tc_insert(cfg, r)) return 0;
                if (trace) trace(ctx, &r, manual ? "manual" : "repo");
            }
        }
    }
    policy->count = cfg->count;
    memcpy(policy->routes, cfg->routes, cfg->count * sizeof *cfg->routes);
    return 1;
}

int tunnel_plan(TunnelConfig *cfg, const char *ip, const char *gw, const char *routes,
                const char *servers, int mtu_value, const LoftPrefs *prefs, const LoftRoutes *split,
                RouteTrace trace, void *ctx) {
    memset(cfg, 0, sizeof *cfg);
    cfg->mtu = mtu_value ? (uint32_t)mtu_value : 1280;
    const char *p = ip;
    uint32_t prefix = 0;
    if (!read_ip(&p, &cfg->ip)) return 0;
    if (*p == '/') {
        p++;
        if (!decimal(&p, 32, &prefix) || !prefix) return 0;
    }
    if (*p || tc_dns(cfg->dns, sizeof cfg->dns, servers) != 1) return 0;
    TunnelPolicy policy;
    if (!tc_policy(&policy, prefs, split, trace, ctx)) return 0;
    cfg->count = policy.count;
    memcpy(cfg->routes, policy.routes, cfg->count * sizeof *cfg->routes);
    /* Routes managed by the node (including legacy peer /32s) win exact
       ties. More specific prefixes still follow normal Windows routing. */
    if (!overlay_routes(cfg, routes, trace, ctx)) return 0;
    /* A bare lease does not specify a subnet. Use advertised networks,
       peer hosts and the gateway, never a fabricated /24. */
    if (prefix && prefix < 32) {
        TunnelRoute subnet = {cfg->ip & (UINT32_MAX << (32 - prefix)), prefix, TC_VIA};
        if (!tc_insert(cfg, subnet)) return 0;
        if (trace) trace(ctx, &subnet, "overlay");
    }
    uint32_t peer = 0;
    if (*gw && !tc_ipv4(gw, &peer)) return 0;
    if (peer && peer != cfg->ip) {
        TunnelRoute r = {peer, 32, TC_VIA};
        if (!tc_insert(cfg, r)) return 0;
        if (trace) trace(ctx, &r, "gateway");
    }
    p = cfg->dns;
    while (*p) {
        TunnelRoute r = {0, 32, TC_VIA};
        if (!read_ip(&p, &r.ip) || r.ip == cfg->ip || !tc_insert(cfg, r)) return 0;
        if (trace) trace(ctx, &r, "dns");
        if (*p) p++;
    }
    if (prefs->defroute) {
        TunnelRoute r = {0, 0, TC_VIA};
        if (!tc_insert(cfg, r)) return 0;
        if (trace) trace(ctx, &r, "default");
    }
    return tc_valid(cfg);
}

int tunnel_config(TunnelConfig *cfg, const char *ip, const char *gw, const char *routes,
                  const char *servers, int mtu_value, const LoftPrefs *prefs, const LoftRoutes *split) {
    return tunnel_plan(cfg, ip, gw, routes, servers, mtu_value, prefs, split, NULL, NULL);
}

/* A second node must be reachable over the physical uplink before its
   handshake, even while another tunnel owns the default route. */
int tc_prepare(TunnelState *s, const TunnelConfig *endpoints, const TunnelOps *ops) {
    RouteKey keys[TC_EXCLUDES] = {0};
    if (s->count || s->ip || endpoints->count > TC_EXCLUDES || !ops->select_path) return 0;
    for (unsigned i = 0; i < endpoints->count; i++) {
        keys[i].route = endpoints->routes[i];
        if (keys[i].route.via != TC_SERVER || keys[i].route.prefix != 32 || !keys[i].route.ip ||
            !ops->select_path(&keys[i]) || !keys[i].index) return 0;
        keys[i].route.via = TC_DIRECT;
    }
    if (reconcile(s, keys, endpoints->count, ops)) return 1;
    reconcile(s, NULL, 0, ops);
    return 0;
}

static int matches(const TunnelConfig *cfg, TunnelRoute r) {
    for (unsigned i = 0; cfg && i < cfg->count; i++)
        if (cfg->routes[i].prefix == r.prefix && cfg->routes[i].ip == r.ip) return 1;
    return 0;
}

/* One owner per exact prefix. Different prefix lengths are left to Windows.
   Keep every original advertisement so a shadowed route can be promoted
   without reconnecting the surviving core. */
const char *tc_group(TunnelGroup *g, const TunnelPolicy *p, uint32_t preferred) {
    int order[TC_SLOTS], count = 0;
    g->primary = -1;
    if (p->count > TC_ROUTES || p->defroute > 1 || p->failover > 1 || p->edit > 1)
        return "invalid routing policy";
    TunnelConfig rules = {0};
    for (unsigned i = 0; i < p->count; i++) {
        TunnelRoute r = p->routes[i];
        if (!r.prefix || r.via > TC_VIA || !tc_insert(&rules, r) ||
            rules.count != i + 1 || rules.routes[i].ip != r.ip) return "invalid split rule";
    }
    for (int i = 0; i < TC_SLOTS; i++) {
        TunnelMember *m = &g->member[i];
        memset(&m->effective, 0, sizeof m->effective);
        m->shadowed = 0;
        if (m->endpoints && m->endpoints->count > TC_EXCLUDES) return "too many endpoints";
        if (!m->node) continue;
        if (!m->priority || !tc_valid(m->node)) return "invalid tunnel configuration";
        int pos = count++;
        while (pos && g->member[order[pos-1]].priority > m->priority) {
            order[pos] = order[pos-1];
            pos--;
        }
        order[pos] = i;
    }
    if (count && (p->failover || !preferred || g->member[order[0]].priority == preferred))
        g->primary = order[0];
    for (int pos = 0; pos < count; pos++) {
        TunnelMember *m = &g->member[order[pos]];
        const TunnelConfig *c = m->node;
        TunnelConfig *out = &m->effective;
        out->ip = c->ip;
        out->mtu = c->mtu;
        for (int j = 0; j < pos; j++) {
            const TunnelMember *old = &g->member[order[j]];
            if (old->node->ip == c->ip) return "duplicate local IPv4 address across tunnels";
            if (old->priority == m->priority) return "duplicate tunnel priority";
            if (tc_dns_contains(c->dns, old->node->ip) || tc_dns_contains(old->node->dns, c->ip))
                return "DNS conflicts with another tunnel's local IPv4 address";
        }
        /* A shared DNS address belongs to the first eligible profile.
           Never point an adapter's DNS at a route through another tunnel. */
        const char *dns = c->dns;
        while (*dns) {
            const char *begin = dns;
            uint32_t ip;
            if (!read_ip(&dns, &ip)) return "invalid resolver";
            TunnelRoute host = {ip, 32, TC_VIA};
            int taken = 0;
            for (int j = 0; j < pos; j++)
                if (matches(&g->member[order[j]].effective, host)) taken = 1;
            if (!taken) {
                size_t n = strlen(out->dns);
                if (n) out->dns[n++] = ',';
                memcpy(out->dns + n, begin, (size_t)(dns - begin));
            }
            if (*dns) dns++;
        }
        for (unsigned i = 0; i < c->count; i++) {
            TunnelRoute r = c->routes[i];
            if (r.via != TC_VIA || !r.prefix) return "invalid node route";
            int taken = 0;
            for (int j = 0; j < pos; j++)
                if (matches(&g->member[order[j]].effective, r)) taken = 1;
            if (taken) m->shadowed++;
            else if (!tc_insert(out, r)) return "route table full";
        }
        for (const char *q = out->dns; *q;) {
            uint32_t ip;
            if (!read_ip(&q, &ip) || !matches(out, (TunnelRoute){ip, 32, TC_VIA}))
                return "missing DNS host route";
            if (*q) q++;
        }
        if (m->endpoints) for (unsigned i = 0; i < m->endpoints->count; i++)
            if (!tc_insert(out, m->endpoints->routes[i])) return "route table full";
    }
    for (int i = 0; i < TC_SLOTS; i++) {
        const TunnelConfig *ep = g->member[i].endpoints;
        for (unsigned k = 0; ep && k < ep->count; k++) {
            TunnelRoute host = ep->routes[k];
            if (!host.ip || host.prefix != 32 || host.via != TC_SERVER) return "invalid server endpoint";
            for (int j = 0; j < count; j++) {
                const TunnelConfig *c = g->member[order[j]].node;
                if (c->ip == host.ip || matches(c, host)) return "server conflicts with tunnel host";
            }
        }
    }
    if (g->primary >= 0) {
        TunnelConfig *out = &g->member[g->primary].effective;
        for (unsigned i = 0; i < p->count; i++) {
            TunnelRoute r = p->routes[i];
            int taken = 0;
            for (int j = 0; j < TC_SLOTS; j++)
                if (matches(g->member[j].node, r) || matches(g->member[j].endpoints, r)) taken = 1;
            if (!taken && !tc_insert(out, r)) return "split route table full";
        }
        if (p->defroute && !tc_insert(out, (TunnelRoute){0, 0, TC_VIA})) return "default route table full";
    }
    return NULL;
}

/* A changing advertisement can move a DNS /32 from one live interface
   to another, even in both directions at once. Remove transferred host
   routes before GetBestRoute verifies the new owners. The previous
   configuration stays intact for rollback. */
int tc_withdraw_dns(TunnelConfig *stage, const TunnelConfig *previous, const TunnelGroup *next, unsigned slot) {
    int changed = 0;
    for (unsigned i = 0; i < previous->count; i++) {
        TunnelRoute r = previous->routes[i];
        if (r.via != TC_VIA || r.prefix != 32) continue;
        for (unsigned j = 0; j < TC_SLOTS; j++) {
            if (j == slot || !tc_dns_contains(next->member[j].effective.dns, r.ip)) continue;
            if (!changed) *stage = *previous;
            changed = 1;
            if (tc_dns_contains(stage->dns, r.ip)) stage->dns[0] = 0;
            for (unsigned k = 0; k < stage->count; k++) {
                if (stage->routes[k].ip != r.ip || stage->routes[k].prefix != 32) continue;
                stage->routes[k] = stage->routes[--stage->count];
                break;
            }
            break;
        }
    }
    return changed;
}
