/* Per-adapter IPv4 state. All entry points run under the service tunnel lock. */
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <iphlpapi.h>
#include <objbase.h>
#include <stdio.h>
#include "network.h"
#include "readiness.h"

typedef struct {
    Readiness address, routes;
    const char *initial, *dad;
    int connected, skip;
    DWORD error, first_route_error;
    ULONG via, first_via;
    char resolver[16];
} PathChecks;

static const WCHAR interfaces_key[] = L"SYSTEM\\CurrentControlSet\\Services\\Tcpip\\Parameters\\Interfaces\\";

typedef struct {
    NET_LUID luid;
    NET_IFINDEX index;
    TunnelState state;
    TunnelConfig applied;
    PMIB_IPFORWARD_TABLE2 table;
    PMIB_IPINTERFACE_TABLE interfaces;
    HANDLE route_watch, interface_watch;
    GUID guid;
    DWORD checked, error, notify_error, flush_error;
    int modern;
    unsigned added, removed, borrowed, dns_writes;
    int paths_dirty;
    const char *stage;
    char report[128];
    PathChecks checks;
    HANDLE waits[3];
    volatile LONG changed;
    DWORD metric;
    void (*log)(const char *);
    DWORD initial_mtu, initial_metric, old_type, old_size;
    BOOLEAN initial_auto;
    WCHAR old_dns[1024];
    int saved, had_dns;
    WCHAR adapter[39], key[ARRAYSIZE(interfaces_key) + 38];
} Network;
static Network networks[TC_SLOTS];
/* The portable TunnelOps callbacks run synchronously. Never use this
   selection in packet workers or in IP Helper notification callbacks. */
static Network *selected;
#define net (*selected)

/* Never enter the service lock from an IP Helper callback. Notifications
   only invalidate the snapshot. The serialized watchdog reconciles it. */
static void CALLBACK route_changed(PVOID ctx, PMIB_IPFORWARD_ROW2 row, MIB_NOTIFICATION_TYPE type) {
    (void)row; (void)type;
    InterlockedExchange(&((Network *)ctx)->changed, 1);
}
static void CALLBACK interface_changed(PVOID ctx, PMIB_IPINTERFACE_ROW row, MIB_NOTIFICATION_TYPE type) {
    (void)row; (void)type;
    InterlockedExchange(&((Network *)ctx)->changed, 1);
}

static int fail(const char *stage, DWORD e) {
    if (!net.error) {
        net.error = e ? e : ERROR_INVALID_DATA;
        net.stage = stage;
    }
    SetLastError(net.error);
    return 0;
}

static int same_row(const MIB_IPFORWARD_ROW2 *r, const RouteKey *k) {
    return r->DestinationPrefix.PrefixLength == k->route.prefix &&
           ntohl(r->DestinationPrefix.Prefix.Ipv4.sin_addr.s_addr) == k->route.ip &&
           ntohl(r->NextHop.Ipv4.sin_addr.s_addr) == k->hop &&
           (k->route.via == TC_VIA ? r->InterfaceLuid.Value == net.luid.Value : r->InterfaceIndex == k->index);
}

static int exists(const RouteKey *key) {
    for (ULONG i = 0; i < net.table->NumEntries; i++) {
        const MIB_IPFORWARD_ROW2 *r = &net.table->Table[i];
        if (same_row(r, key) && r->Protocol == MIB_IPPROTO_NETMGMT && !r->Metric) return 1;
    }
    return 0;
}

static int owned(const MIB_IPFORWARD_ROW2 *r) {
    if (r->Metric || r->Protocol != MIB_IPPROTO_NETMGMT) return 0;
    for (unsigned j = 0; j < TC_SLOTS; j++) {
        const TunnelState *s = &networks[j].state;
        for (unsigned i = 0; i < s->count; i++)
            if (s->owned[i].route.via != TC_VIA && same_row(r, &s->owned[i])) return 1;
    }
    return 0;
}

static int loft_interface(NET_LUID luid) {
    for (unsigned i = 0; i < TC_SLOTS; i++)
        if (networks[i].index && networks[i].luid.Value == luid.Value) return 1;
    return 0;
}

