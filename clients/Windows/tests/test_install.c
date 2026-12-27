/* In-memory Win32 calls. Run the production file transaction and service
   controller with a failure at each rename, then check every original. */
#include "install.h"
#include "registration.h"
#include "service_control.h"
#include <assert.h>
#include <stdio.h>
#include <string.h>

#define DEST L"C:\\Loft"
#define SRC L"C:\\Stage"
#define OLD L"\"" DEST L"\\loft-svc.exe\""
#define CURRENT L"\"" DEST L"\\bin\\loft-service.exe\""
#define USER DEST L"\\lang\\custom.lang"
typedef struct { wchar_t name[MAX_PATH]; int version, directory; } File;
static File files[220];
static int count, fails_at, moves, fail_start, fail_launch, fail_meta, fail_delete, fail_backup;
static int registered, client, stops, starts, cleared, fail_copy;
static DWORD state, tick, err, busy_until;
static wchar_t image[MAX_PATH];
static const wchar_t *const names[] = {
    L"loft.exe", LOFT_SERVICE_PATH, LOFT_CORE_PATH, LOFT_WINTUN_PATH, LOFT_SETUP_PATH,
    L"lang\\fr.lang", L"lang\\de.lang", L"lang\\it.lang", L"lang\\pt.lang", L"lang\\ru.lang",
    L"lang\\vi.lang", L"lang\\zh.lang", L"lang\\ja.lang", L"lang\\ko.lang", NULL
};
DWORD GetLastError(void) { return err; }
void SetLastError(DWORD error) { err = error; }
DWORD GetTickCount(void) { return tick; }
void Sleep(DWORD n) { tick += n; }

static File *lookup(const wchar_t *name) {
    for (int i = 0; i < count; i++) if (files[i].version && !wcscmp(files[i].name, name)) return &files[i];
    err = ERROR_FILE_NOT_FOUND;
    return NULL;
}
static void put(const wchar_t *name, int v, int dir) {
    assert(!lookup(name) && count < 220);
    File *f = &files[count++];
    wcscpy(f->name, name);
    f->version = v;
    f->directory = dir;
}
int GetFileAttributesExW(const wchar_t *name, int unused, WIN32_FILE_ATTRIBUTE_DATA *a) {
    (void)unused;
    File *f = lookup(name);
    if (!f) return 0;
    *a = (WIN32_FILE_ATTRIBUTE_DATA){f->directory, 1, 0};
    return 1;
}
int CreateDirectoryW(const wchar_t *name, void *unused) {
    (void)unused;
    if (lookup(name)) { err = ERROR_ALREADY_EXISTS; return 0; }
    put(name, 1, FILE_ATTRIBUTE_DIRECTORY);
    return 1;
}
static File *child(const wchar_t *name) {
    size_t n = wcslen(name);
    for (int i = 0; i < count; i++)
        if (files[i].version && !wcsncmp(name, files[i].name, n) && files[i].name[n] == L'\\') return &files[i];
    return NULL;
}
int RemoveDirectoryW(const wchar_t *name) {
    File *f = lookup(name);
    if (!f || child(name)) return 0;
    f->version = 0;
    return 1;
}
HANDLE FindFirstFileW(const wchar_t *spec, WIN32_FIND_DATAW *d) {
    wchar_t path[MAX_PATH];
    wcscpy(path, spec);
    *wcsrchr(path, L'\\') = 0;
    if (!child(path)) { err = ERROR_FILE_NOT_FOUND; return INVALID_HANDLE_VALUE; }
    wcscpy(d->cFileName, L"existing");
    return 1;
}
int DeleteFileW(const wchar_t *path) {
    File *f = lookup(path);
    if (!f) return 0;
    assert(!f->directory);
    f->version = 0;
    return 1;
}
int CopyFileW(const wchar_t *from, const wchar_t *to, int exclusive) {
    File *f = lookup(from);
    assert(exclusive && !lookup(to));
    if (!f || fail_copy) return 0;
    put(to, f->version, 0);
    return 1;
}
int MoveFileExW(const wchar_t *from, const wchar_t *to, DWORD flags) {
    File *f = lookup(from), *dst = lookup(to);
    assert(f && !f->directory);
    if (tick < busy_until) { err = ERROR_SHARING_VIOLATION; return 0; }
    if (++moves == fails_at || (fail_backup && wcsstr(from, L".old"))) {
        err = ERROR_INVALID_DATA;
        return 0;
    }
    if (dst) {
        assert(flags & MOVEFILE_REPLACE_EXISTING);
        dst->version = 0;
    }
    wcscpy(f->name, to);
    return 1;
}

