/* Temporary Windows Filtering Platform rules for bootstrap, hold and full TUN.
   The engine owns every filter. Stopping the service removes all filters. */
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <iphlpapi.h>
#include <objbase.h>
#include <fwpmu.h>
#include "hold.h"
#ifndef FWPM_SESSION_FLAG_DYNAMIC
#define FWPM_SESSION_FLAG_DYNAMIC 0x00000001
#endif

/* Windows SDK fwpmu.h identifiers are missing in some MinGW headers. */
static const GUID outbound[] = {
    {0x09e61aea,0xd214,0x46e2,{0x9b,0x21,0xb2,0x6b,0x0b,0x2f,0x28,0xc8}},
    {0xe1735bde,0x013f,0x4655,{0xb3,0x51,0xa4,0x9e,0x15,0x76,0x2d,0xf0}}
};
static const GUID flags = {0x632ce23b,0x5167,0x435c,{0x86,0xd7,0xe9,0x03,0x68,0x4a,0xa8,0x0c}};
static const GUID remote_ip = {0xb235ae9a,0x1d64,0x49b8,{0xa4,0x4c,0x5f,0xf3,0xd9,0x09,0x50,0x45}};
static const GUID remote_port = {0xc35a604d,0xd22b,0x4e1a,{0x91,0xb4,0x68,0xf6,0x74,0xee,0x67,0x4b}};
static const GUID local_if = {0x4cd62a49,0x59c3,0x4969,{0xb7,0xf3,0xbd,0xa5,0xd3,0x28,0x90,0xa4}};
static HANDLE engine;
static int blocking;

int hold_active(void) { return blocking; }

static DWORD rule(HANDLE h, GUID sub, int family, const GUID *field, UINT64 value, UINT32 prefix) {
    FWPM_FILTER0 filter = {0};
    FWPM_FILTER_CONDITION0 condition = {0};
    int block = field == &flags;
    filter.displayData.name = L"Loft VPN hold";
    filter.layerKey = outbound[family];
    filter.subLayerKey = sub;
    filter.weight.type = FWP_UINT8;
    filter.weight.uint8 = block ? 1 : field == &local_if ? 13 : 10;
    filter.action.type = block ? FWP_ACTION_BLOCK : FWP_ACTION_PERMIT;
    filter.numFilterConditions = 1;
    filter.filterCondition = &condition;
    condition.fieldKey = *field;
    condition.matchType = block ? FWP_MATCH_FLAGS_NONE_SET : FWP_MATCH_EQUAL;
    FWP_V4_ADDR_AND_MASK range;
    if (field == &local_if) {
        condition.conditionValue.type = FWP_UINT64;
        condition.conditionValue.uint64 = &value;
    } else if (field == &remote_ip && prefix < 32) {
        range.addr = (UINT32)value;
        range.mask = prefix ? UINT32_MAX << (32 - prefix) : 0;
        condition.conditionValue.type = FWP_V4_ADDR_MASK;
        condition.conditionValue.v4AddrMask = &range;
    } else {
        condition.conditionValue.type = FWP_UINT32;
        condition.conditionValue.uint32 = (UINT32)value;
    }
    return FwpmFilterAdd0(h, &filter, NULL, NULL);
}

/* Permit bootstrap DNS only to configured resolvers. Once a tunnel DNS
   policy is active, block off-adapter port 53 even for direct exemptions. */
static DWORD dns_rule(HANDLE h, GUID sub, const SOCKADDR *addr) {
    int v6 = addr && addr->sa_family == AF_INET6;
    FWPM_FILTER0 filter = {0};
    FWPM_FILTER_CONDITION0 conditions[2] = {0};
    filter.displayData.name = L"Loft DNS";
    filter.layerKey = outbound[v6];
    filter.subLayerKey = sub;
    filter.weight.type = FWP_UINT8;
    filter.weight.uint8 = addr ? 12 : 11;
    filter.action.type = addr ? FWP_ACTION_PERMIT : FWP_ACTION_BLOCK;
    filter.numFilterConditions = 2;
    filter.filterCondition = conditions;
    conditions[0].fieldKey = remote_port;
    conditions[0].matchType = FWP_MATCH_EQUAL;
    conditions[0].conditionValue.type = FWP_UINT16;
    conditions[0].conditionValue.uint16 = 53;
    conditions[1].fieldKey = addr ? remote_ip : flags;
    conditions[1].matchType = addr ? FWP_MATCH_EQUAL : FWP_MATCH_FLAGS_NONE_SET;
    FWP_BYTE_ARRAY16 ip;
    if (v6) {
        memcpy(ip.byteArray16, &((const SOCKADDR_IN6 *)addr)->sin6_addr, 16);
        conditions[1].conditionValue.type = FWP_BYTE_ARRAY16_TYPE;
        conditions[1].conditionValue.byteArray16 = &ip;
    } else {
        conditions[1].conditionValue.type = FWP_UINT32;
        conditions[1].conditionValue.uint32 = addr ?
            ntohl(((const SOCKADDR_IN *)addr)->sin_addr.s_addr) : FWP_CONDITION_FLAG_IS_LOOPBACK;
    }
    return FwpmFilterAdd0(h, &filter, NULL, NULL);
}

