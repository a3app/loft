/* Run the production desktop state machine on the host. The completion
   order is controlled here, including late replies from cancelled jobs. */
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "util.h"
typedef void *HANDLE, *HWND;
typedef unsigned DWORD;
#include "session.h"
#define LOFT_WIN_COMMON_H
static struct {
    Sess sess[LOFT_SESS];
    LoftProfile prof[LOFT_PROFILES];
    LoftRoutes routes;
    LoftPrefs prefs;
    int prefs_invalid, store_failed, routes_invalid, nprof, active, quit, held, service_state, service_busy, service_failed, service_in_use;
    uint32_t need_svc;
    HWND msg;
} g;

static TunnelRequest last;
static int jobs, starts, fail_start;
static char listener[80];

int svc_submit(const TunnelRequest *req, const LoftProfile *profile) {
    (void)profile;
    jobs++;
    last = *req;
    return 1;
}

int core_start(Sess *s, const char *socks, int tun) {
    assert(tun == s->owns_tun);
    if (fail_start) return 0;
    starts++;
    strcpy(listener, socks);
    s->proc = s;
    return 1;
}
int core_socks(Sess *s, const char *address) {
    assert(s->proc && !s->shared);
    strcpy(listener, address);
    return 1;
}

static DWORD ticks;
#define GetProcessId(h) 1234
#define GetTickCount() ticks
#define CloseHandle(h) ((void)0)
#define TerminateProcess(h, n) ((void)0)
#define KillTimer(h, i) ((void)0)
static int timer_ok(unsigned ms) { (void)ms; return 1; }
#define SetTimer(h, i, ms, cb) timer_ok(ms)
#define store_save_active() (1)
static int saves, save_error, warnings;
static int store_save_prefs(void) { saves++; return !save_error; }
static int store_save_routes(const LoftRoutes *list) { assert(list); saves++; return !save_error; }
#define ui_error(w,k) ((void)warnings++)
#define open_edit(i) ((void)0)
static int notices;
static void journal_add(const char *msg) {
    if (!strcmp(msg, "svc.need")) notices++;
}
#define tray_update() ((void)0)
#define redraw_all() ((void)0)
#define redraw_status() ((void)0)
static int rate_redraws;
#define redraw_rates() ((void)rate_redraws++)
#define net_extip(i) ((void)0)
#define loft_t(k) (k)
#include "../src/win/session.c"

static void init(void) {
    memset(&g, 0, sizeof g);
    memset(&edit, 0, sizeof edit);
    saves = warnings = save_error = 0;
    g.nprof = LOFT_PROFILES;
    loft_prefs_default(&g.prefs);
    for (int i = 0; i < g.nprof; i++) {
        loft_profile_clear(&g.prof[i]);
        snprintf(g.prof[i].id, LOFT_ID, "profile-%d", i);
        strcpy(g.prof[i].socks, "auto");
        g.prof[i].has_key = 1;
    }
    starts = jobs = fail_start = ticks = polling = notices = 0;
}

static void reply_to(unsigned op, uint32_t id, int error, int active, int held) {
    SvcJob job = {0};
    job.request.op = op;
    job.request.id = id;
    job.reply.magic = TC_MAGIC;
    job.reply.error = error;
    job.reply.id = id;
    job.reply.active = active;
    job.reply.held = held;
    session_service_done(&job);
}

static uint32_t open_tun(int profile) {
    session_connect(profile);
    assert(last.op == TC_OPEN);
    uint32_t id = last.id;
    reply_to(TC_OPEN, id, 0, 0, 0);
    return id;
}

static void test_missing_service(void) {
    init();
    for (int i = 0; i < 4; i++) {
        session_connect(0);
        assert(last.op == TC_OPEN);
        SvcJob missing = {.request = last, .missing = 1};
        missing.reply.error = 1;
        session_service_done(&missing);
        assert(session_needs_service() == lookup(last.id) && !starts && jobs == i + 1);
    }
    assert(notices == 1 && session_phase() == PH_ERR);
    g.prof[0].tun = 0;
    assert(!session_needs_service());
    session_install_service(0);
    assert(jobs == 4);
    g.prof[0].tun = 1;
    session_install_service(0);
    session_install_service(0);
    assert(jobs == 5 && last.op == TC_INSTALL);
    g.active = 1;
    reply_to(TC_INSTALL, last.id, 0, 0, 0);
    assert(!g.need_svc && !starts && jobs == 5 && g.active == 1);
    session_connect(1);
    SvcJob missing = {.request = last, .missing = 1};
    missing.reply.error = 1;
    session_service_done(&missing);
    assert(notices == 2);
    session_install_service(0);
    assert(last.op == TC_INSTALL && last.id == missing.request.id);
    reply_to(TC_INSTALL, last.id, 0, 0, 0);
    assert(last.op == TC_OPEN && !g.need_svc && last.id != missing.request.id);
    reply_to(TC_OPEN, last.id, 0, 0, 0);
    assert(starts == 1 && session_primary()->profile == 1);
}

