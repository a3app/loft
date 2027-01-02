/* Exercise the desktop recovery code on the build host. Each mock file
   supports a single atomic write, rename or delete, as on Win32. */
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <windows.h>
#include "profile.h"
#include "util.h"
#include "share.h"
#define LOFT_WIN_COMMON_H
#define ARRAYSIZE(a) (sizeof(a)/sizeof((a)[0]))
#define INVALID_FILE_ATTRIBUTES ((DWORD)-1)
#define CreateFileW(...) 1
#define journal_add(...) ((void)0)

static struct {
    int store_failed, prefs_invalid, nprof, active;
    LoftProfile prof[LOFT_PROFILES];
    LoftPrefs prefs;
} g;
typedef struct { wchar_t name[MAX_PATH]; unsigned char data[4096]; int size; } File;
static File files[12];
static int moves, fail_at, deny_cleanup;

static File *lookup(const wchar_t *path) {
    for (unsigned i = 0; i < ARRAYSIZE(files); i++)
        if (!wcscmp(files[i].name, path)) return files+i;
    return NULL;
}
static int file_write_bin(const wchar_t *p, const void *buf, int n) {
    File *f = lookup(p);
    if (!f) f = lookup(L"");
    assert(f && n <= (int)sizeof f->data);
    wcscpy(f->name, p);
    memcpy(f->data, buf, n);
    f->size = n;
    return 1;
}
static int file_read_bin(const wchar_t *p, unsigned char **buf, int *n) {
    File *f = lookup(p);
    if (!f) return 0;
    *buf = malloc(f->size);
    *n = f->size;
    memcpy(*buf, f->data, f->size);
    return 1;
}
static int store_root(wchar_t *d, int n) { (void)n; wcscpy(d, L"root"); return 1; }
static int layout_join(wchar_t *p, const wchar_t *dir, const wchar_t *name) {
    return swprintf(p, MAX_PATH, L"%ls\\%ls", dir, name) > 0;
}
static int widen(const char *s, wchar_t *d, int cap) { return (int)mbstowcs(d, s, cap); }
DWORD GetLastError(void) { return ERROR_FILE_NOT_FOUND; }
static DWORD GetFileAttributesW(const wchar_t *p) { return lookup(p) ? 0 : INVALID_FILE_ATTRIBUTES; }
int MoveFileExW(const wchar_t *src, const wchar_t *dst, DWORD flags) {
    File *from = lookup(src), *to = lookup(dst);
    if (++moves == fail_at || !from || (to && !(flags & MOVEFILE_REPLACE_EXISTING))) return 0;
    if (to) memset(to, 0, sizeof *to);
    wcscpy(from->name, dst);
    return 1;
}
int DeleteFileW(const wchar_t *p) {
    File *f = lookup(p);
    if (!f || deny_cleanup) return 0;
    memset(f, 0, sizeof *f);
    return 1;
}

#include "../src/win/store_tx.c"

static void scenario(int failure, int crash, int cleanup) {
    const wchar_t *a = L"root\\profiles\\a.yaml", *b = L"root\\keys\\b.bin", *prefs = L"root\\prefs.yaml";
    const wchar_t *legacy = L"root\\active";
    memset(files, 0, sizeof files);
    moves = deny_cleanup = g.store_failed = 0;
    fail_at = failure;
    file_write_bin(a, "old", 4);
    file_write_bin(prefs, "old", 4);
    file_write_bin(legacy, "a\n", 3);
    StoreTxn t = {0};
    assert(store_track(&t, ST_PROFILE, "a") && store_track(&t, ST_KEY, "b") && store_track(&t, ST_PREFS, ""));
    assert(store_track(&t, ST_LEGACY_ACTIVE, ""));
    int committed = 0;
    if (store_begin(&t)) {
        file_write_bin(a, "new", 4);
        file_write_bin(b, "new", 4);
        if (!crash) {
            file_write_bin(prefs, "new", 4);
            deny_cleanup = cleanup;
            committed = store_finish(&t, 1);
            assert(g.store_failed == cleanup);
        }
    }
    assert(committed == (!failure && !crash));
    deny_cleanup = g.store_failed = 0;
    assert(store_recover() && store_recover());
    assert(!memcmp(lookup(a)->data, committed ? "new" : "old", 4));
    assert(!memcmp(lookup(prefs)->data, committed ? "new" : "old", 4));
    assert(!!lookup(b) == committed);
    if (committed) assert(!lookup(legacy));
    else assert(lookup(legacy) && !memcmp(lookup(legacy)->data, "a\n", 3));
    unsigned count = 0;
    for (unsigned i = 0; i < ARRAYSIZE(files); i++) if (*files[i].name) count++;
    assert(count == 3);
}

