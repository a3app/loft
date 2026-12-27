/* Windows client GUI: self-update. Replaces the running GitHub build from a
   flat update ZIP. Store builds do not call this. net.c finds and
   downloads the zip and checks its SHA-256; this file verifies hashes,
   unpacks the zip (with puff.c for deflate) and swaps the files in two
   steps: upd_stage unpacks into a temp folder and starts the new exe, which
   then calls the same install_run transaction as setup. */
#include "common.h"
#include "update.h"
#include "service_control.h"
#include "install.h"

#include <bcrypt.h>
#include <userenv.h>
#include <wchar.h>

/* hex_eq compares two 64-character SHA-256 hex strings, ignoring letter
   case. a may be followed by whitespace or the end of the string. */
static int hex_eq(const char *a, const char *b) {
    int i;
    if (!a || !b) return 0;
    for (i = 0; i < 64; i++) {
        char x = a[i], y = b[i];
        if (x >= 'A' && x <= 'F') x = (char)(x - 'A' + 'a');
        if (y >= 'A' && y <= 'F') y = (char)(y - 'A' + 'a');
        if (!x || !y || x != y) return 0;
    }
    return a[64] == 0 || a[64] == ' ' || a[64] == '\t' || a[64] == '\r' || a[64] == '\n';
}

/* upd_sha256_hex hashes a file with SHA-256 (Windows CNG, available on
   Windows 7) and writes the lowercase hex digest to dst, which needs room
   for 65 bytes. Returns 1 on success. Used to check a downloaded zip against
   the release's SHA256SUMS. */
