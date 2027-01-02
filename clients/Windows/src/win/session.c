/* GUI-thread session state. All service work is serialized in service_client.c.
   The same attempt ID follows the core, timer, service and external IP query. */
#include "common.h"

static uint32_t sequence;
static int polling;

/* One request updates the entire group. Keep unconfirmed edits out of the
   public settings, including unrelated saves while the request is in flight. */
static struct {
    uint32_t owner;
    int list, split, defroute, failover;
    LoftRoutes routes;
} edit;

int session_edit_pending(void) { return edit.owner != 0; }

static uint32_t next_id(void) {
    if (++sequence >= 0x7ffffff0u) sequence = 1;
    return sequence;
}

static Sess *lookup(uint32_t id) {
    if (!id) return NULL;
    for (int i = 0; i < LOFT_SESS; i++)
        if (g.sess[i].used && g.sess[i].id == id) return &g.sess[i];
    return NULL;
}

static void refresh(void) {
    tray_update();
    redraw_status();
}

static int command(unsigned op, uint32_t id, const LoftProfile *profile) {
    TunnelRequest req = {.magic = TC_MAGIC, .op = op, .id = id, .hold = !!g.prefs.hold};
    if (profile) {
        loft_strlcpy(req.profile.id, LOFT_ID, profile->id);
        loft_strlcpy(req.profile.name, LOFT_NAME, profile->name);
    }
    if (op == TC_OPEN) req.profile.priority = lookup(id)->priority;
    if (svc_submit(&req, profile)) return 1;
    journal_add("Cannot queue service command");
    return 0;
}

void session_profile_changed(const LoftProfile *profile, unsigned op) {
#ifndef LOFT_STORE
    if (g.service_state == SVC_UNKNOWN || g.service_state == SVC_LOCAL || g.service_state == SVC_PORTABLE)
        command(op, 0, profile);
#else
    (void)profile;
    (void)op;
#endif
}

static int auto_socks(const Sess *s) {
    return s->profile >= 0 && s->profile < g.nprof && loft_streq(g.prof[s->profile].socks, "auto");
}

static int socks_owner_slot(const Sess *starting) {
    int first = -1, score = 0;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (!s->used || s->user_stop || !auto_socks(s) ||
            (s->phase != PH_ON && s->phase != PH_CONNECTING)) continue;
        if (s->shared) return i;
        if (s != starting && !s->proc && !s->tun_wait && !s->want_spawn) continue;
        int rank = 1 + 4 * (s->phase == PH_ON) + 2 * (s->owns_tun || s->want_tun) + !!s->proc;
        if (rank > score || (rank == score && s->priority && s->priority < g.sess[first].priority)) {
            first = i;
            score = rank;
        }
    }
    return first;
}

/* socks_arg builds the -socks value for loft-core (the local SOCKS5 proxy
   address, or "off").
   - The profile may turn SOCKS off or give its own port or host:port.
   - Otherwise, with shared SOCKS off, each slot gets the base port plus its
     slot number so several sessions do not fight over one port.
   - With shared SOCKS on, only the owner slot listens on the base port and
     the other sessions get "off". */
static void socks_arg(Sess *s, char *dst, int n) {
    const LoftProfile *p = &g.prof[s->profile];
    if (!p->socks[0] || loft_streq(p->socks, "off")) {
        loft_strlcpy(dst, (size_t)n, "off");
        return;
    }
    if (p->socks[0] && !loft_streq(p->socks, "auto")) {
        if (strchr(p->socks, ':')) loft_strlcpy(dst, (size_t)n, p->socks);
        else snprintf(dst, (size_t)n, "127.0.0.1:%s", p->socks);
        return;
    }
    if (!g.prefs.socks_share) {
        int port = g.prefs.socks_port + s->socks_slot;
        if (port > 65535) port = g.prefs.socks_port;
        snprintf(dst, (size_t)n, "127.0.0.1:%d", port);
        return;
    }
    if (socks_owner_slot(s) == (int)(s - g.sess)) snprintf(dst, (size_t)n, "127.0.0.1:%d", g.prefs.socks_port);
    else loft_strlcpy(dst, (size_t)n, "off");
}

/* A live TUN can have no listener, for example when another slot owns
   the shared port. The generic "off" label describes the entire app. */
const char *session_socks_label(const Sess *s) {
    if (!s || !s->proc || !*s->socks || loft_streq(s->socks, "off")) return loft_t("pref.off");
    return s->socks;
}

static int spawn_core(Sess *s, int with_tun) {
    socks_arg(s, s->socks, sizeof s->socks);
    s->shared = g.prefs.socks_share && auto_socks(s) && strcmp(s->socks, "off");
    if (!core_start(s, s->socks, with_tun)) return 0;
    /* The profile may have been edited while the service was opening TUN. */
    loft_strlcpy(s->running_name, sizeof s->running_name, g.prof[s->profile].name);
    s->profile_changed = 0;
    return 1;
}