#define UP "STATUS state=on ip=10.4.0.2 gw=10.4.0.1 tun=1 dns=192.0.2.1 msg="
static void test_reconnect(void) {
    init();
    session_connect(0);
    uint32_t id = last.id;
    SvcJob dns = {.request = last, .retryable = 1};
    dns.reply.error = 1;
    session_service_done(&dns);
    assert(lookup(id)->retry_n == 1 && session_phase() == PH_CONNECTING);
    ticks = 100000;
    session_service_poll(); /* already waiting on a timer */
    assert(lookup(id)->retry_n == 1);
    session_retry(id);
    assert(last.id != id && last.op == TC_OPEN);
    SvcJob ok = {.request = last};
    ok.reply.id = last.id;
    strcpy(ok.ips.node, "192.0.2.1,192.0.2.2");
    strcpy(ok.ips.edge, "192.0.2.3");
    session_service_done(&ok);
    id = last.id;
    assert(!strcmp(lookup(id)->ips.node, ok.ips.node));
    assert(!strcmp(lookup(id)->ips.edge, ok.ips.edge));
    session_on_status(id, "STATUS state=fatal msg=server auth_expired");
    session_on_exit(id);
    session_retry(id);
    assert(last.op == TC_CLOSE && session_phase() == PH_ERR && starts == 1);

    init();
    g.prof[0].tun = 0;
    session_connect(0);
    id = session_primary()->id;
    ticks = 46000;
    session_service_poll();
    assert(session_phase() == PH_ERR && !jobs);
    session_on_status(id, "STATUS state=on tun=0 msg=");
    assert(session_phase() == PH_ERR);
    session_on_exit(id);
    session_retry(id);
    assert(starts == 2 && session_primary()->id != id);
    id = session_primary()->id;
    session_on_exit(id);
    g.prefs.reconnect = 0;
    session_retry(id);
    assert(starts == 2 && session_phase() == PH_ERR);

    init();
    session_connect(0);
    id = last.id;
    ticks = 76000;
    session_service_poll();
    assert(last.op == TC_CLOSE && lookup(id)->retry_n == 1);
    reply_to(TC_OPEN, id, 0, 0, 0);
    assert(!starts);
    session_disconnect_active();
    session_retry(id);
    assert(!starts && !session_count());

    init();
    g.service_state = SVC_PORTABLE;
    g.held = 1;
    session_remove_service();
    assert(!jobs);
    g.held = 0;
    session_remove_service();
    session_remove_service();
    assert(jobs == 1 && last.op == TC_UNINSTALL);
    reply_to(TC_UNINSTALL, 0, 0, 0, 0);
    assert(!g.service_state && !g.service_busy);
}

