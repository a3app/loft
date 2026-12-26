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

int tc_route(TunnelConfig *cfg, const char *s, unsigned via) {
    TunnelRoute r = {0, 32, via};
    if (!s || !read_ip(&s, &r.ip)) return 0;
    if (*s == '/') {
        s++;
        if (!decimal(&s, 32, &r.prefix)) return 0;
    }
    return !*s && tc_insert(cfg, r);
}

int tc_valid(const TunnelConfig *cfg) {
    if (!cfg->ip || cfg->ip >= 0xe0000000U || cfg->mtu < 576 || cfg->mtu > 65535 ||
        cfg->count > TC_ROUTES || !memchr(cfg->dns, 0, sizeof cfg->dns)) return 0;
    const char *dns = cfg->dns;
    while (*dns) {
        uint32_t ip;
        if (!read_ip(&dns, &ip) || !ip) return 0;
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
    if (strcmp(s->dns, value) && !ops->dns(value)) return 0;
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
                if (!gw || !gw->index) return 0;
                rows[n] = *gw;
            }
            if (r.via == TC_SERVER) r.via = TC_DIRECT;
            rows[n++].route = r;
        }
    }
    TunnelState before = *s;
    if (address(s, cfg->ip, ops) && mtu(s, cfg->mtu, ops) &&
        reconcile(s, rows, n, ops) && dns(s, cfg->dns, ops)) return 1;
    int ok = dns(s, before.dns, ops);
    ok &= reconcile(s, before.owned, before.count, ops);
    ok &= mtu(s, before.mtu, ops);
    ok &= address(s, before.ip, ops);
    return ok ? 0 : -1;
}

int tc_clear(TunnelState *s, const TunnelOps *ops) {
    int ok = reconcile(s, NULL, 0, ops);
    ok &= dns(s, "", ops);
    ok &= mtu(s, 0, ops);
    ok &= address(s, 0, ops);
    return ok;
}

static int overlay_routes(TunnelConfig *cfg, const char *list) {
    while (*list) {
        char cidr[48];
        size_t n = strcspn(list, ",");
        if (n >= sizeof cidr || !n) return 0;
        memcpy(cidr, list, n);
        cidr[n] = 0;
        unsigned before = cfg->count;
        if (!tc_route(cfg, cidr, TC_VIA)) return 0;
        /* The desktop preference alone controls the default route. */
        if (cfg->count > before && !cfg->routes[before].prefix) cfg->count--;
        list += n;
        if (*list) list++;
    }
    return 1;
}

int tunnel_config(TunnelConfig *cfg, const char *ip, const char *gw, const char *routes,
                  const char *servers, int mtu_value, const LoftPrefs *prefs, const LoftRoutes *split) {
    memset(cfg, 0, sizeof *cfg);
    cfg->mtu = mtu_value ? (uint32_t)mtu_value : 1280;
    const char *p = ip;
    uint32_t prefix = 24;
    if (!read_ip(&p, &cfg->ip)) return 0;
    if (*p == '/') {
        p++;
        if (!decimal(&p, 32, &prefix) || !prefix) return 0;
    }
    if (*p || strlen(servers) >= sizeof cfg->dns) return 0;
    strcpy(cfg->dns, servers);
    if (!overlay_routes(cfg, routes)) return 0;
    if (!prefs->defroute &&
        !tc_insert(cfg, (TunnelRoute){cfg->ip, prefix, TC_VIA})) return 0;
    uint32_t peer;
    if (*gw && (!tc_ipv4(gw, &peer) || (peer && peer != cfg->ip && !tc_route(cfg, gw, TC_VIA)))) return 0;
    if (prefs->split) {
        for (int i = 0; i < split->ns; i++) {
            const LoftSet *set = &split->sets[i];
            if (!set->cidr[0] || !strcmp(set->src, "ignore")) continue;
            unsigned via = TC_VIA;
            for (int j = 0; j < split->nz; j++)
                if (!strcmp(split->zones[j].id, set->zone)) via = split->zones[j].def_via ? TC_VIA : TC_DIRECT;
            if (!tc_route(cfg, set->cidr, via)) return 0;
        }
    }
    for (unsigned i = cfg->count; i-- > 0;)
        if (!cfg->routes[i].prefix) cfg->routes[i] = cfg->routes[--cfg->count];
    if (prefs->defroute && !tc_route(cfg, "0.0.0.0/0", TC_VIA)) return 0;
    return tc_valid(cfg);
}
