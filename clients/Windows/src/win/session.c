/* GUI-thread session state. All service work is serialized in service_client.c.
   The same attempt ID follows the core, timer, service and external IP query. */
#include "common.h"

static uint32_t sequence;
static int polling;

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
    TunnelRequest req = {TC_MAGIC, op, id, !!g.prefs.hold, 0, {0}};
    if (svc_submit(&req, profile)) return 1;
    journal_add("Cannot queue service command");
    return 0;
}

static int auto_socks(const Sess *s) {
    return s->profile >= 0 && s->profile < g.nprof && loft_streq(g.prof[s->profile].socks, "auto");
}

static int socks_owner_slot(void) {
    int first = -1;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (!s->used || s->user_stop || !auto_socks(s) ||
            (s->phase != PH_ON && s->phase != PH_CONNECTING)) continue;
        if (s->owns_tun || s->want_tun) return i;
        if (s->shared || first < 0) first = i;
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
    if (socks_owner_slot() == (int)(s - g.sess)) snprintf(dst, (size_t)n, "127.0.0.1:%d", g.prefs.socks_port);
    else loft_strlcpy(dst, (size_t)n, "off");
}

static int spawn_core(Sess *s, int with_tun) {
    socks_arg(s, s->socks, sizeof s->socks);
    s->shared = g.prefs.socks_share && auto_socks(s) && strcmp(s->socks, "off");
    return core_start(s, s->socks, with_tun);
}

/* Only a successful TC_APPLY can mark a TUN session connected. */
static void connected(Sess *s) {
    s->phase = PH_ON;
    s->retry_n = 0;
    s->failed = 0;
    if (!s->up_since) s->up_since = GetTickCount();
    if (g.prefs.ext_ip && !s->ext_busy && !s->ext_ip[0] && loft_starts(s->socks, "127.0.0.1:")) {
        s->ext_busy = 1;
        net_extip((int)(s - g.sess));
    }
}

static void release_tun(Sess *s) {
    if (s->owns_tun) command(TC_CLOSE, s->id, NULL);
    s->owns_tun = s->tun_wait = s->routed = s->checking = s->configuring = s->dirty = 0;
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

static void apply_routes(Sess *s) {
    if (s->configuring) { s->dirty = 1; return; }
    TunnelRequest req = {TC_MAGIC, TC_APPLY, s->id, !!g.prefs.hold, GetProcessId(s->proc), {0}};
    if (!tunnel_config(&req.config, s->overlay, s->gateway, s->routes, s->dns, s->mtu,
                       &g.prefs, &g.routes)) {
        abort_attempt(s, "Invalid address, DNS, MTU or route list");
        return;
    }
    if (!svc_submit(&req, NULL)) {
        abort_attempt(s, "Cannot queue tunnel configuration");
        return;
    }
    s->started = GetTickCount();
    s->configuring = 1;
    s->dirty = 0;
    s->phase = PH_CONNECTING;
}

/* Validate the exact candidate (including the current overlay) before
   saving a user edit. A rejected edit must leave the running tunnel alone. */
int session_can_apply(const LoftPrefs *prefs, const LoftRoutes *routes) {
    TunnelConfig cfg;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->owns_tun && !s->user_stop && s->overlay[0] &&
            !tunnel_config(&cfg, s->overlay, s->gateway, s->routes, s->dns, s->mtu, prefs, routes)) return 0;
    }
    return 1;
}

void session_apply_split(void) {
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->owns_tun && !s->user_stop && s->overlay[0]) apply_routes(s);
    }
    refresh();
}

void session_hold_changed(void) {
    int owner = 0;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *s = &g.sess[i];
        if (s->used && s->owns_tun) {
            owner = 1;
            if (!command(TC_HOLD, s->id, NULL)) abort_attempt(s, "Cannot update hold");
        }
    }
    if (!owner && !g.prefs.hold) command(TC_RESET, 0, NULL);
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
    int profile = s->profile, retry = s->retry_n, tun = s->want_tun;
    if (profile < 0 || profile >= g.nprof) { s->used = 0; return; }
    memset(s, 0, sizeof *s);
    s->used = 1;
    s->profile = profile;
    s->id = next_id();
    s->started = GetTickCount();
    s->socks_slot = (int)(s - g.sess);
    s->phase = PH_CONNECTING;
    s->retry_n = retry;
    s->owns_tun = s->want_tun = tun;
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

