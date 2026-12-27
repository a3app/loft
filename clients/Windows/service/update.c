/* Local update endpoint. The desktop sends only bytes. Neither the target
   directory nor the worker executable is selected by the pipe client. */
#define WIN32_LEAN_AND_MEAN
#include "update.h"
#include <aclapi.h>
#include <sddl.h>
#include <shlobj.h>
#include <stdlib.h>
#include <string.h>

static LONG receiving;

static int target(wchar_t *dir) {
    wchar_t *tail;
    DWORD n = GetModuleFileNameW(NULL, dir, MAX_PATH);
    if (!n || n >= MAX_PATH || n <= wcslen(L"\\" LOFT_SERVICE_PATH)) return 0;
    tail = dir + n - wcslen(L"\\" LOFT_SERVICE_PATH);
    if (wcsicmp(tail, L"\\" LOFT_SERVICE_PATH)) return 0;
    *tail = 0;
    if (dir[1] != L':' || dir[2] != L'\\' || !dir[3] || update_service_pid(dir, 0) != GetCurrentProcessId()) return 0;
    return service_protected(dir);
}

/* A fresh ACL-protected workspace, outside both the user temp folder and
   the target. Users may read the installed copies, but never modify staging. */
static int workspace(wchar_t *src) {
    wchar_t base[MAX_PATH], name[64], path[MAX_PATH];
    GUID id;
    PSECURITY_DESCRIPTOR sd = NULL;
    wcscpy(name, L"Loft-");
    if (SHGetFolderPathW(NULL, CSIDL_COMMON_APPDATA, NULL, 0, base) != S_OK
        || FAILED(CoCreateGuid(&id)) || !StringFromGUID2(&id, name + 5, 59)
        || !layout_join(path, base, name)
        || !ConvertStringSecurityDescriptorToSecurityDescriptorW(
            L"D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GRGX;;;BU)", SDDL_REVISION_1, &sd, NULL)) return 0;
    SECURITY_ATTRIBUTES sa = {sizeof sa, sd, FALSE};
    int ok = CreateDirectoryW(path, &sa);
    LocalFree(sd);
    if (ok) wcscpy(src, path);
    return ok;
}

static DWORD WINAPI receive_update(void *arg) {
    HANDLE pipe = arg;
    HANDLE child = NULL;
    UpdateHeader hdr;
    char sums[UPDATE_MAX_SUMS];
    BYTE *zip = NULL;
    wchar_t dir[MAX_PATH], src[MAX_PATH] = {0};
    DWORD deadline = GetTickCount() + 60000;
    BYTE error = UPDATE_UNAVAILABLE;
    if (!target(dir) || !update_send(pipe, UPDATE_SEND)) goto fail;
    error = UPDATE_INVALID;
    if (!update_read(pipe, &hdr, sizeof hdr, deadline)
        || hdr.zip_size < 22 || hdr.zip_size > UPDATE_MAX_ZIP
        || !hdr.sums_size || hdr.sums_size > sizeof sums
        || !update_read(pipe, sums, hdr.sums_size, deadline)
        || !(zip = malloc(hdr.zip_size))) goto fail;
    for (DWORD off = 0; off < hdr.zip_size;) {
        DWORD n = min(UPDATE_CHUNK, hdr.zip_size - off);
        if (!update_read(pipe, zip + off, n, deadline)) goto fail;
        off += n;
    }
    if (!update_verify(&hdr, sums, zip)) goto fail;
    error = UPDATE_UNAVAILABLE;
    if (!workspace(src) || !update_extract(zip, hdr.zip_size, src) || !layout_complete(src, 0)
        || !update_spawn(pipe, src, L"--service-update", GetCurrentProcessId(), dir, &child)) goto fail;
    /* The worker inherited this end. DisconnectNamedPipe would break it. */
    goto done;
fail:
    if (src[0]) layout_clear_stage(src);
    update_send(pipe, error);
done:
    free(zip);
    CloseHandle(pipe);
    if (child) {
        /* Only one pending worker. A successful handoff stops this service,
           otherwise wait for failed preflight to release its workspace. */
        WaitForSingleObject(child, INFINITE);
        CloseHandle(child);
    }
    InterlockedExchange(&receiving, 0);
    return 0;
}

/* Transfer ownership of this connection, leaving tunnel commands available. */
int update_accept(HANDLE pipe) {
    if (InterlockedCompareExchange(&receiving, 1, 0)) return 0;
    HANDLE thread = CreateThread(NULL, 0, receive_update, pipe, 0, NULL);
    if (!thread) {
        InterlockedExchange(&receiving, 0);
        return 0;
    }
    CloseHandle(thread);
    return 1;
}
