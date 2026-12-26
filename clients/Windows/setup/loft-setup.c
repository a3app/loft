/* loft-setup: copy the client into Program Files, register the loft service, write the uninstaller.
   Windows 7 and later. No MSI. The exe carries a stored zip after the image (footer LOFTPK01).
   asInvoker: UAC runs only when the user presses Install.

   How it is built: the Makefile compiles this file into loft-setup-stub.exe, then
   setup/pack_setup.py appends a zip of the payload (loft.exe, bin/, lang/)
   and a 16-byte footer. At run time the exe reads that
   zip from its own file. Both setup and the updater call install_run.
   The stub is installed in bin/loft-setup.exe for uninstall. */
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0601
#endif
#ifndef WINVER
#define WINVER 0x0601
#endif
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <shellapi.h>
#include <shlobj.h>
#include <objbase.h>
#include <userenv.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include "install.h"

#ifndef LOFT_VERSION
#define LOFT_VERSION "1.0.0"
#endif

/* Control id of the install-folder edit box. */
#define ID_DIR 10

/* Window and run state.
   g_lang      - UI language: 0 English, 1 Russian, 2 Chinese (from the Windows UI).
   g_uninstall - this run removes Loft instead of installing it.
   g_auto      - start the work at once without a click; set in the elevated copy
                 that on_go starts (--do / --do-uninstall).
   g_open      - start Loft when the install finishes (checkbox).
   g_assoc     - open .loft files and loft:// links in Loft (checkbox).
   g_busy      - work is running; ignore more clicks.
   g_fail      - the last attempt failed; the exit code and status color show it.
   g_dir       - install folder; g_status - the status line under the button.
   g_edit, g_field, g_font - folder edit box, dark field brush, UI font. */
static int g_dpi = 96;
static int g_lang;
static int g_uninstall;
static int g_auto;
static int g_open = 1;
static int g_assoc = 1;
static int g_busy;
static int g_fail;
static DWORD g_launcher;
static wchar_t g_dir[MAX_PATH];
static wchar_t g_status[400];
static HWND g_edit;
static HBRUSH g_field;
static HFONT g_font;

/* sc scales a size given at 96 DPI to the screen DPI. */
static int sc(int px) { return MulDiv(px, g_dpi, 96); }

/* tr picks the text for the current UI language. The installer has no lang
   files of its own, so every string carries all three translations. */
static const wchar_t *tr(const wchar_t *en, const wchar_t *ru, const wchar_t *zh) {
    if (g_lang == 1) return ru;
    if (g_lang == 2) return zh;
    return en;
}

/* Only the window thread owns the displayed text. SendMessage keeps
   temporary strings alive until they have been copied. */
#define WM_SETUP_STATUS (WM_APP + 1)
#define WM_SETUP_DONE (WM_APP + 2)
static void set_status(HWND hwnd, const wchar_t *s) {
    SendMessageW(hwnd, WM_SETUP_STATUS, 0, (LPARAM)s);
}

/* u32 and u16 read little-endian integers, the byte order of zip headers. */
static unsigned u32(const unsigned char *p) {
    return (unsigned)p[0] | ((unsigned)p[1] << 8) | ((unsigned)p[2] << 16) | ((unsigned)p[3] << 24);
}

static unsigned u16(const unsigned char *p) { return (unsigned)p[0] | ((unsigned)p[1] << 8); }

/* crc32_update continues a zip-style CRC-32 over n more bytes (start with 0).
   Used to check that each extracted file matches the zip. */
static unsigned crc32_update(unsigned crc, const unsigned char *p, unsigned n) {
    unsigned i, k;
    crc = ~crc;
    for (i = 0; i < n; i++) {
        crc ^= p[i];
        for (k = 0; k < 8; k++) crc = (crc >> 1) ^ (0xEDB88320u & (0u - (crc & 1u)));
    }
    return ~crc;
}

/* is_admin tells whether this process already runs as an administrator. */
static int is_admin(void) {
    BOOL yes = FALSE;
    SID_IDENTIFIER_AUTHORITY nt = SECURITY_NT_AUTHORITY;
    PSID sid = NULL;
    if (!AllocateAndInitializeSid(&nt, 2, SECURITY_BUILTIN_DOMAIN_RID, DOMAIN_ALIAS_RID_ADMINS, 0, 0, 0, 0, 0, 0, &sid))
        return 0;
    CheckTokenMembership(NULL, sid, &yes);
    FreeSid(sid);
    return yes ? 1 : 0;
}