/* Only a successful TC_APPLY can mark a TUN session connected. */
static void connected(Sess *s) {
    s->phase = PH_ON;
    s->retry_n = 0;
    s->failed = 0;
    if (!s->up_since) s->up_since = GetTickCount();
    if (g.prefs.ext_ip && s->owns_tun && s->primary) {
        s->ext_ip[0] = 0;
        if (s->ext_busy) s->ext_again = 1;
        else net_extip((int)(s - g.sess));
    }
}

static void apply_routes(Sess *s);

static void release_tun(Sess *s) {
    int restore = (edit.owner && edit.owner == s->id) || s->restoring || s->restore_group;
    if (edit.owner && edit.owner == s->id) {
        edit.owner = 0;
        journal_add("Routing edit cancelled on disconnect");
    }
    if (s->owns_tun) command(TC_CLOSE, s->id, NULL);
    s->primary = s->owns_tun = s->tun_wait = s->routed = s->checking = s->configuring = s->dirty = 0;
    s->restoring = s->restore_group = 0;
    /* A cancelled edit may already have committed on the service side.
       Restore the saved policy via a surviving owner after the close. */
    if (restore) for (int i = 0; i < LOFT_SESS; i++) {
        Sess *other = &g.sess[i];
        if (!other->used || !other->owns_tun || other->user_stop) continue;
        other->restore_group = 1;
        if (other->proc && *other->overlay) apply_routes(other);
        break;
    }
}

static void abort_attempt(Sess *s, const char *why) {
    if (why) journal_add(why);
    release_tun(s);
    s->user_stop = 1;
    s->failed = 1;
    s->want_tun = s->want_spawn = 0;
    s->phase = PH_ERR;
    if (s->proc) TerminateProcess(s->proc, 1);
    refresh();
}

static void route_trace(void *ctx, const TunnelRoute *r, const char *source) {
    Sess *s = ctx;
    char line[160];
    snprintf(line, sizeof line, "route id=%u source=%s %u.%u.%u.%u/%u path=%s",
             s->id, source, r->ip >> 24, (r->ip >> 16) & 255, (r->ip >> 8) & 255,
             r->ip & 255, r->prefix, r->via == TC_VIA ? "Loft" : "direct");
    journal_add(line);
}

/* Validation includes the worst-case combined table. On the wire,
   node advertisements and the group policy travel separately. */
static int plan(Sess *s, TunnelConfig *cfg, const LoftPrefs *prefs, const LoftRoutes *list,
                TunnelPolicy *policy) {
    int log = policy != NULL;
    const char *raw = !s->use_dns ? "" : *s->custom_dns ? s->custom_dns : s->dns;
    char dns[TC_DNS];
    int valid = tc_dns(dns, sizeof dns, raw);
    if (valid != 1) {
        if (log) journal_add(valid < 0 ? "DNS has only IPv6 resolvers. Select an IPv4 resolver or system DNS."
                                      : "Invalid DNS address list");
        return 0;
    }
    if (log && strchr(raw, ':')) {
        journal_add("DNS skipped IPv6 resolvers on IPv4 TUN");
        if (prefs->diag) {
            char line[240];
            snprintf(line, sizeof line, "DNS input id=%u %.208s", s->id, raw);
            journal_add(line);
        }
    }
    if (prefs->split && g.routes_invalid) {
        if (log) journal_add(loft_t("routes.load_failed"));
        return 0;
    }
    LoftPrefs node = *prefs;
    if (policy) {
        if (!tc_policy(policy, prefs, list, prefs->diag ? route_trace : NULL, s)) return 0;
        node.split = node.defroute = 0;
    }
    if (!tunnel_plan(cfg, s->overlay, s->gateway, s->routes, dns, s->mtu, &node, list,
                     log && prefs->diag ? route_trace : NULL, s)) return 0;
    if (log) {
        char line[240];
        snprintf(line, sizeof line, "plan id=%u default=%d split=%d rows=%u mtu=%u dns=%s %.128s",
                 s->id, prefs->defroute, prefs->split, cfg->count, cfg->mtu,
                 !s->use_dns ? "system" : *s->custom_dns ? "custom" : "server",
                 prefs->diag ? (*dns ? dns : "unchanged") : "");
        journal_add(line);
        if (prefs->diag) {
            snprintf(line, sizeof line, "TUN id=%u lease=%.63s gateway=%.63s hold=%d", s->id,
                     s->overlay, s->gateway[0] ? s->gateway : "none", prefs->hold);
            journal_add(line);
        }
        if (prefs->diag && !strchr(s->overlay, '/'))
            journal_add("No overlay mask supplied. Using advertised routes and host addresses.");
        if (prefs->diag && prefs->defroute)
            journal_add("Full tunnel uses IPv4. WFP restricts outbound IPv6 while connected.");
    }
    return 1;
}

