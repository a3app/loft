#ifndef LOFT_HOLD_H
#define LOFT_HOLD_H
#include "tunnel.h"
/* NULL endpoints blocks direct traffic. During reconnect admit only
   name resolution and packets addressed to the tunnel endpoints. */
int hold_set(int enabled, const TunnelConfig *endpoints);
int hold_online(int enabled, const TunnelConfig *cfg, uint64_t luid);
int hold_active(void);
#endif
