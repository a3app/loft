/* update-v1 uses one local message-mode pipe for the whole transaction.
   Only the connected pipe handle survives the service and desktop restarts. */
#define WIN32_LEAN_AND_MEAN
#include "update.h"
#include "service_control.h"
#include <stdio.h>
#include <stdlib.h>

int update_read(HANDLE pipe, void *data, DWORD size, DWORD deadline) {
    DWORD available, got;
    while ((LONG)(deadline - GetTickCount()) > 0) {
        if (!PeekNamedPipe(pipe, NULL, 0, NULL, &available, NULL)) return 0;
        if (available)
            return ReadFile(pipe, data, size, &got, NULL) && got == size;
        Sleep(size > 1 ? 1 : 25);
    }
    return 0;
}

int update_write(HANDLE pipe, const void *data, DWORD size) {
    DWORD sent;
    return WriteFile(pipe, data, size, &sent, NULL) && sent == size;
}

int update_send(HANDLE pipe, BYTE code) {
    return update_write(pipe, &code, sizeof code);
}

/* Check the actual server PID, including after acquiring the maintenance
   lock. A request accepted by an obsolete service must never run later. */
DWORD update_service_pid(const wchar_t *dir, int try_start) {
    if (service_owned(dir) != 1) return 0;
    SC_HANDLE scm = OpenSCManagerW(NULL, NULL, SC_MANAGER_CONNECT);
    if (!scm) return 0;
    SC_HANDLE h = OpenServiceW(scm, L"loft", SERVICE_QUERY_STATUS);
    SERVICE_STATUS_PROCESS status;
    DWORD needed, pid = 0, start = GetTickCount();
    while (h && QueryServiceStatusEx(h, SC_STATUS_PROCESS_INFO, (BYTE *)&status, sizeof status, &needed)) {
        if (status.dwCurrentState == SERVICE_RUNNING) {
            pid = status.dwProcessId;
            break;
        }
        if (!try_start || GetTickCount() - start > 15000) break;
        if (status.dwCurrentState == SERVICE_STOPPED) {
            SC_HANDLE run = OpenServiceW(scm, L"loft", SERVICE_START);
            if (!run) break;
            int ok = StartServiceW(run, 0, NULL) || GetLastError() == ERROR_SERVICE_ALREADY_RUNNING;
            CloseServiceHandle(run);
            if (!ok) break;
        } else if (status.dwCurrentState != SERVICE_START_PENDING) break;
        Sleep(100);
    }
    if (h) CloseServiceHandle(h);
    CloseServiceHandle(scm);
    return pid;
}

/* Each side starts a helper in its own security context. Never forward a
   command line, an executable path or an OS handle supplied by the peer. */
int update_spawn(HANDLE pipe, const wchar_t *src, const wchar_t *mode,
                 DWORD pid, const wchar_t *dir, HANDLE *child) {
    STARTUPINFOEXW si = {0};
    PROCESS_INFORMATION pi;
    SIZE_T size = 0;
    HANDLE copy = NULL, self = GetCurrentProcess();
    wchar_t exe[MAX_PATH], cmd[1024];
    int ok = 0;
    if (!layout_join(exe, src, L"loft.exe") || wcschr(dir, L'"')) return 0;
    if (!DuplicateHandle(self, pipe, self, &copy, 0, TRUE, DUPLICATE_SAME_ACCESS)) return 0;
    int n = _snwprintf(cmd, 1024, L"\"%ls\" %ls %llu %lu \"%ls\"",
                       exe, mode, (unsigned long long)(ULONG_PTR)copy, (unsigned long)pid, dir);
    if (n <= 0 || n >= 1024) goto out;
    si.StartupInfo.cb = sizeof si;
    InitializeProcThreadAttributeList(NULL, 1, 0, &size);
    si.lpAttributeList = malloc(size);
    if (!si.lpAttributeList || !InitializeProcThreadAttributeList(si.lpAttributeList, 1, 0, &size)) goto out;
    if (UpdateProcThreadAttribute(si.lpAttributeList, 0, PROC_THREAD_ATTRIBUTE_HANDLE_LIST, &copy,
                                  sizeof copy, NULL, NULL)
        && CreateProcessW(exe, cmd, NULL, NULL, TRUE, EXTENDED_STARTUPINFO_PRESENT | CREATE_NO_WINDOW,
                          NULL, src, &si.StartupInfo, &pi)) {
        CloseHandle(pi.hThread);
        if (child) *child = pi.hProcess;
        else CloseHandle(pi.hProcess);
        ok = 1;
    }
    DeleteProcThreadAttributeList(si.lpAttributeList);
out:
    free(si.lpAttributeList);
    CloseHandle(copy);
    return ok;
}