static int submit_plan(Sess *s, const LoftPrefs *prefs, const LoftRoutes *routes, int editing) {
    TunnelRequest req = {.magic = TC_MAGIC, .op = TC_APPLY, .id = s->id,
                         .hold = !!g.prefs.hold, .core_pid = GetProcessId(s->proc)};
    if (!plan(s, &req.config, prefs, routes, &req.policy)) return 0;
    req.policy.edit = editing || s->restoring || s->restore_group;
    if (!svc_submit(&req, NULL)) return 0;
    if (s->restore_group) {
        s->restoring = 1;
        s->restore_group = 0;
    }
    s->started = GetTickCount();
    s->configuring = 1;
    s->dirty = 0;
    s->retry_routes = 0;
    if (!s->routed) s->phase = PH_CONNECTING;
    return 1;
}

static void apply_routes(Sess *s) {
    if (s->configuring) { s->dirty = 1; return; }
    if (!submit_plan(s, &g.prefs, &g.routes, 0))
        abort_attempt(s, "Cannot submit tunnel configuration. Check address, DNS, MTU and routes.");
}

int session_can_apply(const LoftPrefs *prefs, const LoftRoutes *routes) {
    TunnelConfig cfg;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->owns_tun && !s->user_stop && s->overlay[0] &&
            !plan(s, &cfg, prefs, routes, NULL)) return 0;
    }
    return 1;
}

static int persist_edit(void) {
    if (edit.list) {
        if (!store_save_routes(&edit.routes)) return 0;
        g.routes = edit.routes;
    } else {
        LoftPrefs old = g.prefs;
        g.prefs.split = edit.split;
        g.prefs.defroute = edit.defroute;
        g.prefs.failover = edit.failover;
        if (!store_save_prefs()) { g.prefs = old; return 0; }
    }
    return 1;
}

const char *session_edit_routing(const LoftPrefs *prefs, const LoftRoutes *routes) {
    if (edit.owner) return "routes.busy";
    if (g.routes_invalid && (routes || prefs->split)) return "routes.load_failed";
    edit.list = routes != NULL;
    if (routes) edit.routes = *routes;
    edit.split = prefs->split;
    edit.defroute = prefs->defroute;
    edit.failover = prefs->failover;
    if (!session_can_apply(prefs, routes ? routes : &g.routes)) return "routes.invalid";
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (!s->used || !s->owns_tun || s->user_stop || !*s->overlay) continue;
        if (s->configuring || s->restoring || s->restore_group) return "routes.busy";
        if (!submit_plan(s, prefs, routes ? routes : &g.routes, 1)) return "routes.invalid";
        edit.owner = s->id;
        redraw_all();
        return NULL;
    }
    if (!persist_edit()) return "save.error";
    redraw_all();
    return NULL;
}

void session_hold_changed(void) {
    Sess *owner = session_primary();
    if (owner && owner->owns_tun) {
        if (!command(TC_HOLD, owner->id, NULL)) abort_attempt(owner, "Cannot update hold");
    } else if (!g.prefs.hold) command(TC_RESET, 0, NULL);
}

/* No slot is reused while the previous reader can still report an exit. */
static int alloc_slot(int profile) {
    int slot = -1, reusable = -1;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->profile == profile) { slot = i; continue; }
        if (!g.prefs.multi && s->used) session_disconnect_slot(i);
        if (reusable < 0 && (!s->used || (!s->proc && !s->owns_tun &&
            (s->phase == PH_OFF || s->phase == PH_ERR)))) reusable = i;
    }
    if (slot >= 0) return slot;
    if (reusable < 0) return -1;
    Sess *s = &g.sess[reusable];
    memset(s, 0, sizeof *s);
    s->used = 1;
    s->profile = profile;
    s->socks_slot = reusable;
    return reusable;
}

static void start_attempt(Sess *s) {
    int profile = s->profile, retry = s->retry_n, tun = s->want_tun, shared = s->shared;
    uint32_t priority = s->priority;
    if (profile < 0 || profile >= g.nprof) { s->used = 0; return; }
    memset(s, 0, sizeof *s);
    s->used = 1;
    s->profile = profile;
    s->id = next_id();
    s->priority = tun ? (priority ? priority : s->id) : 0;
    s->shared = shared;
    loft_strlcpy(s->running_name, sizeof s->running_name, g.prof[profile].name);
    s->started = GetTickCount();
    s->socks_slot = (int)(s - g.sess);
    s->phase = PH_CONNECTING;
    s->retry_n = retry;
    s->owns_tun = s->want_tun = tun;
    /* Like other profile fields, DNS policy belongs to this attempt. */
    s->use_dns = g.prof[profile].dns_system;
    loft_strlcpy(s->custom_dns, sizeof s->custom_dns, g.prof[profile].dns);
    char line[128];
    snprintf(line, sizeof line, "connect id=%u mode=%s retry=%d", (unsigned)s->id, tun ? "TUN" : "SOCKS", retry);
    journal_add(line);
    if (tun) {
        s->tun_wait = 1;
        if (!command(TC_OPEN, s->id, &g.prof[profile])) abort_attempt(s, NULL);
    } else if (!spawn_core(s, 0)) abort_attempt(s, "Cannot start loft-core");
}

