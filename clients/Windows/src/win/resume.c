/* One restart, including an empty set of connections. The desktop helper
   holds the mapping across the swap. No file, command-line profile list or
   preference survives a cancelled update or a crashed updater. */
#include "common.h"
#include "install.h"

typedef struct {
    LONG armed;
    DWORD size;
    BYTE data[4096];
} ResumeMap;

typedef struct {
    DWORD saved;
    wchar_t exe[MAX_PATH];
    SessionSnapshot sessions;
} Restart;

HANDLE resume_begin(void) {
    HANDLE map = CreateFileMappingW(INVALID_HANDLE_VALUE, NULL, PAGE_READWRITE,
                                    0, sizeof(ResumeMap), LOFT_RESUME_MAP);
    if (map && GetLastError() == ERROR_ALREADY_EXISTS) {
        CloseHandle(map);
        return NULL;
    }
    return map;
}

static ResumeMap *open_map(void) {
    HANDLE map = OpenFileMappingW(FILE_MAP_WRITE, FALSE, LOFT_RESUME_MAP);
    if (!map) return NULL;
    ResumeMap *view = MapViewOfFile(map, FILE_MAP_WRITE, 0, 0, sizeof(ResumeMap));
    CloseHandle(map);
    return view;
}

/* Capture on the GUI thread at the updater's close request, not when
   starting the download. DPAPI binds the payload to this Windows user. */
int resume_publish(void) {
    Restart state = {.saved = GetTickCount()};
    DWORD n = GetModuleFileNameW(NULL, state.exe, MAX_PATH);
    if (!n || n >= MAX_PATH) return 0;
    ResumeMap *view = open_map();
    if (!view) return 0;
    session_snapshot(&state.sessions);
    DATA_BLOB in = {sizeof state, (BYTE *)&state}, out = {0};
    int ok = CryptProtectData(&in, L"Loft update", NULL, NULL, NULL, CRYPTPROTECT_UI_FORBIDDEN, &out)
             && out.cbData <= sizeof view->data;
    if (ok) {
        memcpy(view->data, out.pbData, out.cbData);
        view->size = out.cbData;
    }
    LocalFree(out.pbData);
    UnmapViewOfFile(view);
    return ok;
}

int resume_take(SessionSnapshot *out) {
    ResumeMap *view = open_map();
    if (!view) return 0;
    int ok = 0;
    DWORD size = view->size;
    if (size && size <= sizeof view->data && InterlockedCompareExchange(&view->armed, 0, 0) == 1) {
        DATA_BLOB in = {size, view->data}, plain = {0};
        if (CryptUnprotectData(&in, NULL, NULL, NULL, NULL, CRYPTPROTECT_UI_FORBIDDEN, &plain)) {
            const Restart *state = (const Restart *)plain.pbData;
            wchar_t exe[MAX_PATH];
            DWORD n = GetModuleFileNameW(NULL, exe, MAX_PATH);
            size_t legacy = offsetof(Restart, sessions) + offsetof(SessionSnapshot, priority);
            if ((plain.cbData == sizeof *state || plain.cbData == legacy) && n && n < MAX_PATH &&
                !state->exe[MAX_PATH - 1] && !wcsicmp(state->exe, exe) &&
                GetTickCount() - state->saved < 180000 &&
                InterlockedCompareExchange(&view->armed, 0, 1) == 1) {
                memset(out, 0, sizeof *out);
                memcpy(out, &state->sessions, plain.cbData - offsetof(Restart, sessions));
                ok = 1;
            }
            LocalFree(plain.pbData);
        }
    }
    UnmapViewOfFile(view);
    return ok;
}