/* read_at reads exactly n bytes at byte offset off. Returns 0 on a short read. */
static int read_at(HANDLE h, unsigned long long off, void *buf, DWORD n) {
    LARGE_INTEGER li;
    DWORD got = 0;
    li.QuadPart = (LONGLONG)off;
    if (!SetFilePointerEx(h, li, NULL, FILE_BEGIN)) return 0;
    while (got < n) {
        DWORD r = 0;
        if (!ReadFile(h, (unsigned char *)buf + got, n - got, &r, NULL) || r == 0) return 0;
        got += r;
    }
    return 1;
}

/* self_path gets the full path of this exe. */
static void self_path(wchar_t *d, int n) {
    d[0] = 0;
    GetModuleFileNameW(NULL, d, n);
    if (n > 0) d[n - 1] = 0;
}

/* payload finds the zip appended to this exe. The last 16 bytes of the file are
   an 8-byte little-endian zip size and the tag "LOFTPK01" (written by
   pack_setup.py); the zip sits right before them. On success *out is an open
   handle to this exe and base/size locate the zip inside it. */
static int payload(HANDLE *out, unsigned long long *base, unsigned long long *size) {
    wchar_t path[MAX_PATH];
    unsigned char foot[16];
    LARGE_INTEGER sz;
    unsigned long long n;
    HANDLE h;
    self_path(path, MAX_PATH);
    h = CreateFileW(path, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (h == INVALID_HANDLE_VALUE) return 0;
    if (!GetFileSizeEx(h, &sz) || sz.QuadPart < 16) {
        CloseHandle(h);
        return 0;
    }
    n = (unsigned long long)sz.QuadPart;
    if (!read_at(h, n - 16, foot, 16) || memcmp(foot + 8, "LOFTPK01", 8) != 0) {
        CloseHandle(h);
        return 0;
    }
    *size = (unsigned long long)u32(foot) | ((unsigned long long)u32(foot + 4) << 32);
    if (*size < 22 || *size + 16 > n) {
        CloseHandle(h);
        return 0;
    }
    *base = n - 16 - *size;
    *out = h;
    return 1;
}

/* mkdir_parents creates every folder on the way to path (not the last part).
   It skips the drive prefix "C:\". The string is changed and restored. */
static void mkdir_parents(wchar_t *path) {
    wchar_t *p;
    for (p = path + 3; *p; p++) {
        if (*p != L'\\') continue;
        *p = 0;
        CreateDirectoryW(path, NULL);
        *p = L'\\';
    }
}

/* safe_path turns a zip entry name into a path under dest. Absolute names, drive
   letters and ".." parts are rejected, so a damaged or hostile zip cannot write
   outside the install folder. "/" becomes "\" and "." parts are dropped. */
static int safe_path(const wchar_t *dest, const char *name, wchar_t *out, int outn) {
    wchar_t rel[260], clean[260];
    wchar_t *p;
    int i, ci = 0;
    if (!name || !name[0] || name[0] == '/' || name[0] == '\\' || strchr(name, ':')) return 0;
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, name, -1, rel, 260)) return 0;
    for (i = 0; rel[i]; i++)
        if (rel[i] == L'/') rel[i] = L'\\';
    p = rel;
    while (*p) {
        wchar_t *start = p;
        int len;
        while (*p && *p != L'\\') p++;
        len = (int)(p - start);
        if (*p == L'\\') p++;
        if (len == 0 || (len == 1 && start[0] == L'.')) continue;
        if (len == 2 && start[0] == L'.' && start[1] == L'.') return 0;
        if (ci && ci < 259) clean[ci++] = L'\\';
        if (ci + len >= 259) return 0;
        memcpy(clean + ci, start, (size_t)len * sizeof(wchar_t));
        ci += len;
    }
    clean[ci] = 0;
    if (!clean[0] || (int)(wcslen(dest) + 1 + wcslen(clean)) >= outn) return 0;
    _snwprintf(out, (size_t)outn, L"%s\\%s", dest, clean);
    out[outn - 1] = 0;
    return 1;
}

/* write_stored copies n bytes of an uncompressed zip entry to path in 64 KiB
   chunks and returns 1 only when the CRC-32 matches the zip header. */