/* Wait for terminating processes to release their SOCKS listeners, without
   waiting on handles on the UI thread. */
static void start_pending(void) {
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->proc && (s->want_spawn || s->user_stop)) return;
    }
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->want_spawn && !s->proc) start_attempt(s);
    }
}

static void restart_as(Sess *s, int tun) {
    if (s->id) KillTimer(g.msg, T_RETRY + s->id);
    release_tun(s);
    s->want_tun = tun;
    s->want_spawn = 1;
    s->user_stop = s->failed = s->retry_n = 0;
    s->phase = PH_CONNECTING;
    if (s->proc) TerminateProcess(s->proc, 0);
}

/* A prompt runs a nested message loop. Only restart the attempt the
   user actually confirmed. Do not steal TUN from another active profile. */
int session_reconnect(int profile, uint32_t attempt) {
    Sess *s = session_for(profile);
    if (!s || s->id != attempt || s->user_stop || s->want_spawn ||
        (s->phase != PH_ON && s->phase != PH_CONNECTING)) return 0;
    int tun = g.prof[profile].tun;
#ifdef LOFT_STORE
    tun = 0;
#endif
    if (tun && g.service_busy) { journal_add(loft_t("svc.busy")); return 0; }
    restart_as(s, tun);
    start_pending();
    refresh();
    return 1;
}

void session_connect(int profile) {
    if (profile < 0 || profile >= g.nprof) return;
    if (g.service_busy && g.prof[profile].tun) { journal_add(loft_t("svc.busy")); return; }
    Sess *existing = session_for(profile);
    if (existing && (existing->phase == PH_ON || existing->phase == PH_CONNECTING)) return;
    if (!g.prof[profile].has_key) {
        journal_add(loft_t("need_key"));
        open_edit(profile);
        return;
    }
    int slot = alloc_slot(profile);
    if (slot < 0) { journal_add("All connection slots are busy"); return; }
    Sess *s = &g.sess[slot];
    g.active = profile;
    if (!store_save_active()) journal_add(loft_t("save.error"));
    int tun = g.prof[profile].tun;
#ifdef LOFT_STORE
    if (tun) journal_add(loft_t("store.tun"));
    tun = 0;
#endif
    s->priority = 0;
    restart_as(s, tun);
    start_pending();
    refresh();
}

void session_snapshot(SessionSnapshot *out) {
    memset(out, 0, sizeof *out);
    for (int i = 0; i < LOFT_SESS; i++) {
        const Sess *s = &g.sess[i];
        if (!s->used || s->user_stop || s->failed || s->profile < 0 || s->profile >= g.nprof ||
            (s->phase != PH_ON && s->phase != PH_CONNECTING)) continue;
        loft_strlcpy(out->id[i], LOFT_ID, g.prof[s->profile].id);
        if (s->owns_tun || s->want_tun) {
            out->priority[i] = s->priority ? s->priority : (unsigned)i + 1;
            if (!out->tun || out->priority[i] < out->priority[out->tun - 1]) out->tun = i + 1;
        }
        if (s->shared) out->shared = i + 1;
    }
}

/* Startup only. Connecting each profile as if clicked would change the
   selection, move the tunnel and renumber local SOCKS ports. Start the
   owners first so the other slots see the right shared listener. */
void session_startup(const SessionSnapshot *saved) {
    if (g.prefs_invalid || g.store_failed || g.routes_invalid || !g.prefs.first_done) return;
    if (!saved) {
        if (g.prefs.auto_connect && g.active >= 0) session_connect(g.active);
        return;
    }
    int started = 0, skipped = 0;
    for (int i = 0; i < LOFT_SESS; i++)
        if (saved->priority[i] > sequence && saved->priority[i] < 0x7ffffff0u) sequence = saved->priority[i];
    int order[LOFT_SESS], count = 0;
    if (saved->tun && saved->tun <= LOFT_SESS) order[count++] = saved->tun - 1;
    if (saved->shared && saved->shared <= LOFT_SESS && saved->shared != saved->tun)
        order[count++] = saved->shared - 1;
    for (int i = 0; i < LOFT_SESS; i++)
        if (i + 1 != saved->tun && i + 1 != saved->shared) order[count++] = i;
    for (int n = 0; n < count; n++) {
        int i = order[n];
        if (!saved->id[i][0]) continue;
        int p = 0;
        while (p < g.nprof && strncmp(g.prof[p].id, saved->id[i], LOFT_ID)) p++;
        int tun = saved->priority[i] != 0 || i + 1 == saved->tun;
#ifdef LOFT_STORE
        tun = 0;
#endif
        if (p == g.nprof || !g.prof[p].has_key || (tun && !g.prof[p].tun) ||
            session_for(p) || g.sess[i].used || (started && !g.prefs.multi)) {
            skipped++;
            continue;
        }
        Sess *s = &g.sess[i];
        s->profile = p;
        s->want_tun = tun;
        s->priority = saved->priority[i];
        s->shared = g.prefs.socks_share && i + 1 == saved->shared;
        start_attempt(s);
        started++;
    }
    char line[96];
    snprintf(line, sizeof line, "update: resuming sessions started=%d skipped=%d", started, skipped);
    journal_add(line);
    refresh();
}

