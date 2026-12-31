/* Real tunnel planner and transaction, with a simulated IP Helper backend. */
#include "tunnel.h"
#include "../service/readiness.h"
#include <assert.h>
#include <stdio.h>
#include <string.h>

static struct {
    RouteKey rows[2 * TC_ROUTES];
    unsigned count, calls, fail, deleted, addr_calls;
    uint32_t ip, mtu;
    char dns[TC_DNS];
} sys;

static int step(void) { return ++sys.calls != sys.fail; }

static int find(const RouteKey *row) {
    for (unsigned i = 0; i < sys.count; i++)
        if (!memcmp(row, &sys.rows[i], sizeof *row)) return (int)i;
    return -1;
}

static int add(const RouteKey *row) {
    if (!step()) return 0;
    if (find(row) >= 0) return 2;
    sys.rows[sys.count++] = *row;
    return 1;
}

static int remove_row(const RouteKey *row) {
    if (!step()) return 0;
    int i = find(row);
    assert(i >= 0);
    sys.rows[i] = sys.rows[--sys.count];
    sys.deleted++;
    return 1;
}

static int addr(uint32_t old, uint32_t ip) {
    assert(sys.ip == old);
    if (!step()) return 0;
    sys.addr_calls++;
    sys.ip = ip;
    return 1;
}

static int set_mtu(uint32_t value) {
    if (!step()) return 0;
    sys.mtu = value;
    return 1;
}

static int dns(const char *value) {
    if (!step()) return 0;
    strcpy(sys.dns, value);
    return 1;
}

static int exists(const RouteKey *row) { return find(row) >= 0; }
static int matches(const char *value) { return !strcmp(value, sys.dns); }
static const TunnelOps ops = {add, remove_row, addr, set_mtu, dns, exists, matches, NULL, NULL, NULL};
static LoftRoutes split;
static LoftPrefs prefs;
static RouteKey gateway = {.index = 7, .hop = 0xc0000201};

static TunnelConfig config(int full) {
    TunnelConfig c;
    prefs.defroute = full;
    assert(tunnel_config(&c, "10.1.2.3", "10.1.2.1", "172.16.0.0/16,0.0.0.0/0",
                         "10.1.2.1,10.1.2.2", 1400, &prefs, &split));
    assert(tc_route(&c, "192.0.2.45", TC_SERVER));
    assert(tc_route(&c, "192.0.2.45/32", TC_VIA));
    assert(c.routes[c.count - 1].via == TC_SERVER);
    return c;
}

static int defaults(void) {
    int count = 0;
    for (unsigned i = 0; i < sys.count; i++)
        if (!sys.rows[i].route.prefix) count++;
    return count;
}

static void repeated(void) {
    TunnelState state = {0};
    TunnelConfig full = config(1), local = config(0);
    assert(tc_apply(&state, &full, NULL, &ops) == 0 && !sys.calls);
    assert(tc_apply(&state, &full, &gateway, &ops) == 1);
    assert(defaults() == 1 && sys.mtu == 1400 && sys.rows[0].index == 7);
    unsigned calls = sys.calls;
    for (int i = 0; i < 500; i++) assert(tc_apply(&state, &full, &gateway, &ops) == 1);
    assert(sys.calls == calls && state.count == full.count);
    assert(remove_row(&sys.rows[sys.count - 1]) && !defaults());
    strcpy(sys.dns, "192.0.2.99");
    assert(tc_apply(&state, &full, &gateway, &ops) == 1);
    assert(defaults() && matches(full.dns));
    assert(tc_apply(&state, &local, &gateway, &ops) == 1);
    assert(!defaults() && sys.addr_calls == 1);
    strcpy(local.dns, "192.0.2.3");
    assert(tc_apply(&state, &local, &gateway, &ops) == 1 && !strcmp(sys.dns, local.dns));
    local.dns[0] = 0;
    RouteKey other = {.index = 9, .hop = 0xc0000202};
    assert(tc_apply(&state, &local, &other, &ops) == 1 && !*sys.dns);
    for (unsigned i = 0; i < sys.count; i++) assert(sys.rows[i].index != 7);
    assert(tc_clear(&state, &ops) && !sys.count && !sys.ip && !sys.mtu);
}