void session_connect(int profile) {
    if (profile < 0 || profile >= g.nprof) return;
    if (g.service_busy && g.prof[profile].tun) { journal_add(loft_t("svc.busy")); return; }
    Sess *existing = session_for(profile);
    if (existing && (existing->phase == PH_ON || existing->phase == PH_CONNECTING)) return;
    if (!g.key[profile][0]) {
        journal_add(loft_t("need_key"));
        open_edit(profile);
        return;
    }
    int slot = alloc_slot(profile);
    if (slot < 0) { journal_add("All connection slots are busy"); return; }
    Sess *s = &g.sess[slot];
    g.active = profile;
    store_save_active();
    int tun = g.prof[profile].tun;
#ifdef LOFT_STORE
    if (tun) journal_add(loft_t("store.tun"));
    tun = 0;
#endif
    if (tun && g.prefs.multi) {
        for (int i = 0; i < LOFT_SESS; i++) {
            Sess *old = &g.sess[i];
            if (i == slot || !old->used || old->user_stop) continue;
            if (old->owns_tun || old->want_tun || (old->shared && auto_socks(s)))
                restart_as(old, 0);
        }
    }
    restart_as(s, tun);
    start_pending();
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
            s->owns_tun = 0;
            session_disconnect_slot(i);
        }
    }
    command(TC_RESET, id, NULL);
    store_save_prefs();
    refresh();
}

/* secret_line reports whether an output line contains any profile key, so
   such lines never reach the journal. Keys of 6 characters or less are
   skipped to avoid false matches. */
static int secret_line(const char *line) {
    int i;
    for (i = 0; i < g.nprof; i++) {
        if (g.key[i][0] && strlen(g.key[i]) > 6 && strstr(line, g.key[i])) return 1;
    }
    return 0;
}

void session_on_status(int id, char *line) {
    Sess *s = lookup(id);
    LoftStatus st;
    if (!s || s->user_stop || s->failed || s->want_spawn || !s->proc || !line || secret_line(line)) return;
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
    else if (s == session_primary()) redraw_rates();
}

static int failover(Sess *lost) {
    if (!g.prefs.multi || !g.prefs.failover || !lost->want_tun) return 0;
    for (int i = 0; i < LOFT_SESS; i++) {
        Sess *other = &g.sess[i];
        if (other != lost && other->used && other->proc && other->phase == PH_ON &&
            other->profile >= 0 && g.prof[other->profile].tun) {
            lost->want_tun = 0;
            g.active = other->profile;
            store_save_active();
            restart_as(other, 1);
            journal_add("Moving the tunnel to another connected profile");
            return 1;
        }
    }
    return 0;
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
    s->rd_thread = s->out_r = s->proc = s->job = NULL;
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
            failover(s);
            schedule_retry(s);
        }
    }
    if (shared && !s->want_spawn && (s->user_stop || s->phase == PH_ERR)) {
        int owner = socks_owner_slot();
        if (owner >= 0 && g.sess[owner].proc && !g.sess[owner].shared && !g.sess[owner].want_spawn)
            restart_as(&g.sess[owner], g.sess[owner].want_tun);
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
    if (op == TC_INSTALL || op == TC_UNINSTALL || op == TC_STATUS || (current && op == TC_OPEN)) {
        int state = job->missing && job->service_state != SVC_MIGRATE ? SVC_ABSENT : job->service_state;
        if (op == TC_INSTALL || op == TC_UNINSTALL) {
            g.service_busy = 0;
            g.service_failed = !!r->error;
            if (!r->error) g.service_in_use = 0;
        }
        int changed = state != g.service_state;
        g.service_state = state;
        if (op == TC_STATUS && service_managed(state) && state != SVC_MIGRATE) g.need_svc = 0;
        if (changed || op == TC_INSTALL || op == TC_UNINSTALL) redraw_all();
    }
    if (op == TC_UNINSTALL) {
        journal_add(r->error ? r->message : loft_t("svc.removed"));
        if (!r->error) g.need_svc = 0;
    } else if (op == TC_INSTALL) {
        if (!r->error) {
            journal_add(loft_t("svc.installed"));
            int retry = s && s == session_needs_service();
            g.need_svc = 0;
            if (retry) session_connect(s->profile);
        } else journal_add(r->message);
    } else if (op == TC_STATUS) {
        polling = 0;
        if (g.held && !r->error && !r->id && !job->request.hold) g.prefs.hold = 1;
    } else if (op == TC_CLOSE || op == TC_RESET) {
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
                } else abort_attempt(s, r->message);
            } else {
                s->ips = job->ips;
                s->started = GetTickCount();
                if (!spawn_core(s, 1)) abort_attempt(s, "Cannot start loft-core");
            }
        } else if (op == TC_APPLY && s->configuring) {
            s->configuring = 0;
            if (r->error || !r->active || r->id != s->id) {
                if (r->active && r->id == s->id && s->routed) {
                    journal_add(r->message);
                    s->phase = PH_ERR;
                    if (s->dirty) apply_routes(s);
                } else abort_attempt(s, r->message);
            } else if (s->dirty) apply_routes(s);
            else {
                s->routed = 1;
                connected(s);
            }
        } else if (op == TC_CHECK) {
            s->checking = 0;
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
        if (s->owns_tun || s->want_tun) return s;
        int rank = s->phase == PH_ON ? 6 : s->phase == PH_CONNECTING ? 4 : 2;
        if (s->profile == g.active) rank++;
        if (rank > score) { best = s; score = rank; }
    }
    return best;
}

int session_phase(void) {
    Sess *s = session_primary();
    if (g.held && (!s || (!s->owns_tun && !s->want_tun))) return PH_HELD;
    return s ? s->phase : PH_OFF;
}
