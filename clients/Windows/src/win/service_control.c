/* SCM operations for setup, ZIP updates and the service command line. */
#define WIN32_LEAN_AND_MEAN
#include "service_control.h"
#include <stdio.h>
#include <stdlib.h>

#ifdef _WIN32
/* During a signed update the observer and worker retain the old pipe
   across service restarts. Look for an independent listener first. Only
   the current SCM process may answer, regardless of the name in use. */
HANDLE service_connect(DWORD pid, DWORD flags, DWORD timeout) {
    wchar_t scoped[64];
    DWORD start = GetTickCount();
    if (!pid) return INVALID_HANDLE_VALUE;
    _snwprintf(scoped, 64, LOFT_PIPE_SCOPED, (unsigned long)pid);
    flags |= SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION;
    do {
        const wchar_t *path = scoped;
        HANDLE h = CreateFileW(path, GENERIC_READ | GENERIC_WRITE, 0, NULL, OPEN_EXISTING, flags, NULL);
        if (h == INVALID_HANDLE_VALUE && GetLastError() == ERROR_FILE_NOT_FOUND) {
            path = LOFT_PIPE_CTL;
            h = CreateFileW(path, GENERIC_READ | GENERIC_WRITE, 0, NULL, OPEN_EXISTING, flags, NULL);
        }
        if (h != INVALID_HANDLE_VALUE) {
            ULONG peer;
            DWORD mode = PIPE_READMODE_MESSAGE;
            if (GetNamedPipeServerProcessId(h, &peer) && peer == pid &&
                SetNamedPipeHandleState(h, &mode, NULL, NULL)) return h;
            CloseHandle(h);
            return INVALID_HANDLE_VALUE;
        }
        DWORD error = GetLastError();
        if (error != ERROR_PIPE_BUSY && error != ERROR_FILE_NOT_FOUND) break;
        if (!WaitNamedPipeW(path, 100)) Sleep(20);
    } while (GetTickCount() - start < timeout);
    return INVALID_HANDLE_VALUE;
}
#endif

static int matches(const wchar_t *path, const wchar_t *dir, const wchar_t *rel) {
    wchar_t expected[MAX_PATH + 2];
    int n = _snwprintf(expected, MAX_PATH + 2, L"\"%ls\\%ls\"", dir, rel);
    if (n < 2 || n >= MAX_PATH + 2) return 0;
    if (!wcsicmp(path, expected)) return 1;
    expected[n - 1] = 0;
    return !wcsicmp(path, expected + 1);
}

static int owner(SC_HANDLE h, const wchar_t *dir, wchar_t *previous, int flat) {
    DWORD needed = 0;
    QUERY_SERVICE_CONFIGW *cfg;
    int result = -1;
    QueryServiceConfigW(h, NULL, 0, &needed);
    if (!needed || !(cfg = malloc(needed))) return -1;
    if (QueryServiceConfigW(h, cfg, needed, &needed)) {
        const wchar_t *path = cfg->lpBinaryPathName;
        result = matches(path, dir, LOFT_SERVICE_PATH) || matches(path, dir, LOFT_OLD_SERVICE)
            || matches(path, dir, L"bin\\" LOFT_OLD_SERVICE);
        if (flat) {
            result = matches(path, dir, LOFT_OLD_SERVICE);
#ifdef _WIN32
            result = result && cfg->dwServiceType == SERVICE_WIN32_OWN_PROCESS &&
                     cfg->lpServiceStartName && !wcsicmp(cfg->lpServiceStartName, L"LocalSystem");
#endif
        }
        if (result && previous) wcscpy(previous, path);
    }
    free(cfg);
    return result;
}

static int service_match(const wchar_t *dir, int flat) {
    SC_HANDLE scm = OpenSCManagerW(NULL, NULL, SC_MANAGER_CONNECT);
    if (!scm) return -1;
    SC_HANDLE h = OpenServiceW(scm, L"loft", SERVICE_QUERY_CONFIG);
    int own = h ? owner(h, dir, NULL, flat) : (GetLastError() == ERROR_SERVICE_DOES_NOT_EXIST ? 0 : -1);
    if (h) CloseServiceHandle(h);
    CloseServiceHandle(scm);
    return own;
}

int service_owned(const wchar_t *dir) { return service_match(dir, 0); }
int service_flat_owned(const wchar_t *dir) { return service_match(dir, 1) == 1; }

void service_close(ServiceChange *s) {
    if (s->handle) CloseServiceHandle(s->handle);
    if (s->scm) CloseServiceHandle(s->scm);
    s->handle = s->scm = NULL;
}

static int stable(SC_HANDLE h, DWORD *state) {
    DWORD begin = GetTickCount();
    SERVICE_STATUS status;
    do {
        if (!QueryServiceStatus(h, &status)) return 0;
        *state = status.dwCurrentState;
        if (*state == SERVICE_STOPPED || *state == SERVICE_RUNNING) return 1;
        if (*state != SERVICE_STOP_PENDING && *state != SERVICE_START_PENDING) {
            SetLastError(ERROR_SERVICE_CANNOT_ACCEPT_CTRL);
            return 0;
        }
        Sleep(100);
    } while (GetTickCount() - begin < 30000);
    SetLastError(ERROR_TIMEOUT);
    return 0;
}