SC_HANDLE OpenServiceW(SC_HANDLE h, const wchar_t *name, DWORD access) {
    (void)h; (void)access;
    assert(!wcscmp(name, L"loft"));
    if (!image[0]) { err = ERROR_SERVICE_DOES_NOT_EXIST; return 0; }
    return (SC_HANDLE)2;
}
int QueryServiceConfigW(SC_HANDLE h, QUERY_SERVICE_CONFIGW *cfg, DWORD cap, DWORD *size) {
    (void)h; (void)cap;
    *size = sizeof *cfg;
    if (!cfg) return 0;
    cfg->lpBinaryPathName = image;
    return 1;
}
int QueryServiceStatus(SC_HANDLE h, SERVICE_STATUS *status) {
    (void)h;
    status->dwCurrentState = state;
    if (state == SERVICE_STOP_PENDING) state = SERVICE_STOPPED;
    if (state == SERVICE_START_PENDING) state = SERVICE_RUNNING;
    return 1;
}
int ControlService(SC_HANDLE h, DWORD control, SERVICE_STATUS *status) {
    (void)h; (void)control; (void)status;
    stops++;
    state = SERVICE_STOP_PENDING;
    return 1;
}
int StartServiceW(SC_HANDLE h, DWORD n, void *args) {
    (void)h; (void)n; (void)args;
    starts++;
    if (fail_start) { fail_start = 0; err = ERROR_INVALID_DATA; return 0; }
    state = SERVICE_START_PENDING;
    return 1;
}
int DeleteService(SC_HANDLE h) {
    (void)h;
    assert(state == SERVICE_STOPPED);
    if (fail_delete) return 0;
    image[0] = 0;
    return 1;
}
int ChangeServiceConfigW(SC_HANDLE h, int a, int b, int c, const wchar_t *path, ...) {
    (void)h; (void)a; (void)b; (void)c;
    wcscpy(image, path);
    return 1;
}
SC_HANDLE CreateServiceW(SC_HANDLE h, const wchar_t *name, const wchar_t *desc, DWORD access,
                   int type, int start, int error, const wchar_t *path, ...) {
    (void)h; (void)name; (void)desc; (void)access; (void)type; (void)start; (void)error;
    assert(!image[0]);
    wcscpy(image, path);
    state = SERVICE_STOPPED;
    return (SC_HANDLE)2;
}

struct Registration { int before; };
Registration *registration_save(const wchar_t *work) {
    (void)work;
    static Registration reg;
    reg.before = registered;
    return &reg;
}
int registration_apply(Registration *reg, const wchar_t *dir, InstallMode mode, int assoc) {
    (void)dir; (void)assoc;
    if (reg) registered = mode == LOFT_REMOVE ? 0 : 2;
    return !fail_meta;
}
int registration_finish(Registration *reg, int commit) {
    if (reg && !commit) registered = reg->before;
    return 1;
}
void registration_clear_user(const wchar_t *dir) { (void)dir; cleared++; }
int install_location(wchar_t *dir) { wcscpy(dir, DEST); return !!registered; }
int install_normalize(const wchar_t *src, wchar_t *dir) { wcscpy(dir, src); return 1; }
int install_close_client(const wchar_t *dir, DWORD pid, int *closed) {
    (void)dir; (void)pid;
    *closed = client;
    client = 0;
    return 1;
}
int install_launch_ready(const wchar_t *dir) { (void)dir; client = !fail_launch; return client; }
void install_reopen(const wchar_t *dir) { (void)dir; client = 1; }

