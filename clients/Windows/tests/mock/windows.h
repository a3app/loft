/* Minimal test surface for the real file plan, SCM and transaction code.
   Only the host test target adds this directory to its include path. */
#ifndef LOFT_TEST_WINDOWS_H
#define LOFT_TEST_WINDOWS_H
#include <stdint.h>
#include <wchar.h>
#include <wctype.h>
typedef uint32_t DWORD;
typedef int HANDLE;
typedef void *SC_HANDLE;
typedef struct { DWORD dwFileAttributes, nFileSizeLow, nFileSizeHigh; } WIN32_FILE_ATTRIBUTE_DATA;
typedef struct { wchar_t cFileName[260]; } WIN32_FIND_DATAW;
typedef struct { DWORD dwCurrentState; } SERVICE_STATUS;
typedef struct { wchar_t *lpBinaryPathName; } QUERY_SERVICE_CONFIGW;
typedef struct { wchar_t *lpDescription; } SERVICE_DESCRIPTIONW;
#define TRUE 1
#define FALSE 0
#define MAX_PATH 260
#define _snwprintf swprintf
#define INVALID_HANDLE_VALUE -1
#define GetFileExInfoStandard 0
#define FILE_ATTRIBUTE_REPARSE_POINT 1
#define FILE_ATTRIBUTE_DIRECTORY 2
#define MOVEFILE_WRITE_THROUGH 8
#define MOVEFILE_REPLACE_EXISTING 1
#define WAIT_OBJECT_0 0
#define WAIT_ABANDONED 128
enum { ERROR_FILE_NOT_FOUND=2, ERROR_PATH_NOT_FOUND, ERROR_INVALID_DATA, ERROR_ALREADY_EXISTS,
       ERROR_DIR_NOT_EMPTY, ERROR_FILENAME_EXCED_RANGE, ERROR_NO_MORE_FILES, ERROR_SHARING_VIOLATION,
       ERROR_ACCESS_DENIED, ERROR_SERVICE_NOT_ACTIVE, ERROR_SERVICE_ALREADY_RUNNING, ERROR_SERVICE_EXISTS, ERROR_SERVICE_DOES_NOT_EXIST,
       ERROR_SERVICE_CANNOT_ACCEPT_CTRL, ERROR_TIMEOUT };
enum { SERVICE_RUNNING=1, SERVICE_STOPPED, SERVICE_START_PENDING, SERVICE_STOP_PENDING,
       SERVICE_CONTROL_STOP, SERVICE_NO_CHANGE, SERVICE_WIN32_OWN_PROCESS, SERVICE_AUTO_START,
       SERVICE_ERROR_NORMAL, SERVICE_CONFIG_DESCRIPTION };
enum { SERVICE_QUERY_CONFIG=1, SERVICE_QUERY_STATUS=2, SERVICE_STOP=4, SERVICE_START=8,
       SERVICE_CHANGE_CONFIG=16, DELETE=32, SC_MANAGER_CONNECT=64, SC_MANAGER_CREATE_SERVICE=128 };
static inline int wcsicmp(const wchar_t *a, const wchar_t *b) {
    while (*a && towlower(*a) == towlower(*b)) { a++; b++; }
    return towlower(*a) != towlower(*b);
}
DWORD GetLastError(void);
void SetLastError(DWORD error);
DWORD GetTickCount(void);
void Sleep(DWORD n);
#define GetCurrentProcessId() 17
#define CreateMutexW(a,b,c) 1
#define WaitForSingleObject(a,b) 0
#define ReleaseMutex(a) ((void)0)
#define CloseHandle(a) ((void)0)
#define CloseServiceHandle(a) ((void)0)
#define FindClose(a) ((void)0)
#define FindNextFileW(a,b) 0
HANDLE FindFirstFileW(const wchar_t *spec, WIN32_FIND_DATAW *d);
int GetFileAttributesExW(const wchar_t *p, int unused, WIN32_FILE_ATTRIBUTE_DATA *a);
int CreateDirectoryW(const wchar_t *p, void *unused);
int RemoveDirectoryW(const wchar_t *p);
int DeleteFileW(const wchar_t *p);
int MoveFileExW(const wchar_t *from, const wchar_t *to, DWORD flags);
int CopyFileW(const wchar_t *from, const wchar_t *to, int exclusive);
#define OpenSCManagerW(a,b,c) ((SC_HANDLE)1)
SC_HANDLE OpenServiceW(SC_HANDLE h, const wchar_t *name, DWORD access);
int QueryServiceConfigW(SC_HANDLE h, QUERY_SERVICE_CONFIGW *cfg, DWORD cap, DWORD *size);
int QueryServiceStatus(SC_HANDLE h, SERVICE_STATUS *status);
int ControlService(SC_HANDLE h, DWORD control, SERVICE_STATUS *status);
int StartServiceW(SC_HANDLE h, DWORD count, void *args);
int DeleteService(SC_HANDLE h);
#define ChangeServiceConfig2W(h,x,d) ((d)->lpDescription != NULL)
int ChangeServiceConfigW(SC_HANDLE h, int a, int b, int c, const wchar_t *path, ...);
SC_HANDLE CreateServiceW(SC_HANDLE h, const wchar_t *name, const wchar_t *desc, DWORD access,
                   int type, int start, int err, const wchar_t *path, ...);
#endif
