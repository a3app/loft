/* The package list is also the deletion policy. Do not enumerate the user's
   directory for removal, even on an uninstall of an old flat release. */
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <stdio.h>
#include <stdlib.h>
#include <wchar.h>
#include "layout.h"

static const wchar_t *const package[] = {
    LOFT_CORE_PATH, LOFT_SERVICE_PATH, LOFT_WINTUN_PATH,
    L"lang\\fr.lang", L"lang\\de.lang", L"lang\\it.lang", L"lang\\pt.lang",
    L"lang\\ru.lang", L"lang\\vi.lang", L"lang\\zh.lang", L"lang\\ja.lang",
    L"lang\\ko.lang", L"loft.exe", LOFT_SETUP_PATH
};
#define COUNT(a) (sizeof(a) / sizeof((a)[0]))
#define SETUP_INDEX (COUNT(package) - 1)

typedef struct {
    wchar_t name[64];
    int replace, saved, placed;
} Entry;

struct FilePlan {
    wchar_t root[MAX_PATH], work[MAX_PATH];
    Entry items[56];
    size_t count;
    int service_only, new_root, new_bin, new_lang, remove, old_tray;
};

int layout_join(wchar_t *out, const wchar_t *dir, const wchar_t *name) {
    int n = _snwprintf(out, MAX_PATH, L"%ls\\%ls", dir, name);
    if (n > 0 && n < MAX_PATH) return 1;
    out[0] = 0;
    SetLastError(ERROR_FILENAME_EXCED_RANGE);
    return 0;
}