static void package(const wchar_t *dir, int v) {
    wchar_t path[MAX_PATH];
    CreateDirectoryW(dir, NULL);
    layout_join(path, dir, L"bin"); CreateDirectoryW(path, NULL);
    layout_join(path, dir, L"lang"); CreateDirectoryW(path, NULL);
    for (int i = 0; names[i]; i++) {
        assert(layout_join(path, dir, names[i]));
        put(path, v, 0);
    }
}
static void reset(int installed) {
    fail_copy = count = moves = fails_at = fail_start = fail_meta = fail_launch = fail_delete = fail_backup = 0;
    starts = stops = cleared = 0;
    registered = client = installed;
    image[0] = 0;
    state = SERVICE_STOPPED;
    package(SRC, 2);
    if (installed) {
        package(DEST, 1);
        put(USER, 7, 0);
        put(DEST L"\\notes.txt", 7, 0);
        wcscpy(image, CURRENT);
        state = SERVICE_RUNNING;
    }
}
static void verify(int v) {
    wchar_t path[MAX_PATH];
    for (int i = 0; names[i]; i++) {
        layout_join(path, DEST, names[i]);
        File *f = lookup(path);
        assert(v ? (f && f->version == v) : !f);
    }
    assert(lookup(USER)->version == 7 && lookup(DEST L"\\notes.txt")->version == 7);
    assert(registered == v);
    assert(!lookup(install_backup_path));
}
static InstallResult run(InstallMode mode) { return install_run(mode, DEST, SRC, 0, 1, 1); }

static void legacy(int bin) {
    reset(1);
    DeleteFileW(DEST L"\\" LOFT_CORE_PATH);
    DeleteFileW(DEST L"\\" LOFT_SERVICE_PATH);
    if (bin) {
        put(DEST L"\\bin\\loft-front.exe", 1, 0);
        put(DEST L"\\bin\\loft-svc.exe", 1, 0);
        wcscpy(image, DEST L"\\bin\\loft-svc.exe");
    } else {
        DeleteFileW(DEST L"\\" LOFT_WINTUN_PATH);
        DeleteFileW(DEST L"\\" LOFT_SETUP_PATH);
        put(DEST L"\\wintun.dll", 1, 0);
        put(DEST L"\\loft-front.exe", 1, 0);
        put(DEST L"\\loft-svc.exe", 1, 0);
        put(DEST L"\\loft-setup.exe", 1, 0);
        CreateDirectoryW(DEST L"\\tray", NULL);
        put(DEST L"\\tray\\loft-tray-light-err-20.png", 1, 0);
        put(DEST L"\\tray\\personal.png", 7, 0);
        wcscpy(image, OLD);
    }
}

static int requests[4], reject_close;

static int desktop(const wchar_t *dir, DWORD pid, int req) {
    assert(!wcscmp(dir, DEST) && pid == 123 && req >= DESKTOP_CLOSE && req <= DESKTOP_REOPEN);
    requests[req - DESKTOP_CLOSE]++;
    if (req == DESKTOP_CLOSE && reject_close) return 0;
    if (req == DESKTOP_START && fail_launch) return 0;
    client = req == DESKTOP_START || req == DESKTOP_REOPEN;
    return 1;
}