static void test_service_settings(void) {
    init();
    g.nprof = 0;
    g.active = -1;
    session_install_service(1); /* Still checking. */
    g.service_state = SVC_OTHER;
    session_upgrade_service();
    session_remove_service();
    session_install_service(1);
    assert(!jobs);
    g.service_state = SVC_LEGACY;
    session_install_service(1);
    session_remove_service();
    g.held = 1;
    session_upgrade_service();
    assert(!jobs);
    g.held = 0;
    session_upgrade_service();
    session_upgrade_service();
    assert(jobs == 1 && last.op == TC_UPGRADE && g.service_busy);
    SvcJob upgraded = {.request = last, .service_state = SVC_LEGACY, .reply.error = 1};
    session_service_done(&upgraded);
    assert(g.service_failed && !g.service_busy && g.service_state == SVC_LEGACY);
    session_upgrade_service();
    upgraded.service_state = SVC_PORTABLE;
    upgraded.reply.error = 0;
    session_service_done(&upgraded);
    assert(!g.service_failed && !g.service_busy && g.service_state == SVC_PORTABLE && !starts);
    jobs = 0;
    g.service_state = SVC_ABSENT;
    session_install_service(1);
    session_install_service(1);
    assert(jobs == 1 && g.service_busy && last.op == TC_INSTALL && !last.id);
    SvcJob installed = {.request = last, .service_state = SVC_LOCAL};
    session_service_done(&installed);
    assert(!g.service_busy && !starts && jobs == 1 && g.service_state == SVC_LOCAL);
    g.service_in_use = 1;
    session_remove_service();
    assert(jobs == 1);
    g.service_in_use = 0;
    session_remove_service();
    assert(jobs == 2 && g.service_busy && last.op == TC_UNINSTALL);
    SvcJob cancelled = {.request = last, .service_state = SVC_LOCAL, .reply.error = 1};
    session_service_done(&cancelled);
    assert(g.service_failed && !g.service_busy && g.service_state == SVC_LOCAL);
    session_remove_service();
    SvcJob removed = {.request = last, .service_state = SVC_ABSENT};
    session_service_done(&removed);
    assert(!g.service_failed && !g.service_busy && g.service_state == SVC_ABSENT);
    init();
    session_connect(0);
    SvcJob legacy = {.request = last, .missing = 1, .service_state = SVC_MIGRATE};
    session_service_done(&legacy);
    assert(session_needs_service());
    session_install_service(1);
    assert(last.op == TC_INSTALL && !last.id);
    installed.request = last;
    installed.service_state = SVC_PORTABLE;
    session_service_done(&installed);
    assert(!g.need_svc && !starts && jobs == 2);
}

static void routing_edits(void) {
    for (int use = 0; use <= 1; use++) {
        init();
        g.prof[0].dns_system = use;
        strcpy(g.prof[0].dns, "192.0.2.53");
        uint32_t id = open_tun(0);
        session_on_status(id, UP);
        assert(!strcmp(last.config.dns, use ? "192.0.2.53" : ""));
    }
    init();
    uint32_t id = open_tun(0);
    session_on_status(id, "STATUS state=on ip=10.4.0.2 gw=10.4.0.1 tun=1 dns=10.4.0.1,2001:db8::53 msg=");
    assert(last.op == TC_APPLY && !strcmp(last.config.dns, "10.4.0.1"));
    reply_to(TC_APPLY, id, 0, 1, 0);
    LoftPrefs p = g.prefs;
    p.defroute = 0;
    int before = saves;
    assert(!session_edit_routing(&p, NULL));
    assert(last.policy.edit && !last.policy.defroute);
    assert(session_edit_routing(&p, NULL) && saves == before && g.prefs.defroute);
    reply_to(TC_APPLY, id, 1, 1, 0);
    assert(warnings && saves == before && g.prefs.defroute && session_count() == 1);
    assert(!session_edit_pending() && session_phase() == PH_ON);
    assert(!session_edit_routing(&p, NULL));
    save_error = 1;
    reply_to(TC_APPLY, id, 0, 1, 0);
    assert(g.prefs.defroute && lookup(id)->restoring && last.op == TC_APPLY);
    assert(last.policy.edit && last.policy.defroute);
    reply_to(TC_APPLY, id, 0, 1, 0);
    save_error = 0;
    assert(!session_edit_routing(&p, NULL));
    reply_to(TC_APPLY, id, 0, 1, 0);
    assert(!g.prefs.defroute && saves == before + 2);
    LoftRoutes list;
    loft_routes_default(&list);
    assert(!session_edit_routing(&g.prefs, &list));
    session_disconnect_active();
    reply_to(TC_APPLY, id, 0, 1, 0);
    assert(!session_edit_pending() && saves == before + 2);
}

