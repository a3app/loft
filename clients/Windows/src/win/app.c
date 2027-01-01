/* Windows client GUI: the global App state g, DPI scaling, paths next to the
   exe, loading the language packs, the journal (in-app log, also written to
   journal.log), shared fonts and brushes, and app start-up and shutdown.
   main.c calls app_boot; the rest of src/win reads g. */
#include "common.h"

/* g is the one global App: settings, profiles, keys, sessions, open windows,
   GDI objects and the journal. All of it is touched only from the GUI thread;
   worker threads post window messages instead. */
App g;

/* Keep the Win7 import table intact. Select per-monitor awareness for
   this GUI thread when available, retaining the manifest's system DPI on 7. */
typedef UINT (WINAPI *DpiForWindow)(HWND);
typedef HANDLE (WINAPI *SetDpiContext)(HANDLE);
static DpiForWindow get_dpi;
static int system_dpi;

void dpi_init(void) {
    HMODULE user = GetModuleHandleW(L"user32.dll");
    SetDpiContext set = (SetDpiContext)(void *)GetProcAddress(user, "SetThreadDpiAwarenessContext");
    if (set && (set((HANDLE)(INT_PTR)-4) || set((HANDLE)(INT_PTR)-3)))
        get_dpi = (DpiForWindow)(void *)GetProcAddress(user, "GetDpiForWindow");
}

int dpi_window(HWND hwnd) {
    int dpi = get_dpi && hwnd ? (int)get_dpi(hwnd) : 0;
    return dpi > 0 ? dpi : system_dpi > 0 ? system_dpi : 96;
}

int sc(int px) {
    int d = g.dpi > 0 ? g.dpi : 96;
    return MulDiv(px, d, 96);
}

/* exe_dir writes the folder that holds loft.exe into d. */
void exe_dir(wchar_t *d, int n) {
    wchar_t *slash;
    if (!d || n <= 0) return;
    d[0] = 0;
    if (!GetModuleFileNameW(NULL, d, n)) return;
    slash = wcsrchr(d, L'\\');
    if (slash) *slash = 0;
}

/* exe_file writes the full path of file name next to loft.exe into d. */
void exe_file(wchar_t *d, int n, const wchar_t *name) {
    wchar_t dir[MAX_PATH];
    exe_dir(dir, MAX_PATH);
    path_join(d, n, dir, name);
}

/* Resource storage belongs to the module and is not NUL-terminated. */
const BYTE *app_resource(const wchar_t *name, DWORD *size) {
    HRSRC res = FindResourceW(g.inst, name, RT_RCDATA);
    HGLOBAL data;
    if (!res || !(*size = SizeofResource(g.inst, res))) return NULL;
    data = LoadResource(g.inst, res);
    return data ? LockResource(data) : NULL;
}

static char *resource_text(const wchar_t *name) {
    DWORD size;
    const BYTE *bytes = app_resource(name, &size);
    char *text;
    if (!bytes) return NULL;
    text = malloc((size_t)size + 1);
    if (!text) return NULL;
    memcpy(text, bytes, size);
    text[size] = 0;
    return text;
}

/* The executable contains English and the Windows-specific overrides.
   Keep the preferred language in prefs even when its file is temporarily
   unavailable. Only the effective UI language falls back to English. */
void app_load_lang(void) {
    wchar_t dir[MAX_PATH], path[MAX_PATH];
    char *english = resource_text(L"IDR_ENGLISH");
    char *win = resource_text(L"IDR_WINDOWS");
    int i;
    loft_l10n_add_macos("en", english);
    free(english);
    exe_file(dir, MAX_PATH, L"lang");
    for (i = 0; i < LOFT_LANGS; i++) {
        const char *code = loft_lang_code(i);
        if (!loft_streq(code, "en")) {
            wchar_t name[32];
            char *text;
            widen(code, name, 32);
            wcscat(name, L".lang");
            path_join(path, MAX_PATH, dir, name);
            text = file_read(path);
            if (text && MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, text, -1, NULL, 0))
                loft_l10n_add_macos(code, text);
            free(text);
        }
        if (win && loft_lang_available(i)) loft_l10n_add_win(code, win);
    }
    free(win);
    loft_l10n_set(g.prefs.lang);
}

/* journal_file appends line with a timestamp to journal.log in the store
   folder, but only when diagnostics are on (g.prefs.diag). Past about 1.5 MB
   the log rotates: journal.log -> .1 -> .2, and the oldest is dropped. */