int upd_sha256_hex(const wchar_t *path, char *dst, int n) {
    BCRYPT_ALG_HANDLE alg = NULL;
    BCRYPT_HASH_HANDLE hash = NULL;
    UCHAR stack[512], dig[32], buf[8192];
    UCHAR *obj = stack;
    DWORD objlen = 0, got = 0, rd = 0;
    HANDLE file;
    int i, ok = 0;
    if (!dst || n < 65) return 0;
    dst[0] = 0;
    if (BCryptOpenAlgorithmProvider(&alg, BCRYPT_SHA256_ALGORITHM, NULL, 0) < 0) return 0;
    if (BCryptGetProperty(alg, BCRYPT_OBJECT_LENGTH, (PUCHAR)&objlen, sizeof objlen, &got, 0) < 0) goto out;
    if (objlen > sizeof stack) {
        obj = (UCHAR *)malloc(objlen);
        if (!obj) goto out;
    }
    if (BCryptCreateHash(alg, &hash, obj, objlen, NULL, 0, 0) < 0) goto out;
    file = CreateFileW(path, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (file == INVALID_HANDLE_VALUE) goto out;
    for (;;) {
        if (!ReadFile(file, buf, sizeof buf, &rd, NULL)) {
            CloseHandle(file);
            goto out;
        }
        if (rd == 0) break;
        if (BCryptHashData(hash, buf, rd, 0) < 0) {
            CloseHandle(file);
            goto out;
        }
    }
    CloseHandle(file);
    if (BCryptFinishHash(hash, dig, 32, 0) < 0) goto out;
    for (i = 0; i < 32; i++) sprintf(dst + i * 2, "%02x", dig[i]);
    dst[64] = 0;
    ok = 1;
out:
    if (hash) BCryptDestroyHash(hash);
    if (alg) BCryptCloseAlgorithmProvider(alg, 0);
    if (obj != stack) free(obj);
    return ok;
}

/* upd_sums_match reports whether a SHA256SUMS text contains a line
   "<hash>  <file>" whose file name ends with name and whose hash equals hex.
   Blank lines and "#" comments are skipped; a "*" before the name (binary
   mode in sha256sum output) is allowed. */
int upd_sums_match(const char *text, const char *name, const char *hex) {
    const char *p;
    if (!text || !name || !name[0] || !hex || !hex[0]) return 0;
    p = text;
    while (*p) {
        const char *line = p, *sp, *end, *file;
        char got[80];
        int i;
        while (*p && *p != '\n') p++;
        end = p;
        if (*p == '\n') p++;
        if (end > line && end[-1] == '\r') end--;
        while (line < end && (*line == ' ' || *line == '\t')) line++;
        if (line >= end || *line == '#') continue;
        sp = line;
        while (sp < end && *sp != ' ' && *sp != '\t') sp++;
        if ((int)(sp - line) < 64) continue;
        for (i = 0; i < 64 && line + i < sp; i++) got[i] = line[i];
        got[64] = 0;
        file = sp;
        while (file < end && (*file == ' ' || *file == '\t' || *file == '*')) file++;
        if ((size_t)(end - file) >= strlen(name) && memcmp(end - strlen(name), name, strlen(name)) == 0 && hex_eq(got, hex))
            return 1;
    }
    return 0;
}

static int unzip_to(const wchar_t *zip, const wchar_t *dest) {
    HANDLE h = CreateFileW(zip, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (h == INVALID_HANDLE_VALUE) return 0;
    LARGE_INTEGER size;
    DWORD rd;
    BYTE *buf = NULL;
    int ok = GetFileSizeEx(h, &size) && size.QuadPart >= 22 && size.QuadPart <= UPDATE_MAX_ZIP
          && (buf = malloc(size.LowPart)) && ReadFile(h, buf, size.LowPart, &rd, NULL) && rd == size.LowPart;
    CloseHandle(h);
    if (ok) ok = update_extract(buf, rd, dest);
    free(buf);
    return ok;
}

/* Keep the portable ZIP free of an on-disk uninstaller. An installed copy
   gets the matching stub embedded in the new GUI's Win32 resources. */
static int stage_stub(const wchar_t *src) {
    wchar_t path[MAX_PATH];
    HMODULE module = GetModuleHandleW(NULL);
    HRSRC res = FindResourceW(module, L"IDR_MAINTENANCE", RT_RCDATA);
    if (!res || !layout_join(path, src, LOFT_SETUP_PATH)) return 0;
    HGLOBAL data = LoadResource(module, res);
    DWORD size = SizeofResource(module, res);
    const BYTE *bytes = data ? LockResource(data) : NULL;
    return bytes && size && update_write_file(path, bytes, size);
}

/* Session zero cannot see the desktop. This pipe is inherited only from
   the service, and survives stop/start of the original server. */
static HANDLE desktop_pipe;

static int desktop_action(const wchar_t *dir, DWORD pid, int request) {
    BYTE ack;
    if (request == DESKTOP_CLOSE && update_service_pid(dir, 0) != pid) return 0;
    return update_send(desktop_pipe, (BYTE)request)
        && update_read(desktop_pipe, &ack, 1, GetTickCount() + 45000) && ack == 1;
}

static int system_account(void) {
    HANDLE token;
    BYTE user[sizeof(TOKEN_USER) + SECURITY_MAX_SID_SIZE];
    DWORD size;
    if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token)) return 0;
    int ok = GetTokenInformation(token, TokenUser, user, sizeof user, &size)
        && IsWellKnownSid(((TOKEN_USER *)user)->User.Sid, WinLocalSystemSid);
    CloseHandle(token);
    return ok;
}