static int start(SC_HANDLE h) {
    DWORD state;
    if (!StartServiceW(h, 0, NULL) && GetLastError() != ERROR_SERVICE_ALREADY_RUNNING) return 0;
    if (!stable(h, &state)) return 0;
    if (state == SERVICE_RUNNING) return 1;
    SetLastError(ERROR_SERVICE_NOT_ACTIVE);
    return 0;
}

int service_stop(ServiceChange *s) {
    SERVICE_STATUS status;
    DWORD state;
    if (!s->handle) return 1;
    if (!stable(s->handle, &state)) return 0;
    if (state == SERVICE_STOPPED) return 1;
#ifdef _WIN32
    /* STOPPED can precede release of the mapped service and Wintun DLL. */
    SERVICE_STATUS_PROCESS process;
    DWORD needed;
    HANDLE exiting = NULL;
    if (QueryServiceStatusEx(s->handle, SC_STATUS_PROCESS_INFO, (BYTE *)&process, sizeof process, &needed)
        && process.dwProcessId) exiting = OpenProcess(SYNCHRONIZE, FALSE, process.dwProcessId);
#endif
    int stopped = (ControlService(s->handle, SERVICE_CONTROL_STOP, &status)
                   || GetLastError() == ERROR_SERVICE_NOT_ACTIVE)
                  && stable(s->handle, &state) && state == SERVICE_STOPPED;
#ifdef _WIN32
    if (exiting) {
        if (stopped) WaitForSingleObject(exiting, 5000);
        CloseHandle(exiting);
    }
#endif
    return stopped;
}

int service_open(ServiceChange *s, const wchar_t *dir, InstallMode mode) {
    DWORD state, access = SERVICE_QUERY_CONFIG | SERVICE_QUERY_STATUS | SERVICE_STOP | SERVICE_START;
    int n = _snwprintf(s->path, MAX_PATH + 2, L"\"%ls\\" LOFT_SERVICE_PATH L"\"", dir);
    if (n <= 0 || n >= MAX_PATH + 2) return 0;
    int own = service_owned(dir);
    if (!own && mode != LOFT_SETUP) return 1;
    if (own < 0) return 0;
    s->scm = OpenSCManagerW(NULL, NULL, SC_MANAGER_CONNECT | (mode == LOFT_SETUP ? SC_MANAGER_CREATE_SERVICE : 0));
    if (!s->scm) return 0;
    access |= mode == LOFT_REMOVE ? DELETE : SERVICE_CHANGE_CONFIG;
    s->handle = OpenServiceW(s->scm, L"loft", access);
    if (!s->handle) return GetLastError() == ERROR_SERVICE_DOES_NOT_EXIST && !own;
    if (owner(s->handle, dir, s->previous, 0) != 1) {
        SetLastError(ERROR_SERVICE_EXISTS);
        return 0;
    }
    if (!stable(s->handle, &state)) return 0;
    s->running = state == SERVICE_RUNNING;
    return 1;
}

static int change_path(SC_HANDLE h, const wchar_t *path) {
    return ChangeServiceConfigW(h, SERVICE_NO_CHANGE, SERVICE_NO_CHANGE, SERVICE_NO_CHANGE,
                                path, NULL, NULL, NULL, NULL, NULL, NULL);
}

int service_apply(ServiceChange *s, InstallMode mode, int force_start) {
    if (mode == LOFT_REMOVE) return !s->handle || DeleteService(s->handle);
    if (!s->handle) {
        if (mode != LOFT_SETUP) return 1;
        s->handle = CreateServiceW(s->scm, L"loft", L"Loft",
            SERVICE_QUERY_STATUS | SERVICE_START | SERVICE_STOP | SERVICE_CHANGE_CONFIG | DELETE,
            SERVICE_WIN32_OWN_PROCESS, SERVICE_AUTO_START, SERVICE_ERROR_NORMAL,
            s->path, NULL, NULL, L"Tcpip\0", NULL, NULL);
        if (!s->handle) return 0;
        s->created = 1;
        SERVICE_DESCRIPTIONW desc = {L"Loft tunnel: Wintun adapter, routes, and the packet pipe for loft-core."};
        if (!ChangeServiceConfig2W(s->handle, SERVICE_CONFIG_DESCRIPTION, &desc)) return 0;
    } else if (wcsicmp(s->path, s->previous)) {
        if (!change_path(s->handle, s->path)) return 0;
        s->changed = 1;
    }
    if (!s->running && !s->created && !force_start) return 1;
    s->start_requested = 1;
    return start(s->handle);
}

/* Caller stops any newly launched service and restores files first. */
int service_restore(ServiceChange *s) {
    if (!s->handle) return 1;
    if (s->created) return DeleteService(s->handle);
    if (s->changed && !change_path(s->handle, s->previous)) return 0;
    return !s->running || start(s->handle);
}