static void journal_file(const char *line) {
    wchar_t root[MAX_PATH], path[MAX_PATH], older[MAX_PATH];
    HANDLE h;
    DWORD sz = 0, w = 0;
    char buf[320];
    SYSTEMTIME st;
    if (!g.prefs.diag) return;
    if (!store_root(root, MAX_PATH)) return;
    path_join(path, MAX_PATH, root, L"journal.log");
    h = CreateFileW(path, FILE_APPEND_DATA | FILE_READ_ATTRIBUTES, FILE_SHARE_READ, NULL, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, NULL);
    if (h == INVALID_HANDLE_VALUE) return;
    sz = GetFileSize(h, NULL);
    if (sz != INVALID_FILE_SIZE && sz > 1500u * 1000u) {
        wchar_t a[MAX_PATH], b[MAX_PATH];
        CloseHandle(h);
        path_join(older, MAX_PATH, root, L"journal.log.2");
        path_join(a, MAX_PATH, root, L"journal.log.1");
        path_join(b, MAX_PATH, root, L"journal.log");
        DeleteFileW(older);
        MoveFileW(a, older);
        MoveFileW(b, a);
        h = CreateFileW(path, FILE_APPEND_DATA, FILE_SHARE_READ, NULL, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, NULL);
        if (h == INVALID_HANDLE_VALUE) return;
    }
    GetLocalTime(&st);
    snprintf(buf, sizeof buf, "%04u-%02u-%02u %02u:%02u:%02u %s\r\n", st.wYear, st.wMonth, st.wDay, st.wHour, st.wMinute, st.wSecond, line);
    WriteFile(h, buf, (DWORD)strlen(buf), &w, NULL);
    CloseHandle(h);
}

/* journal_add records one event in the journal: an in-memory ring of the last
   LOFT_JOURNAL lines shown in the Journal window, plus the file when
   diagnostics are on. Then refreshes the open windows. */
void journal_add(const char *line) {
    if (!line || !line[0]) return;
    loft_strlcpy(g.journal[g.nj % LOFT_JOURNAL], 240, line);
    g.nj++;
    journal_file(line);
    if (IsWindowVisible(chrome_find(WK_JOURNAL))) journal_sync();
}

/* Different top-level windows may be on different monitors. Native edits
   retain the assigned font, so keep each set alive until shutdown. */
typedef struct Fonts {
    struct Fonts *next;
    int dpi;
    HFONT ui, med, semi, mono, small, title, system;
    HPEN menu, check;
} Fonts;
static Fonts *cache;

void dpi_select(int dpi) {
    if (dpi <= 0 || (g.dpi == dpi && g.f_ui)) return;
    g.dpi = dpi;
    for (Fonts *f = cache; f; f = f->next) {
        if (f->dpi != dpi) continue;
        g.f_ui = f->ui; g.f_med = f->med; g.f_semi = f->semi;
        g.f_mono = f->mono; g.f_small = f->small; g.f_title = f->title;
        g.f_system = f->system;
        g.pen_menu = f->menu; g.pen_check = f->check;
        return;
    }
    g.f_ui = NULL;
    fonts_make();
}

/* fonts_make creates the shared fonts once, sized for the current DPI:
   Segoe UI regular, medium and semibold for the UI, Consolas for addresses
   and logs, and a small Segoe UI. */
void fonts_make(void) {
    LOGFONTW lf;
    if (g.f_ui) return;
    Fonts *f = calloc(1, sizeof *f);
    if (!f) return;
    memset(&lf, 0, sizeof lf);
    lf.lfHeight = -sc(14);
    lf.lfWeight = FW_NORMAL;
    lf.lfQuality = CLEARTYPE_QUALITY;
    lf.lfCharSet = DEFAULT_CHARSET;
    wcscpy(lf.lfFaceName, L"Segoe UI");
    g.f_ui = CreateFontIndirectW(&lf);
    lf.lfHeight = -sc(13);
    lf.lfWeight = FW_MEDIUM;
    g.f_med = CreateFontIndirectW(&lf);
    lf.lfHeight = -sc(16);
    lf.lfWeight = FW_SEMIBOLD;
    g.f_semi = CreateFontIndirectW(&lf);
    lf.lfHeight = -sc(20);
    g.f_title = CreateFontIndirectW(&lf);
    lf.lfHeight = -sc(12);
    lf.lfWeight = FW_NORMAL;
    wcscpy(lf.lfFaceName, L"Consolas");
    g.f_mono = CreateFontIndirectW(&lf);
    wcscpy(lf.lfFaceName, L"Segoe UI");
    g.f_small = CreateFontIndirectW(&lf);
    g.pen_menu = CreatePen(PS_SOLID, sc(2), C_STONE);
    g.pen_check = CreatePen(PS_SOLID, sc(2), C_LAMP);
    NONCLIENTMETRICSW metrics = {0};
    metrics.cbSize = sizeof metrics;
    g.f_system = NULL;
    if (SystemParametersInfoW(SPI_GETNONCLIENTMETRICS, sizeof metrics, &metrics, 0)) {
        LOGFONTW *msg = &metrics.lfMessageFont;
        msg->lfHeight = MulDiv(msg->lfHeight, g.dpi, dpi_window(NULL));
        g.f_system = CreateFontIndirectW(msg);
    }
    *f = (Fonts){cache, g.dpi, g.f_ui, g.f_med, g.f_semi, g.f_mono, g.f_small, g.f_title, g.f_system,
                 g.pen_menu, g.pen_check};
    cache = f;
}