/* Find the most specific non-Loft route covering the whole requested
   network. In particular an on-link LAN host must not go via the WAN router.
   An endpoint may not recurse into another tunnel by default. */
static int select_path(RouteKey *path) {
    int longest = -1;
    uint64_t best = UINT64_MAX;
    for (ULONG i = 0; i < net.table->NumEntries; i++) {
        const MIB_IPFORWARD_ROW2 *r = &net.table->Table[i];
        int bits = r->DestinationPrefix.PrefixLength;
        if (bits < longest || bits > (int)path->route.prefix || loft_interface(r->InterfaceLuid) ||
            r->Loopback || !r->ValidLifetime) continue;
        ULONG type = r->InterfaceLuid.Info.IfType;
        if (type == IF_TYPE_SOFTWARE_LOOPBACK || (type == IF_TYPE_TUNNEL && path->route.via == TC_SERVER)) continue;
        uint32_t mask = bits ? UINT32_MAX << (32 - bits) : 0;
        if ((path->route.ip & mask) != ntohl(r->DestinationPrefix.Prefix.Ipv4.sin_addr.s_addr) || owned(r)) continue;
        for (ULONG j = 0; j < net.interfaces->NumEntries; j++) {
            const MIB_IPINTERFACE_ROW *ir = &net.interfaces->Table[j];
            if (r->InterfaceIndex != ir->InterfaceIndex || !ir->Connected) continue;
            uint64_t cost = (uint64_t)ir->Metric + r->Metric;
            if (bits > longest || cost < best) {
                longest = bits;
                best = cost;
                path->index = r->InterfaceIndex;
                path->hop = ntohl(r->NextHop.Ipv4.sin_addr.s_addr);
            }
            break;
        }
    }
    return path->index ? 1 : fail("uplink", ERROR_NETWORK_UNREACHABLE);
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
    /* A direct exception (especially a common server) is a physical
       row shared by multiple ledgers. Borrowed OS rows never enter them. */
    int shared = 0;
    if (key->route.via != TC_VIA) {
        for (unsigned j = 0; j < TC_SLOTS && !shared; j++) {
            const TunnelState *s = &networks[j].state;
            if (selected == &networks[j]) continue;
            for (unsigned i = 0; i < s->count; i++)
                if (!memcmp(key, &s->owned[i], sizeof *key)) { shared = 1; break; }
        }
    }
    if (shared && !add) return 1;
    DWORD e = add ? CreateIpForwardEntry2(&row) : DeleteIpForwardEntry2(&row);
    if (shared && e == ERROR_OBJECT_ALREADY_EXISTS && exists(key)) return 1;
    if (add && e == ERROR_OBJECT_ALREADY_EXISTS) { net.borrowed++; return 2; }
    if (!add && (e == ERROR_NOT_FOUND || e == ERROR_FILE_NOT_FOUND)) return 1;
    if (e) return fail(add ? "route-add" : "route-delete", e);
    net.paths_dirty = 1;
    if (add) net.added++;
    else net.removed++;
    return 1;
}

static int add(const RouteKey *key) { return route_change(key, 1); }
static int remove_route(const RouteKey *key) { return route_change(key, 0); }

/* Windows 7 can keep using a cached physical path despite a new Wintun
   route. Flush once per changed batch, including rollback and teardown. */
static int flush_paths(void) {
    if (!net.paths_dirty) return 1;
    DWORD e = FlushIpPathTable(AF_INET);
    if (e) return fail("path-cache", e);
    net.paths_dirty = 0;
    return 1;
}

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
        if (e) return fail("address-add", e);
    }
    if (old_ip) {
        unicast(&before, old_ip);
        DWORD e = DeleteUnicastIpAddressEntry(&before);
        if (e && e != ERROR_NOT_FOUND && e != ERROR_FILE_NOT_FOUND) {
            /* A PnP rebind can remove the row between the snapshot and
               deletion. Only accept a confirmed absence, never an access
               error or a failed query. */
            if (!ip) {
                DWORD status = GetUnicastIpAddressEntry(&before);
                if (status == ERROR_NOT_FOUND || status == ERROR_FILE_NOT_FOUND) return 1;
            }
            if (ip) DeleteUnicastIpAddressEntry(&next);
            return fail("address-delete", e);
        }
    }
    return 1;
}