void session_disconnect_slot(int slot) {
    if (slot < 0 || slot >= LOFT_SESS || !g.sess[slot].used) return;
    Sess *s = &g.sess[slot];
    s->user_stop = 1;
    s->want_spawn = s->want_tun = s->failed = 0;
    if (s->id) KillTimer(g.msg, T_RETRY + s->id);
    release_tun(s);
    s->phase = PH_OFF;
    if (s->proc) TerminateProcess(s->proc, 0);
    else s->used = 0;
    refresh();
}

void session_disconnect_active(void) {
    Sess *s = session_primary();
    if (s) session_disconnect_slot((int)(s - g.sess));
}

void session_disconnect_all(void) {
    for (int i = 0; i < LOFT_SESS; i++)
        if (g.sess[i].used) session_disconnect_slot(i);
}

void session_reset_routes(void) {
    uint32_t id = 0;
    g.prefs.hold = 0;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && (s->owns_tun || s->want_tun)) {
            if (s->owns_tun) id = s->id;
            /* A pending open can be cancelled before the reset reaches
               the service. Release every owned lease independently. */
            session_disconnect_slot(i);
        }
    }
    command(TC_RESET, id, NULL);
    if (!store_save_prefs()) journal_add(loft_t("save.error"));
    refresh();
}

void session_on_status(int id, char *line) {
    Sess *s = lookup(id);
    LoftStatus st;
    if (!s || s->user_stop || s->failed || s->want_spawn || !s->proc || !line) return;
    if (!s->owns_tun && loft_starts(line, "SOCKS_IP ")) {
        session_extip(id, line + 9);
        return;
    }
    if (!loft_starts(line, "STATUS ")) {
        char entry[320];
        snprintf(entry, sizeof entry, "id=%u %s", (unsigned)s->id, line);
        journal_add(entry);
        return;
    }
    if (!loft_parse_status(line, &st)) {
        abort_attempt(s, "Invalid core status");
        return;
    }
    int previous = s->phase;
    if (st.msg[0] && !loft_streq(st.msg, s->msg)) {
        journal_add(st.msg);
        loft_strlcpy(s->msg, sizeof s->msg, st.msg);
    }
    if (st.front[0]) loft_strlcpy(s->front, sizeof s->front, st.front);
    int rate_changed = (st.has_up && s->up != st.up) || (st.has_down && s->down != st.down);
    if (st.has_up) s->up = st.up;
    if (st.has_down) s->down = st.down;
    if (loft_streq(st.state, "on")) {
        if (s->owns_tun && (!loft_streq(st.tun, "1") || !st.ip[0])) {
            abort_attempt(s, "Tunnel packet channel unavailable");
            return;
        }
        int changed = strcmp(st.ip, s->overlay) || strcmp(st.dns, s->dns) ||
                      strcmp(st.routes, s->routes) || strcmp(st.gw, s->gateway) || s->mtu != st.mtu;
        loft_strlcpy(s->overlay, sizeof s->overlay, st.ip);
        loft_strlcpy(s->dns, sizeof s->dns, st.dns);
        loft_strlcpy(s->routes, sizeof s->routes, st.routes);
        loft_strlcpy(s->gateway, sizeof s->gateway, st.gw);
        s->mtu = st.mtu;
        if (!s->owns_tun) connected(s);
        else if (changed || (!s->routed && !s->configuring)) apply_routes(s);
    } else if (loft_streq(st.state, "fatal")) {
        abort_attempt(s, NULL);
        return;
    } else if (loft_streq(st.state, "error")) {
        s->phase = PH_ERR;
        if (s->owns_tun) {
            s->configuring = 0;
            TerminateProcess(s->proc, 1);
        }
    } else if (loft_streq(st.state, "connecting") && s->phase != PH_ON) {
        s->phase = PH_CONNECTING;
    }
    if (s->phase != previous) refresh();
    /* The primary tick also advances uptime. Secondary rows only need
       repainting when their rates change, including the return to idle. */
    else if ((rate_changed && s->phase == PH_ON) || s == session_primary()) redraw_rates();
}

static void schedule_retry(Sess *s) {
    if (g.prefs.reconnect && s->retry_n < 8) {
        unsigned n = ++s->retry_n;
        unsigned delay = n < 4 ? 2000 * n : 30000;
        if (SetTimer(g.msg, T_RETRY + s->id, delay, NULL)) {
            char line[128];
            snprintf(line, sizeof line, "connect id=%u retry=%u/8 in %us", (unsigned)s->id, n, delay / 1000);
            journal_add(line);
            s->phase = PH_CONNECTING;
            return;
        }
    }
    journal_add(!g.prefs.reconnect ? "Reconnect disabled" :
                s->retry_n == 8 ? "Reconnect limit reached" : "Cannot schedule reconnect");
    s->phase = PH_ERR;
    s->want_tun = 0;
}

