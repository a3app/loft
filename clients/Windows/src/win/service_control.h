#ifndef LOFT_SERVICE_CONTROL_H
#define LOFT_SERVICE_CONTROL_H

#include <windows.h>
#include "layout.h"

typedef struct {
    SC_HANDLE scm, handle;
    wchar_t path[MAX_PATH + 2], previous[MAX_PATH + 2];
    int running, changed, created, start_requested;
} ServiceChange;

#ifdef _WIN32
#define LOFT_PIPE_CTL L"\\\\.\\pipe\\loft-ctl"
#define LOFT_PIPE_SCOPED LOFT_PIPE_CTL L"-%lu"
HANDLE service_connect(DWORD pid, DWORD flags, DWORD timeout);
#endif

/* 1 = this directory, 0 = absent or another portable copy, -1 = unknown. */
int service_flat_owned(const wchar_t *dir);
int service_owned(const wchar_t *dir);
int service_open(ServiceChange *s, const wchar_t *dir, InstallMode mode);
int service_stop(ServiceChange *s);
int service_apply(ServiceChange *s, InstallMode mode, int force_start);
int service_restore(ServiceChange *s);
void service_close(ServiceChange *s);

#endif
