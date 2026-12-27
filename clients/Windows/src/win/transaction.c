/* Setup and ZIP updates share this commit point, as does uninstall. */
#define WIN32_LEAN_AND_MEAN
#include "install.h"
#include "registration.h"
#include "service_control.h"

wchar_t install_backup_path[MAX_PATH];

static InstallResult run(InstallMode mode, const wchar_t *target, const wchar_t *source,
                          DWORD pid, int open_app, int assoc, InstallDesktop desktop) {
    wchar_t dir[MAX_PATH], registered[MAX_PATH];
    FilePlan *files = NULL;
    Registration *reg = NULL;
    ServiceChange service = {0};
    int closed = 0, stopped = 0, launched = 0, restored = 1;
    InstallResult result = INSTALL_LOCATION;
    HANDLE lock = CreateMutexW(NULL, FALSE, L"Global\\LoftMaintenance");
    if (!lock) return INSTALL_BUSY;
    DWORD wait = WaitForSingleObject(lock, 0);
    if (wait != WAIT_OBJECT_0 && wait != WAIT_ABANDONED) {
        CloseHandle(lock);
        return INSTALL_BUSY;
    }
    install_backup_path[0] = 0;
    if (!install_normalize(target, dir)) goto done;
    int known = install_location(registered);
    int installed = known == 1 && !wcsicmp(registered, dir);
    if (known < 0 || (mode == LOFT_REMOVE && !installed)
        || (mode == LOFT_SETUP && known && !installed)) goto done;
    result = INSTALL_STAGE;
    files = layout_prepare(dir, source, mode, installed);
    if (!files) {
        if (GetLastError() == ERROR_DIR_NOT_EMPTY) result = INSTALL_LOCATION;
        goto done;
    }
    wcscpy(install_backup_path, layout_backup(files));
    result = INSTALL_SERVICE;
    if (!service_open(&service, dir, mode)) goto done;
    result = INSTALL_REGISTRATION;
    if (installed || mode == LOFT_SETUP) {
        reg = registration_save(install_backup_path);
        if (!reg) goto done;
    }
    result = INSTALL_CLIENT;
    if (desktop) {
        if (!service.running || !desktop(dir, pid, DESKTOP_CLOSE)) goto done;
        closed = 1;
    } else if (!install_close_client(dir, pid, &closed)) goto done;
    result = INSTALL_SERVICE;
    if (!service_stop(&service)) goto undo;
    stopped = 1;
    result = INSTALL_FILES;
    if (!layout_apply(files) || (mode == LOFT_SERVICE_UPDATE ? !layout_service_complete(dir) :
        (mode != LOFT_REMOVE && !layout_complete(dir, installed || mode == LOFT_SETUP))))
        goto undo;
    result = INSTALL_REGISTRATION;
    if (!registration_apply(reg, dir, mode, assoc)) goto undo;
    result = INSTALL_SERVICE;
    /* On removal this is the last fallible step before commit. No service is
       deleted during a repair or update. */
    if (!service_apply(&service, mode, 0)) goto undo;
    if (mode == LOFT_REMOVE) registration_clear_user(dir);
    else if (open_app) {
        result = INSTALL_LAUNCH;
        launched = 1;
        if (!(desktop ? desktop(dir, pid, DESKTOP_START) : install_launch_ready(dir))) goto undo;
    }
    result = INSTALL_OK;
    goto done;

undo:
    if (launched) {
        int ignored = 0;
        if (!(desktop ? desktop(dir, pid, DESKTOP_UNDO) : install_close_client(dir, 0, &ignored))) restored = 0;
    }
    if (service.start_requested && !service_stop(&service)) restored = 0;
    if (stopped && !layout_restore(files)) restored = 0;
    if ((restored || service.created) && !service_restore(&service)) restored = 0;
done:
    service_close(&service);
    int commit = result == INSTALL_OK;
    int clean = registration_finish(reg, commit);
    if (files && !layout_finish(files, commit)) clean = 0;
    if (!commit && (!restored || !clean)) result = INSTALL_ROLLBACK;
    if (commit && !clean) result = INSTALL_CLEANUP;
    ReleaseMutex(lock);
    CloseHandle(lock);
    if (!commit && restored) {
        if (desktop) {
            if (closed) desktop(dir, pid, DESKTOP_REOPEN);
        } else if (closed || (mode == LOFT_UPDATE && pid && result != INSTALL_LOCATION)) {
            install_reopen(dir);
        }
    }
    return result;
}

InstallResult install_run(InstallMode mode, const wchar_t *target, const wchar_t *source,
                          DWORD pid, int open_app, int assoc) {
    return run(mode, target, source, pid, open_app, assoc, NULL);
}

InstallResult install_service_update(const wchar_t *target, const wchar_t *source,
                                     DWORD service_pid, InstallDesktop desktop) {
    if (!desktop || !service_pid) return INSTALL_SERVICE;
    return run(LOFT_UPDATE, target, source, service_pid, 1, 1, desktop);
}

InstallResult install_tunnel_update(const wchar_t *target, const wchar_t *source,
                                    DWORD service_pid, InstallDesktop desktop) {
    if (!desktop || !service_pid) return INSTALL_SERVICE;
    return run(LOFT_SERVICE_UPDATE, target, source, service_pid, 1, 0, desktop);
}