int update_replace(HANDLE pipe, DWORD pid, const wchar_t *dir) {
    wchar_t src[MAX_PATH], registered[MAX_PATH], exe[MAX_PATH], base[MAX_PATH];
    DWORD flags;
    BYTE reply;
    InstallResult result = INSTALL_STAGE;
    exe_dir(src, MAX_PATH);
    if (!system_account() || !pid || !GetNamedPipeInfo(pipe, &flags, NULL, NULL, NULL)
        || !(flags & PIPE_SERVER_END) || SHGetFolderPathW(NULL, CSIDL_COMMON_APPDATA, NULL, 0, base) != S_OK
        || wcsnicmp(base, src, wcslen(base)) || wcsnicmp(src + wcslen(base), L"\\Loft-{", 7)
        || wcschr(src + wcslen(base) + 1, L'\\') || !layout_join(exe, src, L"loft.exe")) return 0;
    desktop_pipe = pipe;
    int known = install_location(registered);
    if (known >= 0 && (!known || wcsicmp(registered, dir) || stage_stub(src))
        && layout_complete(src, 0) && update_service_pid(dir, 0) == pid
        && update_send(pipe, UPDATE_ACCEPTED)
        && update_read(pipe, &reply, 1, GetTickCount() + 30000) && reply == UPDATE_SEND)
    {
        wchar_t root[MAX_PATH];
        if (portable_root(root) && !wcsicmp(dir, root))
            result = install_tunnel_update(dir, src, pid, desktop_action);
        else result = install_service_update(dir, src, pid, desktop_action);
    }
    SetCurrentDirectoryW(base);
    layout_clear_stage(src);
    /* Our own mapped PE may only be deletable after process exit. */
    if (GetFileAttributesW(exe) != INVALID_FILE_ATTRIBUTES) {
        MoveFileExW(exe, NULL, MOVEFILE_DELAY_UNTIL_REBOOT);
        MoveFileExW(src, NULL, MOVEFILE_DELAY_UNTIL_REBOOT);
    }
    if (update_send(pipe, (BYTE)result) && (result == INSTALL_ROLLBACK || result == INSTALL_CLEANUP))
        update_write(pipe, install_backup_path, sizeof install_backup_path);
    return result == INSTALL_OK || result == INSTALL_CLEANUP;
}

/* Only the running executable can remain after a successful handoff. On
   the next update discard leftover workers, never a directory tree. */
static void discard_old_workers(const wchar_t *root) {
    wchar_t spec[MAX_PATH], dir[MAX_PATH], path[MAX_PATH];
    WIN32_FIND_DATAW data;
    if (!layout_join(spec, root, L"loft-*")) return;
    HANDLE h = FindFirstFileW(spec, &data);
    if (h == INVALID_HANDLE_VALUE) return;
    do {
        static const wchar_t hex[] = L"0123456789abcdef";
        const wchar_t *name = data.cFileName;
        if (!(data.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY)
            || (data.dwFileAttributes & FILE_ATTRIBUTE_REPARSE_POINT)
            || wcslen(name) != 22 || wcsspn(name + 5, hex) != 8
            || name[13] != L'-' || wcsspn(name + 14, hex) != 8
            || !layout_join(dir, root, data.cFileName) || !layout_join(path, dir, L"loft.exe")) continue;
        DeleteFileW(path);
        RemoveDirectoryW(dir);
    } while (FindNextFileW(h, &data));
    FindClose(h);
}

static int run_updater(const wchar_t *src, DWORD pid, const wchar_t *dst, int admin) {
    SHELLEXECUTEINFOW si = {0};
    wchar_t exe[MAX_PATH], params[2048];
    DWORD code = 1;
    if (!layout_join(exe, src, L"loft.exe") || wcschr(src, L'"') || wcschr(dst, L'"')) return 0;
    int n = _snwprintf(params, 2048, L"--apply-update \"%ls\" %lu \"%ls\"", src, (unsigned long)pid, dst);
    if (n < 0 || n >= 2048) return 0;
    si.cbSize = sizeof si;
    si.fMask = SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC;
    si.lpVerb = admin ? L"runas" : L"open";
    si.lpFile = exe;
    si.lpDirectory = src;
    si.lpParameters = params;
    si.nShow = SW_HIDE;
    if (!ShellExecuteExW(&si) || !si.hProcess) return 0;
    /* The current app normally exits while the worker is waiting. On a
       cancelled/failed preflight it survives, so release the download lock. */
    if (WaitForSingleObject(si.hProcess, INFINITE) == WAIT_OBJECT_0) GetExitCodeProcess(si.hProcess, &code);
    CloseHandle(si.hProcess);
    return code == 0;
}