static int write_stored(HANDLE h, unsigned long long off, unsigned n, unsigned expect, const wchar_t *path) {
    wchar_t copy[MAX_PATH];
    HANDLE out;
    unsigned crc = 0, left = n;
    unsigned char buf[65536];
    wcsncpy(copy, path, MAX_PATH - 1);
    copy[MAX_PATH - 1] = 0;
    mkdir_parents(copy);
    out = CreateFileW(path, GENERIC_WRITE, 0, NULL, CREATE_NEW, FILE_ATTRIBUTE_NORMAL, NULL);
    if (out == INVALID_HANDLE_VALUE) return 0;
    while (left) {
        DWORD wr = 0;
        unsigned chunk = left > sizeof buf ? (unsigned)sizeof buf : left;
        if (!read_at(h, off, buf, chunk) || !WriteFile(out, buf, chunk, &wr, NULL) || wr != chunk) {
            CloseHandle(out);
            return 0;
        }
        crc = crc32_update(crc, buf, chunk);
        off += chunk;
        left -= chunk;
    }
    CloseHandle(out);
    return crc == expect;
}

/* extract unpacks the payload zip into dest. It is a small zip reader that
   accepts only what pack_setup.py writes: stored (uncompressed) entries with the
   sizes in the local header, each up to 64 MiB. It walks the local file headers
   and stops with success at the central directory. Anything else (compression,
   bad sizes, a bad name, a CRC mismatch) stops with "The payload is damaged". */
static int extract(HWND hwnd, const wchar_t *dest) {
    HANDLE h = NULL;
    unsigned long long base = 0, size = 0, pos = 0;
    if (!payload(&h, &base, &size)) {
        set_status(hwnd, tr(L"This installer has no payload.", L"В установщике нет данных.", L"安装包里没有数据。"));
        return 0;
    }
    CreateDirectoryW(dest, NULL);
    while (pos + 30 <= size) {
        unsigned char hdr[30];
        char name[260];
        wchar_t path[MAX_PATH], shown[120];
        unsigned sig, method, flags, namelen, extra, comp, uncomp, crc;
        if (!read_at(h, base + pos, hdr, 30)) break;
        sig = u32(hdr);
        if (sig == 0x02014b50u || sig == 0x06054b50u) {
            CloseHandle(h);
            return 1;
        }
        if (sig != 0x04034b50u) break;
        flags = u16(hdr + 6);
        method = u16(hdr + 8);
        crc = u32(hdr + 14);
        comp = u32(hdr + 18);
        uncomp = u32(hdr + 22);
        namelen = u16(hdr + 26);
        extra = u16(hdr + 28);
        /* Flag bit 3 means the sizes come after the data; this reader cannot handle that. */
        if ((flags & 8) || namelen == 0 || namelen >= sizeof name) break;
        if (comp > 64u * 1024u * 1024u || uncomp > 64u * 1024u * 1024u) break;
        pos += 30;
        if (pos + namelen + extra + (unsigned long long)comp > size) break;
        if (!read_at(h, base + pos, name, namelen)) break;
        name[namelen] = 0;
        pos += namelen + extra;
        /* Folder entries carry no data and are skipped. */
        if (name[namelen - 1] == '/' || name[namelen - 1] == '\\') {
            pos += comp;
            continue;
        }
        if (method != 0 || comp != uncomp) break;
        if (!safe_path(dest, name, path, MAX_PATH) || !layout_allowed(path + wcslen(dest) + 1, 1)) break;
        MultiByteToWideChar(CP_UTF8, 0, name, -1, shown, 120);
        set_status(hwnd, shown);
        UpdateWindow(hwnd);
        if (!comp || !write_stored(h, base + pos, comp, crc, path)) break;
        pos += comp;
    }
    CloseHandle(h);
    set_status(hwnd, tr(L"Could not extract setup files. Check disk space and the package.", L"Не удалось распаковать файлы. Проверьте свободное место и установщик.", L"无法解压文件，请检查磁盘空间和安装包。"));
    return 0;
}

