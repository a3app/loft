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

static BYTE *read_release(const wchar_t *work, const char *version, UpdateHeader *hdr, char *sums) {
    DWORD size;
    if (strlen(version) >= sizeof hdr->version
        || !read_small(work, L"update.sig", hdr->signature, sizeof hdr->signature, &size)
        || size != sizeof hdr->signature
        || !read_small(work, L"update.sums", sums, UPDATE_MAX_SUMS, &hdr->sums_size)) return NULL;
    strcpy(hdr->version, version);
    HANDLE zip = input(work, L"update.zip", UPDATE_MAX_ZIP, &hdr->zip_size);
    if (zip == INVALID_HANDLE_VALUE) return NULL;
    BYTE *data = malloc(hdr->zip_size);
    int ok = data && ReadFile(zip, data, hdr->zip_size, &size, NULL) && size == hdr->zip_size;
    CloseHandle(zip);
    if (!ok) { free(data); return NULL; }
    return data;
}

static int upload(HANDLE pipe, const UpdateHeader *hdr, const char *sums, const BYTE *zip) {
    if (!update_write(pipe, hdr, sizeof *hdr) || !update_write(pipe, sums, hdr->sums_size)) return 0;
    for (DWORD off = 0; off < hdr->zip_size; off += UPDATE_CHUNK)
        if (!update_write(pipe, zip + off, min(UPDATE_CHUNK, hdr->zip_size - off))) return 0;
    return 1;
}

const char *update_submit(const wchar_t *dir, const wchar_t *work, const char *version, int *invalid) {
    HANDLE pipe = INVALID_HANDLE_VALUE, child = NULL;
    const char *error = "update: could not read release files";
    wchar_t exe[MAX_PATH], copy[MAX_PATH], service[MAX_PATH], stage[MAX_PATH] = {0};
    UpdateHeader hdr = {0};
    char sums[UPDATE_MAX_SUMS];
    BYTE code;
    BYTE *zip = read_release(work, version, &hdr, sums);
    if (!zip) return error;
    /* Verify the very same buffer used for both copies before requesting
       migration or transmitting anything. SYSTEM repeats verification. */
    if (!update_verify(&hdr, sums, zip)) {
        *invalid = 1;
        error = "update: invalid signature, archive, architecture or version";
        goto out;
    }
    error = "update: service ownership changed";
    if (portable_target(dir, service) != 1) goto out;
    if (!wcsicmp(dir, service) && !service_protected(dir)) {
        wchar_t registered[MAX_PATH];
        int known = install_location(registered);
        error = "update: protected installation folder required";
        if (known < 0 || (known && !wcsicmp(registered, dir))) goto out;
        error = "update: portable service migration cancelled or failed";
        if (!svc_manage_interactive(0) || portable_target(dir, service) != 1 || !wcsicmp(dir, service)) goto out;
    }
    int split = wcsicmp(dir, service) != 0;
    if (split) {
        error = "update: cannot stage verified portable package";
        if (!layout_join(stage, work, L"package") || !CreateDirectoryW(stage, NULL)) {
            stage[0] = 0;
            goto out;
        }
        if (!update_extract(zip, hdr.zip_size, stage) || !layout_complete(stage, 0)) goto out;
    }
    error = "update: service unavailable or incompatible";
    pipe = connect_service(service);
    if (pipe == INVALID_HANDLE_VALUE) goto out;
    if (!update_write(pipe, UPDATE_COMMAND, sizeof UPDATE_COMMAND - 1)
        || !update_read(pipe, &code, 1, GetTickCount() + 15000)) goto out;
    if (code != UPDATE_SEND) { error = "update: service busy or service directory not protected"; goto out; }
    error = "update: service transfer failed";
    if (!upload(pipe, &hdr, sums, zip) || !update_read(pipe, &code, 1, GetTickCount() + 60000)) goto out;
    if (code != UPDATE_ACCEPTED) {
        *invalid = code == UPDATE_INVALID;
        error = *invalid ? "update: service rejected signature, package, architecture or version"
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
        || !update_spawn(pipe, work, split ? L"--observe-portable" : L"--observe-update", GetCurrentProcessId(), dir, &child)) goto out;
    error = NULL;
out:
    free(zip);
    if (pipe != INVALID_HANDLE_VALUE) CloseHandle(pipe);
    if (child) {
        /* Normally the observer closes us first. If preflight failed,
           let the download thread release the lock and report the error. */
        DWORD status = 1;
        if (WaitForSingleObject(child, INFINITE) == WAIT_OBJECT_0) GetExitCodeProcess(child, &status);
        CloseHandle(child);
        if (status) error = "update: service maintenance failed";
    }
    if (stage[0]) layout_clear_stage(stage);
    return error;
}

