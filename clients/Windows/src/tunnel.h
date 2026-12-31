/* Fixed-width control messages shared by the Windows GUI and service.
   IPv4 addresses are in host order. Never send pointers or Win32 handles. */
#ifndef LOFT_TUNNEL_H
#define LOFT_TUNNEL_H
#include <stdint.h>
#include "profile.h"
#include "routes.h"

#define TC_MAGIC_V2 0x3254464cU
#define TC_MAGIC 0x3354464cU
#define TC_SLOTS 8
#define TC_ROUTES 512
#define TC_EXCLUDES 64
#define TC_DNS 256
enum { TC_STATUS = 1, TC_OPEN, TC_ENDPOINTS, TC_APPLY, TC_CLOSE, TC_RESET, TC_HOLD, TC_CHECK,
       TC_RENAME, TC_FORGET };
enum { TC_DIRECT, TC_VIA, TC_SERVER };

typedef struct {
    uint32_t ip, prefix, via;
} TunnelRoute;

typedef struct {
    uint32_t ip, mtu, count;
    char dns[TC_DNS];
    TunnelRoute routes[TC_ROUTES];
} TunnelConfig;

/* Shared split rules are distinct from each node's advertised networks.
   An edit updates the group in one operation, including future failover. */
typedef struct {
    uint32_t defroute, failover, edit, count;
    TunnelRoute routes[TC_ROUTES];
} TunnelPolicy;

typedef struct {
    char id[LOFT_ID], name[LOFT_NAME];
    uint32_t priority;
} TunnelProfile;

typedef struct {
    uint32_t magic, op, id, hold, core_pid;
    TunnelConfig config;
    TunnelProfile profile;
    TunnelPolicy policy;
} TunnelRequest;

typedef struct {
    uint32_t magic, error, id, held, active;
    char message[128];
    uint32_t primary, priority;
} TunnelReply;
#define TC_V2_REQUEST offsetof(TunnelRequest, profile)
#define TC_V2_REPLY offsetof(TunnelReply, primary)

typedef struct {
    const TunnelConfig *node, *endpoints;
    uint32_t priority;
    TunnelConfig effective;
    unsigned shadowed;
} TunnelMember;

typedef struct {
    TunnelMember member[TC_SLOTS];
    int primary; /* slot, or -1 when there is no eligible default */
} TunnelGroup;

typedef struct {
    TunnelRoute route;
    uint32_t index, hop, metric;
} RouteKey;

typedef struct {
    RouteKey owned[TC_ROUTES * 2];
    unsigned count;
    uint32_t ip, mtu;
    char dns[TC_DNS];
} TunnelState;

typedef struct {
    /* add returns 1 for a new route, 2 for an existing route, 0 on error. */
    int (*add)(const RouteKey *);
    int (*remove)(const RouteKey *);
    int (*address)(uint32_t old_ip, uint32_t ip);
    int (*mtu)(uint32_t value);
    int (*dns)(const char *servers);
    /* Optional backend checks are also used before cleanup and rollback. */
    int (*exists)(const RouteKey *);
    int (*dns_matches)(const char *);
    int (*select_path)(RouteKey *);
    int (*verify_paths)(const TunnelConfig *);
    int (*address_ready)(uint32_t ip);
} TunnelOps;

/* Parse resolver lists, normalize IPv4 and skip valid IPv6 in mixed lists.
   Returns 1 on success, 0 on invalid input, -1 for IPv6-only lists. */
int tc_dns(char *out, size_t cap, const char *input);
int tc_user_route(TunnelRoute *out, const char *cidr);
int tc_dns_contains(const char *servers, uint32_t ip);
typedef void (*RouteTrace)(void *, const TunnelRoute *, const char *);
int tc_policy(TunnelPolicy *policy, const LoftPrefs *prefs, const LoftRoutes *split, RouteTrace trace, void *ctx);
const char *tc_group(TunnelGroup *group, const TunnelPolicy *policy, uint32_t preferred);
int tc_withdraw_dns(TunnelConfig *stage, const TunnelConfig *previous, const TunnelGroup *next, unsigned slot);
int tc_prepare(TunnelState *state, const TunnelConfig *endpoints, const TunnelOps *ops);
int tunnel_plan(TunnelConfig *cfg, const char *ip, const char *gw, const char *routes,
                const char *dns, int mtu, const LoftPrefs *prefs, const LoftRoutes *split,
                RouteTrace trace, void *ctx);

int tunnel_config(TunnelConfig *cfg, const char *ip, const char *gw, const char *routes,
                  const char *dns, int mtu, const LoftPrefs *prefs, const LoftRoutes *split);
int tc_ipv4(const char *text, uint32_t *ip);
int tc_route(TunnelConfig *cfg, const char *cidr, unsigned via);
int tc_insert(TunnelConfig *cfg, TunnelRoute route);
int tc_valid(const TunnelConfig *cfg);
int tc_owner(uint32_t pid, uint32_t id, uint32_t caller, uint32_t request);
/* 1 committed, 0 rolled back, -1 recovery incomplete. */
int tc_apply(TunnelState *state, const TunnelConfig *cfg, const RouteKey *gateway,
             const TunnelOps *ops);
int tc_clear(TunnelState *state, const TunnelOps *ops);
/* The tunnel interface was removed by the OS. Direct exceptions and the
   DNS backup still need explicit cleanup. */
void tc_interface_removed(TunnelState *state);
#endif