static int work(HWND hwnd) {
    wchar_t error[512];
    wchar_t temp[MAX_PATH], stage[MAX_PATH] = L"";
    if (g_uninstall) {
        set_status(hwnd, tr(L"Removing Loft.", L"Удаление Loft.", L"正在卸载 Loft。"));
    } else {
        DWORD n = GetTempPathW(MAX_PATH, temp);
        if (n && n < MAX_PATH && temp[n - 1] == L'\\') temp[n - 1] = 0;
        if (!n || n >= MAX_PATH || !layout_workspace(stage, temp)) {
            install_error(INSTALL_STAGE, error, 512);
            set_status(hwnd, error);
            return 0;
        }
        if (!extract(hwnd, stage)) {
            layout_clear_stage(stage);
            return 0;
        }
        set_status(hwnd, tr(L"Installing Loft.", L"Установка Loft.", L"正在安装 Loft。"));
    }
    UpdateWindow(hwnd);
    InstallResult result = install_run(g_uninstall ? LOFT_REMOVE : LOFT_SETUP, g_dir,
                                       stage, 0, g_open, g_assoc);
    layout_clear_stage(stage);
    if (result != INSTALL_OK) {
        install_error(result, error, 512);
        set_status(hwnd, error);
        if (result == INSTALL_CLEANUP) {
            MessageBoxW(hwnd, error, L"Loft", MB_ICONWARNING);
            return 1;
        }
        return 0;
    }
    return 1;
}

static DWORD WINAPI work_thread(LPVOID arg) {
    HWND hwnd = (HWND)arg;
    int ok = work(hwnd);
    PostMessageW(hwnd, WM_SETUP_DONE, ok, 0);
    return 0;
}

/* Release the installed uninstaller before touching its files. The temporary
   copy owns the UI, checks every step and reports the final result itself. */
static int start_removal(const wchar_t *dir) {
    wchar_t own[MAX_PATH], temp[MAX_PATH], helper[MAX_PATH], params[MAX_PATH + 100];
    SHELLEXECUTEINFOW sei = {0};
    DWORD n = GetTempPathW(MAX_PATH, temp);
    if (!n || n >= MAX_PATH) return 0;
    self_path(own, MAX_PATH);
    n = _snwprintf(helper, MAX_PATH, L"%lsloft-remove-%lu-%lu.exe", temp,
                    (unsigned long)GetCurrentProcessId(), (unsigned long)GetTickCount());
    if (n >= MAX_PATH || !CopyFileW(own, helper, TRUE)) return 0;
    swprintf(params, MAX_PATH + 100, L"--do-uninstall --dir \"%ls\" --wait-launcher %lu",
             dir, (unsigned long)GetCurrentProcessId());
    sei.cbSize = sizeof sei;
    sei.fMask = SEE_MASK_NOASYNC;
    sei.lpVerb = L"runas";
    sei.lpFile = helper;
    sei.lpDirectory = temp;
    sei.lpParameters = params;
    sei.nShow = SW_SHOWNORMAL;
    if (ShellExecuteExW(&sei)) return 1;
    DeleteFileW(helper);
    return 0;
}

/* elevate re-runs this exe with parameters through UAC and waits for it.
   Returns 0 when UAC was refused or the start failed; *code gets the child's exit code. */
static int elevate(const wchar_t *parameters, DWORD *code) {
    wchar_t path[MAX_PATH];
    SHELLEXECUTEINFOW sei;
    self_path(path, MAX_PATH);
    memset(&sei, 0, sizeof sei);
    sei.cbSize = sizeof sei;
    sei.fMask = SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC;
    sei.lpVerb = L"runas";
    sei.lpFile = path;
    sei.lpParameters = parameters;
    sei.nShow = SW_SHOWNORMAL;
    if (!ShellExecuteExW(&sei)) return 0;
    if (sei.hProcess) {
        WaitForSingleObject(sei.hProcess, INFINITE);
        if (code) GetExitCodeProcess(sei.hProcess, code);
        CloseHandle(sei.hProcess);
    }
    return 1;
}