/* Return 0 for absent, 1 for the expected kind and -1 for any error. */
static int exists(const wchar_t *path, int directory, int nonempty) {
    WIN32_FILE_ATTRIBUTE_DATA a;
    if (!GetFileAttributesExW(path, GetFileExInfoStandard, &a)) {
        DWORD e = GetLastError();
        return e == ERROR_FILE_NOT_FOUND || e == ERROR_PATH_NOT_FOUND ? 0 : -1;
    }
    if ((a.dwFileAttributes & FILE_ATTRIBUTE_REPARSE_POINT)
        || !!(a.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != directory
        || (nonempty && !a.nFileSizeLow && !a.nFileSizeHigh)) {
        SetLastError(ERROR_INVALID_DATA);
        return -1;
    }
    return 1;
}

static int file_in(const wchar_t *dir, const wchar_t *name) {
    wchar_t path[MAX_PATH];
    return layout_join(path, dir, name) && exists(path, 0, 1) == 1;
}

int layout_allowed(const wchar_t *rel, int setup) {
    for (size_t i = 0; i < SETUP_INDEX + !!setup; i++)
        if (!wcscmp(rel, package[i])) return 1;
    return 0;
}

static int folder(const wchar_t *dir, const wchar_t *name) {
    wchar_t path[MAX_PATH];
    return layout_join(path, dir, name) ? exists(path, 1, 0) : -1;
}

int layout_service_complete(const wchar_t *dir) {
    return exists(dir, 1, 0) == 1 && folder(dir, L"bin") == 1
        && file_in(dir, LOFT_SERVICE_PATH) && file_in(dir, LOFT_WINTUN_PATH);
}

int layout_complete(const wchar_t *dir, int setup) {
    if (exists(dir, 1, 0) != 1 || folder(dir, L"bin") != 1 || folder(dir, L"lang") != 1) return 0;
    for (size_t i = 0; i < SETUP_INDEX + !!setup; i++)
        if (!file_in(dir, package[i])) return 0;
    return 1;
}

int layout_workspace(wchar_t *path, const wchar_t *parent) {
    wchar_t name[48], candidate[MAX_PATH];
    DWORD seed = GetTickCount();
    path[0] = 0;
    for (unsigned i = 0; i < 32; i++) {
        swprintf(name, COUNT(name), L"loft-%08lx-%08lx", (unsigned long)GetCurrentProcessId(), (unsigned long)(seed + i));
        if (!layout_join(candidate, parent, name)) return 0;
        if (CreateDirectoryW(candidate, NULL)) {
            wcscpy(path, candidate);
            return 1;
        }
        if (GetLastError() != ERROR_ALREADY_EXISTS) break;
    }
    return 0;
}

static void empty_folder(const wchar_t *dir, const wchar_t *name) {
    wchar_t path[MAX_PATH];
    if (layout_join(path, dir, name)) RemoveDirectoryW(path);
}

void layout_clear_stage(const wchar_t *dir) {
    wchar_t path[MAX_PATH];
    if (!dir[0] || exists(dir, 1, 0) != 1 || folder(dir, L"bin") < 0 || folder(dir, L"lang") < 0) return;
    for (size_t i = 0; i < COUNT(package); i++)
        if (layout_join(path, dir, package[i])) DeleteFileW(path);
    empty_folder(dir, L"bin");
    empty_folder(dir, L"lang");
    RemoveDirectoryW(dir);
}

static int slot(const FilePlan *p, size_t i, int old, wchar_t *path) {
    wchar_t name[80];
    const wchar_t *base = wcsrchr(p->items[i].name, L'\\');
    swprintf(name, COUNT(name), L"%u-%ls.%ls", (unsigned)i, base ? base + 1 : p->items[i].name,
             old ? L"old" : L"new");
    return layout_join(path, p->work, name);
}

static int add(FilePlan *p, const wchar_t *name, const wchar_t *src) {
    wchar_t dst[MAX_PATH], from[MAX_PATH], staged[MAX_PATH];
    Entry *item;
    if (p->count >= COUNT(p->items) || wcslen(name) >= COUNT(p->items[0].name)
        || !layout_join(dst, p->root, name)) return 0;
    int present = exists(dst, 0, 0);
    if (present < 0) return 0;
    if (!src && !present) return 1;
    item = &p->items[p->count++];
    wcscpy(item->name, name);
    item->replace = src != NULL;
    if (!slot(p, p->count - 1, 1, staged)) return 0;
    if (!src) return 1;
    return layout_join(from, src, name) && slot(p, p->count - 1, 0, staged)
        && CopyFileW(from, staged, TRUE);
}

static int old_files(FilePlan *p, int installed) {
    static const wchar_t *const states[] = {L"", L"-off", L"-err", L"-light", L"-light-off", L"-light-err"};
    static const int sizes[] = {16, 20, 24, 32};
    int flat = file_in(p->root, LOFT_OLD_CORE) && file_in(p->root, LOFT_OLD_SERVICE);
    int stub = installed && file_in(p->root, L"loft-setup.exe");
    int bin = file_in(p->root, L"bin\\" LOFT_OLD_CORE) && file_in(p->root, L"bin\\" LOFT_OLD_SERVICE);
    if (bin && !add(p, L"bin\\" LOFT_OLD_CORE, NULL)) return 0;
    if ((bin || (installed && file_in(p->root, LOFT_SETUP_PATH))) &&
        !add(p, L"bin\\" LOFT_OLD_SERVICE, NULL)) return 0;
    if (stub && !add(p, L"loft-setup.exe", NULL)) return 0;
    if ((flat || stub) && !add(p, LOFT_OLD_SERVICE, NULL)) return 0;
    if (!flat) return 1;
    if (!add(p, LOFT_OLD_CORE, NULL) || !add(p, L"wintun.dll", NULL)) return 0;
    if (folder(p->root, L"tray") != 1) return 1;
    p->old_tray = 1;
    for (size_t i = 0; i < COUNT(states); i++) {
        for (size_t j = 0; j < COUNT(sizes); j++) {
            wchar_t name[64];
            swprintf(name, COUNT(name), L"tray\\loft-tray%ls-%d.png", states[i], sizes[j]);
            if (!add(p, name, NULL)) return 0;
        }
    }
    return 1;
}

static int empty(const wchar_t *dir) {
    wchar_t spec[MAX_PATH];
    WIN32_FIND_DATAW data;
    if (!layout_join(spec, dir, L"*")) return 0;
    HANDLE h = FindFirstFileW(spec, &data);
    if (h == INVALID_HANDLE_VALUE) return GetLastError() == ERROR_FILE_NOT_FOUND;
    int ok = 0;
    do {
        if (wcscmp(data.cFileName, L".") && wcscmp(data.cFileName, L"..")) goto done;
    } while (FindNextFileW(h, &data));
    ok = GetLastError() == ERROR_NO_MORE_FILES;
done:
    FindClose(h);
    return ok;
}

/* Stage every replacement on the destination volume before interrupting the
   client. All subsequent swaps are renames, including the rollback. */
FilePlan *layout_prepare(const wchar_t *dir, const wchar_t *src, InstallMode mode, int installed) {
    FilePlan *p;
    int managed = mode == LOFT_SETUP || installed;
    int root = exists(dir, 1, 0);
    if (root < 0 || (!root && mode != LOFT_SETUP)) return NULL;
    if (mode != LOFT_REMOVE && !layout_complete(src, managed)) return NULL;
    if (root && (folder(dir, L"bin") < 0 || folder(dir, L"lang") < 0)) return NULL;
    if (mode == LOFT_SETUP && root && !installed && !empty(dir)
        && !(file_in(dir, L"loft.exe") && (file_in(dir, LOFT_CORE_PATH) || file_in(dir, LOFT_OLD_CORE)
             || file_in(dir, L"bin\\" LOFT_OLD_CORE)))) {
        SetLastError(ERROR_DIR_NOT_EMPTY);
        return NULL;
    }
    if (mode == LOFT_SERVICE_UPDATE && (installed || !layout_service_complete(dir))) return NULL;
    if (mode == LOFT_UPDATE && !file_in(dir, L"loft.exe")) return NULL;
    p = calloc(1, sizeof *p);
    if (!p) return NULL;
    wcscpy(p->root, dir);
    p->remove = mode == LOFT_REMOVE;
    if (!root) {
        if (!CreateDirectoryW(dir, NULL)) goto fail;
        p->new_root = 1;
    }
    if (!layout_workspace(p->work, dir)) goto fail;
    if (mode == LOFT_SERVICE_UPDATE) {
        p->service_only = 1;
        if (!add(p, LOFT_SERVICE_PATH, src) || !add(p, LOFT_WINTUN_PATH, src)) goto fail;
        return p;
    }
    for (size_t i = 0; i < SETUP_INDEX + managed; i++) {
        if (!add(p, package[i], p->remove ? NULL : src)) goto fail;
    }
    if (!old_files(p, installed)) goto fail;
    if (installed && !add(p, L"assoc.off", NULL)) goto fail;
    return p;
fail: {
        DWORD err = GetLastError();
        layout_finish(p, 0);
        SetLastError(err);
        return NULL;
    }
}

const wchar_t *layout_backup(const FilePlan *p) { return p->work; }

static int make_child(FilePlan *p, const wchar_t *name, int *created) {
    wchar_t path[MAX_PATH];
    if (!layout_join(path, p->root, name)) return 0;
    if (CreateDirectoryW(path, NULL)) *created = 1;
    return *created || exists(path, 1, 0) == 1;
}

static int move_file(const wchar_t *from, const wchar_t *to, DWORD flags) {
    DWORD start = GetTickCount();
    for (;;) {
        if (MoveFileExW(from, to, flags | MOVEFILE_WRITE_THROUGH)) return 1;
        DWORD error = GetLastError();
        if ((error != ERROR_SHARING_VIOLATION && error != ERROR_ACCESS_DENIED) ||
            GetTickCount() - start >= 12000) return 0;
        Sleep(100);
    }
}

int layout_apply(FilePlan *p) {
    wchar_t live[MAX_PATH], temp[MAX_PATH];
    if (!p->remove && !p->service_only && (!make_child(p, L"bin", &p->new_bin) || !make_child(p, L"lang", &p->new_lang))) return 0;
    for (size_t i = 0; i < p->count; i++) {
        Entry *item = &p->items[i];
        if (!layout_join(live, p->root, item->name)) return 0;
        int present = exists(live, 0, 0);
        if (present < 0) return 0;
        if (present) {
            if (!slot(p, i, 1, temp) || !move_file(live, temp, 0)) return 0;
            item->saved = 1;
        }
        if (item->replace) {
            if (!slot(p, i, 0, temp) || !move_file(temp, live, 0)) return 0;
            item->placed = 1;
        }
    }
    return 1;
}

int layout_restore(FilePlan *p) {
    wchar_t live[MAX_PATH], temp[MAX_PATH];
    int ok = 1;
    for (size_t i = p->count; i-- > 0;) {
        Entry *item = &p->items[i];
        if (!layout_join(live, p->root, item->name)) { ok = 0; continue; }
        if (item->saved) {
            if (!slot(p, i, 1, temp) || !move_file(temp, live, item->placed ? MOVEFILE_REPLACE_EXISTING : 0)) ok = 0;
            else item->saved = 0;
        } else if (item->placed && !DeleteFileW(live)) ok = 0;
    }
    return ok;
}

int layout_finish(FilePlan *p, int commit) {
    wchar_t path[MAX_PATH];
    int ok = 1;
    if (p->work[0]) {
        for (size_t i = 0; i < p->count; i++) {
            if (slot(p, i, 0, path) && !DeleteFileW(path) && GetLastError() != ERROR_FILE_NOT_FOUND) ok = 0;
            if (commit && p->items[i].saved && (!slot(p, i, 1, path) || !DeleteFileW(path))) ok = 0;
        }
        if (!RemoveDirectoryW(p->work)) ok = 0;
    }
    if (commit && p->old_tray) empty_folder(p->root, L"tray");
    if ((commit && p->remove) || (!commit && p->new_bin)) empty_folder(p->root, L"bin");
    if ((commit && p->remove) || (!commit && p->new_lang)) empty_folder(p->root, L"lang");
    if ((commit && p->remove) || (!commit && p->new_root)) RemoveDirectoryW(p->root);
    free(p);
    return ok;
}
