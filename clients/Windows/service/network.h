#ifndef LOFT_NETWORK_H
#define LOFT_NETWORK_H
#include "tunnel.h"
int network_init(NET_LUID luid, NET_IFINDEX index, DWORD (*wait)(DWORD), void (*log)(const char *));
int network_apply(const TunnelConfig *cfg);
int network_refresh(void);
int network_clear(void);
const char *network_report(void);
void network_report_clear(void);
#endif
