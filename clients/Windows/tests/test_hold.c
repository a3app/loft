/* Validate the full filter sets in aborted transactions. For the live
   packet check, limit the block rule to the test Wintun peer only. */
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <objbase.h>
#include <fwpmu.h>
#include <stdio.h>

static int staged, probe, scoped, dns_guard;
static DWORD add_filter(HANDLE h, FWPM_FILTER0 *filter);

static DWORD finish_rules(HANDLE engine) {
    staged++;
    if (probe) {
        if (scoped != 1) return ERROR_INVALID_DATA;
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
            if (!IsEqualGUID(&filter->filterCondition[i].fieldKey, &remote_port)) continue;
            if (filter->numFilterConditions != 2) return ERROR_INVALID_DATA;
            if (filter->action.type == FWP_ACTION_BLOCK) dns_guard++;
        }
        return FwpmFilterAdd0(h, filter, NULL, NULL);
    }
    if (IsEqualGUID(&filter->layerKey, &outbound[1])) return ERROR_SUCCESS;
    if (!IsEqualGUID(&filter->layerKey, &outbound[0]) || filter->numFilterConditions != 1 ||
        filter->action.type != FWP_ACTION_BLOCK) return ERROR_INVALID_DATA;
    FWPM_FILTER_CONDITION0 conditions[2] = {0};
    conditions[0] = *filter->filterCondition;
    conditions[1].fieldKey = remote_ip;
    conditions[1].matchType = FWP_MATCH_EQUAL;
    conditions[1].conditionValue.type = FWP_UINT32;
    conditions[1].conditionValue.uint32 = 0xc6120602; /* 198.18.6.2 */
    FWPM_FILTER0 limited = *filter;
    limited.numFilterConditions = 2;
    limited.filterCondition = conditions;
    DWORD e = FwpmFilterAdd0(h, &limited, NULL, NULL);
    if (!e) scoped++;
    return e;
}

int wmain(int argc, wchar_t **argv) {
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
    puts("WFP disconnected, reconnect and full tunnel filters validated and rolled back");
    return 0;
}
