/* IPv4 settings for one Wintun adapter, serialized by the service. */
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <iphlpapi.h>
#include <stdio.h>
#include "network.h"

static struct {
    NET_LUID luid;
    NET_IFINDEX index;
    TunnelState state;
    TunnelConfig applied;
    RouteKey gateway;
    DWORD initial_mtu, initial_metric, old_type, old_size;
    BOOLEAN initial_auto;
    BYTE old_dns[2048];
    int saved, had_dns;
    WCHAR key[300];
} net;

static RouteKey gateway(void) {
    PMIB_IPFORWARD_TABLE2 tab = NULL;
    RouteKey gw = {0};
    uint64_t best = UINT64_MAX;
    if (GetIpForwardTable2(AF_INET, &tab) != NO_ERROR) return gw;
    for (ULONG i = 0; i < tab->NumEntries; i++) {
        const MIB_IPFORWARD_ROW2 *r = &tab->Table[i];
        if (r->DestinationPrefix.PrefixLength || r->InterfaceLuid.Value == net.luid.Value) continue;
        MIB_IPINTERFACE_ROW ir;
        InitializeIpInterfaceEntry(&ir);
        ir.InterfaceLuid = r->InterfaceLuid;
        ir.Family = AF_INET;
        if (GetIpInterfaceEntry(&ir) || !ir.Connected) continue;
        uint64_t cost = (uint64_t)ir.Metric + r->Metric;
        if (cost < best) {
            best = cost;
            gw.index = r->InterfaceIndex;
            gw.hop = ntohl(r->NextHop.Ipv4.sin_addr.s_addr);
        }
    }
    FreeMibTable(tab);
    return gw;
}

static int route_change(const RouteKey *key, int add) {
    MIB_IPFORWARD_ROW2 row;
    InitializeIpForwardEntry(&row);
    if (key->route.via == TC_VIA) row.InterfaceLuid = net.luid;
    else row.InterfaceIndex = key->index;
    row.DestinationPrefix.Prefix.si_family = AF_INET;
    row.DestinationPrefix.Prefix.Ipv4.sin_addr.s_addr = htonl(key->route.ip);
    row.DestinationPrefix.PrefixLength = (UINT8)key->route.prefix;
    row.NextHop.si_family = AF_INET;
    row.NextHop.Ipv4.sin_addr.s_addr = htonl(key->hop);
    row.Metric = 0;
    row.Protocol = MIB_IPPROTO_NETMGMT;
    row.ValidLifetime = row.PreferredLifetime = 0xffffffff;
    DWORD e = add ? CreateIpForwardEntry2(&row) : DeleteIpForwardEntry2(&row);
    if (add && e == ERROR_OBJECT_ALREADY_EXISTS) return 2;
    if (!add && (e == ERROR_NOT_FOUND || e == ERROR_FILE_NOT_FOUND)) return 1;
    if (e) SetLastError(e);
    return !e;
}

static int add(const RouteKey *key) { return route_change(key, 1); }
static int remove_route(const RouteKey *key) { return route_change(key, 0); }

static void unicast(MIB_UNICASTIPADDRESS_ROW *row, uint32_t ip) {
    InitializeUnicastIpAddressEntry(row);
    row->Address.si_family = AF_INET;
    row->Address.Ipv4.sin_addr.s_addr = htonl(ip);
    row->InterfaceLuid = net.luid;
    row->InterfaceIndex = net.index;
    row->OnLinkPrefixLength = 32;
    row->PrefixOrigin = IpPrefixOriginManual;
    row->SuffixOrigin = IpSuffixOriginManual;
    row->ValidLifetime = row->PreferredLifetime = 0xffffffff;
    row->DadState = IpDadStatePreferred;
    row->SkipAsSource = FALSE;
}

static int address(uint32_t old_ip, uint32_t ip) {
    MIB_UNICASTIPADDRESS_ROW before, next;
    if (ip) {
        unicast(&next, ip);
        DWORD e = CreateUnicastIpAddressEntry(&next);
        if (e) { SetLastError(e); return 0; }
    }
    if (old_ip) {
        unicast(&before, old_ip);
        DWORD e = DeleteUnicastIpAddressEntry(&before);
        if (e && e != ERROR_NOT_FOUND) {
            if (ip) DeleteUnicastIpAddressEntry(&next);
            SetLastError(e);
            return 0;
        }
    }
    return 1;
}

static int mtu(uint32_t value) {
    MIB_IPINTERFACE_ROW ir;
    InitializeIpInterfaceEntry(&ir);
    ir.Family = AF_INET;
    ir.InterfaceLuid = net.luid;
    DWORD e = GetIpInterfaceEntry(&ir);
    if (!e) {
        if (!net.initial_mtu) {
            net.initial_mtu = ir.NlMtu;
            net.initial_metric = ir.Metric;
            net.initial_auto = ir.UseAutomaticMetric;
        }
        ir.NlMtu = value ? value : net.initial_mtu;
        ir.SitePrefixLength = 0;
        ir.UseAutomaticMetric = value ? FALSE : net.initial_auto;
        ir.Metric = value ? 1 : net.initial_metric;
        e = SetIpInterfaceEntry(&ir);
    }
    if (e) SetLastError(e);
    return !e;
}