/* brushes_make creates the shared brushes and the edge pen once, one per
   palette colour from common.h, so painting code never creates GDI objects. */
void brushes_make(void) {
    if (g.br_ink) return;
    draw_init();
    g.br_ink = CreateSolidBrush(C_INK);
    g.br_ink2 = CreateSolidBrush(C_INK2);
    g.br_field = CreateSolidBrush(C_FIELD);
    g.br_fly = CreateSolidBrush(C_FLY);
    g.br_copper = CreateSolidBrush(C_COPPER);
    g.br_lamp = CreateSolidBrush(C_LAMP);
    g.br_err = CreateSolidBrush(C_ERR);
    g.br_slate = CreateSolidBrush(C_SLATE);
    g.br_edge = CreateSolidBrush(C_EDGE);
    g.br_close = CreateSolidBrush(C_CLOSE);
    g.pen_edge = CreatePen(PS_SOLID, 1, C_EDGE);
}

/* fonts_free deletes all shared fonts, brushes and the pen and clears them. */
void fonts_free(void) {
    draw_shutdown();
    while (cache) {
        Fonts *f = cache;
        cache = f->next;
        DeleteObject(f->ui); DeleteObject(f->med); DeleteObject(f->semi);
        DeleteObject(f->mono); DeleteObject(f->small); DeleteObject(f->title);
        if (f->system) DeleteObject(f->system);
        DeleteObject(f->menu); DeleteObject(f->check);
        free(f);
    }
    if (g.br_ink) DeleteObject(g.br_ink);
    if (g.br_ink2) DeleteObject(g.br_ink2);
    if (g.br_field) DeleteObject(g.br_field);
    if (g.br_fly) DeleteObject(g.br_fly);
    if (g.br_copper) DeleteObject(g.br_copper);
    if (g.br_lamp) DeleteObject(g.br_lamp);
    if (g.br_err) DeleteObject(g.br_err);
    if (g.br_slate) DeleteObject(g.br_slate);
    if (g.br_edge) DeleteObject(g.br_edge);
    if (g.br_close) DeleteObject(g.br_close);
    if (g.pen_edge) DeleteObject(g.pen_edge);
    g.f_ui = g.f_med = g.f_semi = g.f_mono = g.f_small = g.f_title = g.f_system = NULL;
    g.br_ink = g.br_ink2 = g.br_field = g.br_fly = g.br_copper = NULL;
    g.br_lamp = g.br_err = g.br_slate = g.br_edge = g.br_close = NULL;
    g.pen_edge = g.pen_menu = g.pen_check = NULL;
}

/* app_boot prepares the app before any window opens: reads the DPI, loads
   settings, profiles, keys and routes from disk (store_load), then the
   language packs, fonts and brushes. */
void app_boot(void) {
    HDC dc = GetDC(NULL);
    g.dpi = dc ? GetDeviceCaps(dc, LOGPIXELSX) : 96;
    if (g.dpi < 96) g.dpi = 96;
    if (dc) ReleaseDC(NULL, dc);
    system_dpi = g.dpi;
    g.active = -1;
    loft_prefs_default(&g.prefs);
    store_load();
    app_load_lang();
    if (g.store_failed) journal_add(loft_t("save.rollback"));
    if (g.prefs_invalid) journal_add(loft_t("store.prefs_error"));
    if (g.profiles_invalid) journal_add(loft_t("store.profile_error"));
    if (g.routes_invalid) journal_add(loft_t("routes.load_failed"));
    fonts_make();
    brushes_make();
}

/* app_shutdown cleans up on exit: removes the tray icon, stops every
   loft-core process, wipes keys from memory and frees GDI objects. The service watches
   the owning process and cleans up its own tunnel on exit. */
void app_shutdown(void) {
    int i;
    tray_remove();
    for (i = WK_MAIN; i < WK_COUNT; i++)
        if (g.wins[i].hwnd) DestroyWindow(g.wins[i].hwnd);
    for (i = 0; i < LOFT_SESS; i++) {
        g.sess[i].user_stop = 1;
        if (g.sess[i].proc) TerminateProcess(g.sess[i].proc, 0);
        if (g.sess[i].control) CloseHandle(g.sess[i].control);
        if (g.sess[i].job) CloseHandle(g.sess[i].job);
    }
    /* TerminateProcess returns before Windows releases the executable. */
    DWORD started = GetTickCount();
    for (i = 0; i < LOFT_SESS; i++) {
        DWORD elapsed = GetTickCount() - started;
        if (g.sess[i].proc && elapsed < 3000) WaitForSingleObject(g.sess[i].proc, 3000 - elapsed);
    }
    for (i = 0; i < 4; i++)
        if (g.icon[i]) DestroyIcon(g.icon[i]);
    fonts_free();
    WSACleanup();
}
