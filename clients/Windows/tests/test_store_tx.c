/* Exercise the desktop recovery code on the build host. Each mock file
   supports a single atomic write, rename or delete, as on Win32. */
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <windows.h>
#include "profile.h"
#define LOFT_WIN_COMMON_H
#define ARRAYSIZE(a) (sizeof(a)/sizeof((a)[0]))
#define INVALID_FILE_ATTRIBUTES ((DWORD)-1)
#define CreateFileW(...) 1
#define journal_add(...) ((void)0)

static struct { int store_failed; } g;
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

int main(void) {
    for (int step = 0; step <= 4; step++) scenario(step, 0, 0);
    scenario(0, 1, 0);
    scenario(0, 0, 1);
    StoreTxn added = {.adding = 1};
    assert(store_track(&added, ST_PROFILE, "a") && !store_begin(&added));
    assert(!memcmp(lookup(L"root\\profiles\\a.yaml")->data, "new", 4));
    StoreTxn bad = {0};
    assert(store_track(&bad, ST_PROFILE, "..\\other") && !store_begin(&bad));
    puts("profiles: batch rollback at every rename, interrupted write and deferred cleanup OK");
    return 0;
}