static uint32_t clock_ms(void) { return GetTickCount(); }

static int wait_ms(uint32_t ms) {
    DWORD result = WaitForMultipleObjects(3, net.waits, FALSE, ms);
    return result == WAIT_TIMEOUT || fail("cancel", result == WAIT_FAILED ? GetLastError() : ERROR_OPERATION_ABORTED);
}

static int pending(DWORD e) {
    net.checks.error = e;
    switch (e) {
    case ERROR_NOT_FOUND:
    case ERROR_FILE_NOT_FOUND:
    case ERROR_NOT_READY:
    case ERROR_HOST_UNREACHABLE:
    case ERROR_NETWORK_UNREACHABLE:
        return PROBE_PENDING;
    default:
        return PROBE_FAILED;
    }
}

/* CreateUnicastIpAddressEntry can succeed before Windows finishes DAD.
   Query a fresh row: the state passed to Create is not evidence of readiness. */
static int probe_address(const void *arg) {
    PathChecks *c = &net.checks;
    MIB_UNICASTIPADDRESS_ROW row = {0};
    row.InterfaceLuid = net.luid;
    row.Address.si_family = AF_INET;
    row.Address.Ipv4.sin_addr.s_addr = htonl(*(const uint32_t *)arg);
    DWORD e = GetUnicastIpAddressEntry(&row);
    c->dad = "unknown";
    c->skip = c->connected = -1;
    if (!e) {
        c->skip = row.SkipAsSource;
        switch (row.DadState) {
        case IpDadStatePreferred: c->dad = "preferred"; break;
        case IpDadStateTentative: c->dad = "tentative"; break;
        case IpDadStateDuplicate: c->dad = "duplicate"; e = ERROR_DUP_NAME; break;
        case IpDadStateDeprecated: c->dad = "deprecated"; e = ERROR_INVALID_ADDRESS; break;
        default: c->dad = "invalid"; e = ERROR_INVALID_ADDRESS; break;
        }
    }
    if (!c->initial) c->initial = c->dad;
    if (e) return pending(e);
    MIB_IPINTERFACE_ROW ir;
    InitializeIpInterfaceEntry(&ir);
    ir.Family = AF_INET;
    ir.InterfaceLuid = net.luid;
    e = GetIpInterfaceEntry(&ir);
    if (e) return pending(e);
    c->connected = ir.Connected;
    if (!ir.Connected || row.SkipAsSource || row.DadState != IpDadStatePreferred)
        return pending(ERROR_NOT_READY);
    c->error = 0;
    return PROBE_READY;
}

static int address_ready(uint32_t ip) {
    Readiness *r = &net.checks.address;
    if (await_ready(r, 5000, clock_ms, wait_ms, probe_address, &ip)) return 1;
    return fail("address-ready", r->expired ? ERROR_TIMEOUT : net.checks.error);
}

static int mtu(uint32_t value) {
    MIB_IPINTERFACE_ROW ir;
    InitializeIpInterfaceEntry(&ir);
    ir.Family = AF_INET;
    ir.InterfaceLuid = net.luid;
    DWORD e = GetIpInterfaceEntry(&ir);
    if (!value && (e == ERROR_NOT_FOUND || e == ERROR_FILE_NOT_FOUND)) return 1;
    if (!e) {
        if (!net.initial_mtu) {
            net.initial_mtu = ir.NlMtu;
            net.initial_metric = ir.Metric;
            net.initial_auto = ir.UseAutomaticMetric;
        }
        ir.NlMtu = value ? value : net.initial_mtu;
        ir.SitePrefixLength = 0;
        ir.UseAutomaticMetric = value ? FALSE : net.initial_auto;
        ir.Metric = value ? net.metric : net.initial_metric;
        e = SetIpInterfaceEntry(&ir);
    }
    return !e || fail("mtu", e);
}

/* On the registry path, notify only the interface whose NameServer
   changed. NULL denotes the local machine in the first parameter. The
   second parameter must be the adapter's braced GUID, even for DNS only.
   Leave both the lease and the DHCP mode unchanged. */
