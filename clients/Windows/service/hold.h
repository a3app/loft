#ifndef LOFT_HOLD_H
#define LOFT_HOLD_H
#include "tunnel.h"
/* NULL endpoints blocks direct traffic. During reconnect admit only
   name resolution and packets addressed to the tunnel endpoints. */
typedef struct {
    uint64_t luid;
    const TunnelConfig *routes;      /* active effective config */
    const TunnelConfig *endpoints;   /* permitted while connecting */
} HoldMember;
int hold_group(int hold, const HoldMember *members, unsigned count, int protect_default);
int hold_set(int enabled, const TunnelConfig *endpoints);
int hold_online(int enabled, const TunnelConfig *cfg, uint64_t luid);
int hold_active(void);
#endif