static DWORD system_dns(HANDLE h, GUID sub, const HoldMember *members, unsigned count) {
    ULONG bytes = 16384;
    DWORD e = ERROR_BUFFER_OVERFLOW;
    IP_ADAPTER_ADDRESSES *all = NULL;
    for (int i = 0; i < 3 && e == ERROR_BUFFER_OVERFLOW; i++) {
        free(all);
        all = malloc(bytes);
        if (!all) return ERROR_OUTOFMEMORY;
        e = GetAdaptersAddresses(AF_UNSPEC, GAA_FLAG_SKIP_ANYCAST | GAA_FLAG_SKIP_MULTICAST |
                                 GAA_FLAG_SKIP_UNICAST, NULL, all, &bytes);
    }
    if (!e) for (IP_ADAPTER_ADDRESSES *a = all; a && !e; a = a->Next) {
        if (a->OperStatus != IfOperStatusUp) continue;
        unsigned i = 0;
        while (i < count && members[i].luid != a->Luid.Value) i++;
        if (i != count) continue;
        for (IP_ADAPTER_DNS_SERVER_ADDRESS *d = a->FirstDnsServerAddress; d && !e; d = d->Next) {
            SOCKADDR *ip = d->Address.lpSockaddr;
            if (ip && (ip->sa_family == AF_INET || ip->sa_family == AF_INET6))
                e = dns_rule(h, sub, ip);
        }
    }
    free(all);
    return e == ERROR_NO_DATA ? ERROR_SUCCESS : e;
}

/* Replace all interfaces in a single WFP transaction. An independent
   blocking sublayer per tunnel would also block the other tunnels. */
int hold_group(int hold, const HoldMember *members, unsigned count, int protect_default) {
    int full = 0, dns = 0, live = 0, bootstrap = 0;
    for (unsigned i = 0; i < count; i++) {
        const TunnelConfig *cfg = members[i].routes;
        if (!cfg) { bootstrap |= members[i].endpoints != NULL; continue; }
        live++;
        dns |= !!cfg->dns[0];
        for (unsigned j = 0; j < cfg->count; j++)
            if (!cfg->routes[j].prefix && cfg->routes[j].via == TC_VIA) full = 1;
    }
    int enabled = full || (hold && (!live || protect_default));
    HANDLE next = NULL;
    DWORD e = 0;
    if (enabled) {
        FWPM_SESSION0 session = {0};
        FWPM_SUBLAYER0 sub = {0};
        session.flags = FWPM_SESSION_FLAG_DYNAMIC;
        session.txnWaitTimeoutInMSec = 3000;
        sub.displayData.name = L"Loft VPN hold";
        sub.weight = 0x100;
        if (FAILED(CoCreateGuid(&sub.subLayerKey))) return 0;
        e = FwpmEngineOpen0(NULL, RPC_C_AUTHN_WINNT, NULL, &session, &next);
        if (!e) e = FwpmTransactionBegin0(next, 0);
        if (!e) e = FwpmSubLayerAdd0(next, &sub, NULL);
        /* Full IPv4 tunnels cannot carry IPv6. Keep IPv6 local while up,
           independently of the disconnect policy. Split mode stays open. */
        for (int i = hold ? 0 : 1; !e && i < 2; i++)
            e = rule(next, sub.subLayerKey, i, &flags, FWP_CONDITION_FLAG_IS_LOOPBACK, 0);
        if (!e && !dns && (live || bootstrap)) e = system_dns(next, sub.subLayerKey, members, count);
        if (!e && dns) e = dns_rule(next, sub.subLayerKey, NULL);
        for (unsigned i = 0; !e && i < count; i++) {
            const TunnelConfig *cfg = members[i].routes;
            if (cfg && members[i].luid)
                e = rule(next, sub.subLayerKey, 0, &local_if, members[i].luid, 0);
            if (!cfg) cfg = members[i].endpoints;
            if (!hold || !cfg) continue;
            for (unsigned j = 0; !e && j < cfg->count; j++) {
                const TunnelRoute *r = &cfg->routes[j];
                if (r->via != TC_VIA && r->prefix)
                    e = rule(next, sub.subLayerKey, 0, &remote_ip, r->ip, r->prefix);
            }
        }
        if (!e) e = FwpmTransactionCommit0(next);
        if (e && next) FwpmTransactionAbort0(next);
    }
    /* Commit a replacement before retiring the previous rules. */
    if (!e && engine) e = FwpmEngineClose0(engine);
    if (e) {
        if (next) FwpmEngineClose0(next);
        SetLastError(e);
        return 0;
    }
    engine = next;
    blocking = enabled && !full;
    return 1;
}

int hold_set(int enabled, const TunnelConfig *endpoints) {
    HoldMember member = {0, NULL, endpoints};
    return hold_group(enabled, &member, 1, 0);
}

int hold_online(int enabled, const TunnelConfig *cfg, uint64_t luid) {
    HoldMember member = {luid, cfg, NULL};
    return hold_group(enabled, &member, 1, 0);
}