static void rollback(void) {
    TunnelConfig full = config(1), next = config(0);
    next.ip++;
    next.mtu = 1300;
    strcpy(next.dns, "192.0.2.53");
    assert(tc_route(&next, "198.51.100.0/24", TC_DIRECT));
    for (unsigned fail = 1; fail <= 6; fail++) {
        memset(&sys, 0, sizeof sys);
        TunnelState state = {0};
        assert(tc_apply(&state, &full, &gateway, &ops) == 1);
        sys.fail = sys.calls + fail;
        int result = tc_apply(&state, &next, &gateway, &ops);
        if (fail == 6) { assert(result == 1); continue; }
        assert(result == 0 && sys.count == full.count && defaults() == 1);
        assert(sys.ip == full.ip && sys.mtu == full.mtu && !strcmp(sys.dns, full.dns));
        assert(state.count == sys.count);
        for (unsigned i = 0; i < state.count; i++) assert(find(&state.owned[i]) >= 0);
        assert(tc_clear(&state, &ops) && !sys.count);
    }
}

static void cleanup_rebind(void) {
    TunnelConfig full = config(1);
    TunnelState state = {0};
    memset(&sys, 0, sizeof sys);
    assert(tc_apply(&state, &full, &gateway, &ops) == 1);
    /* The old Wintun has disappeared. Windows can reuse its interface
       index for a new adapter with the same prefixes and a different IP. */
    sys.ip = 0x0a01020f;
    sys.mtu = 1280;
    unsigned remaining = sys.count, calls = sys.addr_calls;
    tc_interface_removed(&state);
    tc_interface_removed(&state);
    assert(state.count == 1 && state.owned[0].route.via == TC_DIRECT);
    assert(!state.mtu && !state.ip && *state.dns);
    /* A failed physical route deletion is still a real error. Keep it
       for retry, but restore DNS and never touch the replacement. */
    sys.fail = sys.calls + 1;
    assert(!tc_clear(&state, &ops) && state.count == 1 && !*sys.dns);
    assert(tc_clear(&state, &ops) && tc_clear(&state, &ops));
    assert(sys.count == remaining - 1 && sys.addr_calls == calls);
    assert(sys.ip == 0x0a01020f && sys.mtu == 1280);
    for (unsigned i = 0; i < sys.count; i++) assert(sys.rows[i].route.via == TC_VIA);
    memset(&sys, 0, sizeof sys);
}

static int wrong_dns_path(const TunnelConfig *cfg) { return !*cfg->dns; }

static void verify_rollback(void) {
    memset(&sys, 0, sizeof sys);
    TunnelState state = {0};
    TunnelConfig full = config(1), next = config(0);
    assert(tc_apply(&state, &full, &gateway, &ops) == 1);
    TunnelOps conflicting = ops;
    conflicting.verify_paths = wrong_dns_path;
    strcpy(next.dns, "192.0.2.53");
    assert(tc_apply(&state, &next, &gateway, &conflicting) == 0);
    assert(defaults() && matches(full.dns) && sys.count == full.count);
    assert(tc_clear(&state, &ops));
}

/* Drive the production wait loop with a fake clock and the real transaction. */
static struct {
    uint32_t now;
    unsigned cancel, tentative, unreachable;
    int duplicate;
    Readiness address, routes;
} sim;

static uint32_t clock_ms(void) { return sim.now; }
static int wait_ms(uint32_t delay) {
    assert(delay <= 50);
    sim.now += delay;
    return !sim.cancel || sim.now < sim.cancel;
}

static int probe_address(const void *arg) {
    assert(sys.ip == *(const uint32_t *)arg && sys.mtu && !sys.count && !*sys.dns);
    if (sim.duplicate) return PROBE_FAILED;
    return sim.address.attempts <= sim.tentative ? PROBE_PENDING : PROBE_READY;
}

static int probe_paths(const void *arg) {
    const TunnelConfig *cfg = arg;
    assert(sys.count == cfg->count && !*sys.dns);
    return sim.routes.attempts <= sim.unreachable ? PROBE_PENDING : PROBE_READY;
}