void session_on_exit(int id) {
    Sess *s = lookup(id);
    if (!s || !s->proc) return;
    /* The reader posts exit only after both EOF and process termination. */
    CloseHandle(s->rd_thread);
    CloseHandle(s->out_r);
    CloseHandle(s->proc);
    if (s->job) CloseHandle(s->job);
    if (s->control) CloseHandle(s->control);
    s->rd_thread = s->out_r = s->proc = s->job = s->control = NULL;
    if (g.quit) return;
    if (!s->user_stop && !s->want_spawn) {
        char line[128];
        snprintf(line, sizeof line, "core exit id=%u phase=%s uptime=%lus", (unsigned)s->id,
                 s->phase == PH_ON ? "connected" : s->phase == PH_CONNECTING ? "connecting" : "error",
                 s->up_since ? (unsigned long)(GetTickCount() - s->up_since) / 1000 : 0UL);
        journal_add(line);
    }
    int shared = s->shared;
    s->shared = 0;
    if (!s->want_spawn) {
        release_tun(s);
        if (s->user_stop) {
            if (!s->failed) s->used = 0;
        } else {
            schedule_retry(s);
        }
    }
    if (shared && g.prefs.socks_share && !s->want_spawn) {
        int owner = socks_owner_slot(NULL);
        Sess *next = owner < 0 ? NULL : &g.sess[owner];
        if (next && next->proc && !next->shared && !next->want_spawn) {
            char address[80];
            snprintf(address, sizeof address, "127.0.0.1:%d", g.prefs.socks_port);
            if (core_socks(next, address)) {
                next->shared = 1;
                loft_strlcpy(next->socks, sizeof next->socks, address);
            } else journal_add("Cannot move shared SOCKS listener");
        }
    }
    start_pending();
    refresh();
}

void session_retry(int id) {
    Sess *s = lookup(id);
    if (!s || s->user_stop || s->proc || s->tun_wait || s->want_spawn || s->phase != PH_CONNECTING) return;
    if (!g.prefs.reconnect) {
        s->phase = PH_ERR;
        s->want_tun = 0;
        refresh();
        return;
    }
    s->want_spawn = 1;
    start_pending();
}

void session_extip(int id, const char *ip) {
    Sess *s = lookup(id);
    if (!s || s->user_stop || s->want_spawn || !s->proc) return;
    s->ext_busy = 0;
    if (s->owns_tun && !s->primary) return;
    if (s->ext_again && g.prefs.ext_ip && s->owns_tun) {
        s->ext_again = 0;
        net_extip((int)(s - g.sess));
        return;
    }
    if (g.prefs.diag) {
        char line[128];
        snprintf(line, sizeof line, "external IP id=%u path=%s result=%.48s", s->id,
                 s->owns_tun ? "Windows" : "SOCKS", ip && *ip ? ip : "unavailable");
        journal_add(line);
    }
    if (ip && *ip) loft_strlcpy(s->ext_ip, sizeof s->ext_ip, ip);
    if (s == session_primary()) redraw_rates();
}

void session_service_refresh(void) {
#ifndef LOFT_STORE
    if (!polling && !g.service_busy) polling = command(TC_STATUS, 0, NULL);
#endif
}

void session_boot(void) {
    session_service_refresh();
    SetTimer(g.msg, T_STATUS, 3000, NULL);
}

/* An installation prompt belongs to the failed TUN attempt. A profile
   switch or an edit to SOCKS-only must not target another connection. */
Sess *session_needs_service(void) {
    Sess *s = lookup(g.need_svc);
    if (!s || !s->failed || s->profile != g.active || g.active < 0 ||
        g.active >= g.nprof || !g.prof[g.active].tun) return NULL;
    return s;
}

/* Only the connection prompt may resume a failed attempt. Settings must
   also work before the user has created a profile. */
void session_install_service(int from_settings) {
#ifndef LOFT_STORE
    Sess *s = from_settings ? NULL : session_needs_service();
    if (g.service_busy || (!from_settings && !s) ||
        (g.service_state != SVC_ABSENT && g.service_state != SVC_MIGRATE)) return;
    if (g.service_state == SVC_MIGRATE && (g.service_in_use || g.held)) {
        journal_add(loft_t("svc.disconnect"));
        return;
    }
    g.service_busy = command(TC_INSTALL, s ? s->id : 0, NULL);
    g.service_failed = !g.service_busy;
    redraw_all();
#else
    (void)from_settings;
#endif
}