static void on_go(HWND hwnd) {
    wchar_t params[MAX_PATH + 80], input[MAX_PATH];
    DWORD code = 1;
    if (g_busy) return;
    if (GetWindowTextLengthW(g_edit) >= MAX_PATH || !GetWindowTextW(g_edit, input, MAX_PATH)
        || !install_normalize(input, g_dir)) {
        install_error(INSTALL_LOCATION, g_status, 400);
        InvalidateRect(hwnd, NULL, FALSE);
        return;
    }
    g_busy = 1;
    if (g_uninstall && !g_launcher) {
        if (start_removal(g_dir)) {
            PostQuitMessage(0);
            return;
        }
    } else if (is_admin()) {
        g_fail = 0;
        EnableWindow(g_edit, FALSE);
        HANDLE thread = CreateThread(NULL, 0, work_thread, hwnd, 0, NULL);
        if (thread) CloseHandle(thread);
        else {
            install_error(INSTALL_STAGE, g_status, 400);
            PostMessageW(hwnd, WM_SETUP_DONE, 0, 0);
        }
        return;
    } else if (!g_uninstall) {
        swprintf(params, MAX_PATH + 80, L"--do --dir \"%ls\"%ls%ls", g_dir,
                 g_open ? L"" : L" --no-open", g_assoc ? L"" : L" --no-assoc");
        ShowWindow(hwnd, SW_HIDE);
        if (elevate(params, &code)) ExitProcess(code);
        ShowWindow(hwnd, SW_SHOWNORMAL);
    }
    set_status(hwnd, tr(L"Could not start elevated setup.", L"Не удалось запустить установщик с правами администратора.", L"无法启动管理员安装程序。"));
    g_busy = 0;
    g_fail = 1;
}

/* wnd_proc runs the installer window. The window has no standard frame or
   buttons: everything except the folder edit box is drawn in WM_PAINT, and
   clicks are matched against the same rectangles in WM_LBUTTONUP
   (close "x", the two checkboxes, the main button). */