static DWORD dns_notify(WCHAR *adapter) {
    typedef DWORD (WINAPI *Notify)(LPWSTR, LPWSTR, BOOL, DWORD, DWORD, DWORD, int);
    HMODULE dhcp = LoadLibraryW(L"dhcpcsvc.dll");
    if (!dhcp) return GetLastError();
    Notify fn = (Notify)(void *)GetProcAddress(dhcp, "DhcpNotifyConfigChange");
    DWORD e = fn ? fn(NULL, adapter, FALSE, 0, 0, 0, 0) : ERROR_PROC_NOT_FOUND;
    FreeLibrary(dhcp);
    return e;
}

static DWORD dns_flush(void) {
    typedef BOOL (WINAPI *Flush)(void);
    HMODULE dns = LoadLibraryW(L"dnsapi.dll");
    if (!dns) return GetLastError();
    Flush fn = (Flush)(void *)GetProcAddress(dns, "DnsFlushResolverCache");
    DWORD e = !fn ? ERROR_PROC_NOT_FOUND : fn() ? ERROR_SUCCESS : ERROR_GEN_FAILURE;
    FreeLibrary(dns);
    return e;
}

/* Win7 SDKs lack DNS_INTERFACE_SETTINGS. Keep the v1 ABI and load the
   Windows 10 API dynamically to avoid an import on older systems. */
typedef struct {
    ULONG version;
    ULONG64 flags;
    PWSTR domain, servers, search;
    ULONG registration, register_name, llmnr, query_name;
    PWSTR profile_servers;
} DnsSettings;
typedef DWORD (WINAPI *SetDns)(GUID, const DnsSettings *);

static int dns_matches(const char *servers) {
    WCHAR value[TC_DNS] = {0};
    DWORD size = sizeof value;
    char raw[TC_DNS], normalized[TC_DNS];
    if (RegGetValueW(HKEY_LOCAL_MACHINE, net.key, L"NameServer", RRF_RT_REG_SZ,
                     NULL, value, &size) != ERROR_SUCCESS) return 0;
    return WideCharToMultiByte(CP_UTF8, 0, value, -1, raw, sizeof raw, NULL, NULL) &&
           tc_dns(normalized, sizeof normalized, raw) == 1 && !strcmp(normalized, servers);
}

static int dns(const char *servers) {
    HKEY key;
    WCHAR value[TC_DNS] = {0};
    if (!*servers && !net.saved) return 1;
    LONG e = RegOpenKeyExW(HKEY_LOCAL_MACHINE, net.key, 0, KEY_QUERY_VALUE | KEY_SET_VALUE, &key);
    if (!*servers && (e == ERROR_FILE_NOT_FOUND || e == ERROR_PATH_NOT_FOUND)) {
        /* Windows already removed this interface's entire registry key. */
        net.saved = 0;
        return 1;
    }
    if (e) return fail("dns-open", e);
    if (!net.saved) {
        net.old_size = sizeof net.old_dns;
        e = RegQueryValueExW(key, L"NameServer", NULL, &net.old_type, (BYTE *)net.old_dns, &net.old_size);
        net.had_dns = e == ERROR_SUCCESS;
        if (e == ERROR_FILE_NOT_FOUND) e = ERROR_SUCCESS;
        if (!e && net.had_dns && (net.old_type != REG_SZ || net.old_size < sizeof(WCHAR) ||
            net.old_size % sizeof(WCHAR) || net.old_dns[net.old_size / sizeof(WCHAR) - 1]))
            e = ERROR_INVALID_DATA;
        net.saved = !e;
    }
    SetDns set = NULL;
#ifndef LOFT_TEST_REGISTRY_DNS
    set = (SetDns)(void *)GetProcAddress(GetModuleHandleW(L"iphlpapi.dll"), "SetInterfaceDnsSettings");
#endif
    int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, servers, -1, value, TC_DNS);
    if (!n) e = ERROR_INVALID_DATA;
    if (!set) net.modern = 0;
    if (!e && set) {
        DnsSettings settings = {0};
        settings.version = 1;
        settings.flags = 2; /* DNS_SETTING_NAMESERVER */
        settings.servers = !*servers && net.had_dns ? net.old_dns : value;
        e = set(net.guid, &settings);
        net.modern = !e;
        if (e == ERROR_NOT_SUPPORTED || e == ERROR_CALL_NOT_IMPLEMENTED) e = 0;
    }
    if (!e && !net.modern && *servers)
        e = RegSetValueExW(key, L"NameServer", 0, REG_SZ, (BYTE *)value, n * sizeof(WCHAR));
    if (!e && !*servers) {
        /* Preserve the exact old value, including absent versus empty. */
        e = net.had_dns ? RegSetValueExW(key, L"NameServer", 0, net.old_type, (BYTE *)net.old_dns, net.old_size)
                        : RegDeleteValueW(key, L"NameServer");
        if (!net.had_dns && e == ERROR_FILE_NOT_FOUND) e = ERROR_SUCCESS;
        if (!e) net.saved = 0;
    }
    RegCloseKey(key);
    if (e) return fail("dns-write", e);
    net.dns_writes++;
    if (!net.modern) {
        char detail[160];
        net.notify_error = dns_notify(net.adapter);
        net.flush_error = dns_flush();
        snprintf(detail, sizeof detail, "dns registry %s adapter=%.38ls notify=%lu flush=%lu",
                 *servers ? "set" : "restore", net.adapter, net.notify_error, net.flush_error);
        net.log(detail);
    }
    return 1;
}