int upd_apply(const wchar_t *src, unsigned long pid, const wchar_t *dst) {
    wchar_t self[MAX_PATH], text[512], installed[MAX_PATH], dir[MAX_PATH];
    exe_dir(self, MAX_PATH);
    if (!pid || !src || !dst || wcsicmp(src, self) || !wcsicmp(src, dst) || wcsstr(src, L"..")
        || !install_normalize(dst, dir) || !wcsicmp(self, dir) || !layout_complete(src, 0)) return 0;
    /* Older clients stage directly in loft-update. New clients use a unique
       child, so an unfinished previous download cannot be overwritten. */
    const wchar_t *tail = wcsrchr(src, L'\\');
    if (!tail || (wcsicmp(tail, L"\\loft-update") && !wcsstr(src, L"\\loft-update\\loft-"))) return 0;
    /* Do not switch to unsigned maintenance if an owned service appeared
       while downloading or an old client invoked the legacy entry point. */
    wchar_t service[MAX_PATH];
    if (portable_target(dir, service) != 0) {
        install_error(INSTALL_SERVICE, text, 512);
        MessageBoxW(NULL, text, L"Loft", MB_ICONERROR);
        return 0;
    }
    if (!install_elevated() && install_needs_admin(dir)) {
        int ok = run_updater(src, pid, dir, 1);
        if (!ok && !FindWindowW(L"LoftMsg", L"Loft")) {
            /* The previous generation exited before requesting UAC. */
            wchar_t old[MAX_PATH];
            if (layout_join(old, dir, L"loft.exe")) ShellExecuteW(NULL, L"open", old, NULL, dir, SW_SHOWNORMAL);
        }
        layout_clear_stage(src);
        return ok;
    }
    InstallResult result = INSTALL_STAGE;
    int registered = install_location(installed);
    if (registered >= 0 && (!registered || wcsicmp(installed, dir) || stage_stub(src)))
        result = install_run(LOFT_UPDATE, dir, src, pid, 1, 1);
    layout_clear_stage(src);
    if (result != INSTALL_OK) {
        install_error(result, text, 512);
        MessageBoxW(NULL, text, L"Loft", result == INSTALL_CLEANUP ? MB_ICONWARNING : MB_ICONERROR);
    }
    return result == INSTALL_OK || result == INSTALL_CLEANUP;
}

int upd_workspace(wchar_t *src) {
    wchar_t temp[MAX_PATH], root[MAX_PATH];
    DWORD n = GetTempPathW(MAX_PATH, temp);
    if (!n || n >= MAX_PATH) return 0;
    if (temp[n - 1] == L'\\') temp[n - 1] = 0;
    if (!layout_join(root, temp, L"loft-update") || (!CreateDirectoryW(root, NULL) && GetLastError() != ERROR_ALREADY_EXISTS)) return 0;
    DWORD attr = GetFileAttributesW(root);
    if (attr == INVALID_FILE_ATTRIBUTES || (attr & FILE_ATTRIBUTE_REPARSE_POINT)
        || !(attr & FILE_ATTRIBUTE_DIRECTORY)) return 0;
    discard_old_workers(root);
    return layout_workspace(src, root);
}

int upd_stage(const wchar_t *zip) {
    wchar_t src[MAX_PATH], dst[MAX_PATH], service[MAX_PATH];
    exe_dir(dst, MAX_PATH);
    if (!zip || !dst[0] || portable_target(dst, service) != 0 || !upd_workspace(src)) return 0;
    int ok = 0;
    if (dst[0] && unzip_to(zip, src) && layout_complete(src, 0)) {
        DeleteFileW(zip);
        ok = run_updater(src, GetCurrentProcessId(), dst, !install_elevated() && install_needs_admin(dst));
    }
    layout_clear_stage(src);
    return ok;
}