static int ready_address(uint32_t ip) {
    return await_ready(&sim.address, 525, clock_ms, wait_ms, probe_address, &ip);
}

static int ready_paths(const TunnelConfig *cfg) {
    return await_ready(&sim.routes, 125, clock_ms, wait_ms, probe_paths, cfg);
}

static void readiness(void) {
    TunnelConfig cfg = config(1);
    TunnelOps checked = ops;
    checked.address_ready = ready_address;
    checked.verify_paths = ready_paths;
    for (unsigned scenario = 0; scenario < 6; scenario++) {
        memset(&sys, 0, sizeof sys);
        memset(&sim, 0, sizeof sim);
        TunnelState state = {0};
        switch (scenario) {
        case 0: break; /* healthy fast path */
        case 1: sim.now = UINT32_MAX - 25; sim.tentative = 3; sim.unreachable = 2; break;
        case 2: sim.tentative = 99; break;
        case 3: sim.duplicate = 1; break;
        case 4: sim.tentative = 99; sim.cancel = 100; break;
        case 5: sim.unreachable = 99; break;
        }
        int success = scenario < 2;
        assert(tc_apply(&state, &cfg, &gateway, &checked) == success);
        if (success) {
            assert(matches(cfg.dns) && defaults() && sim.address.elapsed == sim.tentative * 50 &&
                   sim.routes.elapsed == sim.unreachable * 50);
            assert(tc_clear(&state, &checked));
        } else if (scenario == 5) {
            assert(sim.routes.expired && sim.now == 125 && sys.deleted == cfg.count);
        } else {
            assert(!sim.routes.attempts && !sys.deleted && sys.addr_calls == 2);
            if (scenario == 2) assert(sim.address.expired && sim.now == 525);
            if (scenario == 3) assert(!sim.address.expired && !sim.now && sim.address.attempts == 1);
            if (scenario == 4) assert(!sim.address.expired && sim.now == 100 && sim.address.attempts == 2);
        }
        assert(!sys.count && !sys.mtu && !sys.ip && !*sys.dns && !state.count && !state.ip);
    }
}

static void ownership(void) {
    memset(&sys, 0, sizeof sys);
    TunnelConfig c = config(1);
    RouteKey external = gateway;
    external.route = (TunnelRoute){0xc000022d, 32, TC_DIRECT};
    assert(add(&external) == 1);
    TunnelState state = {0};
    assert(tc_apply(&state, &c, &gateway, &ops) == 1);
    assert(state.count + 1 == c.count);
    sys.fail = sys.calls + 1;
    assert(!tc_clear(&state, &ops) && state.count == 1);
    assert(tc_clear(&state, &ops) && sys.count == 1 && find(&external) >= 0);
    assert(tc_owner(12, 42, 12, 42));
    assert(!tc_owner(12, 42, 12, 41) && !tc_owner(12, 42, 11, 42));
    assert(!tc_owner(0, 0, 0, 0));
}

static int includes(const TunnelConfig *cfg, uint32_t ip, unsigned prefix, unsigned via) {
    for (unsigned i = 0; i < cfg->count; i++) {
        TunnelRoute r = cfg->routes[i];
        if (r.ip == ip && r.prefix == prefix && r.via == via) return 1;
    }
    return 0;
}

static int uplink(RouteKey *key) {
    assert(key->route.via == TC_SERVER);
    key->index = gateway.index;
    key->hop = gateway.hop;
    return 1;
}