/* Check the global IPv4 decision, without forcing a source or an adapter.
   A competing route can win even if our CreateIpForwardEntry2 succeeded. */
static int probe_paths(const void *arg) {
    const TunnelConfig *cfg = arg;
    PathChecks *c = &net.checks;
    char list[TC_DNS], *next;
    strcpy(list, cfg->dns);
    for (char *p = list; p && *p; p = next) {
        next = strchr(p, ',');
        if (next) *next++ = 0;
        uint32_t ip;
        if (!tc_ipv4(p, &ip)) return pending(ERROR_INVALID_DATA);
        MIB_IPFORWARDROW best;
        DWORD e = GetBestRoute(htonl(ip), 0, &best);
        c->via = e ? 0 : best.dwForwardIfIndex;
        snprintf(c->resolver, sizeof c->resolver, "%u.%u.%u.%u",
                 ip >> 24, (ip >> 16) & 255, (ip >> 8) & 255, ip & 255);
        if (!e && c->via == net.index) continue;
        if (!e) e = ERROR_NETWORK_UNREACHABLE;
        if (!c->first_route_error) {
            c->first_route_error = e;
            c->first_via = c->via;
        }
        return pending(e);
    }
    c->error = 0;
    return PROBE_READY;
}

static int verify_paths(const TunnelConfig *cfg) {
    if (!flush_paths()) return 0;
    if (!*cfg->dns) return 1;
    if (await_ready(&net.checks.routes, 1500, clock_ms, wait_ms, probe_paths, cfg)) return 1;
    return fail("dns-route", net.checks.error);
}

static const TunnelOps ops = {add, remove_route, address, mtu, dns, exists, dns_matches, select_path,
                              verify_paths, address_ready};

int network_init(unsigned slot, NET_LUID luid, NET_IFINDEX index, HANDLE service_stop,
                 HANDLE stop, HANDLE owner, void (*log)(const char *)) {
    selected = &networks[slot];
    memset(&net, 0, sizeof net);
    if (ConvertInterfaceLuidToGuid(&luid, &net.guid)) return 0;
    net.luid = luid;
    net.index = index;
    net.waits[0] = service_stop;
    net.waits[1] = stop;
    net.waits[2] = owner;
    net.metric = 1;
    net.log = log;
    if (!StringFromGUID2(&net.guid, net.adapter, ARRAYSIZE(net.adapter))) return 0;
    wcscpy(net.key, interfaces_key);
    wcscat(net.key, net.adapter);
    /* Notification support is an optimization. Poll as a fallback. */
    NotifyRouteChange2(AF_INET, route_changed, selected, FALSE, &net.route_watch);
    NotifyIpInterfaceChange(AF_INET, interface_changed, selected, FALSE, &net.interface_watch);
    return 1;
}

