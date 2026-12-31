/* Undo record for multi-file edits. Never accept a path from the record.
   A rename of the journal commits the batch. Cleanup and undo are idempotent
   so a crash at any rename can be recovered on the next launch. */
#include "common.h"
#include "store_tx.h"

static int location(const StoreEntry *e, wchar_t *path, wchar_t *backup) {
    wchar_t root[MAX_PATH], name[96], id[LOFT_ID];
    if (!store_root(root, MAX_PATH) || !memchr(e->id, 0, sizeof e->id) || e->existed > 1) return 0;
    if (e->kind == ST_PREFS) wcscpy(name, L"prefs.yaml");
    else if (e->kind == ST_LEGACY_ACTIVE) wcscpy(name, L"active");
    else {
        static const wchar_t *const formats[] = {NULL, L"profiles\\%ls.yaml", L"keys\\%ls.bin", L"sessions\\%ls"};
        if (e->kind < ST_PROFILE || e->kind > ST_SESSION || !*e->id ||
            strspn(e->id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != strlen(e->id) ||
            !widen(e->id, id, LOFT_ID)) return 0;
        swprintf(name, ARRAYSIZE(name), formats[e->kind], id);
    }
    if (!layout_join(path, root, name)) return 0;
    wcscat(name, L".previous");
    return layout_join(backup, root, name);
}

static int absent(const wchar_t *path) {
    if (GetFileAttributesW(path) != INVALID_FILE_ATTRIBUTES) return 0;
    DWORD error = GetLastError();
    return error == ERROR_FILE_NOT_FOUND || error == ERROR_PATH_NOT_FOUND;
}

static int discard(const wchar_t *path) {
    return absent(path) || DeleteFileW(path);
}

static HANDLE acquire(void) {
    wchar_t root[MAX_PATH], file[MAX_PATH];
    if (!store_root(root, MAX_PATH) || !layout_join(file, root, L"profile.lock")) return INVALID_HANDLE_VALUE;
    return CreateFileW(file, GENERIC_WRITE | DELETE, 0, NULL, OPEN_ALWAYS, FILE_FLAG_DELETE_ON_CLOSE, NULL);
}

static int records(wchar_t *pending, wchar_t *done) {
    wchar_t root[MAX_PATH];
    return store_root(root, MAX_PATH) && layout_join(pending, root, L"profile.pending")
        && layout_join(done, root, L"profile.committed");
}

static int resolve(const StoreTxn *t, const wchar_t *record, int commit) {
    wchar_t path[MAX_PATH], backup[MAX_PATH];
    int ok = 1;
    for (unsigned i = t->count; i > 0; i--) {
        const StoreEntry *e = &t->items[i-1];
        if (!location(e, path, backup)) return 0;
        if (commit) {
            if (e->existed && !discard(backup)) ok = 0;
        } else if (!e->existed) {
            if (!discard(path)) ok = 0;
        } else if (!absent(backup)) {
            if (!MoveFileExW(backup, path, MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)) ok = 0;
        } else if (absent(path)) ok = 0;
    }
    return ok && DeleteFileW(record);
}

int store_recover(void) {
    wchar_t pending[MAX_PATH], done[MAX_PATH], path[MAX_PATH], backup[MAX_PATH];
    HANDLE lock = acquire();
    if (lock == INVALID_HANDLE_VALUE) return 0;
    int ok = records(pending, done);
    if (ok && (!absent(pending) || !absent(done))) {
        StoreTxn t = {0};
        unsigned char *buf = NULL;
        int n, commit = absent(pending);
        const wchar_t *record = commit ? done : pending;
        ok = (commit || absent(done)) && file_read_bin(record, &buf, &n) && n > 0 &&
             (size_t)n <= sizeof t.items && !(n % sizeof(StoreEntry));
        if (ok) {
            memcpy(t.items, buf, n);
            t.count = n / sizeof(StoreEntry);
            for (unsigned i = 0; i < t.count; i++) if (!location(&t.items[i], path, backup)) ok = 0;
            if (ok) ok = resolve(&t, record, commit);
        }
        free(buf);
    }
    CloseHandle(lock);
    return ok;
}

int store_track(StoreTxn *t, int kind, const char *id) {
    if (t->count >= ARRAYSIZE(t->items) || strlen(id) >= LOFT_ID) return 0;
    StoreEntry *e = &t->items[t->count++];
    e->kind = (unsigned char)kind;
    strcpy(e->id, id);
    return 1;
}

int store_begin(StoreTxn *t) {
    wchar_t pending[MAX_PATH], done[MAX_PATH], path[MAX_PATH], backup[MAX_PATH];
    if (g.store_failed || !t->count || (t->lock = acquire()) == INVALID_HANDLE_VALUE) return 0;
    if (!records(pending, done) || !absent(pending) || !absent(done)) goto fail;
    for (unsigned i = 0; i < t->count; i++) {
        StoreEntry *e = &t->items[i];
        if (!location(e, path, backup) || !absent(backup)) goto fail;
        e->existed = !absent(path);
        if (t->adding && e->kind != ST_PREFS && e->existed) goto fail;
        if (e->existed && (GetFileAttributesW(path) & (FILE_ATTRIBUTE_DIRECTORY | FILE_ATTRIBUTE_REPARSE_POINT))) goto fail;
    }
    if (!file_write_bin(pending, t->items, (int)(t->count * sizeof(StoreEntry)))) goto fail;
    for (unsigned i = 0; i < t->count; i++) {
        StoreEntry *e = &t->items[i];
        if (e->existed && (!location(e, path, backup) || !MoveFileExW(path, backup, MOVEFILE_WRITE_THROUGH)))
            return store_finish(t, 0);
    }
    return 1;
fail:
    CloseHandle(t->lock);
    return 0;
}

int store_finish(StoreTxn *t, int commit) {
    wchar_t pending[MAX_PATH], done[MAX_PATH];
    int ok = records(pending, done);
    commit = ok && commit && MoveFileExW(pending, done, MOVEFILE_WRITE_THROUGH);
    if (!ok || !resolve(t, commit ? done : pending, commit)) {
        g.store_failed = 1;
        journal_add(loft_t(commit ? "store.cleanup" : "save.rollback"));
    }
    CloseHandle(t->lock);
    return commit;
}