void session_upgrade_service(void) {
#ifndef LOFT_STORE
    if (g.service_busy || g.service_state != SVC_LEGACY || session_count() || g.held || g.service_in_use) return;
    g.service_busy = command(TC_UPGRADE, 0, NULL);
    g.service_failed = !g.service_busy;
    redraw_all();
#endif
}

void session_remove_service(void) {
#ifndef LOFT_STORE
    if (g.service_busy || !service_managed(g.service_state) || session_count() || g.held || g.service_in_use) return;
    g.service_busy = command(TC_UNINSTALL, 0, NULL);
    g.service_failed = !g.service_busy;
    redraw_all();
#endif
}

void session_service_poll(void) {
    int owner = 0;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (!s->used || s->user_stop || s->want_spawn || s->failed) continue;
        if (s->owns_tun) owner = 1;
        /* Ignore slots already waiting on a retry timer. Only the reader's
           exit notification may restart a child that still owns sockets. */
        if (s->phase == PH_CONNECTING && !s->routed && (s->proc || s->tun_wait) &&
            GetTickCount() - s->started >= (s->tun_wait ? 75000U : 45000U)) {
            journal_add(s->tun_wait ? "Service startup timed out" :
                        s->configuring ? "Tunnel configuration timed out" : "Core connection timed out");
            release_tun(s);
            if (s->proc) {
                s->failed = 1;
                s->phase = PH_ERR;
                TerminateProcess(s->proc, 1);
            } else schedule_retry(s);
            refresh();
        } else if (s->retry_routes && !s->configuring && GetTickCount() - s->started >= s->retry_routes) {
            apply_routes(s);
        } else if (s->routed && !s->checking && !s->configuring)
            s->checking = command(TC_CHECK, s->id, NULL);
    }
    if (!owner && (g.held || g.service_in_use)) session_service_refresh();
}