static void test_update_resume(void) {
    SessionSnapshot saved;
    init();
    g.prefs.multi = g.prefs.socks_share = 1;
    g.sess[1] = (Sess){.used=1, .profile=2, .phase=PH_ON};
    g.sess[4] = (Sess){.used=1, .profile=3, .phase=PH_ON, .owns_tun=1, .shared=1};
    g.sess[5] = (Sess){.used=1, .profile=4, .phase=PH_CONNECTING, .retry_n=1};
    g.sess[6] = (Sess){.used=1, .profile=5, .phase=PH_ON, .user_stop=1};
    g.sess[7] = (Sess){.used=1, .profile=6, .phase=PH_ERR};
    session_snapshot(&saved);
    assert(saved.tun == 5 && saved.shared == 5 && !saved.id[6][0] && !saved.id[7][0]);

    init();
    g.prefs.first_done = g.prefs.multi = g.prefs.socks_share = 1;
    g.prefs.auto_connect = 0;
    g.active = 7; /* selection is independent of the TUN owner */
    strcpy(g.prof[3].id, "different");
    strcpy(g.prof[8].id, "profile-3");
    session_startup(&saved);
    assert(session_count() == 3 && jobs == 1 && starts == 2);
    assert(last.op == TC_OPEN && g.sess[4].profile == 8 && g.sess[4].owns_tun);
    assert(!g.sess[1].owns_tun && !strcmp(g.sess[1].socks, "off"));
    reply_to(TC_OPEN, last.id, 0, 0, 0);
    assert(starts == 3 && g.sess[4].shared && !g.sess[5].shared);
    assert(g.active == 7 && !g.prefs.auto_connect && !saves);

    init();
    g.prefs.first_done = g.prefs.multi = 1;
    g.prefs.socks_share = 0;
    g.prefs.socks_port = 1080;
    g.prof[2].has_key = 0;
    strcpy(g.prof[3].id, "removed");
    session_startup(&saved);
    assert(!jobs && starts == 1 && !strcmp(g.sess[5].socks, "127.0.0.1:1085"));

    /* The shared SOCKS owner may be a later slot with no tunnel. */
    init();
    g.sess[0] = (Sess){.used=1, .profile=2, .phase=PH_ON};
    g.sess[6] = (Sess){.used=1, .profile=5, .phase=PH_ON, .shared=1};
    session_snapshot(&saved);
    assert(!saved.tun && saved.shared == 7);
    init();
    g.prefs.first_done = g.prefs.multi = g.prefs.socks_share = 1;
    g.prefs.socks_port = 1080;
    g.prof[2].tun = g.prof[5].tun = 0;
    g.store_failed = 1;
    session_startup(&saved);
    assert(!starts && !jobs);
    g.store_failed = 0;
    session_startup(&saved);
    assert(starts == 2 && !jobs && g.sess[6].shared && !g.sess[0].shared);
    assert(!strcmp(g.sess[6].socks, "127.0.0.1:1080") && !strcmp(g.sess[0].socks, "off"));

    /* Normal single-profile, manual-connect case, including a pending TUN retry. */
    init();
    g.sess[0] = (Sess){.used=1, .profile=2, .phase=PH_CONNECTING, .want_tun=1};
    session_snapshot(&saved);
    init();
    g.prefs.first_done = 1;
    g.prefs.auto_connect = g.prefs.multi = 0;
    g.prof[2].tun = 0;
    session_startup(&saved);
    assert(!starts && !jobs && !session_count());
    g.prof[2].tun = 1;
    session_startup(&saved);
    assert(jobs == 1 && last.op == TC_OPEN && g.sess[0].owns_tun && g.sess[0].profile == 2);

    init();
    g.prefs.first_done = g.prefs.auto_connect = 1;
    session_snapshot(&saved); /* an intentionally disconnected restart */
    session_startup(&saved);
    assert(!session_count() && !jobs && !starts);
    g.routes_invalid = 1;
    session_startup(NULL);
    assert(!jobs);
    g.routes_invalid = 0;
    session_startup(NULL); /* a later normal launch still auto-connects */
    assert(jobs == 1 && last.op == TC_OPEN);
    puts("update: snapshot, TUN and shared SOCKS ownership, listener slots and manual startup OK");
}

