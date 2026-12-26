/* User-side transport and desktop observer for signed service updates. */
#include "common.h"
#include "update.h"

static HANDLE connect_service(const wchar_t *dir) {
    const wchar_t *name = L"\\\\.\\pipe\\loft-ctl";
    DWORD expected = update_service_pid(dir, 1), started = GetTickCount();
    if (!expected) return INVALID_HANDLE_VALUE;
    do {
        HANDLE h = CreateFileW(name, GENERIC_READ | GENERIC_WRITE, 0, NULL, OPEN_EXISTING,
                               SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION, NULL);
        if (h != INVALID_HANDLE_VALUE) {
            ULONG pid;
            DWORD mode = PIPE_READMODE_MESSAGE;
            if (GetNamedPipeServerProcessId(h, &pid) && pid == expected
                && SetNamedPipeHandleState(h, &mode, NULL, NULL)) return h;
            CloseHandle(h);
            break;
        }
        if (GetLastError() != ERROR_PIPE_BUSY && GetLastError() != ERROR_FILE_NOT_FOUND) break;
        if (!WaitNamedPipeW(name, 100)) Sleep(20);
    } while (GetTickCount() - started < 5000);
    return INVALID_HANDLE_VALUE;
}

static HANDLE input(const wchar_t *work, const wchar_t *name, DWORD max_size, DWORD *size) {
    wchar_t path[MAX_PATH];
    LARGE_INTEGER n;
    if (!layout_join(path, work, name)) return INVALID_HANDLE_VALUE;
    HANDLE h = CreateFileW(path, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_FLAG_OPEN_REPARSE_POINT, NULL);
    if (h != INVALID_HANDLE_VALUE) {
        if (GetFileSizeEx(h, &n) && n.QuadPart > 0 && n.QuadPart <= max_size) {
            *size = n.LowPart;
            return h;
        }
        CloseHandle(h);
    }
    return INVALID_HANDLE_VALUE;
}

static int read_small(const wchar_t *work, const wchar_t *name, void *bytes, DWORD limit, DWORD *size) {
    HANDLE h = input(work, name, limit, size);
    DWORD got;
    if (h == INVALID_HANDLE_VALUE) return 0;
    int ok = ReadFile(h, bytes, *size, &got, NULL) && got == *size;
    CloseHandle(h);
    return ok;
}

static int upload(HANDLE pipe, const wchar_t *work, const char *version) {
    UpdateHeader hdr = {0};
    BYTE buf[UPDATE_CHUNK];
    char sums[UPDATE_MAX_SUMS];
    DWORD size;
    if (strlen(version) >= sizeof hdr.version
        || !read_small(work, L"update.sig", hdr.signature, sizeof hdr.signature, &size)
        || size != sizeof hdr.signature
        || !read_small(work, L"update.sums", sums, sizeof sums, &hdr.sums_size)) return 0;
    strcpy(hdr.version, version);
    HANDLE zip = input(work, L"update.zip", UPDATE_MAX_ZIP, &hdr.zip_size);
    if (zip == INVALID_HANDLE_VALUE) return 0;
    int ok = update_write(pipe, &hdr, sizeof hdr) && update_write(pipe, sums, hdr.sums_size);
    for (DWORD remaining = hdr.zip_size; ok && remaining;) {
        DWORD n = min(remaining, sizeof buf), got;
        ok = ReadFile(zip, buf, n, &got, NULL) && got == n && update_write(pipe, buf, n);
        remaining -= n;
    }
    CloseHandle(zip);
    return ok;
}

const char *update_submit(const wchar_t *dir, const wchar_t *work, const char *version) {
    HANDLE pipe = connect_service(dir), child = NULL;
    const char *error = "update: service unavailable or incompatible, check the service and installation folder";
    wchar_t exe[MAX_PATH], copy[MAX_PATH];
    BYTE code;
    if (pipe == INVALID_HANDLE_VALUE) return error;
    if (!update_write(pipe, UPDATE_COMMAND, sizeof UPDATE_COMMAND - 1)
        || !update_read(pipe, &code, 1, GetTickCount() + 15000) || code != UPDATE_SEND) goto out;
    error = "update: service transfer failed";
    if (!upload(pipe, work, version) || !update_read(pipe, &code, 1, GetTickCount() + 60000)) goto out;
    if (code != UPDATE_ACCEPTED) {
        error = code == UPDATE_INVALID ? "update: invalid signature, package, architecture or version"
                                       : "update: service could not stage the release";
        goto out;
    }
    /* Use the existing client as observer, never an executable supplied
       by the network. All downloaded files can now be discarded. */
    if (layout_join(copy, work, L"update.zip")) DeleteFileW(copy);
    if (layout_join(copy, work, L"update.sums")) DeleteFileW(copy);
    if (layout_join(copy, work, L"update.sig")) DeleteFileW(copy);
    error = "update: cannot start the desktop observer";
    if (!layout_join(exe, dir, L"loft.exe") || !layout_join(copy, work, L"loft.exe")
        || !CopyFileW(exe, copy, TRUE)
        || !update_spawn(pipe, work, L"--observe-update", GetCurrentProcessId(), dir, &child)) goto out;
    error = NULL;
out:
    CloseHandle(pipe);
    if (child) {
        /* Normally the observer closes us first. If preflight failed,
           let the download thread release the lock and report the error. */
        DWORD status = 1;
        if (WaitForSingleObject(child, INFINITE) == WAIT_OBJECT_0) GetExitCodeProcess(child, &status);
        CloseHandle(child);
        if (status) error = "update: service maintenance failed";
    }
    return error;
}

int update_observe(HANDLE pipe, DWORD pid, const wchar_t *dir) {
    int closed = 0, started = 0;
    BYTE code;
    DWORD flags;
    if (!pid || !GetNamedPipeInfo(pipe, &flags, NULL, NULL, NULL) || (flags & PIPE_SERVER_END)
        || !update_send(pipe, UPDATE_SEND)) return 0;
    while (update_read(pipe, &code, 1, GetTickCount() + 180000)) {
        int ok = 0;
        if (code <= INSTALL_CLEANUP) {
            if (code == INSTALL_ROLLBACK || code == INSTALL_CLEANUP) {
                if (!update_read(pipe, install_backup_path, sizeof install_backup_path, GetTickCount() + 5000))
                    install_backup_path[0] = 0;
                install_backup_path[MAX_PATH - 1] = 0;
            }
            if (code != INSTALL_OK) {
                wchar_t text[512];
                install_error((InstallResult)code, text, 512);
                MessageBoxW(NULL, text, L"Loft", code == INSTALL_CLEANUP ? MB_ICONWARNING : MB_ICONERROR);
            }
            return code == INSTALL_OK || code == INSTALL_CLEANUP;
        }
        if (code == DESKTOP_CLOSE && !closed) {
            ok = install_close_client(dir, pid, &closed);
            if (ok) closed = 1;
        } else if (code == DESKTOP_START && closed && !started) {
            started = 1;
            ok = install_launch_ready(dir);
        } else if (code == DESKTOP_UNDO && started) {
            int ignored = 0;
            ok = install_close_client(dir, 0, &ignored);
        } else if (code == DESKTOP_REOPEN && closed) {
            install_reopen(dir);
            ok = 1;
        } else break;
        if (!update_send(pipe, (BYTE)ok)) break;
    }
    if (closed) MessageBoxW(NULL, L"Lost contact with the Loft updater.", L"Loft", MB_ICONERROR);
    return 0;
}
