/* Shared maintenance coordinator. Request elevation and stage a complete
   package before asking the running GUI to release the target directory. */
#define WIN32_LEAN_AND_MEAN
#include "install.h"
#include "service_control.h"
#include <shellapi.h>
#include <shlobj.h>
#include <userenv.h>
#include <stdio.h>
#include <string.h>

int install_normalize(const wchar_t *input, wchar_t *dir) {
    wchar_t full[MAX_PATH];
    if (!input || !input[0] || input[1] != L':' || input[2] != L'\\' || wcschr(input, L'"')) return 0;
    DWORD n = GetFullPathNameW(input, MAX_PATH, full, NULL);
    if (!n || n >= MAX_PATH) return 0;
    while (n > 3 && full[n - 1] == L'\\') full[--n] = 0;
    if (n <= 3 || n + 64 >= MAX_PATH) return 0;
    wcscpy(dir, full);
    return 1;
}

/* elevated reports whether this process runs with administrator rights
   (UAC elevation). */
int install_elevated(void) {
#ifdef LOFT_UI_TEST
    /* A hosted test runner has no interactive Explorer desktop. Exercise
       the normal same-user launch in the isolated test executable. */
    return 0;
#else
    HANDLE tok = NULL;
    TOKEN_ELEVATION el;
    DWORD n = 0;
    int on = 0;
    if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &tok)) return 0;
    if (GetTokenInformation(tok, TokenElevation, &el, sizeof el, &n)) on = el.TokenIsElevated ? 1 : 0;
    CloseHandle(tok);
    return on;
#endif
}

/* launch_user starts exe as the normal desktop user while this process is
   elevated. It copies the token of the shell process (Explorer) so the
   restarted app does not keep admin rights. */
static int launch_user(const wchar_t *exe, const wchar_t *dir) {
    HWND shell = GetShellWindow();
    DWORD pid = 0;
    HANDLE proc = NULL, tok = NULL, dup = NULL;
    LPVOID env = NULL;
    STARTUPINFOW si;
    PROCESS_INFORMATION pi;
    wchar_t cmd[MAX_PATH + 8];
    int ok = 0, n;
    if (!shell) return 0;
    GetWindowThreadProcessId(shell, &pid);
    proc = OpenProcess(PROCESS_QUERY_INFORMATION, FALSE, pid);
    if (!proc || !OpenProcessToken(proc, TOKEN_DUPLICATE | TOKEN_QUERY, &tok)) goto done;
    if (!DuplicateTokenEx(tok, TOKEN_QUERY | TOKEN_DUPLICATE | TOKEN_ASSIGN_PRIMARY | TOKEN_ADJUST_DEFAULT | TOKEN_ADJUST_SESSIONID, NULL, SecurityImpersonation, TokenPrimary, &dup))
        goto done;
    if (!CreateEnvironmentBlock(&env, dup, FALSE)) env = NULL;
    n = _snwprintf(cmd, MAX_PATH + 8, L"\"%s\"", exe);
    if (n < 0 || n >= MAX_PATH + 8) goto done;
    memset(&si, 0, sizeof si);
    si.cb = sizeof si;
    si.dwFlags = STARTF_USESHOWWINDOW;
    si.wShowWindow = SW_SHOWNORMAL;
    memset(&pi, 0, sizeof pi);
    if (CreateProcessAsUserW(dup, exe, cmd, NULL, NULL, FALSE, CREATE_UNICODE_ENVIRONMENT, env, dir, &si, &pi)) {
        CloseHandle(pi.hThread);
        CloseHandle(pi.hProcess);
        ok = 1;
    }
done:
    if (env) DestroyEnvironmentBlock(env);
    if (dup) CloseHandle(dup);
    if (tok) CloseHandle(tok);
    if (proc) CloseHandle(proc);
    return ok;
}

/* launch_explorer asks explorer.exe to open exe. The program then starts as
   the normal user; this is the fallback when launch_user fails. */