static void shared_subnet(void) {
    LoftPrefs node = {0};
    TunnelConfig a, b, server = {0};
    assert(tunnel_config(&a, "10.10.0.16/24", "10.10.0.1", "10.10.0.0/24",
                         "10.10.0.1", 1280, &node, &split));
    assert(tunnel_config(&b, "10.10.0.15/24", "10.10.0.1", "10.10.0.0/24",
                         "10.10.0.1", 1280, &node, &split));
    assert(tc_route(&server, "192.0.2.44", TC_SERVER));
    TunnelPolicy policy = {.defroute = 1, .failover = 1};
    for (int i = 0; i < 2; i++) {
        TunnelGroup g = {0};
        g.member[i] = (TunnelMember){.node = &a, .endpoints = &server, .priority = 1};
        g.member[1-i] = (TunnelMember){.node = &b, .endpoints = &server, .priority = 2};
        TunnelConfig *primary = &g.member[i].effective, *standby = &g.member[1-i].effective;
        assert(!tc_group(&g, &policy, 1) && g.primary == i);
        assert(primary->ip == a.ip && standby->ip == b.ip && !*standby->dns);
        assert(includes(primary, 0xc000022c, 32, TC_SERVER));
        assert(standby->count == 1 && includes(standby, 0xc000022c, 32, TC_SERVER));
        assert(includes(primary, 0, 0, TC_VIA) && includes(primary, 0x0a0a0000, 24, TC_VIA));
        assert(includes(primary, 0x0a0a0001, 32, TC_VIA) && !strcmp(primary->dns, a.dns));
        g.member[i].node = NULL;
        assert(!tc_group(&g, &policy, 1) && g.primary == 1-i);
        assert(includes(standby, 0, 0, TC_VIA) && includes(standby, 0x0a0a0000, 24, TC_VIA));
        assert(includes(standby, 0x0a0a0001, 32, TC_VIA) && !strcmp(standby->dns, b.dns));
    }
}

