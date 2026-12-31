#ifndef LOFT_NETWORK_H
#define LOFT_NETWORK_H
#include "tunnel.h"
int network_init(unsigned slot, NET_LUID luid, NET_IFINDEX index, HANDLE service_stop,
                 HANDLE stop, HANDLE owner, void (*log)(const char *));
int network_prepare(unsigned slot, const TunnelConfig *endpoints);
int network_apply(unsigned slot, const TunnelConfig *cfg, int primary);
int network_refresh(unsigned slot, int rebound);
int network_clear(unsigned slot);
const char *network_report(unsigned slot);
void network_report_clear(unsigned slot);
#endif