static void test_session_rates(void) {
    init();
    g.prefs.multi = 1;
    uint32_t first = open_tun(0);
    session_on_status(first, UP);
    reply_to(TC_APPLY, first, 0, 1, 0);
    g.prof[1].tun = 0;
    session_connect(1);
    Sess *other = session_for(1);
    session_on_status(other->id, "STATUS state=on tun=0 msg=");
    assert(other->phase == PH_ON && session_primary()->id == first);
    rate_redraws = 0;
    session_on_status(other->id, "STATUS state=on tun=0 up=1 down=65536 msg=");
    assert(rate_redraws == 1 && other->up == 1 && other->down == 65536);
    assert(!session_primary()->up && !session_primary()->down);
    session_on_status(other->id, "STATUS state=on tun=0 up=1 down=65536 msg=");
    assert(rate_redraws == 1);
    session_on_status(other->id, "STATUS state=on tun=0 up=0 down=0 msg=");
    assert(rate_redraws == 2 && !other->up && !other->down);
    session_on_status(first, UP);
    assert(rate_redraws == 3); /* Uptime still advances at idle. */
}

static void test_profile_reconnect(void) {
    init();
    strcpy(g.prof[0].name, "and-book");
    uint32_t old = open_tun(0);
    session_on_status(old, UP);
    reply_to(TC_APPLY, old, 0, 1, 0);
    Sess *s = session_primary();
    assert(s && s->phase == PH_ON && starts == 1);
    strcpy(g.prof[0].name, "w7home");
    s->profile_changed = 1;
    g.active = 1;
    /* Saving alone leaves the old attempt and its label intact. */
    assert(!strcmp(s->running_name, "and-book") && s->id == old);
    assert(!session_reconnect(0, old + 1) && !session_reconnect(1, old));
    assert(session_reconnect(0, old) && last.op == TC_CLOSE);
    assert(s->want_spawn && starts == 1 && g.active == 1);
    session_on_exit(old);
    assert(last.op == TC_OPEN && last.id != old && !s->profile_changed);
    uint32_t current = last.id;
    reply_to(TC_OPEN, current, 0, 0, 0);
    session_on_status(current, UP);
    reply_to(TC_APPLY, current, 0, 1, 0);
    assert(starts == 2 && s->phase == PH_ON && s->owns_tun && !strcmp(s->running_name, "w7home"));
    assert(!session_reconnect(0, old));
    session_disconnect_active();
    assert(!session_reconnect(0, current));

    /* Refreshing a second connection must not take over the tunnel. */
    init();
    g.prefs.multi = 1;
    g.prof[1].tun = 0;
    old = open_tun(0);
    session_connect(1);
    Sess *other = session_for(1);
    assert(other && !other->owns_tun);
    current = other->id;
    session_on_status(current, "STATUS state=on ip=10.4.0.3 tun=0 msg=");
    assert(session_reconnect(1, current));
    session_on_exit(current);
    assert(other->id != current && !other->owns_tun);
    assert(session_primary()->id == old && session_primary()->owns_tun);
}