static void group_routes(void) {
    LoftPrefs node = {0};
    TunnelConfig a, b, endpoints = {0};
    assert(tunnel_config(&a, "10.1.0.2/24", "10.1.0.1", "172.16.0.0/16",
                         "10.1.0.1,8.8.8.8", 1280, &node, &split));
    assert(tunnel_config(&b, "10.2.0.2/24", "10.2.0.1", "172.16.0.0/16,172.16.1.0/24",
                         "8.8.8.8,10.2.0.1", 1400, &node, &split));
    assert(tc_route(&endpoints, "192.0.2.44", TC_SERVER));
    TunnelPolicy policy = {.defroute = 1, .failover = 1, .count = 3, .routes = {
        {0xc6336400, 24, TC_DIRECT}, {0xac100000, 16, TC_DIRECT}, {0xc000022c, 32, TC_VIA}}};
    /* Deliberately reverse priority and slot order. */
    TunnelGroup g = {0};
    g.member[7] = (TunnelMember){.node = &a, .endpoints = &endpoints, .priority = 5};
    g.member[0] = (TunnelMember){.node = &b, .endpoints = &endpoints, .priority = 8};
    const TunnelConfig *first = &g.member[7].effective, *second = &g.member[0].effective;
    assert(!tc_group(&g, &policy, 5) && g.primary == 7);
    assert(includes(first, 0, 0, TC_VIA) && !includes(second, 0, 0, TC_VIA));
    assert(includes(first, 0xc6336400, 24, TC_DIRECT) && !includes(second, 0xc6336400, 24, TC_DIRECT));
    assert(includes(first, 0xac100000, 16, TC_VIA) && !includes(second, 0xac100000, 16, TC_VIA));
    assert(includes(second, 0xac100100, 24, TC_VIA) && g.member[0].shadowed == 2);
    assert(includes(first, 0xc000022c, 32, TC_SERVER) && includes(second, 0xc000022c, 32, TC_SERVER));
    assert(!strcmp(first->dns, a.dns) && !strcmp(second->dns, "10.2.0.1"));
    assert(first->mtu == 1280 && second->mtu == 1400);
    TunnelConfig staged;
    assert(tc_withdraw_dns(&staged, &b, &g, 0));
    assert(!includes(&staged, 0x08080808, 32, TC_VIA) && !*staged.dns);
    assert(includes(&staged, 0x0a020001, 32, TC_VIA) && tc_valid(&staged));
    assert(!tc_withdraw_dns(&staged, second, &g, 0));
    assert(!tc_withdraw_dns(&staged, first, &g, 7));
    g.member[7].node = NULL;
    assert(!tc_group(&g, &policy, 5) && g.primary == 0 && !first->count);
    assert(includes(second, 0, 0, TC_VIA) && includes(second, 0xac100000, 16, TC_VIA));
    assert(!strcmp(second->dns, b.dns) && includes(second, 0x08080808, 32, TC_VIA));
    policy.failover = 0;
    assert(!tc_group(&g, &policy, 5) && g.primary == -1 && !includes(second, 0, 0, TC_VIA));
    assert(includes(second, 0xac100100, 24, TC_VIA));
    g.member[7].node = &a;
    policy.defroute = 0;
    assert(!tc_group(&g, &policy, 5) && g.primary == 7 && !includes(first, 0, 0, TC_VIA));
    assert(!strcmp(second->dns, "10.2.0.1"));
    uint32_t old_ip = b.ip;
    b.ip = a.ip;
    assert(tc_group(&g, &policy, 5));
    b.ip = 0x08080808;
    assert(tc_group(&g, &policy, 5));
    b.ip = old_ip;
    g.member[0].priority = 5;
    assert(tc_group(&g, &policy, 5));
    g.member[0].priority = 8;
    assert(tc_route(&endpoints, "10.1.0.1", TC_SERVER));
    assert(tc_group(&g, &policy, 5)); /* including a pending server against another adapter's DNS */
    endpoints.count--;
    assert(tc_route(&b, "0.0.0.0/0", TC_VIA) && tc_group(&g, &policy, 5));
    b.count--;
    assert(tc_route(&b, "172.31.0.0/16", TC_DIRECT) && tc_group(&g, &policy, 5));
    memset(&sys, 0, sizeof sys);
    TunnelOps backend = ops;
    backend.select_path = uplink;
    TunnelState state = {0};
    assert(tc_prepare(&state, &endpoints, &backend));
    assert(sys.count == 1 && !state.ip && !state.mtu && !*state.dns);
    assert(tc_route(&a, "192.0.2.44", TC_SERVER));
    assert(tc_apply(&state, &a, &gateway, &backend) == 1 && !sys.deleted);
    assert(tc_clear(&state, &backend) && !sys.count);
    TunnelConfig nodes[TC_SLOTS];
    memset(&g, 0, sizeof g);
    policy = (TunnelPolicy){.failover = 1, .defroute = 1};
    for (int i = 0; i < TC_SLOTS; i++) {
        nodes[i] = (TunnelConfig){.ip = 0x0a020001u + i, .mtu = 1280};
        assert(tc_route(&nodes[i], "10.2.0.0/24", TC_VIA));
        g.member[i].node = &nodes[i];
        g.member[i].priority = TC_SLOTS - i;
    }
    for (int i = TC_SLOTS - 1; i >= 0; i--) {
        assert(!tc_group(&g, &policy, 1) && g.primary == i);
        for (int j = 0; j < TC_SLOTS; j++)
            assert(g.member[j].effective.count == (unsigned)(j == i ? 2 : 0));
        g.member[i].node = NULL;
    }
    assert(!tc_group(&g, &policy, 1) && g.primary == -1);
    puts("multi-TUN: eight slots, priorities, failover, shared endpoints and DNS, conflicts, split policy OK");
}

int main(void) {
    repeated();
    rollback();
    cleanup_rebind();
    verify_rollback();
    readiness();
    ownership();
    shared_subnet();
    group_routes();
    TunnelConfig c = {0};
    assert(!tc_route(&c, "10.0.0.0/xyz", TC_VIA));
    assert(!tc_route(&c, "10.0.0.0/33", TC_VIA));
    assert(!tc_route(&c, "10.0.0.999", TC_DIRECT));
    for (unsigned i = 0; i < TC_ROUTES; i++) assert(tc_insert(&c, (TunnelRoute){i, 32, TC_VIA}));
    assert(!tc_insert(&c, (TunnelRoute){TC_ROUTES, 32, TC_VIA}));
    assert(!tunnel_config(&c, "10.1.2.3", "", "", "bad", 0, &prefs, &split));
    assert(!tunnel_config(&c, "10.1.2.3", "", "", "", 1, &prefs, &split));
    puts("tunnel: readiness, cancellation, default toggle, 500 updates, DNS, MTU, gateway, ownership, limits and rollback OK");
    return 0;
}
