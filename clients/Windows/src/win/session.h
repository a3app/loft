#ifndef LOFT_SESSION_H
#define LOFT_SESSION_H
#include "tunnel.h"
#define LOFT_SESS TC_SLOTS
#define T_RETRY 10
#define T_STATUS 4
/* Session phase. PH_HELD means disconnected while "hold" keeps traffic
   blocked (no internet outside the tunnel). */
enum { PH_OFF = 0, PH_CONNECTING, PH_ON, PH_ERR, PH_HELD };
/* The UI owns each slot. A unique attempt ID accompanies core messages,
   service completions, timers and external-IP lookups. */
typedef struct {
    char node[TC_EXCLUDES * 16], edge[TC_EXCLUDES * 16];
} EndpointIPs;

typedef struct Sess {
    EndpointIPs ips;
    int used, profile, phase, owns_tun;
    /* A saved profile can change while its old core is still connected. */
    char running_name[LOFT_NAME];
    int profile_changed;
    int routed, user_stop, want_spawn, want_tun, tun_wait;
    int configuring, dirty, checking, shared, failed;
    uint32_t id, priority;
    int primary;
    int socks_slot;
    int retry_n;
    int ext_busy, ext_again;
    DWORD started, up_since;
    char socks[80];
    HANDLE proc, control;
    HANDLE job;
    HANDLE rd_thread;
    HANDLE out_r;
    char overlay[64];
    char dns[TC_DNS]; /* advertised, before profile policy */
    char custom_dns[128];
    int use_dns, restoring, restore_group;
    DWORD retry_routes;
    unsigned route_failures;
    char front[24];
    char msg[256];
    char routes[4096], gateway[64];
    int mtu;
    char ext_ip[48];
    long long up, down;
} Sess;

/* service_client.c: commands to the loft service over its control pipe. */
enum { TC_INSTALL = 100, TC_UNINSTALL, TC_UPGRADE };
enum { SVC_UNKNOWN, SVC_ABSENT, SVC_LOCAL, SVC_PORTABLE, SVC_MIGRATE, SVC_LEGACY, SVC_OTHER, SVC_UNAVAILABLE };
static inline int service_managed(int state) {
    return state == SVC_LOCAL || state == SVC_PORTABLE || state == SVC_MIGRATE;
}
typedef struct SvcJob {
    struct SvcJob *next;
    HWND target;
    TunnelRequest request;
    TunnelReply reply;
    char url[LOFT_URL], edge[LOFT_URL];
    EndpointIPs ips;
    char diagnostic[160];
    int missing, stopped, retryable, service_state;
} SvcJob;
int svc_endpoints(TunnelConfig *cfg, SvcJob *job);
int svc_manage_interactive(int action);
int svc_submit(const TunnelRequest *request, const LoftProfile *profile);
void session_service_done(const SvcJob *job);
void session_service_poll(void);
Sess *session_needs_service(void);
void session_service_refresh(void);
void session_upgrade_service(void);
void session_install_service(int from_settings);
void session_remove_service(void);
void session_hold_changed(void);
void session_boot(void);

/* Stable profile IDs, indexed by listener slot. Never copy a Sess (handles,
   transient network state) or LoftProfile into the restart handoff. */
typedef struct {
    char id[LOFT_SESS][LOFT_ID];
    uint8_t tun, shared; /* legacy primary and shared listener slots, one-based */
    uint32_t priority[LOFT_SESS]; /* zero for SOCKS-only */
} SessionSnapshot;
void session_snapshot(SessionSnapshot *out);
void session_startup(const SessionSnapshot *saved);

void session_profile_changed(const LoftProfile *profile, unsigned op);
int session_reconnect(int profile, uint32_t attempt);
void session_connect(int profile);
void session_disconnect_slot(int slot);
void session_disconnect_active(void);
void session_disconnect_all(void);
int session_count(void);
const char *session_socks_label(const Sess *s);
Sess *session_for(int profile);
int session_can_apply(const LoftPrefs *prefs, const LoftRoutes *routes);
void session_reset_routes(void);
void session_on_status(int id, char *line);
void session_on_exit(int id);
void session_retry(int id);
void session_extip(int id, const char *ip);
int session_phase(void);
Sess *session_primary(void);
/* Stage one policy edit for all TUN sessions. NULL on success, otherwise a UI key. */
const char *session_edit_routing(const LoftPrefs *prefs, const LoftRoutes *routes);
int session_edit_pending(void);

int core_socks(Sess *s, const char *address);
int core_start(Sess *s, const char *socks, int with_tun);
#endif