static void signed_update(void) {
    reset(1);
    assert(install_service_update(DEST, SRC, 123, desktop) == INSTALL_OK);
    verify(2);
    assert(stops == 1 && starts == 1 && requests[0] == 1 && requests[1] == 1 && client);
    reset(1); fail_launch = 1;
    assert(install_service_update(DEST, SRC, 123, desktop) == INSTALL_LAUNCH);
    verify(1);
    assert(starts == 2 && state == SERVICE_RUNNING && requests[2] == 1 && requests[3] == 1 && client);
    reset(1); fail_start = 1;
    assert(install_service_update(DEST, SRC, 123, desktop) == INSTALL_SERVICE);
    verify(1);
    assert(state == SERVICE_RUNNING && requests[3] == 2 && client);
    reset(1); reject_close = 1;
    assert(install_service_update(DEST, SRC, 123, desktop) == INSTALL_CLIENT);
    verify(1);
    assert(!moves && !stops && client);
    reject_close = 0;
    reset(1); image[0] = 0;
    assert(install_service_update(DEST, SRC, 123, desktop) != INSTALL_OK);
    verify(1);
    assert(!moves && !stops && client);
    puts("service update: desktop handoff, failed preflight, service and GUI rollback OK");
}

static void portable_update(void) {
    /* The privileged side has no GUI, language files or core. */
    reset(0);
    CreateDirectoryW(DEST, NULL);
    CreateDirectoryW(DEST L"\\bin", NULL);
    put(DEST L"\\" LOFT_SERVICE_PATH, 1, 0);
    put(DEST L"\\" LOFT_WINTUN_PATH, 1, 0);
    put(DEST L"\\owner.dat", 7, 0);
    wcscpy(image, CURRENT);
    state = SERVICE_RUNNING;
    fail_launch = 1;
    assert(install_tunnel_update(DEST, SRC, 123, desktop) == INSTALL_LAUNCH);
    assert(lookup(DEST L"\\" LOFT_SERVICE_PATH)->version == 1);
    assert(lookup(DEST L"\\" LOFT_WINTUN_PATH)->version == 1 && state == SERVICE_RUNNING);
    fail_launch = 0;
    busy_until = tick + 4500;
    assert(install_tunnel_update(DEST, SRC, 123, desktop) == INSTALL_OK);
    assert(tick >= busy_until && lookup(DEST L"\\" LOFT_SERVICE_PATH)->version == 2);
    assert(lookup(DEST L"\\" LOFT_WINTUN_PATH)->version == 2 && state == SERVICE_RUNNING);
    assert(lookup(DEST L"\\owner.dat")->version == 7 && !registered);
    assert(!lookup(DEST L"\\loft.exe") && !lookup(DEST L"\\lang") && !lookup(DEST L"\\" LOFT_CORE_PATH));
    assert(install_tunnel_update(DEST, SRC, 123, desktop) == INSTALL_OK);
    busy_until = tick + 20000;
    assert(install_tunnel_update(DEST, SRC, 123, desktop) == INSTALL_FILES);
    assert(state == SERVICE_RUNNING && tick < busy_until);
    busy_until = 0;
    puts("portable: service-only swap, consecutive updates, delayed unlock and rollback OK");
}

