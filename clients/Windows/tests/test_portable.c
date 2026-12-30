/* Run the previous desktop from the actual portable directory. The observer
   must close this process before it can replace the mapped executable. */
#include "common.h"
#include "install.h"
#include "update.h"

static int launched, reopened;
static int test_launch(const wchar_t *dir) {
    /* The original process has exited. Only the observer can still be
       keeping the restart section alive across the portable swap. */
    HANDLE map = OpenFileMappingW(FILE_MAP_READ, FALSE, LOFT_RESUME_MAP);
    if (!map) return 0;
    CloseHandle(map);
    WIN32_FILE_ATTRIBUTE_DATA attr;
    wchar_t file[MAX_PATH];
    if (!layout_join(file, dir, L"lang\\ru.lang") ||
        !GetFileAttributesExW(file, GetFileExInfoStandard, &attr) || attr.nFileSizeLow < 100) return 0;
    launched = 1;
    return !GetEnvironmentVariableW(L"LOFT_TEST_FAIL_LAUNCH", NULL, 0);
}

/* A hosted runner need not have an interactive shell. Simulate only the
   new GUI's startup response, reopening it and the error dialog. */
#define install_launch_ready test_launch
#define install_reopen(dir) (reopened = 1)
#define MessageBoxW(...) ((void)0)
#include "../src/win/update_client.c"

int svc_manage_interactive(int remove) { (void)remove; return 0; }

void exe_dir(wchar_t *dir, int capacity) {
    DWORD size = GetModuleFileNameW(NULL, dir, capacity);
    wchar_t *end = size && size < (DWORD)capacity ? wcsrchr(dir, L'\\') : NULL;
    if (!end) ExitProcess(2);
    *end = 0;
}

static DWORD WINAPI submit(void *args) {
    wchar_t **argv = args, dir[MAX_PATH];
    char version[UPDATE_VERSION];
    int invalid = 0;
    exe_dir(dir, MAX_PATH);
    if (!WideCharToMultiByte(CP_UTF8, 0, argv[3], -1, version, sizeof version, NULL, NULL)) ExitProcess(2);
    const char *why = update_submit(dir, argv[2], version, &invalid);
    fprintf(stderr, "Desktop was not closed: %s\n", why ? why : "unexpected success");
    ExitProcess(1);
}

static LRESULT CALLBACK window(HWND h, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_CLOSE) ExitProcess(wp == GetCurrentProcessId() ? 0 : 1);
    return DefWindowProcW(h, msg, wp, lp);
}

int wmain(int argc, wchar_t **argv) {
    if (!GetEnvironmentVariableW(L"GITHUB_ACTIONS", NULL, 0)) return 2;
    if (argc == 5 && !wcscmp(argv[1], L"--observe-portable")) {
        HANDLE pipe = (HANDLE)(ULONG_PTR)wcstoull(argv[2], NULL, 10);
        int ok = update_observe(pipe, wcstoul(argv[3], NULL, 10), argv[4], 1);
        const char *result = !launched ? "failed" : ok ? "committed" : reopened ? "restored" : "incomplete";
        /* update_spawn sets the observer's working directory to the stage. */
        return !update_write_file(L"observer.result", (const BYTE *)result, (DWORD)strlen(result));
    }
    if (argc != 4 || wcscmp(argv[1], L"--submit")) return 2;
    HANDLE map = CreateFileMappingW(INVALID_HANDLE_VALUE, NULL, PAGE_READWRITE, 0, sizeof(LONG), LOFT_RESUME_MAP);
    if (!map || GetLastError() == ERROR_ALREADY_EXISTS) return 2;
    WNDCLASSW cls = {.lpfnWndProc = window, .hInstance = GetModuleHandleW(NULL), .lpszClassName = L"LoftMsg"};
    if (!RegisterClassW(&cls) || !CreateWindowW(cls.lpszClassName, L"Loft", 0, 0, 0, 0, 0,
                                                NULL, NULL, cls.hInstance, NULL)) return 2;
    if (!QueueUserWorkItem(submit, argv, WT_EXECUTELONGFUNCTION)) return 2;
    MSG msg;
    while (GetMessageW(&msg, NULL, 0, 0) > 0) DispatchMessageW(&msg);
    return 2;
}
