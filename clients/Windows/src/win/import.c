/* Import planning and persistence. Dialogs run before the file transaction. */
#include "common.h"
#include "import.h"
#include "store_tx.h"

static int same_profile(LoftProfile a, LoftProfile b) {
    char x[16384], y[16384];
    if (strcmp(a.name, b.name) || strcmp(a.url, b.url)) return 0;
    if (!strcmp(a.fronts, a.kind)) a.fronts[0] = 0;
    if (!strcmp(b.fronts, b.kind)) b.fronts[0] = 0;
    return loft_profile_yaml(&a, NULL, x, sizeof x) && loft_profile_yaml(&b, NULL, y, sizeof y) && !strcmp(x, y);
}

static int name_used(const char *name, const LoftParsed *ps, int n) {
    for (int i = 0; i < g.nprof; i++)
        if (loft_strieq(name, g.prof[i].name)) return 1;
    for (int i = 0; i < n; i++)
        if (loft_strieq(name, ps[i].p.name)) return 1;
    return 0;
}

/* Leave space for a readable suffix without splitting a UTF-8 character. */
static void name_copy(LoftParsed *ps, int n) {
    char base[LOFT_NAME];
    strcpy(base, ps[n].p.name);
    for (int i = 2; ; i++) {
        char suffix[16];
        snprintf(suffix, sizeof suffix, " (%d)", i);
        size_t keep = LOFT_NAME - strlen(suffix) - 1;
        if (keep < strlen(base)) {
            while (keep && ((unsigned char)base[keep] & 0xc0) == 0x80) keep--;
            base[keep] = 0;
        }
        strcpy(ps[n].p.name, base);
        strcat(ps[n].p.name, suffix);
        if (!name_used(ps[n].p.name, ps, n)) return;
    }
}

/* Remove exact duplicates first, before renaming any copies. A duplicate-only
   import can select an existing profile, but only after explicit confirmation. */
const char *store_plan_import(LoftParsed *ps, int n, ImportPlan *plan, ImportConflict choose) {
    *plan = (ImportPlan){.selected = -1};
    if (!ps || n <= 0 || !choose) return "import.body";
    int count = 0;
    for (int i = 0; i < n; i++) {
        if (!loft_normalize(&ps[i])) return "profile.invalid";
        int duplicate = 0;
        for (int j = 0; j < count && !duplicate; j++)
            duplicate = same_profile(ps[i].p, ps[j].p) && !strcmp(ps[i].key, ps[j].key);
        for (int j = 0; j < g.nprof && !duplicate; j++) {
            if (!same_profile(ps[i].p, g.prof[j])) continue;
            char key[LOFT_KEY] = {0};
            int ok = !g.prof[j].has_key || key_load(g.prof[j].id, key, sizeof key);
            duplicate = ok && !strcmp(key, ps[i].key);
            loft_wipe(key, sizeof key);
            if (!ok) return "store.key_error";
            if (duplicate && plan->selected < 0) plan->selected = j;
        }
        if (!duplicate) {
            if (count == LOFT_PROFILES) return "profiles.full";
            if (count != i) ps[count] = ps[i];
            count++;
        }
    }

    int next = g.nprof, used[LOFT_PROFILES] = {0};
    for (int i = 0; i < count; i++) {
        LoftProfile *p = &ps[i].p;
        int target = -1;
        for (int j = 0; j < g.nprof; j++) {
            if (used[j] || !loft_strieq(p->name, g.prof[j].name)) continue;
            /* Never silently pair a keyless import with a stored credential. */
            if (!ps[i].key[0] && g.prof[j].has_key) break;
            int action = choose(&g.prof[j], p);
            if (action == IMPORT_CANCEL) return "";
            if (action == IMPORT_REPLACE) {
                target = j;
                used[j] = 1;
                strcpy(p->id, g.prof[j].id);
            }
            break;
        }
        if (target < 0) {
            if (next >= LOFT_PROFILES) return "profiles.full";
            if (name_used(p->name, ps, i)) name_copy(ps, i);
            if (!store_unique_id(ps, i)) return "save.error";
            target = next++;
        }
        plan->target[i] = target;
    }
    plan->count = count;
    if (count) plan->selected = plan->target[0];
    return NULL;
}

int store_commit_import(LoftParsed *ps, const ImportPlan *plan) {
    if (g.prefs_invalid || g.store_failed || plan->selected < 0 ||
        plan->count < 0 || plan->count > LOFT_PROFILES ||
        (plan->count && plan->target[0] != plan->selected)) return 0;
    StoreTxn t = {0};
    LoftPrefs next = g.prefs;
    int total = g.nprof;
    for (int i = 0; i < plan->count; i++) {
        const char *id = ps[i].p.id;
        int target = plan->target[i];
        if (target < 0 || target > total || target >= LOFT_PROFILES) return 0;
        int adding = target == total;
        if (adding) total++;
        else if (target >= g.nprof || strcmp(g.prof[target].id, id)) return 0;
        unsigned start = t.count;
        if (!store_track(&t, ST_PROFILE, id) ||
            (*ps[i].key && !store_track(&t, ST_KEY, id))) return 0;
        if (adding) {
            for (unsigned j = start; j < t.count; j++) t.require_new[j] = 1;
        }
    }
    if (plan->selected >= total || !store_track(&t, ST_PREFS, "") || !store_begin(&t)) return 0;
    next.first_done = 1;
    strcpy(next.active, plan->count ? ps[0].p.id : g.prof[plan->selected].id);
    int ok = 1;
    for (int i = 0; ok && i < plan->count; i++) ok = store_write_profile(&ps[i]);
    if (!store_finish(&t, ok && store_write_prefs(&next))) return 0;
    for (int i = 0; i < plan->count; i++) g.prof[plan->target[i]] = ps[i].p;
    g.nprof = total;
    g.active = plan->selected;
    g.prefs = next;
    return 1;
}