static LRESULT CALLBACK wnd_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    switch (msg) {
    case WM_CREATE:
        g_edit = CreateWindowExW(0, L"EDIT", g_dir, WS_CHILD | WS_VISIBLE | ES_AUTOHSCROLL | (g_uninstall ? ES_READONLY : 0), sc(16), sc(78), sc(448), sc(24), hwnd, (HMENU)(INT_PTR)ID_DIR, NULL, NULL);
        SendMessageW(g_edit, WM_SETFONT, (WPARAM)g_font, TRUE);
        if (g_auto) PostMessageW(hwnd, WM_APP, 0, 0);
        return 0;
    case WM_APP:
        on_go(hwnd);
        return 0;
    case WM_SETUP_STATUS:
        lstrcpynW(g_status, (const wchar_t *)lp, 400);
        InvalidateRect(hwnd, NULL, FALSE);
        return 0;
    case WM_SETUP_DONE:
        g_fail = !wp;
        g_busy = 0;
        if (!g_fail) PostQuitMessage(0);
        else {
            EnableWindow(g_edit, TRUE);
            InvalidateRect(hwnd, NULL, FALSE);
        }
        return 0;
    case WM_CLOSE:
        if (!g_busy) DestroyWindow(hwnd);
        return 0;
    case WM_ERASEBKGND:
        return 1;
    case WM_CTLCOLOREDIT: {
        HDC dc = (HDC)wp;
        SetTextColor(dc, RGB(0xF3, 0xED, 0xE4));
        SetBkColor(dc, RGB(0x21, 0x1C, 0x19));
        return (LRESULT)g_field;
    }
    case WM_COMMAND:
        if (!g_busy && LOWORD(wp) == ID_DIR && HIWORD(wp) == EN_CHANGE) GetWindowTextW(g_edit, g_dir, MAX_PATH);
        return 0;
    case WM_LBUTTONUP: {
        if (g_busy) return 0;
        int x = LOWORD(lp), y = HIWORD(lp);
        RECT go, open, assoc, closeb;
        SetRect(&go, sc(16), sc(210), sc(200), sc(244));
        SetRect(&open, sc(16), sc(150), sc(460), sc(172));
        SetRect(&assoc, sc(16), sc(176), sc(460), sc(198));
        SetRect(&closeb, sc(434), 0, sc(480), sc(32));
        {
            POINT pt;
            pt.x = x;
            pt.y = y;
            if (PtInRect(&closeb, pt)) {
                PostQuitMessage(g_fail ? 1 : 0);
                return 0;
            }
            if (!g_uninstall && PtInRect(&open, pt)) {
                g_open = !g_open;
                InvalidateRect(hwnd, NULL, FALSE);
                return 0;
            }
            if (!g_uninstall && PtInRect(&assoc, pt)) {
                g_assoc = !g_assoc;
                InvalidateRect(hwnd, NULL, FALSE);
                return 0;
            }
            if (PtInRect(&go, pt)) on_go(hwnd);
        }
        return 0;
    }
    case WM_PAINT: {
        PAINTSTRUCT ps;
        HDC dc = BeginPaint(hwnd, &ps);
        RECT rc, go;
        wchar_t box[8];
        GetClientRect(hwnd, &rc);
        FillRect(dc, &rc, (HBRUSH)GetStockObject(BLACK_BRUSH));
        SetBkMode(dc, TRANSPARENT);
        SelectObject(dc, g_font);
        SetTextColor(dc, RGB(0xE8, 0xB8, 0x4A));
        TextOutW(dc, sc(16), sc(8), L"Loft", 4);
        SetTextColor(dc, RGB(0xF3, 0xED, 0xE4));
        TextOutW(dc, sc(434), sc(6), L"\x00D7", 1);
        SetTextColor(dc, RGB(0xB7, 0xA9, 0x9A));
        {
            const wchar_t *body = g_uninstall ? tr(L"Remove Loft, the service and the Start menu shortcut. The driver stays. Profiles stay in AppData.", L"Удалить Loft, службу и ярлык в меню Пуск. Драйвер остаётся. Профили остаются в AppData.", L"删除 Loft、服务和开始菜单快捷方式。驱动保留。配置留在 AppData。")
                                              : tr(L"Copy Loft to the folder below and register the loft service. Windows 7 and later.", L"Скопировать Loft в папку ниже и зарегистрировать службу loft. Windows 7 и новее.", L"把 Loft 复制到下面的文件夹，并注册 loft 服务。Windows 7 及更高版本。");
            RECT br;
            SetRect(&br, sc(16), sc(36), sc(464), sc(74));
            DrawTextW(dc, body, -1, &br, DT_LEFT | DT_WORDBREAK);
        }
        if (!g_uninstall) {
            SetTextColor(dc, RGB(0xF3, 0xED, 0xE4));
            lstrcpyW(box, g_open ? L"[x]" : L"[ ]");
            TextOutW(dc, sc(16), sc(150), box, 3);
            TextOutW(dc, sc(44), sc(150), tr(L"Open Loft when finished", L"Открыть Loft после установки", L"完成后打开 Loft"), (int)wcslen(tr(L"Open Loft when finished", L"Открыть Loft после установки", L"完成后打开 Loft")));
            lstrcpyW(box, g_assoc ? L"[x]" : L"[ ]");
            TextOutW(dc, sc(16), sc(176), box, 3);
            TextOutW(dc, sc(44), sc(176), tr(L"Open .loft and loft:// in Loft", L"Открывать .loft и loft:// в Loft", L"用 Loft 打开 .loft 和 loft://"), (int)wcslen(tr(L"Open .loft and loft:// in Loft", L"Открывать .loft и loft:// в Loft", L"用 Loft 打开 .loft 和 loft://")));
        }
        SetRect(&go, sc(16), sc(210), sc(200), sc(244));
        FillRect(dc, &go, g_field);
        SetTextColor(dc, RGB(0xE8, 0xB8, 0x4A));
        DrawTextW(dc, g_uninstall ? tr(L"Uninstall", L"Удалить", L"卸载") : tr(L"Install", L"Установить", L"安装"), -1, &go, DT_CENTER | DT_VCENTER | DT_SINGLELINE);
        SetTextColor(dc, g_fail ? RGB(0xE2, 0x4B, 0x4B) : RGB(0xB7, 0xA9, 0x9A));
        {
            RECT sr;
            SetRect(&sr, sc(16), sc(252), sc(464), sc(292));
            DrawTextW(dc, g_status, -1, &sr, DT_LEFT | DT_WORDBREAK);
        }
        EndPaint(hwnd, &ps);
        return 0;
    }
    case WM_DESTROY:
        PostQuitMessage(g_fail ? 1 : 0);
        return 0;
    default:
        return DefWindowProcW(hwnd, msg, wp, lp);
    }
}

static void default_dir(void) {
    wchar_t pf[MAX_PATH];
    if (install_location(g_dir) == 1 || g_uninstall) return;
    if (SHGetFolderPathW(NULL, CSIDL_PROGRAM_FILES, NULL, SHGFP_TYPE_CURRENT, pf) != S_OK)
        lstrcpyW(pf, L"C:\\Program Files");
    layout_join(g_dir, pf, L"Loft");
}