int main(void) {
    test_session_rates();
    test_profile_reconnect();
    test_update_resume();
    routing_edits();
    test_service_settings();
    test_reconnect();
    test_missing_service();
    init();
    uint32_t id = open_tun(0);
    session_on_status(id, "STATUS state=on ip=10.4.0.2 tun=0 msg=");
    assert(session_phase() == PH_ERR && last.op == TC_CLOSE && jobs == 2);
    init();
    id = open_tun(0);
    session_on_status(id, UP);
    assert(last.op == TC_APPLY && last.core_pid == 1234 && session_phase() == PH_CONNECTING);
    session_on_status(id, UP);
    assert(jobs == 2);
    reply_to(TC_APPLY, id, 1, 0, 0);
    assert(last.op == TC_CLOSE && session_phase() == PH_ERR && !lookup(id)->routed);
    init();
    id = open_tun(0);
    session_on_status(id, UP);
    g.prefs.defroute = 0;
    apply_routes(lookup(id));
    assert(jobs == 2);
    reply_to(TC_APPLY, id, 0, 1, 0);
    assert(last.op == TC_APPLY && jobs == 3 && session_phase() == PH_CONNECTING);
    for (unsigned i = 0; i < last.config.count; i++) assert(last.config.routes[i].prefix);
    reply_to(TC_APPLY, id, 0, 1, 0);
    assert(session_phase() == PH_ON && lookup(id)->routed);
    session_on_status(id, "STATUS state=on ip=10.4.0.2 gw=10.4.0.1 tun=1 dns= msg=");
    assert(last.op == TC_APPLY && jobs == 4 && !last.config.dns[0]);
    reply_to(TC_APPLY, id, 1, 1, 0);
    session_on_status(id, "STATUS state=on ip=10.4.0.2 gw=10.4.0.1 tun=1 dns= msg=");
    assert(session_phase() == PH_ON && jobs == 4 && lookup(id)->retry_routes);
    ticks += 2000;
    session_service_poll();
    assert(last.op == TC_APPLY && jobs == 5);
    reply_to(TC_APPLY, id, 0, 1, 0);
    assert(!lookup(id)->retry_routes && session_count() == 1);
    init();
    session_connect(0);
    id = last.id;
    session_connect(1);
    uint32_t next = last.id;
    assert(id != next && jobs == 3);
    reply_to(TC_OPEN, id, 0, 0, 1);
    assert(!g.held);
    session_retry(id);
    assert(!starts && jobs == 3);
    reply_to(TC_OPEN, next, 0, 0, 0);
    assert(starts == 1 && lookup(next)->owns_tun);
    session_reset_routes();
    session_on_status(next, UP);
    assert(last.op == TC_RESET && last.id == next && session_phase() == PH_OFF);
    init();
    for (int i = 0; i < LOFT_PROFILES; i++) {
        g.prof[i].tun = 0;
        session_connect(i);
        assert(!strcmp(listener, "127.0.0.1:1080"));
        id = session_primary()->id;
        session_disconnect_active();
        session_on_exit(id);
        assert(!session_primary());
    }
    assert(starts == LOFT_PROFILES && !jobs);
    init();
    fail_start = 1;
    open_tun(0);
    assert(session_phase() == PH_ERR && last.op == TC_CLOSE);
    init();
    g.prefs.multi = 1;
    id = open_tun(0);
    session_on_status(id, UP);
    reply_to(TC_APPLY, id, 0, 1, 0);
    assert(lookup(id)->shared && lookup(id)->routed);
    uint32_t rank = lookup(id)->priority;
    next = open_tun(1);
    assert(starts == 2 && lookup(id)->proc && lookup(id)->owns_tun && !lookup(id)->want_spawn);
    assert(last.profile.priority > rank && !strcmp(last.profile.id, "profile-1"));
    assert(!strcmp(listener, "off"));
    session_on_status(next, "STATUS state=on ip=10.5.0.2 gw=10.5.0.1 tun=1 dns=10.5.0.1 msg=");
    assert(last.op == TC_APPLY && last.policy.defroute && last.policy.failover);
    reply_to(TC_APPLY, next, 0, 1, 0);
    assert(session_count() == 2 && lookup(next)->routed && session_primary()->id == id);
    assert(!strcmp(session_socks_label(NULL), "pref.off"));
    assert(!strcmp(session_socks_label(lookup(id)), "127.0.0.1:1080"));
    assert(!strcmp(session_socks_label(lookup(next)), "pref.off"));
    SessionSnapshot both;
    session_snapshot(&both);
    assert(both.tun == 1 && both.priority[0] == rank && both.priority[1] > rank);
    session_on_exit(id);
    assert(last.op == TC_CLOSE && last.id == id && lookup(next)->shared && lookup(next)->routed);
    assert(starts == 2 && lookup(next)->id == next && !lookup(next)->want_spawn);
    assert(!strcmp(listener, lookup(next)->socks) && session_primary()->id == next && g.active == 1);
    assert(!strcmp(session_socks_label(session_primary()), "127.0.0.1:1080"));
    assert(!strcmp(session_socks_label(lookup(id)), "pref.off"));
    puts("SOCKS5 label: disabled TUN listener and shared port handoff OK");
    session_retry(id);
    assert(last.op == TC_OPEN && last.profile.priority == rank && lookup(next)->proc);
    init();
    g.prefs.first_done = g.prefs.multi = 1;
    session_startup(&both);
    assert(jobs == 2 && last.op == TC_OPEN && g.sess[0].owns_tun && g.sess[1].owns_tun);
    assert(g.sess[0].priority == rank && g.sess[1].priority == both.priority[1]);
    reply_to(TC_OPEN, g.sess[0].id, 0, 0, 0);
    reply_to(TC_OPEN, g.sess[1].id, 0, 0, 0);
    assert(starts == 2 && g.sess[0].shared && !g.sess[1].shared);
    id = g.sess[0].id;
    next = g.sess[1].id;
    session_on_status(id, UP);
    reply_to(TC_APPLY, id, 0, 1, 0);
    session_on_status(next, "STATUS state=on ip=10.5.0.2 gw=10.5.0.1 tun=1 dns=10.5.0.1 msg=");
    reply_to(TC_APPLY, next, 0, 1, 0);
    LoftPrefs edited = g.prefs;
    edited.failover = 0;
    assert(!session_edit_routing(&edited, NULL) && last.policy.edit && !last.policy.failover);
    session_disconnect_slot(0);
    assert(!session_edit_pending() && last.id == next && last.op == TC_APPLY);
    assert(last.policy.edit && last.policy.failover && lookup(next)->restoring);
    reply_to(TC_APPLY, next, 0, 1, 0);
    assert(!lookup(next)->restoring && starts == 2);
    reply_to(TC_STATUS, 0, 0, 0, 1);
    assert(g.held);
    init();
    id = open_tun(0);
    ticks = 90001;
    session_service_poll();
    assert(last.op == TC_CLOSE && session_phase() == PH_ERR);
    session_on_exit(id);
    session_retry(id);
    assert(starts == 1 && last.op == TC_OPEN && last.id != id);
    reply_to(TC_OPEN, last.id, 0, 0, 0);
    assert(starts == 2);
    init();
    id = open_tun(0);
    session_on_status(id, UP);
    reply_to(TC_APPLY, id, 0, 1, 0);
    session_service_poll();
    assert(last.op == TC_CHECK);
    reply_to(TC_CHECK, id, 1, 0, 1);
    session_on_exit(id);
    assert(last.op == TC_CLOSE && g.held);
    session_retry(id);
    assert(last.op == TC_OPEN && last.id != id);
    reply_to(TC_CHECK, id, 0, 1, 0);
    assert(g.held);
    /* A temporary DNS failure during recovery must not stop all retries. */
    for (int retry = 1; retry <= 8; retry++) {
        id = last.id;
        SvcJob failed = {.request = last, .retryable = 1};
        failed.reply.error = 1;
        session_service_done(&failed);
        session_retry(id);
        if (retry < 8) assert(last.op == TC_OPEN && last.id != id);
        else assert(last.id == id && lookup(id)->phase == PH_ERR && !lookup(id)->want_tun);
    }
    init();
    g.prefs.multi = 1;
    for (int i = 0; i < LOFT_SESS; i++) {
        g.prof[i].tun = 0;
        session_connect(i);
        if (i) assert(session_phase() == PH_ON && session_primary()->phase == PH_ON);
        session_on_status(g.sess[i].id, "STATUS state=on tun=0 msg=");
    }
    assert(session_count() == 8 && session_primary()->profile == 7);
    id = g.sess[7].id;
    session_connect(7);
    assert(g.sess[7].id == id && !g.sess[7].want_spawn);
    session_disconnect_active();
    assert(g.sess[7].user_stop && session_count() == 7);
    for (int i = 0; i < 7; i++) assert(!g.sess[i].user_stop);
    session_disconnect_all();
    assert(!session_primary() && session_count() == 0);

    init();
    id = open_tun(0);
    session_on_status(id, UP);
    reply_to(TC_APPLY, id, 0, 1, 0);
    LoftRoutes candidate;
    loft_routes_default(&candidate);
    strcpy(candidate.sets[0].zone, "global");
    candidate.ns = 1;
    strcpy(candidate.sets[0].cidr, "10.0.0.0/33");
    g.prefs.split = 1;
    assert(!session_can_apply(&g.prefs, &candidate));
    assert(session_phase() == PH_ON && jobs == 2);
    strcpy(candidate.sets[0].cidr, "10.0.0.0/8");
    assert(session_can_apply(&g.prefs, &candidate));
    /* Resetting a held route must not close independent SOCKS sessions. */
    init();
    g.prefs.multi = 1;
    g.prefs.hold = 1;
    g.prof[1].tun = 0;
    id = open_tun(0);
    session_connect(1);
    uint32_t socks_id = session_for(1)->id;
    session_on_status(socks_id, "STATUS state=on tun=0 msg=");
    session_reset_routes();
    assert(last.op == TC_RESET && last.id == id && !g.prefs.hold);
    assert(session_count() == 1 && session_primary()->id == socks_id && session_phase() == PH_ON);
    puts("sessions: readiness, delayed ACK, coalescing, DNS, rapid switch, reset, all profiles, failover OK");
    return 0;
}
