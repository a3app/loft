#ifndef LOFT_ADAPTER_H
#define LOFT_ADAPTER_H
#include "tunnel.h"

typedef struct {
    GUID guid;
    WCHAR alias[128];
} AdapterIdentity;

int adapter_identity(HANDLE caller, const TunnelProfile *profile, AdapterIdentity *id);
int adapter_rename(NET_LUID luid, const WCHAR *alias);
#endif