void session_service_done(const SvcJob *job) {
    const TunnelReply *r = &job->reply;
    unsigned op = job->request.op;
    Sess *s = lookup(job->request.id);
    int current = s && !s->user_stop && !s->want_spawn && s->owns_tun;
    if (op == TC_STATUS || op == TC_RESET || op == TC_CLOSE || current) {
        if (r->magic == TC_MAGIC) {
            if (current && r->id == s->id && r->priority) s->priority = r->priority;
            for (int i = 0; i < LOFT_SESS; i++) {
                Sess *other = &g.sess[i];
                if (!other->used || !other->owns_tun) continue;
                int primary = r->primary == other->id;
                if (other->primary == primary) continue;
                other->primary = primary;
                other->ext_ip[0] = 0;
                if (primary && other->phase == PH_ON && g.prefs.ext_ip) {
                    if (other->ext_busy) other->ext_again = 1;
                    else net_extip(i);
                }
                if (primary) {
                    char line[80];
                    snprintf(line, sizeof line, "Primary TUN id=%u priority=%u", other->id, other->priority);
                    journal_add(line);
                }
            }
            g.held = !!r->held;
            g.service_in_use = !!(r->id || r->active);
        } else if (job->missing || job->stopped) g.held = g.service_in_use = 0;
    }
    if (current && (op == TC_OPEN || op == TC_APPLY || r->error)) {
        char entry[160];
        snprintf(entry, sizeof entry, "service id=%u op=%s elapsed=%lums active=%u hold=%u error=%u",
                 (unsigned)s->id, op == TC_OPEN ? "open" : op == TC_APPLY ? "apply" : "check",
                 (unsigned long)(GetTickCount() - s->started), (unsigned)r->active,
                 (unsigned)r->held, (unsigned)r->error);
        journal_add(entry);
    }
    if (op == TC_INSTALL || op == TC_UPGRADE || op == TC_UNINSTALL || op == TC_STATUS || (current && op == TC_OPEN)) {
        int state = job->missing && job->service_state != SVC_MIGRATE ? SVC_ABSENT : job->service_state;
        if (op == TC_INSTALL || op == TC_UPGRADE || op == TC_UNINSTALL) {
            g.service_busy = 0;
            g.service_failed = !!r->error;
            if (!r->error) g.service_in_use = 0;
        }
        int changed = state != g.service_state;
        g.service_state = state;
        if (op == TC_STATUS && service_managed(state) && state != SVC_MIGRATE) g.need_svc = 0;
        if (changed || op == TC_INSTALL || op == TC_UPGRADE || op == TC_UNINSTALL) redraw_all();
    }
    if (op == TC_UNINSTALL) {
        journal_add(r->error ? r->message : loft_t("svc.removed"));
        if (!r->error) g.need_svc = 0;
    } else if (op == TC_INSTALL || op == TC_UPGRADE) {
        if (!r->error) {
            journal_add(loft_t("svc.installed"));
            int retry = s && s == session_needs_service();
            g.need_svc = 0;
            if (retry) session_connect(s->profile);
        } else journal_add(r->message);
    } else if (op == TC_STATUS) {
        polling = 0;
        if (g.held && !r->error && !r->id && !job->request.hold) g.prefs.hold = 1;
    } else if (op == TC_CLOSE || op == TC_RESET || op == TC_RENAME || op == TC_FORGET) {
        if (r->error && !job->missing) journal_add(r->message);
    } else if (current) {
        if (op == TC_OPEN && s->tun_wait) {
            s->tun_wait = 0;
            if (job->missing) {
                s->owns_tun = 0;
                int first = !g.need_svc;
                g.need_svc = s->id;
                abort_attempt(s, first ? loft_t(job->service_state == SVC_MIGRATE ? "svc.move_need" : "svc.need") : NULL);
                return;
            }
            g.need_svc = 0;
            if (job->diagnostic[0]) journal_add(job->diagnostic);
            if (r->error || r->id != s->id) {
                s->owns_tun = 0;
                if (job->retryable) {
                    journal_add(r->message);
                    schedule_retry(s);
                } else abort_attempt(s, job->service_state == SVC_LEGACY ? loft_t("svc.legacy") :
                                      job->service_state == SVC_OTHER ? loft_t("svc.other") : r->message);
            } else {
                s->ips = job->ips;
                if (g.prefs.diag) {
                    const char *endpoint[] = {s->ips.node, s->ips.edge};
                    for (int i = 0; i < 2; i++) {
                        if (!endpoint[i][0]) continue;
                        char line[240];
                        snprintf(line, sizeof line, "exclusions id=%u source=%s path=direct %.175s",
                                 s->id, i ? "edge" : "node", endpoint[i]);
                        journal_add(line);
                    }
                }
                s->started = GetTickCount();
                if (!spawn_core(s, 1)) abort_attempt(s, "Cannot start loft-core");
            }
        } else if (op == TC_APPLY && s->configuring) {
            s->configuring = 0;
            int editing = edit.owner == s->id;
            if (editing) edit.owner = 0;
            if (r->error || !r->active || r->id != s->id) {
                if (r->active && r->id == s->id && s->routed && !s->restoring) {
                    journal_add(r->message);
                    journal_add("Routing rollback confirmed. Previous settings remain active.");
                    s->phase = PH_ON;
                    if (s->dirty) apply_routes(s);
                    else if (!editing) {
                        if (++s->route_failures > 3) abort_attempt(s, "Cannot synchronize node routes");
                        else s->retry_routes = 2000U << (s->route_failures - 1);
                    }
                } else abort_attempt(s, job->service_state == SVC_LEGACY ? loft_t("svc.legacy") :
                                      job->service_state == SVC_OTHER ? loft_t("svc.other") : r->message);
                if (editing) ui_error(NULL, "routes.failed");
            } else {
                s->routed = 1;
                s->route_failures = 0;
                s->restoring = 0;
                if (r->message[0] && g.prefs.diag) journal_add(r->message);
                if (editing && !persist_edit()) {
                    journal_add("Saving routes failed. Reapplying the last saved configuration.");
                    s->restoring = 1;
                    apply_routes(s);
                    ui_error(NULL, "save.error");
                } else {
                    if (editing) journal_add("Routing edit committed");
                    if (s->dirty) apply_routes(s);
                    else connected(s);
                }
            }
            if (editing) redraw_all();
        } else if (op == TC_CHECK) {
            s->checking = 0;
            if (!r->error && *r->message && g.prefs.diag) journal_add(r->message);
            if ((r->error || !r->active || r->id != s->id) && s->proc) {
                journal_add("Service lost the active tunnel");
                s->phase = PH_ERR;
                TerminateProcess(s->proc, 1);
            }
        } else if (op == TC_HOLD && r->error) abort_attempt(s, r->message);
    }
    refresh();
}

Sess *session_for(int profile) {
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->profile == profile && s->phase != PH_OFF) return s;
    }
    return NULL;
}

int session_count(void) {
    int count = 0;
    for (int i = 0; i < LOFT_SESS; i++)
        if (g.sess[i].used && (g.sess[i].phase == PH_ON || g.sess[i].phase == PH_CONNECTING)) count++;
    return count;
}

/* The tray, status panel and their commands share one target. TUN has
   priority. Among SOCKS sessions prefer connected, then connecting. */
Sess *session_primary(void) {
    Sess *best = NULL;
    int score = 0;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (!s->used || s->profile < 0 || s->phase == PH_OFF) continue;
        if (s->owns_tun && s->primary) return s;
        int rank = s->phase == PH_ON ? 6 : s->phase == PH_CONNECTING ? 4 : 2;
        if (s->owns_tun || s->want_tun) rank += 8;
        else if (s->profile == g.active) rank++;
        if (rank > score || (rank == score && s->priority && s->priority < best->priority)) {
            best = s;
            score = rank;
        }
    }
    return best;
}

int session_phase(void) {
    Sess *s = session_primary();
    if (g.held && (!s || (!s->owns_tun && !s->want_tun))) return PH_HELD;
    return s ? s->phase : PH_OFF;
}