const char *network_report(unsigned slot) { return networks[slot].report; }
void network_report_clear(unsigned slot) { networks[slot].report[0] = 0; }

int network_prepare(unsigned slot, const TunnelConfig *endpoints) {
    selected = &networks[slot];
    if (!endpoints->count) return 1;
    DWORD e = GetIpForwardTable2(AF_INET, &net.table);
    if (!e) e = GetIpInterfaceTable(AF_INET, &net.interfaces);
    int ok = !e && tc_prepare(&net.state, endpoints, &ops);
    if (net.table) FreeMibTable(net.table);
    if (net.interfaces) FreeMibTable(net.interfaces);
    net.table = NULL;
    net.interfaces = NULL;
    return flush_paths() && ok;
}

static int configure(const TunnelConfig *cfg, int refresh) {
    InterlockedExchange(&net.changed, 0);
    net.checked = GetTickCount();
    net.added = net.removed = net.borrowed = net.dns_writes = 0;
    net.error = net.notify_error = net.flush_error = 0;
    net.stage = "plan";
    PathChecks *c = &net.checks;
    *c = (PathChecks){.dad = "-", .connected = -1, .skip = -1};
    DWORD e = GetIpForwardTable2(AF_INET, &net.table);
    if (!e) e = GetIpInterfaceTable(AF_INET, &net.interfaces);
    RouteKey empty = {0};
    int result = e ? fail("route-snapshot", e) : tc_apply(&net.state, cfg, &empty, &ops);
    if (result != 1 && !flush_paths()) result = -1;
    if (net.table) FreeMibTable(net.table);
    if (net.interfaces) FreeMibTable(net.interfaces);
    net.table = NULL;
    net.interfaces = NULL;
    int report = !refresh || net.added || net.removed || net.dns_writes;
    const char *outcome = result == 1 ? "ok" : result ? "rollback incomplete" : "rolled back";
    const char *method = !*cfg->dns ? "system" : net.modern ? "api" : "registry";
    if (result != 1 || report || c->address.attempts > 1 || c->routes.attempts > 1) {
        char detail[512];
        uint32_t ip = cfg->ip;
        snprintf(detail, sizeof detail,
                 "network %s %s stage=%s win32=%lu tun=%lu ip=%u.%u.%u.%u dad=%s->%s connected=%d skip=%d"
                 " address=%ums/%u dns=%s via=%lu firstVia=%lu firstError=%lu routes=%ums/%u"
                 " timeout=%d lastError=%lu +%u -%u shared=%u writes=%u notify=%lu flush=%lu",
                 refresh ? "refresh" : "apply", outcome, result == 1 ? "done" : net.stage, net.error,
                 (unsigned long)net.index, ip >> 24, (ip >> 16) & 255, (ip >> 8) & 255, ip & 255,
                 c->initial ? c->initial : "-", c->dad, c->connected, c->skip, c->address.elapsed,
                 c->address.attempts, *c->resolver ? c->resolver : "-", c->via, c->first_via,
                 c->first_route_error, c->routes.elapsed, c->routes.attempts, c->address.expired || c->routes.expired,
                 c->error, net.added, net.removed, net.borrowed, net.dns_writes, net.notify_error, net.flush_error);
        net.log(detail);
    }
    if (result != 1) {
        char info[64];
        if (c->routes.attempts)
            snprintf(info, sizeof info, "dns=%s via=%lu %ums", c->resolver, c->via, c->routes.elapsed);
        else snprintf(info, sizeof info, "dad=%s link=%d %ums", c->dad, c->connected, c->address.elapsed);
        snprintf(net.report, sizeof net.report, "network %s stage=%s win32=%lu tun=%lu %s",
                 outcome, net.stage, net.error, (unsigned long)net.index, info);
        SetLastError(net.error ? net.error : ERROR_INVALID_DATA);
        return result;
    }
    if (!refresh) net.applied = *cfg;
    if (report) {
        RouteKey via = {0};
        for (unsigned i = 0; i < net.state.count; i++)
            if (net.state.owned[i].index) { via = net.state.owned[i]; break; }
        uint32_t h = via.hop;
        snprintf(net.report, sizeof net.report,
                 "%s tun=%lu if=%u gw=%u.%u.%u.%u +%u -%u shared=%u dns=%s wait=%u+%ums notify=%lu flush=%lu",
                 refresh ? "repair" : "apply", (unsigned long)net.index, via.index,
                 h >> 24, (h >> 16) & 255, (h >> 8) & 255, h & 255, net.added,
                 net.removed, net.borrowed, method, c->address.elapsed, c->routes.elapsed, net.notify_error, net.flush_error);
    }
    return 1;
}