static int launch_explorer(const wchar_t *exe) {
    wchar_t params[MAX_PATH + 8];
    SHELLEXECUTEINFOW si;
    int n;
    n = _snwprintf(params, MAX_PATH + 8, L"\"%s\"", exe);
    if (n < 0 || n >= MAX_PATH + 8) return 0;
    memset(&si, 0, sizeof si);
    si.cbSize = sizeof si;
    si.fMask = SEE_MASK_FLAG_NO_UI;
    si.lpFile = L"explorer.exe";
    si.lpParameters = params;
    si.nShow = SW_SHOWNORMAL;
    return ShellExecuteExW(&si) ? 1 : 0;
}

/* start_app starts the updated loft.exe from dir. When the update ran
   elevated, the app is started as the normal user instead. */
static int start_app(const wchar_t *dir) {
    wchar_t exe[MAX_PATH], cmd[MAX_PATH + 8];
    STARTUPINFOW si;
    PROCESS_INFORMATION pi;
    int n;
    if (!layout_join(exe, dir, L"loft.exe")) return 0;
    if (GetFileAttributesW(exe) == INVALID_FILE_ATTRIBUTES) return 0;
    if (install_elevated()) {
        if (launch_user(exe, dir)) return 1;
        return launch_explorer(exe);
    }
    n = _snwprintf(cmd, MAX_PATH + 8, L"\"%s\"", exe);
    if (n < 0 || n >= MAX_PATH + 8) return 0;
    memset(&si, 0, sizeof si);
    si.cb = sizeof si;
    memset(&pi, 0, sizeof pi);
    if (!CreateProcessW(exe, cmd, NULL, NULL, FALSE, 0, NULL, dir, &si, &pi)) return 0;
    CloseHandle(pi.hThread);
    CloseHandle(pi.hProcess);
    return 1;
}

int install_needs_admin(const wchar_t *dir) {
    wchar_t existing[MAX_PATH], probe[MAX_PATH];
    int installed = install_location(existing);
    if (installed < 0 || (installed && !wcsicmp(dir, existing)) || service_owned(dir) != 0) return 1;
    if (!layout_workspace(probe, dir)) return 1;
    RemoveDirectoryW(probe);
    return 0;
}

/* Return the process for this directory only. A second portable installation
   must not be closed or mistaken for a successful restart. */