int main(void) {
    signed_update();
    portable_update();
    reset(1);
    assert(run(LOFT_UPDATE) == INSTALL_OK);
    verify(2);
    assert(stops == 1 && starts == 1 && state == SERVICE_RUNNING && client);
    int swaps = moves;
    for (int i = 1; i <= swaps; i++) {
        reset(1);
        fails_at = i;
        assert(run(LOFT_UPDATE) == INSTALL_FILES);
        verify(1);
        assert(state == SERVICE_RUNNING && client);
    }
    for (int i = 1; i <= swaps / 2; i++) {
        reset(1);
        fails_at = i;
        assert(run(LOFT_REMOVE) == INSTALL_FILES);
        verify(1);
        assert(client && state == SERVICE_RUNNING && !cleared);
    }
    reset(1); fail_copy = 1;
    assert(run(LOFT_UPDATE) == INSTALL_STAGE && !moves && !stops && client);
    verify(1);
    reset(0);
    CreateDirectoryW(DEST, NULL);
    put(DEST L"\\notes.txt", 7, 0);
    assert(run(LOFT_SETUP) == INSTALL_LOCATION && lookup(DEST L"\\notes.txt"));
    reset(1);
    DeleteFileW(SRC L"\\" LOFT_SERVICE_PATH);
    assert(run(LOFT_UPDATE) == INSTALL_STAGE && !moves && !stops);
    verify(1);
    for (int bin = 0; bin < 2; bin++) {
        legacy(bin);
        fail_launch = 1;
        assert(run(LOFT_UPDATE) == INSTALL_LAUNCH);
        assert(state == SERVICE_RUNNING && client && registered == 1);
        assert(lookup(bin ? DEST L"\\bin\\loft-svc.exe" : DEST L"\\loft-svc.exe"));
        assert(!wcscmp(image, bin ? DEST L"\\bin\\loft-svc.exe" : OLD));
        fail_launch = 0;
        assert(run(LOFT_UPDATE) == INSTALL_OK && !wcscmp(image, CURRENT));
        assert(!lookup(DEST L"\\bin\\loft-svc.exe") && !lookup(DEST L"\\loft-svc.exe"));
        assert(!lookup(DEST L"\\loft-setup.exe") && !lookup(DEST L"\\wintun.dll"));
        if (!bin) assert(lookup(DEST L"\\tray\\personal.png") && !lookup(DEST L"\\tray\\loft-tray-light-err-20.png"));
        verify(2);
    }
    reset(1); fail_meta = 1;
    assert(run(LOFT_SETUP) == INSTALL_REGISTRATION); verify(1);
    reset(1); fail_launch = 1;
    assert(run(LOFT_UPDATE) == INSTALL_LAUNCH); verify(1);
    assert(starts == 2 && state == SERVICE_RUNNING && client);
    reset(1); fail_start = 1; wcscpy(image, OLD);
    assert(run(LOFT_UPDATE) == INSTALL_SERVICE); verify(1);
    assert(!wcscmp(image, OLD) && state == SERVICE_RUNNING && client);
    reset(1); state = SERVICE_STOPPED;
    assert(run(LOFT_UPDATE) == INSTALL_OK && !starts && !stops); verify(2);
    reset(1); wcscpy(image, L"C:\\Other\\bin\\loft-service.exe");
    assert(run(LOFT_SETUP) == INSTALL_SERVICE); verify(1);
    assert(run(LOFT_UPDATE) == INSTALL_OK && !stops && !starts);
    reset(1); fail_delete = 1;
    assert(run(LOFT_REMOVE) == INSTALL_SERVICE && !cleared); verify(1);
    reset(1);
    assert(run(LOFT_REMOVE) == INSTALL_OK && !image[0] && cleared); verify(0);
    assert(run(LOFT_REMOVE) == INSTALL_LOCATION);
    reset(0); fail_start = 1;
    assert(run(LOFT_SETUP) == INSTALL_SERVICE && !image[0] && !registered && !lookup(DEST));
    reset(0);
    assert(run(LOFT_SETUP) == INSTALL_OK && client && state == SERVICE_RUNNING);
    reset(1); registered = 0; image[0] = 0;
    DeleteFileW(DEST L"\\" LOFT_SETUP_PATH);
    assert(run(LOFT_UPDATE) == INSTALL_OK && !registered && !starts && !lookup(DEST L"\\" LOFT_SETUP_PATH));
    reset(1); lookup(DEST L"\\bin")->directory |= FILE_ATTRIBUTE_REPARSE_POINT;
    assert(run(LOFT_REMOVE) == INSTALL_STAGE && !moves);
    reset(1); fail_backup = 1; fails_at = 2;
    assert(run(LOFT_UPDATE) == INSTALL_ROLLBACK && lookup(install_backup_path));
    reset(1); put(DEST L"\\loft-setup.exe", 1, 0); put(DEST L"\\loft-svc.exe", 1, 0);
    assert(run(LOFT_UPDATE) == INSTALL_OK && !lookup(DEST L"\\loft-setup.exe") && !lookup(DEST L"\\loft-svc.exe"));
    verify(2);
    printf("install: %d update and %d uninstall failures, rollback, migration and service lifecycle OK\n", swaps, swaps / 2);
}