/* dns_flush clears the Windows DNS cache and tells the TCP/IP stack that the
   adapter settings changed, so a new NameServer takes effect without a reboot.
   Both functions are looked up at run time; a missing one is skipped. */
static void dns_flush(void) {
    HMODULE dns = LoadLibraryW(L"dnsapi.dll");
    HMODULE dhcp = LoadLibraryW(L"dhcpcsvc.dll");
    if (dns) {
        BOOL(WINAPI * fn)(void) = (BOOL(WINAPI *)(void))(void *)GetProcAddress(dns, "DnsFlushResolverCache");
        if (fn) fn();
        FreeLibrary(dns);
    }
    if (dhcp) {
        DWORD(WINAPI * fn)(LPCWSTR, LPCWSTR, BOOL, DWORD, DWORD, DWORD, int) =
            (DWORD(WINAPI *)(LPCWSTR, LPCWSTR, BOOL, DWORD, DWORD, DWORD, int))(void *)GetProcAddress(dhcp, "DhcpNotifyConfigChange");
        if (fn) fn(NULL, NULL, FALSE, 0, 0, 0, 0);
        FreeLibrary(dhcp);
    }
}

/* guid_key builds the registry path that holds the TCP/IP settings of the adapter
   with GUID g (under HKLM). */
static void guid_key(const GUID *g, WCHAR *dst, int n) {
    _snwprintf(dst, (size_t)n,
               L"SYSTEM\\CurrentControlSet\\Services\\Tcpip\\Parameters\\Interfaces\\{%08lX-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
               g->Data1, (unsigned)g->Data2, (unsigned)g->Data3, (unsigned)g->Data4[0], (unsigned)g->Data4[1],
               (unsigned)g->Data4[2], (unsigned)g->Data4[3], (unsigned)g->Data4[4], (unsigned)g->Data4[5],
               (unsigned)g->Data4[6], (unsigned)g->Data4[7]);
    dst[n - 1] = 0;
}

/* Distinguish an absent value from an empty string on restore. */
static int dns(const char *servers) {
    HKEY key;
    WCHAR value[TC_DNS];
    if (!*servers && !net.saved) return 1;
    LONG e = RegOpenKeyExW(HKEY_LOCAL_MACHINE, net.key, 0, KEY_QUERY_VALUE | KEY_SET_VALUE, &key);
    if (e) { SetLastError(e); return 0; }
    if (!net.saved) {
        net.old_size = sizeof net.old_dns;
        e = RegQueryValueExW(key, L"NameServer", NULL, &net.old_type, net.old_dns, &net.old_size);
        net.had_dns = e == ERROR_SUCCESS;
        if (e == ERROR_FILE_NOT_FOUND) e = ERROR_SUCCESS;
        net.saved = !e;
    }
    if (!e && *servers) {
        int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, servers, -1, value, TC_DNS);
        e = n ? RegSetValueExW(key, L"NameServer", 0, REG_SZ, (BYTE *)value, n * sizeof(WCHAR)) : ERROR_INVALID_DATA;
    } else if (!e) {
        e = net.had_dns ? RegSetValueExW(key, L"NameServer", 0, net.old_type, net.old_dns, net.old_size)
                        : RegDeleteValueW(key, L"NameServer");
        if (!net.had_dns && e == ERROR_FILE_NOT_FOUND) e = ERROR_SUCCESS;
        if (!e) net.saved = 0;
    }
    RegCloseKey(key);
    if (e) { SetLastError(e); return 0; }
    dns_flush();
    return 1;
}

static const TunnelOps ops = {add, remove_route, address, mtu, dns};

int network_init(NET_LUID luid, NET_IFINDEX index) {
    GUID id;
    if (ConvertInterfaceLuidToGuid(&luid, &id)) return 0;
    memset(&net, 0, sizeof net);
    net.luid = luid;
    net.index = index;
    guid_key(&id, net.key, 300);
    return 1;
}

static int configure(const TunnelConfig *cfg, RouteKey gw) {
    int result = tc_apply(&net.state, cfg, &gw, &ops);
    if (result == 1) {
        net.applied = *cfg;
        net.gateway = gw;
    }
    return result;
}

int network_apply(const TunnelConfig *cfg) { return configure(cfg, gateway()); }

int network_refresh(void) {
    RouteKey gw = gateway();
    if (!memcmp(&net.gateway, &gw, sizeof gw)) return 1;
    return configure(&net.applied, gw) == 1;
}

int network_clear(void) {
    return tc_clear(&net.state, &ops);
}