int network_apply(unsigned slot, const TunnelConfig *cfg, int primary) {
    selected = &networks[slot];
    DWORD old = net.metric;
    net.metric = primary ? 1 : 2 + slot;
    int change = net.state.mtu && net.metric != old;
    if (change && !mtu(net.state.mtu)) { net.metric = old; return 0; }
    int result = configure(cfg, 0);
    if (result != 1) {
        net.metric = old;
        if (change && !mtu(net.state.mtu)) return -1;
    }
    return result;
}

int network_refresh(unsigned slot, int rebound) {
    selected = &networks[slot];
    if (rebound) {
        /* A PnP restart can discard the IP, routes or MTU independently.
           Reconcile the old lease without dropping the physical bypass. */
        MIB_UNICASTIPADDRESS_ROW row;
        unicast(&row, net.state.ip);
        DWORD e = GetUnicastIpAddressEntry(&row);
        if (e == ERROR_NOT_FOUND || e == ERROR_FILE_NOT_FOUND) net.state.ip = 0;
        if (!mtu(net.applied.mtu)) {
            snprintf(net.report, sizeof net.report, "network rebind stage=mtu win32=%lu tun=%lu",
                     net.error, (unsigned long)net.index);
            return 0;
        }
    } else if (!InterlockedCompareExchange(&net.changed, 0, 0) &&
        GetTickCount() - net.checked < (net.route_watch && net.interface_watch ? 15000U : 3000U)) return 1;
    return configure(&net.applied, 1) == 1;
}

int network_clear(unsigned slot) {
    selected = &networks[slot];
    net.error = 0;
    net.stage = "cleanup";
    net.report[0] = 0;
    if (net.route_watch) CancelMibChangeNotify2(net.route_watch);
    if (net.interface_watch) CancelMibChangeNotify2(net.interface_watch);
    net.route_watch = net.interface_watch = NULL;
    /* A driver rebind may retire the old LUID or give its index to a
       different adapter. Never delete the replacement's routes/addresses.
       A disconnected but still present Wintun must be cleaned normally. */
    MIB_IF_ROW2 row = {0};
    row.InterfaceLuid = net.luid;
    DWORD status = GetIfEntry2(&row);
    if (status == ERROR_NOT_FOUND || status == ERROR_FILE_NOT_FOUND ||
        (!status && !IsEqualGUID(&row.InterfaceGuid, &net.guid))) {
        tc_interface_removed(&net.state);
    } else if (status) {
        fail("cleanup-interface", status);
        goto failed;
    }
    /* Do not remove a route that another application has replaced. */
    if (net.state.count) {
        DWORD e = GetIpForwardTable2(AF_INET, &net.table);
        if (e) {
            fail("cleanup-snapshot", e);
            goto failed;
        }
        for (unsigned i = net.state.count; i-- > 0;)
            if (!exists(&net.state.owned[i])) net.state.owned[i] = net.state.owned[--net.state.count];
        FreeMibTable(net.table);
        net.table = NULL;
    }
    int cleared = tc_clear(&net.state, &ops);
    if (!flush_paths() || !cleared) goto failed;
    if (net.saved && !dns("")) goto failed;
    net.index = 0;
    return 1;
failed:
    snprintf(net.report, sizeof net.report,
             "stage=%s win32=%lu tun=%lu routes=%u dns=%d mtu=%u address=%d",
             net.stage, net.error, (unsigned long)net.index, net.state.count,
             net.saved, net.state.mtu, !!net.state.ip);
    SetLastError(net.error ? net.error : ERROR_GEN_FAILURE);
    return 0;
}
