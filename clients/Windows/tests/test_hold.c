/* Validate the full filter sets in aborted transactions. For the live
   packet check, limit every rule to the two test Wintun peers. */
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <objbase.h>
#include <fwpmu.h>
#include <stdio.h>

static int staged, probe, scoped, dns_guard, permitted;
static DWORD add_filter(HANDLE h, FWPM_FILTER0 *filter);

static DWORD finish_rules(HANDLE engine) {
    staged++;
    if (probe) {
        if (scoped != (probe == 2 ? 2 : 1)) return ERROR_INVALID_DATA;
        return FwpmTransactionCommit0(engine);
    }
    return FwpmTransactionAbort0(engine);
}

#define FwpmFilterAdd0(h, f, sd, id) add_filter(h, f)
#define FwpmTransactionCommit0 finish_rules
#include "../service/hold.c"
#undef FwpmFilterAdd0
#undef FwpmTransactionCommit0

static DWORD add_filter(HANDLE h, FWPM_FILTER0 *filter) {
    if (!probe) {
        for (UINT32 i = 0; i < filter->numFilterConditions; i++) {
            FWPM_FILTER_CONDITION0 *cond = &filter->filterCondition[i];
            if (IsEqualGUID(&cond->fieldKey, &local_if)) {
                if (cond->conditionValue.type != FWP_UINT64 || filter->action.type != FWP_ACTION_PERMIT)
                    return ERROR_INVALID_DATA;
                permitted |= (int)*cond->conditionValue.uint64;
            }
            if (!IsEqualGUID(&cond->fieldKey, &remote_port)) continue;
            if (filter->numFilterConditions != 2) return ERROR_INVALID_DATA;
            if (filter->action.type == FWP_ACTION_BLOCK) dns_guard++;
        }
        return FwpmFilterAdd0(h, filter, NULL, NULL);
    }
    if (IsEqualGUID(&filter->layerKey, &outbound[1])) return ERROR_SUCCESS;
    if (!IsEqualGUID(&filter->layerKey, &outbound[0]) ||
        !filter->numFilterConditions || filter->numFilterConditions > 2) return ERROR_INVALID_DATA;
    FWPM_FILTER_CONDITION0 conditions[3] = {0};
    UINT32 n = filter->numFilterConditions;
    for (UINT32 i = 0; i < n; i++) {
        conditions[i] = filter->filterCondition[i];
        if (IsEqualGUID(&conditions[i].fieldKey, &remote_ip)) return ERROR_INVALID_DATA;
    }
    conditions[n].fieldKey = remote_ip;
    conditions[n].matchType = FWP_MATCH_EQUAL;
    conditions[n].conditionValue.type = FWP_UINT32;
    FWPM_FILTER0 limited = *filter;
    limited.numFilterConditions = n + 1;
    limited.filterCondition = conditions;
    for (int i = 0; i < probe; i++) {
        conditions[n].conditionValue.uint32 = 0xc6120602 + i * 256; /* 198.18.{6,7}.2 */
        DWORD e = FwpmFilterAdd0(h, &limited, NULL, NULL);
        if (e) return e;
        if (filter->action.type == FWP_ACTION_BLOCK && n == 1) scoped++;
    }
    return ERROR_SUCCESS;
}

/* Apply real interface permits to two routed Wintun hosts. No physical
   default route or DNS server is changed by this helper. */
static int multi_probe(void) {
    TunnelConfig cfg[2] = {{0}};
    HoldMember members[2] = {0};
    probe = 2;
    for (int i = 0; i < 2; i++) {
        MIB_IPFORWARDROW route;
        NET_LUID luid;
        if (GetBestRoute(htonl(0xc6120602 + i * 256), 0, &route) ||
            ConvertInterfaceIndexToLuid(route.dwForwardIfIndex, &luid)) return 1;
        strcpy(cfg[i].dns, i ? "198.18.7.2" : "198.18.6.2");
        cfg[i].routes[cfg[i].count++] = (TunnelRoute){0, 0, TC_VIA};
        members[i] = (HoldMember){luid.Value, &cfg[i], NULL};
    }
    if (!members[0].luid || !members[1].luid || members[0].luid == members[1].luid) return 1;
    for (int step = 0; step < 3; step++) {
        scoped = 0;
        cfg[1].count = step == 2;
        if (!hold_group(1, members + (step == 2), step == 1 ? 2 : 1, 0)) {
            fprintf(stderr, "WFP stage %d failed: 0x%08lx\n", step, (unsigned long)GetLastError());
            return 1;
        }
        puts("READY");
        fflush(stdout);
        if (getchar() == EOF) return 1;
    }
    return hold_set(0, NULL) ? 0 : 1;
}

int wmain(int argc, wchar_t **argv) {
    if (argc == 2 && !wcscmp(argv[1], L"--multi")) return multi_probe();
    if (argc == 2 && !wcscmp(argv[1], L"--probe")) {
        probe = 1;
        if (!hold_set(1, NULL) || !hold_active()) {
            fprintf(stderr, "WFP probe failed: 0x%08lx\n", (unsigned long)GetLastError());
            return 1;
        }
        puts("READY");
        fflush(stdout);
        getchar(); /* The parent releases this dynamic session after sending its UDP probe. */
        return hold_set(0, NULL) && !hold_active() ? 0 : 1;
    }
    TunnelConfig cfg = {0};
    cfg.routes[cfg.count++] = (TunnelRoute){0xc0000201, 32, TC_SERVER};
    cfg.routes[cfg.count++] = (TunnelRoute){0xc6336400, 24, TC_DIRECT};
    cfg.routes[cfg.count++] = (TunnelRoute){0, 0, TC_VIA};
    if (!hold_set(1, NULL) || !hold_active() ||
        !hold_set(1, &cfg) || !hold_active() ||
        !hold_online(1, &cfg, 1) || hold_active() ||
        !hold_set(0, NULL) || staged != 3) {
        fprintf(stderr, "WFP validation failed after %d transactions, code 0x%08lx\n",
                staged, (unsigned long)GetLastError());
        return 1;
    }
    strcpy(cfg.dns, "198.18.6.2");
    if (!hold_online(0, &cfg, 1) || !hold_online(1, &cfg, 1) ||
        dns_guard != 2 || !hold_set(0, NULL)) return 1;
    TunnelConfig secondary = {.ip = 0xc6120701};
    HoldMember members[] = {{1, &cfg, NULL}, {2, &secondary, NULL}};
    permitted = 0;
    if (!hold_group(1, members, 2, 0) || permitted != 3 || hold_active() || dns_guard != 3) return 1;
    permitted = 0;
    if (!hold_group(1, members + 1, 1, 1) || permitted != 2 || !hold_active() || !hold_set(0, NULL)) return 1;
    puts("WFP disconnected, reconnect and full tunnel filters validated and rolled back");
    return 0;
}