int update_observe(HANDLE pipe, DWORD pid, const wchar_t *dir, int split) {
    int closed = 0, started = 0;
    BYTE code;
    DWORD flags;
    FilePlan *files = NULL;
    wchar_t backup[MAX_PATH] = {0};
    int commit = 0, applied = 0, restored = 1, complete = 0;
    if (!pid || !GetNamedPipeInfo(pipe, &flags, NULL, NULL, NULL) || (flags & PIPE_SERVER_END)) return 0;
    if (split) {
        wchar_t work[MAX_PATH], stage[MAX_PATH], service[MAX_PATH], normalized[MAX_PATH];
        exe_dir(work, MAX_PATH);
        if (!install_normalize(dir, normalized) || wcsicmp(dir, normalized)
            || portable_target(dir, service) != 1 || !wcsicmp(dir, service)
            || !layout_join(stage, work, L"package")) return 0;
        files = layout_prepare(dir, stage, LOFT_UPDATE, 0);
        layout_clear_stage(stage);
        if (!files) return 0;
        wcscpy(backup, layout_backup(files));
    }
    if (!update_send(pipe, UPDATE_SEND)) goto done;
    while (update_read(pipe, &code, 1, GetTickCount() + 180000)) {
        int ok = 0;
        if (code <= INSTALL_CLEANUP) {
            complete = 1;
            commit = code == INSTALL_OK || code == INSTALL_CLEANUP;
            if (code == INSTALL_ROLLBACK || code == INSTALL_CLEANUP) {
                if (!update_read(pipe, install_backup_path, sizeof install_backup_path, GetTickCount() + 5000))
                    install_backup_path[0] = 0;
                install_backup_path[MAX_PATH - 1] = 0;
            }
            break;
        }
        if (code == DESKTOP_CLOSE && !closed) {
            ok = install_close_client(dir, pid, &closed);
            if (ok) closed = 1;
        } else if (code == DESKTOP_START && closed && !started) {
            started = 1;
            applied = files != NULL;
            ok = (!files || (layout_apply(files) && layout_complete(dir, 0))) && install_launch_ready(dir);
        } else if (code == DESKTOP_UNDO && started) {
            int ignored = 0;
            ok = install_close_client(dir, 0, &ignored);
            if (applied) {
                restored = ok && layout_restore(files);
                ok = restored;
                applied = 0;
            }
        } else if (code == DESKTOP_REOPEN && closed && restored) {
            install_reopen(dir);
            ok = 1;
        } else break;
        if (!update_send(pipe, (BYTE)ok)) break;
    }
done:
    /* When the worker disappears after a swap, retain the previous files.
       We cannot assume the service has committed or rolled back. */
    if (files && (!layout_finish(files, commit) || !restored || (applied && !commit))) {
        wcscpy(install_backup_path, backup);
        code = commit ? INSTALL_CLEANUP : INSTALL_ROLLBACK;
        complete = 1;
    }
    if (complete && code != INSTALL_OK) {
        wchar_t text[512];
        install_error((InstallResult)code, text, 512);
        MessageBoxW(NULL, text, L"Loft", code == INSTALL_CLEANUP ? MB_ICONWARNING : MB_ICONERROR);
    } else if (!complete && closed) MessageBoxW(NULL, L"Lost contact with the Loft updater.", L"Loft", MB_ICONERROR);
    return commit;
}
