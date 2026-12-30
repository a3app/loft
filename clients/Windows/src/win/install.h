#ifndef LOFT_INSTALL_H
#define LOFT_INSTALL_H

#include <windows.h>
#include "layout.h"

#define LOFT_UNINSTALL_KEY L"Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\Loft"

/* The GUI creates a session-local, pagefile-backed section only while
   updating. The desktop updater pins it across file replacement and arms
   its first word for each launch, including a rollback. */
#ifdef LOFT_UI_TEST
#define LOFT_RESUME_MAP L"Local\\LoftTestUpdateResume-v1"
#else
#define LOFT_RESUME_MAP L"Local\\LoftUpdateResume-v1"
#endif

typedef enum {
    INSTALL_OK, INSTALL_BUSY, INSTALL_LOCATION, INSTALL_STAGE, INSTALL_CLIENT,
    INSTALL_SERVICE, INSTALL_FILES, INSTALL_REGISTRATION, INSTALL_LAUNCH,
    INSTALL_ROLLBACK, INSTALL_CLEANUP
} InstallResult;

/* The SYSTEM worker delegates desktop operations back to the originating
   session. No desktop process is launched in the service account. */
enum { DESKTOP_CLOSE = 32, DESKTOP_START, DESKTOP_UNDO, DESKTOP_REOPEN };
typedef int (*InstallDesktop)(const wchar_t *dir, DWORD pid, int request);
InstallResult install_service_update(const wchar_t *target, const wchar_t *source,
                                     DWORD service_pid, InstallDesktop desktop);

InstallResult install_tunnel_update(const wchar_t *target, const wchar_t *source,
                                    DWORD service_pid, InstallDesktop desktop);
extern wchar_t install_backup_path[MAX_PATH];
int install_close_client(const wchar_t *dir, DWORD pid, int *closed);
int install_launch_ready(const wchar_t *dir);
void install_reopen(const wchar_t *dir);
int install_location(wchar_t *dir);
int install_normalize(const wchar_t *input, wchar_t *dir);
int install_elevated(void);
int install_needs_admin(const wchar_t *dir);
InstallResult install_run(InstallMode mode, const wchar_t *dir, const wchar_t *source,
                          DWORD pid, int open_app, int assoc);
void install_error(InstallResult result, wchar_t *text, int capacity);

#endif