/* Use the release import planner and transaction with synthetic keys. */
#include "../src/win/import.h"
static int deny_prefs, decision;
int store_unique_id(LoftParsed *ps, int i) {
    loft_slug(ps[i].p.name, ps[i].p.id, LOFT_ID);
    return 1;
}
static int key_load(const char *id, char *out, int n) {
    wchar_t file[MAX_PATH];
    swprintf(file, MAX_PATH, L"root\\keys\\%s.bin", id);
    File *f = lookup(file);
    if (!f || n < f->size) return 0;
    memcpy(out, f->data, f->size);
    return 1;
}
int store_write_profile(const LoftParsed *p) {
    wchar_t file[MAX_PATH];
    char yaml[4096];
    assert(loft_profile_yaml(&p->p, NULL, yaml, sizeof yaml));
    swprintf(file, MAX_PATH, L"root\\profiles\\%s.yaml", p->p.id);
    file_write_bin(file, yaml, (int)strlen(yaml)+1);
    swprintf(file, MAX_PATH, L"root\\keys\\%s.bin", p->p.id);
    return file_write_bin(file, p->key, (int)strlen(p->key)+1);
}
int store_write_prefs(const LoftPrefs *prefs) {
    char yaml[4096];
    assert(loft_prefs_save(prefs, yaml, sizeof yaml));
    return !deny_prefs && file_write_bin(L"root\\prefs.yaml", yaml, (int)strlen(yaml)+1);
}
#include "../src/win/import.c"
static int choose(const LoftProfile *old, const LoftProfile *next) {
    assert(!strcmp(old->name, next->name));
    return decision;
}

static void test_import(void) {
    memset(files, 0, sizeof files);
    memset(&g, 0, sizeof g);
    moves = fail_at = 0;
    loft_prefs_default(&g.prefs);
    const char *old = "loft://demoA@server.test/?get=/path#and-book";
    const char *link = "loft://demoB@server.test/?get=/path#w7home";
    const char *change = "loft://demoC@server.test/?get=/path#and-book";
    LoftParsed batch[3] = {0};
    ImportPlan plan;
    char key[LOFT_KEY];
    assert(loft_parse_share(old, NULL, batch, 3) == 1);
    assert(!store_plan_import(batch, 1, &plan, choose) && store_commit_import(batch, &plan));
    assert(g.nprof == 1 && g.active == 0 && !strcmp(g.prefs.active, "and-book"));
    assert(loft_parse_share(link, NULL, batch, 1) == 1);
    assert(loft_parse_share(change, NULL, batch+1, 1) == 1);
    decision = IMPORT_CANCEL;
    const char *err = store_plan_import(batch, 2, &plan, choose);
    assert(err && !*err && g.nprof == 1 && g.active == 0);
    decision = IMPORT_REPLACE;
    assert(!store_plan_import(batch, 2, &plan, choose));
    assert(plan.count == 2 && plan.target[0] == 1 && plan.target[1] == 0);
    deny_prefs = 1;
    assert(!store_commit_import(batch, &plan));
    assert(!g.store_failed && g.nprof == 1 && g.active == 0);
    assert(!lookup(L"root\\profiles\\w7home.yaml") && !lookup(L"root\\keys\\w7home.bin"));
    assert(key_load("and-book", key, sizeof key) && !strcmp(key, "demoA"));
    deny_prefs = 0;
    assert(store_commit_import(batch, &plan));
    assert(g.nprof == 2 && g.active == 1 && !strcmp(g.prefs.active, "w7home"));
    assert(key_load(g.prof[g.active].id, key, sizeof key) && !strcmp(key, "demoB"));
    assert(key_load("and-book", key, sizeof key) && !strcmp(key, "demoC"));
    LoftPrefs saved;
    loft_prefs_default(&saved);
    assert(loft_prefs_load(&saved, (char *)lookup(L"root\\prefs.yaml")->data));
    assert(!strcmp(saved.active, "w7home"));
    assert(loft_parse_share(change, NULL, batch, 1) == 1);
    assert(!store_plan_import(batch, 1, &plan, choose) && !plan.count);
    assert(store_commit_import(batch, &plan) && g.active == 0 && g.nprof == 2);
    assert(loft_parse_share(old, NULL, batch, 1) == 1);
    decision = IMPORT_COPY;
    assert(!store_plan_import(batch, 1, &plan, choose) && store_commit_import(batch, &plan));
    assert(g.active == 2 && !strcmp(g.prof[2].name, "and-book (2)"));
    assert(key_load(g.prof[2].id, key, sizeof key) && !strcmp(key, "demoA"));
    assert(key_load(g.prof[0].id, key, sizeof key) && !strcmp(key, "demoC"));
    puts("import: selection, conflict, cancel, copy, persisted keys and mixed-batch rollback OK");
}

int main(void) {
    for (int step = 0; step <= 4; step++) scenario(step, 0, 0);
    scenario(0, 1, 0);
    scenario(0, 0, 1);
    StoreTxn added = {.require_new = {1}};
    assert(store_track(&added, ST_PROFILE, "a") && !store_begin(&added));
    assert(!memcmp(lookup(L"root\\profiles\\a.yaml")->data, "new", 4));
    StoreTxn bad = {0};
    assert(store_track(&bad, ST_PROFILE, "..\\other") && !store_begin(&bad));
    test_import();
    puts("profiles: batch rollback at every rename, interrupted write and deferred cleanup OK");
    return 0;
}