int WINAPI wWinMain(HINSTANCE inst, HINSTANCE prev, LPWSTR cmd, int show) {
    WNDCLASSW wc;
    HWND hwnd;
    MSG msg;
    int argc = 0, i;
    LPWSTR *argv;
    HDC dc;
    (void)prev;
    (void)cmd;
    (void)show;
    g_lang = 0;
    switch (PRIMARYLANGID(GetUserDefaultUILanguage())) {
    case LANG_RUSSIAN:
        g_lang = 1;
        break;
    case LANG_CHINESE:
        g_lang = 2;
        break;
    default:
        break;
    }
    argv = CommandLineToArgvW(GetCommandLineW(), &argc);
    for (i = 1; argv && i < argc; i++) {
        if (wcscmp(argv[i], L"--uninstall") == 0) g_uninstall = 1;
        else if (wcscmp(argv[i], L"--do") == 0) g_auto = 1;
        else if (wcscmp(argv[i], L"--do-uninstall") == 0) {
            g_uninstall = 1;
            g_auto = 1;
        } else if (wcscmp(argv[i], L"--no-open") == 0) g_open = 0;
        else if (wcscmp(argv[i], L"--no-assoc") == 0) g_assoc = 0;
        else if (wcscmp(argv[i], L"--dir") == 0 && i + 1 < argc) {
            if (!install_normalize(argv[++i], g_dir)) return 1;
        } else if (wcscmp(argv[i], L"--wait-launcher") == 0 && i + 1 < argc) {
            g_launcher = wcstoul(argv[++i], NULL, 10);
        }
    }
    if (argv) LocalFree(argv);
    if (!g_dir[0]) default_dir();
    if (g_uninstall) {
        wchar_t registered[MAX_PATH];
        if (install_location(registered) != 1 || wcsicmp(registered, g_dir)) {
            install_error(INSTALL_LOCATION, g_status, 400);
            MessageBoxW(NULL, g_status, L"Loft", MB_ICONERROR);
            return 1;
        }
        if (g_launcher) {
            HANDLE h = OpenProcess(SYNCHRONIZE, FALSE, g_launcher);
            if (h) {
                DWORD wait = WaitForSingleObject(h, 30000);
                CloseHandle(h);
                if (wait != WAIT_OBJECT_0) return 1;
            }
            wchar_t own[MAX_PATH], temp[MAX_PATH];
            self_path(own, MAX_PATH);
            DWORD n = GetTempPathW(MAX_PATH, temp);
            if (n && n < MAX_PATH && !wcsnicmp(own, temp, n) && !wcsncmp(own + n, L"loft-remove-", 12))
                MoveFileExW(own, NULL, MOVEFILE_DELAY_UNTIL_REBOOT);
        }
    }
    /* Window setup: DPI, font, dark field brush, centred borderless window. */
    SetProcessDPIAware();
    dc = GetDC(NULL);
    if (dc) {
        g_dpi = GetDeviceCaps(dc, LOGPIXELSX);
        if (g_dpi < 96) g_dpi = 96;
        ReleaseDC(NULL, dc);
    }
    g_font = CreateFontW(-sc(15), 0, 0, 0, FW_NORMAL, FALSE, FALSE, FALSE, DEFAULT_CHARSET, OUT_DEFAULT_PRECIS, CLIP_DEFAULT_PRECIS, CLEARTYPE_QUALITY, DEFAULT_PITCH, L"Segoe UI");
    g_field = CreateSolidBrush(RGB(0x21, 0x1C, 0x19));
    memset(&wc, 0, sizeof wc);
    wc.lpfnWndProc = wnd_proc;
    wc.hInstance = inst;
    wc.lpszClassName = L"LoftSetup";
    wc.hIcon = LoadIconW(inst, MAKEINTRESOURCEW(1));
    wc.hCursor = LoadCursor(NULL, IDC_ARROW);
    wc.hbrBackground = (HBRUSH)GetStockObject(BLACK_BRUSH);
    RegisterClassW(&wc);
    hwnd = CreateWindowExW(WS_EX_APPWINDOW, L"LoftSetup", L"Loft", WS_POPUP | WS_VISIBLE, (GetSystemMetrics(SM_CXSCREEN) - sc(480)) / 2, (GetSystemMetrics(SM_CYSCREEN) - sc(300)) / 2, sc(480), sc(300), NULL, NULL, inst, NULL);
    if (!hwnd) return 1;
    while (GetMessageW(&msg, NULL, 0, 0) > 0) {
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }
    return (int)msg.wParam;
}