static HANDLE client_process(const wchar_t *dir, DWORD expected, HWND *window) {
    DWORD pid = 0, n = MAX_PATH;
    wchar_t image[MAX_PATH], exe[MAX_PATH];
    *window = FindWindowW(L"LoftMsg", L"Loft");
    if (*window) GetWindowThreadProcessId(*window, &pid);
    if (!pid) pid = expected;
    if (!pid) return NULL;
    HANDLE h = OpenProcess(SYNCHRONIZE | PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
    if (!h) return GetLastError() == ERROR_INVALID_PARAMETER ? NULL : INVALID_HANDLE_VALUE;
    if (!QueryFullProcessImageNameW(h, 0, image, &n) ||
        !layout_join(exe, dir, L"loft.exe") || wcsicmp(exe, image) || (expected && pid != expected)) {
        CloseHandle(h);
        return INVALID_HANDLE_VALUE;
    }
    return h;
}

/* One maintenance transaction per process. Keep a handle to the named
   section until the replacement (or the restored copy) has started. */
static HANDLE resume_map;

int install_close_client(const wchar_t *dir, DWORD pid, int *closed) {
    HWND window;
    HANDLE h = client_process(dir, pid, &window);
    if (!h) return 1;
    if (h == INVALID_HANDLE_VALUE) return 0;
    if (window && pid && !resume_map) {
        resume_map = OpenFileMappingW(FILE_MAP_WRITE, FALSE, LOFT_RESUME_MAP);
        /* Clients predating the handoff have no mapping. */
        if (!resume_map && GetLastError() != ERROR_FILE_NOT_FOUND) {
            CloseHandle(h);
            return 0;
        }
    }
    if (window) PostMessageW(window, WM_CLOSE, resume_map ? pid : 0, 0);
    int ok = WaitForSingleObject(h, 30000) == WAIT_OBJECT_0;
    CloseHandle(h);
    if (ok) *closed = 1;
    return ok;
}

void install_reopen(const wchar_t *dir) {
    HWND window;
    HANDLE h = client_process(dir, 0, &window);
    if (!h && resume_map) install_launch_ready(dir);
    else if (!h) start_app(dir);
    else if (h != INVALID_HANDLE_VALUE) CloseHandle(h);
}

static int launch_ready(const wchar_t *dir) {
    if (!start_app(dir)) return 0;
    DWORD begin = GetTickCount();
    do {
        HWND window;
        HANDLE h = client_process(dir, 0, &window);
        if (h == INVALID_HANDLE_VALUE) return 0;
        if (h) {
            DWORD_PTR result;
            int ready = SendMessageTimeoutW(window, WM_NULL, 0, 0, SMTO_ABORTIFHUNG, 1000, &result)
                && WaitForSingleObject(h, 0) == WAIT_TIMEOUT;
            CloseHandle(h);
            if (ready) return 1;
        }
        Sleep(100);
    } while (GetTickCount() - begin < 15000);
    return 0;
}

int install_launch_ready(const wchar_t *dir) {
    if (!resume_map) return launch_ready(dir);
    LONG *gate = MapViewOfFile(resume_map, FILE_MAP_WRITE, 0, 0, sizeof *gate);
    if (!gate) return 0;
    InterlockedExchange(gate, 1);
    int ready = launch_ready(dir);
    /* Disarm even on a failed launch. Only an explicit rollback may
       make these connections available to another process again. */
    InterlockedExchange(gate, 0);
    UnmapViewOfFile(gate);
    if (ready) {
        CloseHandle(resume_map);
        resume_map = NULL;
    }
    return ready;
}

void install_error(InstallResult result, wchar_t *text, int capacity) {
    static const wchar_t *const errors[][3] = {
        {L"Done.", L"Готово.", L"完成。"},
        {L"Another Loft maintenance operation is running.", L"Уже выполняется установка или обновление Loft.", L"另一项 Loft 维护操作正在进行。"},
        {L"Use the registered Loft folder or an empty folder.", L"Выберите папку установленного Loft или пустую папку.", L"请选择已注册的 Loft 目录或空目录。"},
        {L"Could not prepare the package. Check disk space and permissions.", L"Не удалось подготовить файлы. Проверьте свободное место и права.", L"无法准备文件，请检查磁盘空间和权限。"},
        {L"Close the running Loft client and retry.", L"Закройте запущенный клиент Loft и повторите попытку.", L"请关闭 Loft 后重试。"},
        {L"Could not change the Loft service. Check which copy owns it.", L"Не удалось изменить службу Loft. Проверьте, какой копии она принадлежит.", L"无法更改 Loft 服务，请确认服务所属的安装目录。"},
        {L"Could not replace the application files.", L"Не удалось заменить файлы приложения.", L"无法替换应用程序文件。"},
        {L"Could not update the shortcut or uninstall entry.", L"Не удалось изменить ярлык или запись об установке.", L"无法更新快捷方式或卸载信息。"},
        {L"The new client did not start.", L"Новый клиент не запустился.", L"新客户端无法启动。"},
        {L"Rollback incomplete. Check the backup folder.", L"Откат выполнен не полностью. Проверьте папку резервной копии.", L"回滚未完成，请检查备份目录。"},
        {L"Changes applied. Could not clear all backup files.", L"Изменения применены. Не все резервные файлы удалось удалить.", L"操作已生效，未能清除全部备份文件。"}
    };
    WORD lang = PRIMARYLANGID(GetUserDefaultUILanguage());
    const wchar_t *msg = errors[result][lang == LANG_RUSSIAN ? 1 : lang == LANG_CHINESE ? 2 : 0];
    _snwprintf(text, capacity, L"%ls%ls%ls", msg, result >= INSTALL_ROLLBACK ? L"\n" : L"",
               result >= INSTALL_ROLLBACK ? install_backup_path : L"");
    text[capacity - 1] = 0;
}
