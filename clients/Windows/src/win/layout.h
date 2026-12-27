#ifndef LOFT_WIN_LAYOUT_H
#define LOFT_WIN_LAYOUT_H

#include <wchar.h>

#define LOFT_CORE_PATH L"bin\\loft-core.exe"
#define LOFT_SERVICE_PATH L"bin\\loft-service.exe"
#define LOFT_WINTUN_PATH L"bin\\wintun.dll"
#define LOFT_SETUP_PATH L"bin\\loft-setup.exe"
#define LOFT_OLD_CORE L"loft-front.exe"
#define LOFT_OLD_SERVICE L"loft-svc.exe"

typedef enum { LOFT_SETUP, LOFT_UPDATE, LOFT_REMOVE, LOFT_SERVICE_UPDATE } InstallMode;
typedef struct FilePlan FilePlan;

int layout_join(wchar_t *out, const wchar_t *dir, const wchar_t *name);
int layout_service_complete(const wchar_t *dir);
int layout_complete(const wchar_t *dir, int setup);
int layout_allowed(const wchar_t *rel, int setup);
int layout_workspace(wchar_t *path, const wchar_t *parent);
void layout_clear_stage(const wchar_t *dir);
FilePlan *layout_prepare(const wchar_t *dir, const wchar_t *src, InstallMode mode, int installed);
const wchar_t *layout_backup(const FilePlan *plan);
int layout_apply(FilePlan *plan);
int layout_restore(FilePlan *plan);
int layout_finish(FilePlan *plan, int commit);

#endif
