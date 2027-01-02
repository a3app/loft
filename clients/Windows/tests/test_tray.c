/* Exercise real Win32 popups without loading user settings or starting Loft. */
#include "native.h"
#include "install.h"
#include "service_control.h"
#include <gdiplus.h>
#include <assert.h>
#include "store_tx.h"
#include "import.h"

/* Link the real GUI with a private data directory, no registry integration
   and a deterministic notification area, including Explorer restart. */
wchar_t test_store[MAX_PATH];
RECT test_work_area;
const char *test_release;
int assoc_apply(int change) { (void)change; return 1; }
int login_apply(int change) { (void)change; return 1; }
static int adds, modifies, ready, live_shell;

BOOL test_notify(DWORD op, NOTIFYICONDATAW *data) {
    if (live_shell) return Shell_NotifyIconW(op, data);
    if (op == NIM_ADD) adds++;
    if (op == NIM_MODIFY) modifies++;
    if (op == NIM_ADD || op == NIM_MODIFY) assert(data->hIcon);
    return ready;
}

/* Service sessions can run without Explorer. Exercise the real shell as
   well as the deterministic failure cases whenever a taskbar is present. */
static void test_shell(void) {
    if (!FindWindowW(L"Shell_TrayWnd", NULL)) {
        puts("Explorer taskbar unavailable on this desktop, live icon check skipped");
        return;
    }
    live_shell = 1;
    tray_init();
    assert(g.tray_on && g.taskbar_created);
    g.held = 1;
    tray_update();
    assert(g.tray_on && g.nid.hIcon == g.icon[2]);
    tray_remove();
    g.held = 0;
    tray_restore();
    assert(g.tray_on && g.nid.hIcon == g.icon[0]);
    tray_remove();
    live_shell = 0;
    puts("Explorer: live icon registration, update, removal and re-registration OK");
}

static void test_icons(void) {
    for (int size = 16; size <= 32; size += 4) {
        DWORD lamps[3];
        for (int state = 0; state < 3; state++) {
            HICON icon = tray_classic_icon(size, state);
            ICONINFO info;
            assert(icon && GetIconInfo(icon, &info));
            BITMAPINFO bi = {0};
            bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
            bi.bmiHeader.biWidth = size;
            bi.bmiHeader.biHeight = -size;
            bi.bmiHeader.biPlanes = 1;
            bi.bmiHeader.biBitCount = 32;
            DWORD pixels[32 * 32];
            HDC dc = GetDC(NULL);
            assert(GetDIBits(dc, info.hbmColor, 0, size, pixels, &bi, DIB_RGB_COLORS) == size);
            ReleaseDC(NULL, dc);
            DWORD body = pixels[(size * 11 / 16) * size + size / 2];
            lamps[state] = pixels[(size * 6 / 16) * size + size / 2];
            assert(!(pixels[0] >> 24) && (body >> 24) == 255);
            assert((body & 0xffffff) == 0xd88b45 && lamps[state] != body);
            DeleteObject(info.hbmColor);
            DeleteObject(info.hbmMask);
            DestroyIcon(icon);
        }
        assert(lamps[0] != lamps[1] && lamps[1] != lamps[2] && lamps[2] != lamps[0]);
    }
    tray_init();
    assert(!g.tray_on && adds == 1);
    ready = 1;
    tray_restore();
    assert(g.tray_on && adds == 2);
    int old = modifies;
    tray_update();
    assert(old == modifies);
    g.held = 1;
    tray_update();
    assert(old + 1 == modifies);
    ready = 0;
    g.held = 0;
    tray_update();
    assert(!g.tray_on);
    ready = 1;
    tray_restore();
    assert(g.tray_on && adds == 3 && g.nid.hIcon == g.icon[0]);
    tray_remove();
}

/* Native mode must own real HWNDs. Check styles and notifications instead
   of expecting any particular colours from the current Windows theme. */
static HWND child_class(HWND parent, int id, const wchar_t *cls) {
    HWND h = GetDlgItem(parent, id);
    if (!h) {
        HWND page = GetDlgItem(parent, NATIVE_PAGE);
        if (page) h = GetDlgItem(page, id);
    }
    wchar_t actual[80];
    assert(h && GetClassNameW(h, actual, ARRAYSIZE(actual)));
    assert(!lstrcmpiW(actual, cls) && (GetWindowLongW(h, GWL_STYLE) & WS_VISIBLE));
    return h;
}

static void select_combo(HWND parent, int id, int row) {
    HWND combo = child_class(parent, id, WC_COMBOBOXW);
    assert((GetWindowLongW(combo, GWL_STYLE) & 3) == CBS_DROPDOWNLIST);
    assert(ComboBox_SetCurSel(combo, row) == row);
    SendMessageW(GetParent(combo), WM_COMMAND, MAKEWPARAM(id, CBN_SELCHANGE), (LPARAM)combo);
    MSG msg;
    if (id == ID_APPEARANCE) {
        assert(PeekMessageW(&msg, parent, WM_LOFT_CHOICE, WM_LOFT_CHOICE, PM_REMOVE));
        DispatchMessageW(&msg);
    }
}

static void test_menu(void);

static int key_matches(int i, const char *expected) {
    char key[LOFT_KEY] = {0};
    int ok = key_load(g.prof[i].id, key, sizeof key) && !strcmp(key, expected);
    loft_wipe(key, sizeof key);
    return ok;
}

static int import_choice;
static int choose_test_profile(const LoftProfile *saved, const LoftProfile *incoming) {
    assert(!strcmp(saved->name, incoming->name));
    return import_choice;
}

static void test_profiles(void) {
    wchar_t temp[MAX_PATH], file[MAX_PATH];
    assert(GetTempPathW(MAX_PATH, temp));
    assert(GetTempFileNameW(temp, L"lft", 0, test_store));
    assert(DeleteFileW(test_store) && CreateDirectoryW(test_store, NULL));
    for (int i = 0; i < 2; i++) {
        LoftParsed p = {0};
        loft_profile_clear(&p.p);
        strcpy(p.p.url, "https://example.invalid");
        strcpy(p.p.name, i ? "Работа" : "Дом");
        strcpy(p.key, i ? "test-two" : "test-one");
        assert(store_add_parsed(&p) == i);
    }
    store_load();
    assert(g.nprof == 2 && g.active >= 0);
    int i = g.active;
    assert(!strcmp(g.prof[i].id, "connection-2") && key_matches(i, "test-two"));
    assert(!strcmp(g.prof[1-i].id, "connection") && key_matches(1-i, "test-one"));
    LoftParsed edit = {.p = g.prof[i]};
    strcpy(edit.p.name, "Office");
    assert(store_update_profile(i, &edit));
    edit.p.url[0] = 0;
    assert(!store_update_profile(i, &edit));
    store_load();
    assert(!strcmp(g.prof[g.active].name, "Office") && key_matches(g.active, "test-two"));
    open_edit(g.active);
    Win *editor = &g.wins[WK_EDIT];
    assert(editor->extra[3] == 1);
    ui_command(editor->hwnd, editor, ID_DNS_MODE);
    assert(editor->extra[3] == 2);
    SetWindowTextW(editor->ed[5], L"192.0.2.53 192.0.2.54");
    ui_command(editor->hwnd, editor, ID_SAVE);
    store_load();
    assert(g.prof[g.active].dns_system && !strcmp(g.prof[g.active].dns, "192.0.2.53,192.0.2.54"));
    open_edit(g.active);
    ui_command(editor->hwnd, editor, ID_DNS_MODE);
    assert(editor->extra[3] == 0);
    ui_command(editor->hwnd, editor, ID_SAVE);
    store_load();
    assert(!g.prof[g.active].dns_system);
    /* Deny replacement of the key file. The previous YAML must survive. */
    path_join(file, MAX_PATH, test_store, L"keys\\connection-2.bin");
    HANDLE lock = CreateFileW(file, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, 0, NULL);
    assert(lock != INVALID_HANDLE_VALUE);
    edit.p = g.prof[g.active];
    strcpy(edit.p.name, "Failed write");
    strcpy(edit.key, "test-replace");
    assert(!store_update_profile(g.active, &edit));
    CloseHandle(lock);
    store_load();
    assert(!strcmp(g.prof[g.active].name, "Office") && key_matches(g.active, "test-two"));
    /* The selector in prefs wins even if a stale legacy file survives. */
    path_join(file, MAX_PATH, test_store, L"active");
    assert(file_write(file, "connection\n"));
    store_load();
    assert(g.active >= 0 && !strcmp(g.prof[g.active].name, "Office"));
    assert(DeleteFileW(file));
    LoftParsed batch[3] = {0};
    const char *input = "loft://demo@one.test?ws=/socket#Alpha\nloft://demo@one.test?ws=/socket#Alpha\ntrojan://demo@two.test#Beta";
    assert(loft_parse_share(input, NULL, batch, 3) == 3);
    ImportPlan plan;
    assert(!store_plan_import(batch, 3, &plan, choose_test_profile) && plan.count == 2);
    assert(store_commit_import(batch, &plan) && g.nprof == 4 && g.active == 2);
    store_load();
    assert(g.nprof == 4 && !strcmp(g.prof[g.active].name, "Alpha") && key_matches(g.active, "demo"));
    assert(loft_parse_share(input, NULL, batch, 3) == 3);
    assert(!store_plan_import(batch, 3, &plan, choose_test_profile) && !plan.count && plan.selected == g.active);
    const char *change = "loft://different@one.test?ws=/socket#Alpha";
    int original_profile = g.active;
    assert(loft_parse_share(change, NULL, batch, 3) == 1);
    import_choice = IMPORT_CANCEL;
    const char *cancel = store_plan_import(batch, 1, &plan, choose_test_profile);
    assert(cancel && !*cancel && key_matches(original_profile, "demo"));
    import_choice = IMPORT_COPY;
    assert(!store_plan_import(batch, 1, &plan, choose_test_profile) && store_commit_import(batch, &plan));
    assert(g.nprof == 5 && !strcmp(g.prof[g.active].name, "Alpha (2)") && key_matches(g.active, "different"));
    assert(key_matches(original_profile, "demo") && store_delete_profile(g.active));
    assert(loft_parse_share(change, NULL, batch, 3) == 1);
    import_choice = IMPORT_REPLACE;
    assert(!store_plan_import(batch, 1, &plan, choose_test_profile) && plan.target[0] == original_profile);
    assert(store_commit_import(batch, &plan) && g.active == original_profile && g.nprof == 4);
    store_load();
    assert(!strcmp(g.prof[g.active].id, "alpha") && key_matches(g.active, "different"));
    path_join(file, MAX_PATH, test_store, L"profiles\\beta.yaml");
    char *local = file_read(file);
    assert(local && !strstr(local, "demo"));
    free(local);
    /* Simulate a crash after the first file was replaced. */
    StoreTxn t = {0};
    assert(store_track(&t, ST_PROFILE, "beta") && store_track(&t, ST_KEY, "beta") && store_begin(&t));
    assert(file_write(file, "incomplete"));
    CloseHandle(t.lock);
    store_load();
    assert(!g.store_failed && g.nprof == 4 && !g.profiles_invalid);
    /* Legacy URL credentials must match an existing DPAPI key. */
    assert(file_write(file, "kind: trojan\nurl: trojan://different@two.test\n"));
    store_load();
    assert(g.profiles_invalid && g.nprof == 3);
    assert(file_write(file, "kind: trojan\nurl: trojan://demo@two.test\n"));
    store_load();
    local = file_read(file);
    assert(local && !strstr(local, "demo") && !g.profiles_invalid && g.nprof == 4);
    free(local);
    wchar_t legacy[MAX_PATH];
    path_join(legacy, MAX_PATH, test_store, L"active");
    assert(file_write(legacy, "beta\r\n"));
    path_join(file, MAX_PATH, test_store, L"keys\\beta.bin");
    lock = CreateFileW(file, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, 0, NULL);
    assert(lock != INVALID_HANDLE_VALUE);
    for (int j = 0; j < g.nprof; j++)
        if (!strcmp(g.prof[j].id, "beta")) assert(!store_delete_profile(j));
    CloseHandle(lock);
    assert(GetFileAttributesW(legacy) != INVALID_FILE_ATTRIBUTES);
    store_load();
    assert(g.nprof == 4 && !g.store_failed);
    path_join(file, MAX_PATH, test_store, L"sessions");
    assert(CreateDirectoryW(file, NULL));
    path_join(file, MAX_PATH, test_store, L"sessions\\beta");
    assert(file_write(file, "old instance"));
    /* Delete one inactive profile and leave the chosen profile usable. */
    int beta = -1;
    for (int j = 0; j < g.nprof; j++)
        if (!strcmp(g.prof[j].id, "beta")) beta = j;
    assert(beta >= 0 && beta != g.active && key_matches(beta, "demo"));
    assert(store_delete_profile(beta));
    assert(GetFileAttributesW(legacy) == INVALID_FILE_ATTRIBUTES);
    assert(GetFileAttributesW(file) == INVALID_FILE_ATTRIBUTES);
    path_join(file, MAX_PATH, test_store, L"keys\\beta.bin");
    assert(GetFileAttributesW(file) == INVALID_FILE_ATTRIBUTES);
    path_join(file, MAX_PATH, test_store, L"profiles\\beta.yaml");
    assert(GetFileAttributesW(file) == INVALID_FILE_ATTRIBUTES);
    store_load();
    assert(!g.store_failed && g.nprof == 3 && !g.profiles_invalid && g.active >= 0);
    assert(!strcmp(g.prof[g.active].id, "alpha") && key_matches(g.active, "different"));
    while (g.nprof) assert(store_delete_profile(0));
    puts("Profile deletion: locked key rollback, YAML, DPAPI, session and legacy selection cleanup, survivor reload OK");
    path_join(file, MAX_PATH, test_store, L"sessions");
    assert(RemoveDirectoryW(file));
    open_settings();
    Win *settings = &g.wins[WK_SET];
    HWND original = settings->hwnd;
    HWND port = settings->ed[0];
    int simple = g.prefs.simple;
    assert(!g.prefs.native_ui);
    UpdateWindow(original);
    ui_command(original, settings, ID_APPEARANCE);
    Win *choices = &g.wins[WK_LANG];
    assert(IsWindowVisible(choices->hwnd) && choices->extra[0] == ID_APPEARANCE);
    ui_command(choices->hwnd, choices, ID_OPTION + 1);
    UpdateWindow(original);
    assert(settings->hwnd == original && settings->ed[0] == port && !settings->switch_timer);
    assert(GetParent(port) == GetDlgItem(original, NATIVE_PAGE));
    assert(g.prefs.simple == simple && g.prefs.native_ui);
    assert(!settings->buffer && settings->native && GetMenu(original) == NULL);
    assert((GetWindowLongW(original, GWL_STYLE) & WS_OVERLAPPEDWINDOW) == WS_OVERLAPPEDWINDOW);
    store_load();
    assert(g.prefs.native_ui && g.prefs.simple == simple);
    select_combo(original, ID_RATE, 0);
    assert(!g.prefs.rate_bits && g.prefs.native_ui);
    select_combo(original, ID_APPEARANCE, 0);
    assert(!g.prefs.native_ui && !settings->native && !GetDlgItem(original, ID_RATE));
    assert(!GetDlgItem(original, NATIVE_PAGE) && !GetDlgItem(original, NATIVE_TABS));
    assert(settings->ed[0] == port && GetParent(port) == original);
    ui_command(original, settings, ID_APPEARANCE);
    ui_command(choices->hwnd, choices, ID_OPTION + 1);
    assert(settings->native && g.prefs.native_ui);
    settings->tab = 2;
    SetWindowTextW(settings->ed[0], L"7777");
    SetWindowTextW(settings->ed[1], L"https://example.invalid");
    assert(ui_capture(settings) && g.prefs.socks_port == 7777);
    ui_command(settings->hwnd, settings, ID_DEFAULTS);
    chrome_hide(settings->hwnd);
    store_load();
    assert(!g.prefs.native_ui && g.prefs.socks_port == 1080 && !strcmp(g.prefs.ext_ip_url, "https://api.ipify.org"));
    test_menu();
    ui_command(settings->hwnd, settings, ID_LANG);
    HWND picker = chrome_find(WK_LANG);
    assert(IsWindowVisible(picker) && chrome_win(picker)->anchor == settings->hwnd);
    pop_close();
    DestroyWindow(picker);
    DestroyWindow(settings->hwnd);
    path_join(file, MAX_PATH, test_store, L"prefs.yaml");
    assert(DeleteFileW(file));
    path_join(file, MAX_PATH, test_store, L"active");
    assert(GetFileAttributesW(file) == INVALID_FILE_ATTRIBUTES);
    path_join(file, MAX_PATH, test_store, L"profiles");
    assert(RemoveDirectoryW(file));
    path_join(file, MAX_PATH, test_store, L"keys");
    assert(RemoveDirectoryW(file));
    assert(RemoveDirectoryW(test_store));
    test_store[0] = 0;
}

static int item_y(Win *w, int id) {
    for (int i = 0; i < w->nitems; i++) if (w->items[i].id == id) return w->items[i].y;
    assert(0);
    return -1;
}

/* These PNGs come from the test DC alone, never the desktop or user data.
   HBITMAP must be deselected before handing it to the PNG encoder. */
static const wchar_t *shot_dir;

static void save_render(HBITMAP bitmap, const wchar_t *name) {
    if (!shot_dir) return;
    static const CLSID png = {0x557cf406, 0x1a04, 0x11d3, {0x9a,0x73,0x00,0x00,0xf8,0x1e,0xf3,0x2e}};
    wchar_t file[MAX_PATH];
    assert(swprintf(file, MAX_PATH, L"%ls\\%ls-%ls-%d.png", shot_dir, name,
                    g.prefs.native_ui ? L"system" : L"loft", g.dpi) > 0);
    GpBitmap *image = NULL;
    assert(GdipCreateBitmapFromHBITMAP(bitmap, NULL, &image) == Ok);
    assert(GdipSaveImageToFile((GpImage *)image, file, &png, NULL) == Ok);
    GdipDisposeImage((GpImage *)image);
}

static HBRUSH background(int kind) {
    return pop_kind(kind) ? g.br_fly : g.br_ink;
}

/* Both lobes, the notch and the single-cell tip must survive every DPI. */
static void check_heart(HDC canvas, int x, int y, int u, COLORREF bg) {
    static const char *grid[] = {"0110110", "1111111", "1111111", "0111110", "0011100", "0001000"};
    for (int j = 0; j < 6 * u; j++)
        for (int i = 0; i < 7 * u; i++)
            assert(GetPixel(canvas, x + i, y + j) == (grid[j / u][i / u] == '1' ? C_LAMP : bg));
}

static void check_about_credit(HDC canvas, Win *w, int width, int height) {
    int a = ui_text_width("Made with love", g.f_small), b = ui_text_width("by A³", g.f_small);
    int box = sc(12), gap = sc(4), u = max(1, min(box / 7, sc(10) / 6));
    int left = (width - a - b - box - 2 * gap) / 2;
    int x = left + a + gap + (box - 7 * u) / 2;
    int y = height - sc(14) - sc(20) + sc(20) / 2 - 2 * u;
    assert(a > b && b > 0 && left > 0);
    assert(w->nitems == 1 && w->items[0].id == ID_CHECK_UPDATE);
    assert(w->items[0].x == sc(28) && w->items[0].w == width - 2 * sc(28));
    assert(w->items[0].y + w->items[0].h < y);
    assert(GetPixel(canvas, w->items[0].x + sc(12), w->items[0].y + sc(18)) == C_SLATE);
    check_heart(canvas, x, y, u, C_INK);
}

static void check_heart_position(HWND heart, int unit) {
    RECT icon;
    GetWindowRect(heart, &icon);
    HWND parent = GetParent(heart);
    for (HWND h = GetWindow(parent, GW_CHILD); h; h = GetWindow(h, GW_HWNDNEXT)) {
        wchar_t label[64];
        if (!GetWindowTextW(h, label, ARRAYSIZE(label)) || wcscmp(label, L"Made with love")) continue;
        RECT text;
        GetWindowRect(h, &text);
        assert(text.right < icon.left);
        assert(icon.top + 2 * unit == text.top + (text.bottom - text.top) / 2);
        return;
    }
    assert(0 && "Missing About credit");
}

static void check_about_image(Win *w, int id, int width, int height) {
    HWND h = child_class(w->hwnd, id, WC_STATICW);
    assert((GetWindowLongW(h, GWL_STYLE) & SS_TYPEMASK) == SS_ICON);
    RECT r;
    GetClientRect(h, &r);
    assert(r.right == width && r.bottom == height);
    HICON icon = (HICON)SendMessageW(h, STM_GETICON, 0, 0);
    ICONINFO ii;
    BITMAP bm;
    assert(icon && GetIconInfo(icon, &ii));
    assert(GetObjectW(ii.hbmColor, sizeof bm, &bm) && bm.bmWidth == width && bm.bmHeight == height);
    DeleteObject(ii.hbmMask);
    DeleteObject(ii.hbmColor);
    HDC screen = GetDC(NULL), dc = CreateCompatibleDC(screen);
    HBITMAP image = CreateCompatibleBitmap(screen, width, height);
    ReleaseDC(NULL, screen);
    assert(dc && image);
    HGDIOBJ old = SelectObject(dc, image);
    FillRect(dc, &r, g.br_slate);
    assert(DrawIconEx(dc, 0, 0, icon, width, height, 0, NULL, DI_NORMAL));
    if (id == NATIVE_HEART) {
        check_heart(dc, 0, 0, width / 7, C_SLATE);
        check_heart_position(h, width / 7);
    } else {
        /* Transparent to the right of the roof, with a solid lamp and body. */
        assert(GetPixel(dc, width * 3 / 4, height / 3) == C_SLATE);
        assert(GetPixel(dc, width * 2 / 5, height / 2) == C_LAMP);
        COLORREF body = GetPixel(dc, width / 4, height / 2);
        assert(body == C_INK || body == C_SNOW);
        /* Mirror the roof and the lamp about the centre of the walls. */
        int left = 0, right = width - 1;
        while (left < width && GetPixel(dc, left, height / 3) == C_SLATE) left++;
        while (right > left && GetPixel(dc, right, height / 3) == C_SLATE) right--;
        assert(right > left);
        for (int y = 0; y < height * 5 / 8; y++) {
            for (int x = left; x <= (left + right) / 2; x++) {
                COLORREF a = GetPixel(dc, x, y), b = GetPixel(dc, left + right - x, y);
                assert(abs(GetRValue(a) - GetRValue(b)) <= 1);
                assert(abs(GetGValue(a) - GetGValue(b)) <= 1);
                assert(abs(GetBValue(a) - GetBValue(b)) <= 1);
            }
        }
        /* Count roof rows with partial coverage on either slope. */
        int smooth = 0;
        for (int y = height / 10; y < height * 3 / 10; y++) {
            for (int x = width / 6; x < width * 2 / 3; x++) {
                COLORREF c = GetPixel(dc, x, y);
                if (c != C_SLATE && c != body) { smooth++; break; }
            }
        }
        assert(smooth >= height / 10);
    }
    SelectObject(dc, old);
    DeleteObject(image);
    DeleteDC(dc);
}

/* Compare actual rate rows after changing one session at a time. Positions
   come from the controls adjacent to each row at the current DPI. */
static void check_rates(HDC screen, HDC canvas, int kind) {
    int fly = kind == WK_FLY, width = sc(fly ? 340 : 440);
    int multi = g.prefs.multi, bits = g.prefs.rate_bits;
    assert(g.nprof == 1 && !session_count());
    g.nprof = 2;
    g.prefs.multi = 1;
    g.prefs.rate_bits = 1;
    strcpy(g.prof[1].name, "Studio");
    for (int i = 0; i < 2; i++)
        g.sess[i] = (Sess){.used = 1, .profile = i, .id = i + 1, .phase = PH_ON,
                           .owns_tun = 1, .primary = !i, .routed = 1};
    g.sess[0].proc = GetCurrentProcess();
    strcpy(g.sess[0].socks, "off");
    assert(!strcmp(session_socks_label(session_primary()), "выкл"));
    Win w = {.kind = kind};
    int height = ui_measure(&w, width);
    BITMAPINFO info = {0};
    info.bmiHeader = (BITMAPINFOHEADER){.biSize = sizeof(BITMAPINFOHEADER), .biWidth = width,
        .biHeight = -height, .biPlanes = 1, .biBitCount = 32, .biCompression = BI_RGB};
    void *pixels = NULL;
    HBITMAP bitmap = CreateDIBSection(screen, &info, DIB_RGB_COLORS, &pixels, NULL, 0);
    assert(bitmap && pixels);
    HGDIOBJ prev = SelectObject(canvas, bitmap);
    size_t size = (size_t)width * sc(16) * 4;
    unsigned char *rows = malloc(size * 2);
    assert(rows);
    for (int pass = 0; pass < 4; pass++) {
        if (pass == 1) { g.sess[0].up = 20; g.sess[0].down = 242750; }
        if (pass == 2) { g.sess[1].up = 65536; g.sess[1].down = 1; }
        if (pass == 3) g.prefs.rate_bits = 0;
        RECT bounds = {0, 0, width, height};
        FillRect(canvas, &bounds, background(kind));
        paint_begin(NULL, canvas);
        ui_layout(NULL, &w, width, height);
        GdiFlush();
        int y[] = {item_y(&w, ID_CONNECT) - sc(8) - sc(18),
                   item_y(&w, (fly ? ID_SESSION : ID_PROF) + 1) + sc(fly ? 26 : 36)};
        for (int i = 0; i < 2; i++) {
            assert(y[i] > 0 && y[i] + sc(16) <= height);
            unsigned char *row = (unsigned char *)pixels + (size_t)y[i] * width * 4;
            if (pass) assert(!!memcmp(rows + i * size, row, size) == (pass == 3 || pass == i + 1));
            memcpy(rows + i * size, row, size);
            char label[144];
            loft_format_rates(label, sizeof label, g.sess[i].up, g.sess[i].down, g.prefs.rate_bits);
            assert(ui_text_width(label, g.f_small) <= width - 2 * sc(fly ? 18 : 22));
        }
        if (pass == 2) {
            SelectObject(canvas, prev);
            save_render(bitmap, fly ? L"rates-flyout" : L"rates-main");
            SelectObject(canvas, bitmap);
        }
    }
    SelectObject(canvas, prev);
    DeleteObject(bitmap);
    free(rows);
    memset(g.sess, 0, sizeof g.sess);
    memset(&g.prof[1], 0, sizeof g.prof[1]);
    g.nprof = 1;
    g.prefs.multi = multi;
    g.prefs.rate_bits = bits;
    printf("Rates %u-bit %s %d DPI %s: independent TUN rows, sub-kilobit values and unit switching OK\n",
           (unsigned)sizeof(void *) * 8, g.prefs.native_ui ? "System" : "Loft", g.dpi, fly ? "tray" : "main");
}

/* Hit-test the centre of every rendered action, including the tray's
   second page. Full-height DCs keep this independent of monitor size. */
static void check_views(HDC screen, HDC canvas) {
    static const struct { int kind, width, tab; const wchar_t *name; } views[] = {
        {WK_SET, 480, 1, L"routing"}, {WK_SET, 480, 2, L"client"},
        {WK_MAIN, 440, 0, L"main"}, {WK_ABOUT, ABOUT_WIDTH, 0, L"about"},
        {WK_FLY, 340, 0, L"flyout"}, {WK_LIST, 380, 0, L"profiles"},
        {WK_MENU, 300, 0, L"menu"}, {WK_MENU, 300, 1, L"languages"},
        {WK_LANG, 190, ID_LANG, L"language-picker"}, {WK_LANG, 190, ID_KIND, L"protocol-picker"},
        {WK_LANG, 220, ID_DOCK, L"taskbar-picker"}, {WK_LANG, 190, ID_APPEARANCE, L"theme-picker"},
        {WK_LANG, 190, ID_RATE, L"rate-picker"},
        {WK_FIRST, 440, 0, L"welcome"}, {WK_EDIT, 440, 0, L"editor"},
        {WK_ROUTES, 480, 0, L"routes"}, {WK_UPDATE, 380, 0, L"update"}
    };
    for (unsigned j = 0; j < ARRAYSIZE(views); ++j) {
        Win w = {.kind = views[j].kind, .tab = views[j].tab};
        if (w.kind == WK_MENU) w.showing_languages = w.tab;
        if (w.kind == WK_LANG) w.extra[0] = w.tab;
        int width = sc(views[j].width), height = ui_measure(&w, width);
        HBITMAP bitmap = CreateCompatibleBitmap(screen, width, height);
        assert(bitmap);
        HGDIOBJ prev = SelectObject(canvas, bitmap);
        RECT bounds = {0, 0, width, height};
        FillRect(canvas, &bounds, background(w.kind));
        paint_begin(NULL, canvas);
        ui_layout(NULL, &w, width, height);
        if (w.kind == WK_ABOUT) check_about_credit(canvas, &w, width, height);
        SelectObject(canvas, prev);
        if (views[j].name) save_render(bitmap, views[j].name);
        DeleteObject(bitmap);
        assert(w.nitems > 0);
        for (int i = 0; i < w.nitems; ++i) {
            int id = w.items[i].id;
            int x = w.items[i].x + w.items[i].w / 2, y = w.items[i].y + w.items[i].h / 2;
            assert(w.items[i].x >= 0 && w.items[i].x + w.items[i].w <= width);
            if (w.kind == WK_SET && (id == ID_DEFAULTS || (id >= ID_TAB0 && id <= ID_TAB2))) {
                assert(w.items[i].fixed && w.items[i].y >= sc(32) && w.items[i].y + w.items[i].h <= w.top);
            } else assert(w.items[i].y >= w.top && w.items[i].y + w.items[i].h <= height);
            assert(draw_hover(&w, x, y) == id);
            assert(ui_click(NULL, &w, x, y, width, height) == id);
        }
        if (w.kind == WK_MENU) {
            assert(w.items[0].id == (w.showing_languages ? ID_MENU_BACK : ID_CONNECT));
            int target = w.showing_languages ? ID_LANGI + loft_lang_index("ru") : ID_SPLIT_GO;
            assert(draw_hover(&w, sc(21), item_y(&w, target) + sc(12)) == target);
        }
    }
}

static void check_settings_desktop(Win *w);

/* Also exercise real HWNDs. Supply WM_DPICHANGED's suggested bounds without
   changing display settings on the runner. Test the menu in both directions. */
static void check_window_dpi(int dpi) {
    int prev = g.dpi;
    dpi_select(96);
    open_settings();
    Win *settings = &g.wins[WK_SET];
    menu_popup();
    Win *menu = &g.wins[WK_MENU];
    Win *windows[] = {settings, menu};
    for (unsigned i = 0; i < ARRAYSIZE(windows); ++i) {
        Win *w = windows[i];
        RECT bounds;
        GetWindowRect(w->hwnd, &bounds);
        bounds.right = bounds.left + MulDiv(w->width, dpi, 96);
        SendMessageW(w->hwnd, 0x02E0, MAKEWPARAM(dpi, dpi), (LPARAM)&bounds);
        chrome_fit(w);
        UpdateWindow(w->hwnd);
        assert(w->dpi == dpi && w->buffer && w->nitems);
    }
    dpi_select(dpi);
    assert(settings->nchoices == 4 && !settings->switch_timer);
    assert(item_y(settings, ID_TAB0) < item_y(settings, ID_LOGIN));
    assert(item_y(settings, ID_JOURNAL) >= settings->bottom);
    assert(menu->items[0].id == ID_CONNECT);
    menu->focus = ID_LANG;
    MSG key = {.hwnd = menu->hwnd, .message = WM_KEYDOWN, .wParam = VK_RIGHT};
    assert(chrome_key(&key));
    UpdateWindow(menu->hwnd);
    assert(menu->showing_languages && menu->items[0].id == ID_MENU_BACK);
    key.wParam = VK_LEFT;
    assert(chrome_key(&key) && !menu->showing_languages && menu->focus == ID_LANG);
    pop_close();
    DestroyWindow(menu->hwnd);
    check_settings_desktop(settings);
    DestroyWindow(settings->hwnd);
    dpi_select(prev);
}

static wchar_t journal_path[MAX_PATH];

static BOOL WINAPI choose_journal(OPENFILENAMEW *ofn) {
    wchar_t dir[MAX_PATH];
    assert(ofn->hwndOwner == chrome_find(WK_JOURNAL) && (ofn->Flags & OFN_OVERWRITEPROMPT));
    assert(wcsstr(ofn->lpstrFile, L".log") && GetTempPathW(MAX_PATH, dir));
    assert(GetTempFileNameW(dir, L"lft", 0, journal_path));
    wcscpy(ofn->lpstrFile, journal_path);
    journal_add("Event received while choosing the file");
    return TRUE;
}

/* WM_PRINT with PRF_CHILDREN on the whole frame can paint the tab over
   its sibling page. Print the HWNDs back to front, clipping at each parent
   boundary. The destination starts at the window or back buffer origin. */
static void print_children(HDC dc, HWND parent, POINT origin) {
    HWND first = GetWindow(parent, GW_CHILD);
    if (!first) return;
    for (HWND h = GetWindow(first, GW_HWNDLAST); h; h = GetWindow(h, GW_HWNDPREV)) {
        if (!IsWindowVisible(h)) continue;
        RECT r;
        GetWindowRect(h, &r);
        int state = SaveDC(dc);
        assert(state);
        OffsetViewportOrgEx(dc, r.left - origin.x, r.top - origin.y, NULL);
        int width = r.right - r.left, height = r.bottom - r.top;
        int flags = PRF_CLIENT | PRF_NONCLIENT | PRF_ERASEBKGND;
        if (GetDlgCtrlID(h) == NATIVE_PAGE) {
            /* WM_PRINT may replace the DC clip. Give the page its own
               surface so scrolled children cannot paint over the frame. */
            HDC page = CreateCompatibleDC(dc);
            HBITMAP image = CreateCompatibleBitmap(dc, width, height);
            assert(page && image);
            HGDIOBJ old = SelectObject(page, image);
            BitBlt(page, 0, 0, width, height, dc, 0, 0, SRCCOPY);
            SendMessageW(h, WM_PRINT, (WPARAM)page, flags);
            print_children(page, h, (POINT){r.left, r.top});
            BitBlt(dc, 0, 0, width, height, page, 0, 0, SRCCOPY);
            SelectObject(page, old);
            DeleteObject(image);
            DeleteDC(page);
        } else if (IntersectClipRect(dc, 0, 0, width, height) != NULLREGION) {
            SendMessageW(h, WM_PRINT, (WPARAM)dc, flags | PRF_CHILDREN);
        }
        RestoreDC(dc, state);
    }
}

/* Include the actual edit windows, which are separate from Loft's bitmap. */
static void render_buffer(Win *w, const wchar_t *name) {
    if (!shot_dir) return;
    UpdateWindow(w->hwnd);
    HDC dc = CreateCompatibleDC(w->buffer);
    HBITMAP image = CreateCompatibleBitmap(w->buffer, w->bw, w->bh);
    assert(dc && image);
    HGDIOBJ old = SelectObject(dc, image);
    BitBlt(dc, 0, 0, w->bw, w->bh, w->buffer, 0, 0, SRCCOPY);
    POINT origin = {0};
    ClientToScreen(w->hwnd, &origin);
    print_children(dc, w->hwnd, origin);
    SelectObject(dc, old);
    save_render(image, name);
    DeleteObject(image);
    DeleteDC(dc);
}

static int checkbox_rendered(HDC dc, Win *w, RECT frame) {
    const int ids[] = {ID_LOGIN, ID_DEFROUTE, ID_AUTO};
    RECT box;
    GetWindowRect(child_class(w->hwnd, ids[w->tab], WC_BUTTONW), &box);
    OffsetRect(&box, -frame.left, -frame.top);
    COLORREF bg = GetPixel(dc, box.left, box.top);
    for (int y = box.top; y < box.bottom; y += 2)
        for (int x = box.left; x < min(box.right, box.left + sc(120)); x += 2) {
            COLORREF p = GetPixel(dc, x, y);
            if (p != CLR_INVALID && abs((int)GetRValue(p) - (int)GetRValue(bg)) > 48) return 1;
        }
    return 0;
}

static void render_native(Win *w, const wchar_t *name) {
    if (!shot_dir) return;
    UpdateWindow(w->hwnd);
    RECT r;
    GetWindowRect(w->hwnd, &r);
    HDC screen = GetDC(NULL);
    HDC dc = CreateCompatibleDC(screen);
    HBITMAP image = CreateCompatibleBitmap(screen, r.right - r.left, r.bottom - r.top);
    assert(dc && image);
    HGDIOBJ old = SelectObject(dc, image);
    int flags = PRF_CLIENT | PRF_NONCLIENT | PRF_ERASEBKGND;
    SendMessageW(w->hwnd, WM_PRINT, (WPARAM)dc, flags | (w->kind == WK_SET ? 0 : PRF_CHILDREN));
    if (w->kind == WK_SET) {
        print_children(dc, w->hwnd, (POINT){r.left, r.top});
        if (!w->limit) assert(checkbox_rendered(dc, w, r));
    }
    SelectObject(dc, old);
    save_render(image, name);
    DeleteObject(image);
    DeleteDC(dc);
    ReleaseDC(NULL, screen);
}

static void render_settings(Win *w, const wchar_t *name) {
    if (w->native) render_native(w, name);
    else render_buffer(w, name);
}

static int settings_visible(Win *w, int id) {
    RECT client, r;
    GetClientRect(w->hwnd, &client);
    if (w->native) {
        HWND button = child_class(w->hwnd, id, WC_BUTTONW);
        HWND parent = GetParent(button);
        GetClientRect(parent, &client);
        GetWindowRect(button, &r);
        MapWindowPoints(NULL, parent, (POINT *)&r, 2);
        return r.left >= 0 && r.top >= 0 && r.right <= client.right && r.bottom <= client.bottom;
    }
    for (int i = 0; i < w->nitems; ++i) {
        if (w->items[i].id != id || !w->items[i].w) continue;
        int x = w->items[i].x + w->items[i].w / 2, y = w->items[i].y + w->items[i].h / 2;
        assert(draw_hover(w, x, y) == id);
        assert(ui_click(w->hwnd, w, x, y, client.right, client.bottom) == id);
        if (!w->items[i].fixed) {
            int top = w->items[i].y + (w->items[i].h - sc(22)) / 2;
            assert(top >= w->top && top + sc(22) <= w->bottom);
        }
        return 1;
    }
    return 0;
}

/* Keep the service state deterministic when entering Routing. Switching
   from it to Client and back to General goes through the normal handlers. */
static void settings_tab(Win *w, int tab) {
    HWND h = w->hwnd;
    if (tab == 1) {
        w->tab = tab;
        w->scroll = 0;
        chrome_fit(w);
    } else if (w->native) {
        HWND tabs = child_class(h, NATIVE_TABS, WC_TABCONTROLW);
        TabCtrl_SetCurSel(tabs, tab);
        NMHDR note = {tabs, NATIVE_TABS, TCN_SELCHANGE};
        SendMessageW(h, WM_NOTIFY, NATIVE_TABS, (LPARAM)&note);
    } else {
        assert(settings_visible(w, ID_TAB0 + tab));
        ui_command(h, w, ID_TAB0 + tab);
    }
    RedrawWindow(h, NULL, NULL, RDW_INVALIDATE | RDW_UPDATENOW | RDW_ALLCHILDREN);
    assert(w->tab == tab && !w->scroll);
    RECT r;
    GetWindowRect(h, &r);
    assert(r.left >= 0 && r.top >= 0 && r.right <= test_work_area.right && r.bottom <= test_work_area.bottom);
}

static void check_loft_pages(Win *w) {
    for (int i = 1; i <= 2; i++) {
        settings_tab(w, i);
        assert(settings_visible(w, i == 1 ? ID_DEFROUTE : ID_AUTO));
        render_settings(w, i == 1 ? L"routing-1024x768" : L"client-1024x768");
        int tab_y = item_y(w, ID_TAB0 + i);
        while (w->scroll < w->limit) {
            int before = w->scroll;
            SendMessageW(w->hwnd, WM_MOUSEWHEEL, MAKEWPARAM(0, -WHEEL_DELTA), 0);
            UpdateWindow(w->hwnd);
            assert(w->scroll > before && w->scroll <= w->limit);
            assert(item_y(w, ID_TAB0 + i) == tab_y && settings_visible(w, ID_DEFAULTS));
        }
        assert(settings_visible(w, ID_JOURNAL) && settings_visible(w, ID_ABOUT));
        if (i == 1) assert(settings_visible(w, ID_INSTALL));
        else assert(IsWindowVisible(w->ed[1]));
        render_settings(w, i == 1 ? L"routing-1024x768-bottom" : L"client-1024x768-bottom");
    }
    settings_tab(w, 0);
    assert(!IsWindowVisible(w->ed[0]) && !IsWindowVisible(w->ed[1]));
}

/* Use the actual client origin, font and edit margins. These also govern
   the insertion caret and the hit area of a single-line password field. */
static void check_edit_alignment(HWND ed) {
    RECT frame, text;
    assert(!(GetWindowLongW(ed, GWL_STYLE) & ES_MULTILINE));
    assert(GetWindowLongW(ed, GWL_EXSTYLE) & WS_EX_CLIENTEDGE);
    GetWindowRect(ed, &frame);
    SendMessageW(ed, EM_GETRECT, 0, (LPARAM)&text);
    MapWindowPoints(ed, NULL, (POINT *)&text, 2);
    HDC dc = GetDC(ed);
    HFONT font = (HFONT)SendMessageW(ed, WM_GETFONT, 0, 0);
    HGDIOBJ old = SelectObject(dc, font);
    TEXTMETRICW tm;
    assert(GetTextMetricsW(dc, &tm));
    SelectObject(dc, old);
    ReleaseDC(ed, dc);
    int top = text.top - frame.top, bottom = frame.bottom - text.top - tm.tmHeight;
    DWORD margins = (DWORD)SendMessageW(ed, EM_GETMARGINS, 0, 0);
    if (GetDlgCtrlID(ed) == 710)
        printf("System %d DPI edit margins %d/%d, line %ld, top/bottom %d/%d\n",
               g.dpi, LOWORD(margins), HIWORD(margins), tm.tmHeight, top, bottom);
    assert(LOWORD(margins) == sc(6) && HIWORD(margins) == sc(6));
    assert(top >= sc(2) && bottom >= sc(2) && abs(top - bottom) <= 2);
    POINT pt = {(frame.left + frame.right) / 2, frame.top + max(2, top - 1)};
    assert(SendMessageW(ed, WM_NCHITTEST, 0, MAKELPARAM(pt.x, pt.y)) == HTCLIENT);
}

static void check_side_label(HWND field) {
    HWND caption = GetWindow(field, GW_HWNDPREV);
    RECT label, box;
    assert(caption && GetWindowRect(caption, &label) && GetWindowRect(field, &box));
    assert(label.right < box.left);
    assert(abs((label.top + label.bottom) - (box.top + box.bottom)) <= 3);
}

/* Exercise both parents (settings dialog page and normal window) and
   both drawing states without requiring an interactive desktop. */
static void check_combo_alignment(HWND combo, int index) {
    DWORD style = GetWindowLongW(combo, GWL_STYLE);
    assert((style & CBS_OWNERDRAWFIXED) && (style & CBS_HASSTRINGS));
    int height = (int)SendMessageW(combo, CB_GETITEMHEIGHT, (WPARAM)-1, 0);
    assert(height >= sc(20) && height == SendMessageW(combo, CB_GETITEMHEIGHT, 0, 0));
    int width = sc(140);
    HDC screen = GetDC(combo), dc = CreateCompatibleDC(screen);
    HBITMAP image = CreateCompatibleBitmap(screen, width, height);
    assert(dc && image);
    HGDIOBJ old = SelectObject(dc, image);
    for (int selected = 0; selected <= 1; selected++) {
        DRAWITEMSTRUCT row = {.CtlType = ODT_COMBOBOX, .CtlID = GetDlgCtrlID(combo),
            .hwndItem = combo, .hDC = dc, .itemID = index, .itemAction = ODA_DRAWENTIRE,
            .itemState = selected ? ODS_SELECTED : ODS_COMBOBOXEDIT, .rcItem = {0, 0, width, height}};
        assert(SendMessageW(GetParent(combo), WM_DRAWITEM, row.CtlID, (LPARAM)&row));
        COLORREF bg = GetSysColor(selected ? COLOR_HIGHLIGHT : COLOR_WINDOW);
        int left = width, top = height, bottom = -1;
        for (int y = 0; y < height; y++) {
            for (int x = 0; x < sc(40); x++) {
                if (GetPixel(dc, x, y) == bg) continue;
                left = min(left, x);
                top = min(top, y);
                bottom = max(bottom, y);
            }
        }
        printf("System %d DPI combo %d selected %d, left %d, top/bottom %d/%d\n",
               g.dpi, GetDlgCtrlID(combo), selected, left, top, height - 1 - bottom);
        assert(left >= sc(5) && left < sc(10));
        assert(top > 0 && bottom < height - 1 && abs(top + bottom + 1 - height) <= sc(4));
    }
    SelectObject(dc, old);
    DeleteObject(image);
    DeleteDC(dc);
    ReleaseDC(combo, screen);
}

/* The display rectangle belongs to the common control, including its
   theme-dependent borders. Every visible field must fit inside the page. */
static void check_native_pages(Win *w, RECT outer) {
    HWND h = w->hwnd, tabs = child_class(h, NATIVE_TABS, WC_TABCONTROLW);
    HWND page = child_class(h, NATIVE_PAGE, L"#32770");
    assert(GetWindowLongW(page, GWL_EXSTYLE) & WS_EX_CONTROLPARENT);
    assert(GetWindowLongW(tabs, GWL_STYLE) & WS_CLIPSIBLINGS);
    int first[] = {ID_LOGIN, ID_DEFROUTE, ID_AUTO};
    for (int i = 0; i < 3; i++) {
        if (i) settings_tab(w, i);
        RECT r, expected, actual;
        GetWindowRect(h, &r);
        assert(EqualRect(&r, &outer) && TabCtrl_GetCurSel(tabs) == i);
        assert(!w->limit && !w->scroll && !(GetWindowLongW(h, GWL_STYLE) & WS_VSCROLL));
        GetClientRect(tabs, &expected);
        TabCtrl_AdjustRect(tabs, FALSE, &expected);
        MapWindowPoints(tabs, NULL, (POINT *)&expected, 2);
        GetWindowRect(page, &actual);
        assert(EqualRect(&expected, &actual));
        assert(GetParent(child_class(h, first[i], WC_BUTTONW)) == page);
        if (i == 1) assert(settings_visible(w, ID_INSTALL));
        if (i == 0) {
            HWND appearance = child_class(h, ID_APPEARANCE, WC_COMBOBOXW);
            check_combo_alignment(appearance, 0);
            if (w->compact_rows == 2) check_side_label(appearance);
        }
        if (i == 2) {
            assert(IsWindowVisible(w->ed[0]) && IsWindowVisible(w->ed[1]));
            check_edit_alignment(w->ed[0]);
            check_edit_alignment(w->ed[1]);
            if (w->compact_rows == 2) {
                check_side_label(w->ed[0]);
                check_side_label(w->ed[1]);
            }
        }
        if (i) render_settings(w, i == 1 ? L"routing-1024x768" : L"client-1024x768");
        for (HWND field = GetWindow(page, GW_CHILD); field; field = GetWindow(field, GW_HWNDNEXT)) {
            if (!(GetWindowLongW(field, GWL_STYLE) & WS_VISIBLE)) continue;
            GetWindowRect(field, &r);
            assert(r.left >= actual.left && r.right <= actual.right && r.top >= actual.top && r.bottom <= actual.bottom);
            if (GetWindowLongW(field, GWL_STYLE) & WS_TABSTOP) {
                /* Check the live Z order independently of the PNG renderer. */
                POINT pt = {(r.left + r.right) / 2, (r.top + r.bottom) / 2};
                ScreenToClient(h, &pt);
                assert(ChildWindowFromPointEx(h, pt, CWP_SKIPINVISIBLE) == page);
                MapWindowPoints(h, page, &pt, 1);
                assert(ChildWindowFromPointEx(page, pt, CWP_SKIPINVISIBLE) == field);
            }
        }
        GetWindowRect(tabs, &r);
        int ids[] = {ID_DEFAULTS, ID_JOURNAL, ID_ABOUT};
        for (unsigned j = 0; j < ARRAYSIZE(ids); j++) {
            HWND button = child_class(h, ids[j], WC_BUTTONW);
            GetWindowRect(button, &actual);
            assert(GetParent(button) == h && actual.top > r.bottom && settings_visible(w, ids[j]));
        }
    }
    settings_tab(w, 0);
    assert(!IsWindowVisible(w->ed[0]) && !IsWindowVisible(w->ed[1]));
}

/* Give the real window a 1024x768 work area with a scaled taskbar. Only
   the monitor bounds are simulated here, the runner display is untouched. */
static void check_settings_desktop(Win *w) {
    const int ids[] = {ID_LOGIN, ID_SIMPLE, ID_UPD, ID_DIAG, ID_ASSOC_F, ID_ASSOC_L};
    int seen[ARRAYSIZE(ids)] = {0};
    HWND h = w->hwnd;
    SetRect(&test_work_area, 0, 0, 1024, 768 - sc(26));
    chrome_fit(w);
    RedrawWindow(h, NULL, NULL, RDW_INVALIDATE | RDW_UPDATENOW | RDW_ALLCHILDREN);
    RECT r;
    GetWindowRect(h, &r);
    assert(r.left >= 0 && r.top >= 0 && r.right <= test_work_area.right && r.bottom <= test_work_area.bottom);
    assert(!w->scroll && settings_visible(w, ID_DEFAULTS) && settings_visible(w, ID_LOGIN));
    if (w->native) check_native_pages(w, r);
    else {
        if (g.dpi == 96) assert(!w->limit);
        if (g.dpi >= 144) assert(w->limit > 0);
        check_loft_pages(w);
    }
    render_settings(w, L"settings-1024x768-top");
    for (;;) {
        if (!w->native) assert(settings_visible(w, ID_DEFAULTS) && settings_visible(w, ID_JOURNAL));
        for (unsigned i = 0; i < ARRAYSIZE(ids); ++i) seen[i] |= settings_visible(w, ids[i]);
        if (w->scroll == w->limit) break;
        int prev = w->scroll;
        SendMessageW(h, WM_MOUSEWHEEL, MAKEWPARAM(0, -WHEEL_DELTA), 0);
        UpdateWindow(h);
        assert(w->scroll > prev && w->scroll <= w->limit);
    }
    for (unsigned i = 0; i < ARRAYSIZE(ids); ++i) assert(seen[i]);
    assert(settings_visible(w, ID_ASSOC_L) && settings_visible(w, ID_ABOUT));
    render_settings(w, L"settings-1024x768-bottom");
    if (w->native) {
        if (w->limit) assert(GetScrollPos(h, SB_VERT) == w->limit);
        SendMessageW(h, WM_VSCROLL, SB_TOP, 0);
    } else {
        MSG key = {.hwnd = h, .message = WM_KEYDOWN, .wParam = VK_PRIOR};
        while (w->scroll) {
            int prev = w->scroll;
            assert(chrome_key(&key) && w->scroll < prev);
            UpdateWindow(h);
        }
    }
    assert(!w->scroll && settings_visible(w, ID_DEFAULTS) && settings_visible(w, ID_LOGIN));
    printf("Settings 1024x768 %u-bit %s %d DPI, window %ldx%ld, scroll 0..%d..0, all toggles and reset OK, all three tabs OK\n",
           (unsigned)sizeof(void *) * 8, w->native ? "System" : "Loft", g.dpi,
           r.right - r.left, r.bottom - r.top, w->limit);
    if (!w->native) {
        /* At 96 DPI Loft fits on a 768px desktop. Force a real wheel round
           trip at the work area height measured on the Win7 RDP desktop. */
        test_work_area.bottom = 525;
        chrome_fit(w);
        RedrawWindow(h, NULL, NULL, RDW_INVALIDATE | RDW_UPDATENOW);
        assert(w->limit && !w->scroll && settings_visible(w, ID_LOGIN));
        int x = w->bw - sc(22) - sc(25);
        int y = (item_y(w, ID_LOGIN) + item_y(w, ID_DOCK)) / 2;
        COLORREF knob = GetPixel(w->buffer, x, y);
        assert(knob == RGB(255,255,255));
        render_settings(w, L"settings-repaint-before");
        SendMessageW(h, WM_MOUSEWHEEL, MAKEWPARAM(0, -WHEEL_DELTA), 0);
        UpdateWindow(h);
        assert(w->scroll > 0 && !settings_visible(w, ID_LOGIN) && settings_visible(w, ID_DEFAULTS));
        assert(GetPixel(w->buffer, x, y) != knob);
        SendMessageW(h, WM_MOUSEWHEEL, MAKEWPARAM(0, WHEEL_DELTA), 0);
        UpdateWindow(h);
        assert(!w->scroll && settings_visible(w, ID_LOGIN) && settings_visible(w, ID_DEFAULTS));
        assert(GetPixel(w->buffer, x, y) == knob);
        render_settings(w, L"settings-repaint-after");
        printf("Settings repaint %u-bit Loft %d DPI, wheel and switch pixels OK\n",
               (unsigned)sizeof(void *) * 8, g.dpi);
    }
    SetRectEmpty(&test_work_area);
    chrome_fit(w);
    UpdateWindow(h);
}

static void native_journal_buttons(Win *w) {
    int ids[] = {ID_JOURNAL_COPY, ID_EXPORT, ID_DELETE, ID_JOURNAL_CLOSE};
    RECT r, first = {0}, client;
    GetClientRect(w->hwnd, &client);
    int cols = client.right - 2 * sc(12) < sc(500) ? 2 : 4;
    for (int i = 0; i < 4; i++) {
        HWND button = child_class(w->hwnd, ids[i], WC_BUTTONW);
        GetWindowRect(button, &r);
        MapWindowPoints(NULL, w->hwnd, (POINT *)&r, 2);
        if (!i) first = r;
        assert(r.right - r.left == first.right - first.left && r.bottom - r.top == sc(32));
        assert(r.left == first.left + i % cols * (first.right - first.left + sc(8)));
        assert(r.top == first.top + i / cols * (sc(32) + sc(8)));
        assert(r.bottom <= client.bottom && r.right <= client.right);
    }
    render_native(w, L"journal");
}

static void check_journal(int dpi) {
    const char *details = "21:14:08  DNS  Ответ получен, адрес добавлен в таблицу маршрутизации. "
                          "The active resolver has returned two IPv4 addresses for the selected profile.";
    char url[210] = "https://example.test/";
    memset(url + strlen(url), 'x', sizeof url - strlen(url) - 1);
    assert(!g.prefs.diag && !g.nj);
    journal_add(details);
    for (int i = 1; i < LOFT_JOURNAL - 2; i++) {
        char event[100];
        snprintf(event, sizeof event, "21:14:%02d  TUN  Office  ·  route 10.8.%d.0/24 via 10.8.0.1", i % 60, i % 256);
        journal_add(event);
    }
    journal_add(url);
    journal_add(details);
    open_journal();
    Win *w = &g.wins[WK_JOURNAL];
    HWND ed = w->ed[0];
    assert(w->hwnd && w->width == 640 && ed && IsWindowVisible(ed));
    RECT r, thumb;
    GetWindowRect(w->hwnd, &r);
    r.right = r.left + sc(640);
    r.bottom = r.top + sc(512);
    SendMessageW(w->hwnd, 0x02E0, MAKEWPARAM(dpi, dpi), (LPARAM)&r);
    chrome_fit(w);
    UpdateWindow(w->hwnd);
    LONG style = GetWindowLongW(ed, GWL_STYLE);
    assert((style & ES_READONLY) && !(style & (WS_HSCROLL | ES_AUTOHSCROLL)));
    assert(!!(style & WS_VSCROLL) == !!g.prefs.native_ui);
    assert(w->journal_page > 1 && SendMessageW(ed, EM_GETLINECOUNT, 0, 0) > LOFT_JOURNAL + 4);
    int bottom = (int)SendMessageW(ed, EM_GETFIRSTVISIBLELINE, 0, 0);
    assert(bottom > LOFT_JOURNAL / 2);
    assert(journal_thumb(w, &thumb) == !g.prefs.native_ui);
    if (g.prefs.native_ui) native_journal_buttons(w);
    else {
        render_buffer(w, L"journal");
        const int actions[] = {ID_JOURNAL_COPY, ID_EXPORT, ID_DELETE, ID_JOURNAL_CLOSE};
        int first_action = 0, cols = w->bw - 2 * sc(12) < sc(500) ? 2 : 4;
        for (unsigned j = 0; j < ARRAYSIZE(actions); j++) {
            int i = 0;
            while (i < w->nitems && w->items[i].id != actions[j]) i++;
            assert(i < w->nitems && w->items[i].y + w->items[i].h <= w->bh);
            if (!j) first_action = i;
            int bw = w->items[first_action].w, bh = w->items[first_action].h;
            assert(w->items[i].w == bw && w->items[i].h == bh);
            assert(w->items[i].x == w->items[first_action].x + ((int)j % cols) * (bw + sc(8)));
            assert(w->items[i].y == w->items[first_action].y + ((int)j / cols) * (bh + sc(8)));
            assert(w->items[i].x >= 0 && w->items[i].x + bw <= w->bw);
            int x = w->items[i].x + w->items[i].w / 2, y = w->items[i].y + w->items[i].h / 2;
            assert(ui_click(w->hwnd, w, x, y, w->bw, w->bh) == actions[j]);
        }
        int x = (thumb.left + thumb.right) / 2;
        SendMessageW(w->hwnd, WM_LBUTTONDOWN, MK_LBUTTON, MAKELPARAM(x, thumb.top + 2));
        assert(w->dragging);
        LPARAM start = MAKELPARAM(x, w->journal_track.top);
        SendMessageW(w->hwnd, WM_MOUSEMOVE, MK_LBUTTON, start);
        SendMessageW(w->hwnd, WM_LBUTTONUP, 0, start);
        assert(!w->dragging && !SendMessageW(ed, EM_GETFIRSTVISIBLELINE, 0, 0));
        SendMessageW(ed, WM_MOUSEWHEEL, MAKEWPARAM(0, -WHEEL_DELTA), 0);
        assert(SendMessageW(ed, EM_GETFIRSTVISIBLELINE, 0, 0) > 0);
    }
    /* The first entry spans multiple rows and contains multi-byte text.
       Evict it without losing a selection or moving the reader to the end. */
    wchar_t first[244], beginning[32];
    int cut = widen(details, first, ARRAYSIZE(first)) + 2;
    SendMessageW(ed, EM_SETSEL, cut, cut + 8);
    SendMessageW(ed, EM_LINESCROLL, 0, -LOFT_JOURNAL * 2);
    journal_add("connected");
    DWORD a, b;
    SendMessageW(ed, EM_GETSEL, (WPARAM)&a, (LPARAM)&b);
    assert(a == 0 && b == 8 && !SendMessageW(ed, EM_GETFIRSTVISIBLELINE, 0, 0));
    GetWindowTextW(ed, beginning, ARRAYSIZE(beginning));
    assert(!wcsncmp(beginning, L"21:14:01", 8));
    g.prefs.native_ui = !g.prefs.native_ui;
    chrome_theme();
    UpdateWindow(w->hwnd);
    assert(w->ed[0] == ed && !!(GetWindowLongW(ed, GWL_STYLE) & WS_VSCROLL) == !!g.prefs.native_ui);
    SendMessageW(ed, EM_GETSEL, (WPARAM)&a, (LPARAM)&b);
    assert(!a && b == 8);
    g.prefs.native_ui = !g.prefs.native_ui;
    chrome_theme();
    UpdateWindow(w->hwnd);
    journal_export(w->hwnd, choose_journal);
    char *text = file_read(journal_path);
    assert(text && !strncmp(text, "21:14:01", 8) && strstr(text, url) && strstr(text, details));
    assert(strstr(text, "connected\r\n") && !strstr(text, "Event received"));
    int count = 0;
    for (const char *p = text; *p; p++) if (*p == '\n') count++;
    assert(count == LOFT_JOURNAL && DeleteFileW(journal_path));
    free(text);
    ui_command(w->hwnd, w, ID_DELETE);
    assert(!g.nj && !GetWindowTextLengthW(ed) && !journal_thumb(w, &thumb));
    ui_command(w->hwnd, w, ID_JOURNAL_CLOSE);
    assert(!IsWindowVisible(w->hwnd));
    DestroyWindow(w->hwnd);
    printf("Win32 %u-bit %s %d DPI: journal wrapping, scrolling, rollover, selection, theme, export and close OK\n",
           (unsigned)sizeof(void *) * 8, g.prefs.native_ui ? "System" : "Loft", dpi);
}

static Win *native_window(int kind, int width, int height, int dpi) {
    HWND h = chrome_open(kind, sc(width), sc(height));
    Win *w = chrome_win(h);
    assert(w && w->native);
    RECT r;
    GetWindowRect(h, &r);
    SendMessageW(h, 0x02E0, MAKEWPARAM(dpi, dpi), (LPARAM)&r);
    chrome_fit(w);
    ShowWindow(h, SW_SHOWNOACTIVATE);
    UpdateWindow(h);
    assert(!w->buffer && !w->nitems && !w->switch_timer && w->dpi == dpi);
    DWORD style = GetWindowLongW(h, GWL_STYLE);
    if (kind == WK_FLY) assert(style & WS_POPUP);
    else assert(!(style & WS_POPUP) && (style & WS_OVERLAPPEDWINDOW) == WS_OVERLAPPEDWINDOW);
    return w;
}

static int menu_tracked;
static void CALLBACK dismiss_menu(HWND h, UINT msg, UINT_PTR id, DWORD ticks) {
    (void)msg;
    (void)ticks;
    menu_tracked = EndMenu();
    KillTimer(h, id);
}

static void check_native_menu(HWND owner) {
    HMENU menu = native_menu(0);
    assert(IsMenu(menu) && GetMenuItemID(menu, 0) == ID_CONNECT);
    UINT split = GetMenuState(menu, ID_SPLIT_GO, MF_BYCOMMAND);
    assert(split != (UINT)-1 && (split & MF_CHECKED));
    HMENU profiles = GetSubMenu(menu, 1);
    HMENU actions = GetSubMenu(profiles, 0);
    assert(actions && GetMenuItemID(actions, 0) == ID_PROF);
    assert(GetMenuItemID(actions, 1) == ID_RUN && GetMenuItemID(actions, 2) == ID_EDIT_ROW);
    HMENU languages = GetSubMenu(menu, GetMenuItemCount(menu) - 4);
    int lang = ID_LANGI + loft_lang_index("ru");
    assert(languages && GetMenuState(languages, lang, MF_BYCOMMAND) != (UINT)-1);
    assert(GetMenuState(languages, lang, MF_BYCOMMAND) & MF_CHECKED);
    assert(DestroyMenu(menu) && !IsMenu(actions) && !IsMenu(languages));
    /* Use the test's own top-level window as owner. Dismiss via the menu
       loop on this thread, without injecting mouse or keyboard input. */
    HWND msg = g.msg;
    g.msg = owner;
    for (int profiles = 0; profiles < 2; profiles++) {
        menu_tracked = 0;
        assert(SetTimer(owner, 505, 50, dismiss_menu));
        if (profiles) list_popup(owner);
        else menu_popup();
        KillTimer(owner, 505);
        assert(menu_tracked && !chrome_find(WK_MENU) && !chrome_find(WK_LIST));
    }
    g.msg = msg;
}

static int has_label(HWND parent, const char *label) {
    wchar_t expected[256], actual[256];
    widen(label, expected, ARRAYSIZE(expected));
    for (HWND h = GetWindow(parent, GW_CHILD); h; h = GetWindow(h, GW_HWNDNEXT)) {
        if (GetDlgCtrlID(h) < 2000) continue;
        GetWindowTextW(h, actual, ARRAYSIZE(actual));
        if (!wcscmp(expected, actual)) return 1;
    }
    return 0;
}

/* A visible child can still lie outside a scrolled window. Check its
   actual bounds at the bottom of the viewport, then restore the top. */
static void check_bottom(Win *w, int id, const wchar_t *shot) {
    HWND h = w->hwnd;
    SendMessageW(h, WM_VSCROLL, SB_BOTTOM, 0);
    assert(w->scroll == w->limit);
    if (w->limit) assert(GetScrollPos(h, SB_VERT) == w->limit);
    RECT client, button;
    GetClientRect(h, &client);
    GetWindowRect(child_class(h, id, WC_BUTTONW), &button);
    MapWindowPoints(NULL, h, (POINT *)&button, 2);
    assert(button.left >= 0 && button.top >= 0 && button.right <= client.right && button.bottom <= client.bottom);
    if (shot) render_native(w, shot);
    SendMessageW(h, WM_VSCROLL, SB_TOP, 0);
    assert(!w->scroll);
}

/* WM_PRINT draws a fresh copy, hiding stale pixels left by a real scroll.
   Check the damage on a checkbox and the next label while both stay in
   the viewport, so uncovering a previously hidden control cannot pass. */
static void check_settings_repaint(Win *w) {
    HWND h = w->hwnd;
    HWND pinned[] = {GetDlgItem(h, NATIVE_TABS), GetDlgItem(h, NATIVE_PAGE),
                     GetDlgItem(h, ID_DEFAULTS), GetDlgItem(h, ID_JOURNAL), GetDlgItem(h, ID_ABOUT)};
    RECT bounds[ARRAYSIZE(pinned)];
    for (unsigned i = 0; i < ARRAYSIZE(pinned); i++) assert(GetWindowRect(pinned[i], &bounds[i]));
    HWND simple = child_class(h, ID_SIMPLE, WC_BUTTONW);
    HWND row[] = {simple, GetWindow(simple, GW_HWNDNEXT)};
    assert(row[1] && child_class(h, GetDlgCtrlID(row[1]), WC_STATICW) == row[1]);
    RECT start[ARRAYSIZE(row)];
    for (unsigned i = 0; i < ARRAYSIZE(row); i++) GetWindowRect(row[i], &start[i]);

    /* A wheel step followed by progressively smaller thumb movements back
       to the top. nTrackPos belongs to Windows, so feed its offsets into
       the same scroll path used by SB_THUMBTRACK. */
    const int positions[] = {sc(72), sc(31), sc(7), 0};
    assert(!w->scroll && w->limit >= positions[0]);
    render_settings(w, L"settings-repaint-before");
    for (unsigned step = 0; step < ARRAYSIZE(positions); step++) {
        RedrawWindow(h, NULL, NULL, RDW_UPDATENOW | RDW_ALLCHILDREN);
        if (!step) SendMessageW(GetParent(simple), WM_MOUSEWHEEL, MAKEWPARAM(0, -WHEEL_DELTA), 0);
        else if (!positions[step]) SendMessageW(h, WM_VSCROLL, SB_TOP, 0);
        else chrome_scroll(w, positions[step] - w->scroll);
        assert(w->scroll == positions[step] && GetScrollPos(h, SB_VERT) == w->scroll);
        for (unsigned i = 0; i < ARRAYSIZE(pinned); i++) {
            RECT r;
            assert(GetWindowRect(pinned[i], &r) && EqualRect(&r, &bounds[i]));
            POINT pt = {(r.left + r.right) / 2, i ? (r.top + r.bottom) / 2 : r.top + sc(12)};
            ScreenToClient(h, &pt);
            assert(ChildWindowFromPointEx(h, pt, CWP_SKIPINVISIBLE) == pinned[i]);
        }
        for (unsigned i = 0; i < ARRAYSIZE(row); i++) {
            RECT actual, client, dirty;
            GetWindowRect(row[i], &actual);
            OffsetRect(&actual, 0, w->scroll);
            assert(EqualRect(&actual, &start[i]));
            GetClientRect(row[i], &client);
            assert(GetUpdateRect(row[i], &dirty, FALSE) && EqualRect(&dirty, &client));
        }
    }
    RedrawWindow(h, NULL, NULL, RDW_UPDATENOW | RDW_ALLCHILDREN);
    render_settings(w, L"settings-repaint-after");
    printf("Settings repaint %u-bit System %d DPI, checkbox and label update regions OK\n",
           (unsigned)sizeof(void *) * 8, g.dpi);
}

static void check_native_rates(int dpi) {
    int multi = g.prefs.multi, bits = g.prefs.rate_bits;
    g.nprof = 2;
    g.prefs.multi = 1;
    strcpy(g.prof[1].name, "Studio");
    for (int i = 0; i < 2; i++)
        g.sess[i] = (Sess){.used = 1, .profile = i, .id = i + 1, .phase = PH_ON,
                           .owns_tun = 1, .primary = !i, .routed = 1};
    g.sess[0].proc = GetCurrentProcess();
    Win *main = native_window(WK_MAIN, 440, 592, dpi);
    Win *fly = native_window(WK_FLY, 340, 0, dpi);
    HWND list = child_class(main->hwnd, NATIVE_PROFILES, WC_LISTVIEWW);
    HWND button = child_class(main->hwnd, ID_CONNECT, WC_BUTTONW);
    assert(ListView_GetItemCount(list) == 2 && ListView_GetNextItem(list, -1, LVNI_SELECTED) == 0);
    child_class(fly->hwnd, ID_SESSION + 1, WC_BUTTONW);
    for (int i = 0; i < 3; i++) {
        g.prefs.rate_bits = i != 2;
        g.sess[0].up = i == 0 ? 20 : 242750;
        g.sess[1].down = i == 0 ? 65536 : 1;
        redraw_rates();
        UpdateWindow(main->hwnd);
        UpdateWindow(fly->hwnd);
        assert(button == GetDlgItem(main->hwnd, ID_CONNECT));
        assert(list == GetDlgItem(main->hwnd, NATIVE_PROFILES));
        char label[144];
        loft_format_rates(label, sizeof label, g.sess[0].up, 0, g.prefs.rate_bits);
        assert(has_label(main->hwnd, label) && has_label(fly->hwnd, label));
        loft_format_rates(label, sizeof label, 0, g.sess[1].down, g.prefs.rate_bits);
        assert(has_label(fly->hwnd, label));
        wchar_t expected[144], actual[144];
        widen(label, expected, ARRAYSIZE(expected));
        ListView_GetItemText(list, 1, 1, actual, ARRAYSIZE(actual));
        assert(!wcscmp(expected, actual));
    }
    render_native(main, L"rates-main");
    render_native(fly, L"rates-flyout");
    check_bottom(main, ID_SETTINGS, L"rates-main-bottom");
    check_bottom(fly, ID_QUIT, L"rates-flyout-bottom");
    DestroyWindow(fly->hwnd);
    DestroyWindow(main->hwnd);
    memset(g.sess, 0, sizeof g.sess);
    memset(&g.prof[1], 0, sizeof g.prof[1]);
    g.nprof = 1;
    g.prefs.multi = multi;
    g.prefs.rate_bits = bits;
}

static void check_native_windows(int dpi) {
    Win *settings = native_window(WK_SET, 480, 640, dpi);
    HWND h = settings->hwnd;
    check_native_menu(h);
    HWND tabs = child_class(h, NATIVE_TABS, WC_TABCONTROLW);
    HWND login = child_class(h, ID_LOGIN, WC_BUTTONW);
    assert(TabCtrl_GetItemCount(tabs) == 3);
    assert((GetWindowLongW(login, GWL_STYLE) & BS_TYPEMASK) == BS_AUTOCHECKBOX);
    assert(Button_GetCheck(login) == g.prefs.login);
    assert(ComboBox_GetCurSel(child_class(h, ID_APPEARANCE, WC_COMBOBOXW)) == 1);
    child_class(h, ID_LANG, WC_COMBOBOXW);
    render_native(settings, L"settings");
    check_settings_desktop(settings);
    RECT sizing;
    GetWindowRect(h, &sizing);
    SendMessageW(h, WM_SIZING, WMSZ_BOTTOM, (LPARAM)&sizing);
    SetWindowPos(h, NULL, 0, 0, sc(480), sc(250), SWP_NOZORDER | SWP_NOMOVE | SWP_NOACTIVATE);
    assert(settings->limit > 0 && (GetWindowLongW(h, GWL_STYLE) & WS_VSCROLL));
    check_settings_repaint(settings);
    check_bottom(settings, ID_ABOUT, L"settings-bottom");
    SetWindowPos(h, NULL, 0, 0, sizing.right - sizing.left, sizing.bottom - sizing.top,
                 SWP_NOZORDER | SWP_NOMOVE | SWP_NOACTIVATE);
    settings->tab = 1;
    chrome_fit(settings);
    assert(!GetDlgItem(GetDlgItem(h, NATIVE_PAGE), ID_LOGIN) && TabCtrl_GetCurSel(tabs) == 1);
    child_class(h, ID_DEFROUTE, WC_BUTTONW);
    render_native(settings, L"routing");
    check_bottom(settings, ID_JOURNAL, L"routing-bottom");
    TabCtrl_SetCurSel(tabs, 2);
    NMHDR note = {tabs, NATIVE_TABS, TCN_SELCHANGE};
    SendMessageW(h, WM_NOTIFY, NATIVE_TABS, (LPARAM)&note);
    assert(settings->tab == 2 && child_class(h, 710, WC_EDITW) == settings->ed[0]);
    check_edit_alignment(settings->ed[0]);
    check_edit_alignment(settings->ed[1]);
    render_native(settings, L"client");
    check_bottom(settings, ID_ABOUT, L"client-bottom");
    MSG key = {.hwnd = tabs, .message = WM_KEYDOWN, .wParam = VK_TAB};
    assert(chrome_key(&key));
    DestroyWindow(h);

    Win *editor = native_window(WK_EDIT, 440, 700, dpi);
    h = editor->hwnd;
    assert(GetWindowLongW(editor->ed[3], GWL_STYLE) & ES_PASSWORD);
    check_combo_alignment(child_class(h, ID_KIND, WC_COMBOBOXW), 2);
    select_combo(h, ID_KIND, 2);
    assert(editor->extra[1] == 2);
    select_combo(h, ID_DNS_MODE, 2);
    assert(editor->extra[3] == 2 && IsWindowVisible(editor->ed[5]));
    for (int i = 0; i < 8; i++) check_edit_alignment(editor->ed[i]);
    SetWindowTextW(editor->ed[0], L"Office");
    SetWindowTextW(editor->ed[1], L"https://example.invalid");
    SetWindowTextW(editor->ed[3], L"sample");
    SendMessageW(child_class(h, ID_TUN, WC_BUTTONW), BM_CLICK, 0, 0);
    assert(editor->extra[2] == 1);
    assert(strcmp(loft_t("edit.tun"), loft_t("edit.tun.d")) && has_label(h, loft_t("edit.tun.d")));
    render_native(editor, L"editor");
    check_bottom(editor, ID_SAVE, L"editor-bottom");
    SetWindowTextW(editor->ed[0], L"draft");
    SendMessageW(editor->ed[0], EM_SETSEL, 1, 4);
    HWND edit = editor->ed[0];
    for (int i = 0; i < 2; i++) {
        g.prefs.native_ui = i;
        chrome_theme();
        UpdateWindow(h);
        assert(editor->ed[0] == edit && GetWindowTextLengthW(edit) == 5);
        if (i) check_edit_alignment(edit);
        else assert(!(GetWindowLongW(edit, GWL_EXSTYLE) & WS_EX_CLIENTEDGE));
        assert(SendMessageW(edit, EM_GETSEL, 0, 0) == MAKELONG(1, 4));
        assert(!!GetDlgItem(h, ID_SAVE) == i && !!(GetWindowLongW(h, GWL_STYLE) & WS_CAPTION) == i);
    }
    DestroyWindow(h);
    assert(loft_routes_add(&g.routes, "global", "Office", "192.0.2.0/24", "me"));
    assert(loft_routes_add(&g.routes, "local", "Home", "198.51.100.0/24", "me"));
    Win *routes = native_window(WK_ROUTES, 480, 640, dpi);
    check_edit_alignment(routes->ed[0]);
    check_edit_alignment(routes->ed[1]);
    HWND sets = child_class(routes->hwnd, NATIVE_SETS, WC_LISTVIEWW);
    assert(ListView_GetItemCount(sets) == 1);
    ListView_SetItemState(sets, 0, LVIS_SELECTED, LVIS_SELECTED);
    assert(routes->extra[1] == 1); /* Row 0 points to the second stored CIDR. */
    select_combo(routes->hwnd, NATIVE_ZONES, 1);
    assert(routes->extra[0] == 1 && routes->extra[1] == -1);
    ListView_SetItemState(sets, 0, LVIS_SELECTED, LVIS_SELECTED);
    assert(routes->extra[1] == 0);
    ListView_SetItemState(sets, 0, 0, LVIS_SELECTED);
    assert(routes->extra[1] == -1);
    render_native(routes, L"routes");
    check_bottom(routes, ID_BAT, L"routes-bottom");
    DestroyWindow(routes->hwnd);
    loft_routes_default(&g.routes);
    Win *first = native_window(WK_FIRST, 440, 552, dpi);
    for (int i = 0; i < 3; i++) check_edit_alignment(first->ed[i]);
    child_class(first->hwnd, ID_CONT, WC_BUTTONW);
    render_native(first, L"welcome");
    check_bottom(first, ID_CONT, NULL);
    DestroyWindow(first->hwnd);
    Win *about = native_window(WK_ABOUT, ABOUT_WIDTH, 0, dpi);
    child_class(about->hwnd, ID_CHECK_UPDATE, WC_BUTTONW);
    assert(has_label(about->hwnd, "Made with love") && has_label(about->hwnd, "by A³"));
    check_about_image(about, NATIVE_ICON, sc(72), sc(72));
    int unit = max(1, min(sc(12) / 7, sc(10) / 6));
    check_about_image(about, NATIVE_HEART, 7 * unit, 6 * unit);
    render_native(about, L"about");
    check_bottom(about, ID_CHECK_UPDATE, about->limit ? L"about-bottom" : NULL);
    DestroyWindow(about->hwnd);
    Win *offer = native_window(WK_UPDATE, 380, 308, dpi);
    wchar_t offer_title[256], expected[256];
    GetWindowTextW(offer->hwnd, offer_title, ARRAYSIZE(offer_title));
    widen(loft_t("upd_offer_title"), expected, ARRAYSIZE(expected));
    assert(!wcscmp(offer_title, expected));
    check_bottom(offer, ID_QUIET, NULL);
    child_class(offer->hwnd, ID_LATER, WC_BUTTONW);
    g.update.phase = UV_DOWNLOADING;
    ui_update_progress(42);
    UpdateWindow(offer->hwnd);
    HWND progress = child_class(offer->hwnd, NATIVE_PROGRESS, PROGRESS_CLASSW);
    assert(SendMessageW(progress, PBM_GETPOS, 0, 0) == 42);
    render_native(offer, L"update");
    DestroyWindow(offer->hwnd);
    memset(&g.update, 0, sizeof g.update);
    Win *main = native_window(WK_MAIN, 440, 592, dpi);
    child_class(main->hwnd, ID_CONN_ROW, WC_BUTTONW);
    render_native(main, L"main");
    DestroyWindow(main->hwnd);
    Win *fly = native_window(WK_FLY, 340, 0, dpi);
    child_class(fly->hwnd, ID_SETTINGS, WC_BUTTONW);
    render_native(fly, L"flyout");
    DestroyWindow(fly->hwnd);
    check_native_rates(dpi);
    check_journal(dpi);
    printf("Win32 %u-bit System %d DPI: native frames, child controls, menus, rates and theme changes OK\n",
           (unsigned)sizeof(void *) * 8, dpi);
}

/* The Win7 RDP desktop was 1024x768. Also force scrolling independently
   of monitor size, taskbar settings, translations and font metrics. */
static void check_settings_scroll(Win *w, HDC canvas, int width, int normal) {
    int right = width - sc(22), reset = item_y(w, ID_DEFAULTS), tabs = item_y(w, ID_TAB0);
    int available = 768 - sc(26) - 8;
    assert(width <= 1024 - 8);
    int full = ui_fit_height(w, width, available);
    assert(w->compact_rows && full < normal);
    if (g.dpi == 96) assert(full <= available);
    int heights[] = {min(available, full), sc(380)};
    for (unsigned k = 0; k < ARRAYSIZE(heights); ++k) {
        int height = heights[k];
        w->limit = full - height;
        RECT rect = {0, 0, width, height};
        int offsets[] = {0, w->limit / 2, w->limit};
        for (unsigned j = 0; j < ARRAYSIZE(offsets); ++j) {
            w->scroll = offsets[j];
            FillRect(canvas, &rect, background(WK_SET));
            paint_begin(NULL, canvas);
            ui_layout(NULL, w, width, height);
            assert(item_y(w, ID_DEFAULTS) == reset && item_y(w, ID_TAB0) == tabs);
            assert(reset >= sc(32) && tabs + sc(32) <= w->top);
            assert(draw_hover(w, right - sc(20), reset + sc(15)) == ID_DEFAULTS);
            assert(ui_click(NULL, w, right - sc(20), reset + sc(15), width, height) == ID_DEFAULTS);
            assert(ui_click(NULL, w, sc(40), tabs + sc(16), width, height) == ID_TAB0);
            int journal = item_y(w, ID_JOURNAL);
            assert(journal == w->bottom + sc(8));
            assert(draw_hover(w, sc(40), journal + sc(8)) == ID_JOURNAL);
            assert(ui_click(NULL, w, sc(40), journal + sc(8), width, height) == ID_JOURNAL);
            for (int i = 0; i < w->nitems; ++i) {
                if (w->items[i].fixed) continue;
                int id = w->items[i].id, y = w->items[i].y, h = w->items[i].h;
                if ((!w->scroll && id == ID_LOGIN) || (w->scroll == w->limit && id == ID_ASSOC_L))
                    assert(w->items[i].w && y >= w->top && y + h <= w->bottom);
                if (!w->items[i].w) continue;
                int ch = sc(id == ID_DOCK || id == ID_APPEARANCE || id == ID_RATE || id == ID_LANG ? 32 : 22);
                int control = y + (h - ch) / 2;
                assert(control >= w->top && control + ch <= w->bottom);
                assert(draw_hover(w, right - sc(10), y + h / 2) == id);
                assert(ui_click(NULL, w, right - sc(10), y + h / 2, width, height) == id);
            }
        }
    }
    /* Put the first switch exactly across the upper clip edge. */
    w->scroll = (item_y(w, ID_DOCK) - item_y(w, ID_LOGIN)) / 2;
    RECT rect = {0, 0, width, sc(380)};
    FillRect(canvas, &rect, background(WK_SET));
    paint_begin(NULL, canvas);
    ui_layout(NULL, w, width, rect.bottom);
    assert(GetPixel(canvas, right - sc(25), w->top + 1) == C_INK);
    assert(!draw_hover(w, right - sc(25), w->top + 1));
    assert(!ui_click(NULL, w, right - sc(25), w->top + 1, width, rect.bottom));
    w->scroll = w->limit = 0;
    assert(ui_fit_height(w, width, normal) == normal && !w->compact_rows);
}

/* Exercise the real layout and renderer, even on single-DPI CI displays.
   No HWND means no animations, persistence or network actions. */
static void test_preferences_dpi(int full) {
    const int scales[] = {96, 120, 144, 192};
    int original = g.dpi;
    HDC screen = GetDC(NULL);
    HDC canvas = CreateCompatibleDC(screen);
    assert(screen && canvas);
    for (int k = 0; k < 4; k++) {
        dpi_select(scales[k]);
        if (g.prefs.native_ui) {
            check_native_windows(scales[k]);
            continue;
        }
        Win w = {.kind = WK_SET};
        int width = sc(480), height = ui_measure(&w, width);
        HBITMAP image = CreateCompatibleBitmap(screen, width, height);
        assert(image);
        HGDIOBJ prev = SelectObject(canvas, image);
        RECT rect = {0, 0, width, height};
        FillRect(canvas, &rect, background(WK_SET));
        paint_begin(NULL, canvas);
        ui_layout(NULL, &w, width, height);
        assert(w.nchoices == 4 && !w.switch_timer);
        int right = width - sc(22);
        for (int i = 0; i < w.nchoices; i++)
            assert(w.choices[i].rect.right == right);
        int off = item_y(&w, ID_LOGIN);
        int on = item_y(&w, ID_UPD);
        int a = (off + item_y(&w, ID_DOCK)) / 2;
        int b = (on + item_y(&w, ID_DIAG)) / 2;
        assert(item_y(&w, ID_DOCK) - off >= sc(56));
        assert(a < b && b < w.bottom);
        SelectObject(canvas, prev);
        save_render(image, L"settings");
        SelectObject(canvas, image);
        assert(GetPixel(canvas, right - sc(25), a) == RGB(255,255,255));
        assert(GetPixel(canvas, right - sc(11), a) == C_SLATE);
        assert(GetPixel(canvas, right - sc(11), b) == RGB(255,255,255));
        assert(GetPixel(canvas, right - sc(25), b) == C_LAMP);
        assert(GetPixel(canvas, right - 1, b - sc(10)) == C_INK);
        assert(draw_hover(&w, right - sc(4), a) == ID_LOGIN);
        assert(draw_hover(&w, sc(26), b) == ID_UPD);
        assert(!draw_hover(&w, sc(6), b));
        assert(ui_click(NULL, &w, right - sc(4), a, width, height) == ID_LOGIN);
        assert(ui_click(NULL, &w, sc(26), a, width, height) == ID_LOGIN);
        assert(ui_click(NULL, &w, sc(26), b, width, height) == ID_UPD);
        check_settings_scroll(&w, canvas, width, height);
        assert(ui_wrap_height("First line\nSecond line", width, g.f_small) > sc(16));
        SelectObject(canvas, prev);
        DeleteObject(image);
        if (full) {
            check_views(screen, canvas);
            check_rates(screen, canvas, WK_MAIN);
            check_rates(screen, canvas, WK_FLY);
            check_window_dpi(scales[k]);
            check_journal(scales[k]);
            printf("Win32 %u-bit %s %d DPI (%d%%): settings, switches, tray/menu, keyboard, WM_DPICHANGED, views and hit tests OK\n",
                   (unsigned)sizeof(void *) * 8, g.prefs.native_ui ? "System" : "Loft", scales[k], MulDiv(scales[k], 100, 96));
        }
    }
    DeleteDC(canvas);
    ReleaseDC(NULL, screen);
    dpi_select(original);
    puts(g.prefs.native_ui ? "Win32: DPI 100/125/150/200, native controls and menu tracking OK" :
         "Win32: DPI 100/125/150/200, switch pixels, wrap, row targets and pinned footer OK");
}

static void click_row(Win *menu, int id, int x) {
    UpdateWindow(menu->hwnd);
    LPARAM point = MAKELPARAM(x, item_y(menu, id) + sc(13));
    SendMessageW(menu->hwnd, WM_LBUTTONDOWN, MK_LBUTTON, point);
    assert(menu->pressed == id);
    SendMessageW(menu->hwnd, WM_LBUTTONUP, 0, point);
    UpdateWindow(menu->hwnd);
}

/* Remove the hover fill before measuring the glyph column. */
static int first_ink(Win *menu, int id, int left) {
    menu->hot = menu->focus = 0;
    InvalidateRect(menu->hwnd, NULL, FALSE);
    UpdateWindow(menu->hwnd);
    int y = item_y(menu, id);
    assert(menu->buffer);
    for (int x = sc(left); x < sc(75); x++) {
        for (int j = sc(3); j < sc(23); j++)
            if (GetPixel(menu->buffer, x, y + j) != C_FLY) return x;
    }
    assert(0);
    return 0;
}

static void test_menu(void) {
    RECT before, after;
    menu_popup();
    Win *m = &g.wins[WK_MENU];
    HWND h = m->hwnd;
    UpdateWindow(h);
    assert(!g.prefs.split);
    int text = first_ink(m, ID_SPLIT_GO, 10);
    assert(text >= sc(36) && text == first_ink(m, ID_SETTINGS, 10));
    click_row(m, ID_SPLIT_GO, sc(21));
    assert(g.prefs.split && first_ink(m, ID_SPLIT_GO, 10) < sc(32));
    assert(first_ink(m, ID_SPLIT_GO, 32) == text);
    click_row(m, ID_SPLIT_GO, sc(65));
    assert(!g.prefs.split && first_ink(m, ID_SPLIT_GO, 10) == text);

    GetWindowRect(h, &before);
    click_row(m, ID_LANG, sc(55));
    assert(m->showing_languages && chrome_find(WK_MENU) == h && IsWindowVisible(h));
    assert(!IsWindowVisible(chrome_find(WK_LANG)));
    GetWindowRect(h, &after);
    assert(after.left == before.left && after.top == before.top && after.right == before.right);
    assert(m->items[0].id == ID_MENU_BACK && item_y(m, ID_LANGI) > item_y(m, ID_MENU_BACK));
    assert(first_ink(m, ID_MENU_BACK, 10) < sc(32) && first_ink(m, ID_LANGI, 10) < sc(32));
    click_row(m, ID_MENU_BACK, sc(22));
    assert(!m->showing_languages && IsWindowVisible(h));
    GetWindowRect(h, &after);
    assert(EqualRect(&before, &after));

    MSG key = {.hwnd = h, .message = WM_KEYDOWN, .wParam = VK_RIGHT};
    m->focus = ID_LANG;
    assert(chrome_key(&key) && m->showing_languages && m->focus == ID_MENU_BACK);
    key.wParam = VK_LEFT;
    assert(chrome_key(&key) && !m->showing_languages && m->focus == ID_LANG);
    key.wParam = VK_RETURN;
    assert(chrome_key(&key) && m->showing_languages);
    key.wParam = VK_ESCAPE;
    assert(chrome_key(&key) && !m->showing_languages && IsWindowVisible(h));
    assert(chrome_key(&key) && !IsWindowVisible(h));

    menu_popup();
    click_row(m, ID_LANG, sc(45));
    click_row(m, ID_LANGI, sc(45));
    assert(!IsWindowVisible(h));
    menu_popup();
    assert(!m->showing_languages && !m->focus);
    pop_close();
    puts("Win32: in-place language menu, Back, Esc, arrow keys and fixed checkmark column OK");
}

/* The test's message-only window is a STATIC. Consume the real worker's
   reply here the same way msg_proc does, with a bounded wait. */
static void finish_check(UpdatePhase expected) {
    MSG msg;
    for (int i = 0; i < 500; i++) {
        if (PeekMessageW(&msg, g.msg, WM_LOFT_UPD, WM_LOFT_UPD, PM_REMOVE)) {
            ui_update_event((UpdatePhase)msg.wParam, (const char *)msg.lParam);
            free((void *)msg.lParam);
            assert(g.update.phase == expected);
            return;
        }
        Sleep(10);
    }
    assert(0 && "release lookup timed out");
}

static void test_about(void) {
    const char *release = "{\"tag_name\":\"v9.8.7\",\"assets\":["
        "{\"browser_download_url\":\"https://example.invalid/loft-windows-9.8.7-amd64.zip\"},"
        "{\"browser_download_url\":\"https://example.invalid/loft-windows-9.8.7-SHA256SUMS.txt\"}]}";
    Win *w = &g.wins[WK_ABOUT];
    RECT r;
    open_about();
    assert(IsWindowVisible(w->hwnd) && g.update.phase == UV_IDLE);
    UpdateWindow(w->hwnd);
    GetClientRect(w->hwnd, &r);
    int x = r.right / 2, y = item_y(w, ID_CHECK_UPDATE) + 5;
    assert(y < r.bottom && ui_click(w->hwnd, w, x, y, r.right, r.bottom) == ID_CHECK_UPDATE);
    test_release = "{\"tag_name\":\"v" LOFT_VERSION "\"}";
    ui_command(w->hwnd, w, ID_CHECK_UPDATE);
    assert(g.update.phase == UV_CHECKING && !ui_click(w->hwnd, w, x, y, r.right, r.bottom));
    ui_command(w->hwnd, w, ID_CHECK_UPDATE);
    finish_check(UV_CURRENT);
    test_release = NULL;
    ui_command(w->hwnd, w, ID_CHECK_UPDATE);
    finish_check(UV_NETWORK);
    assert(update_error_key(&g.update));
    test_release = "{}";
    ui_command(w->hwnd, w, ID_CHECK_UPDATE);
    finish_check(UV_CHECK_FAILED);
    test_release = "{\"tag_name\":\"v9.8.7\"}";
    ui_command(w->hwnd, w, ID_CHECK_UPDATE);
    finish_check(UV_NO_ASSET);
    test_release = release;
    ui_command(w->hwnd, w, ID_CHECK_UPDATE);
    finish_check(UV_AVAILABLE);
    UpdateWindow(w->hwnd);
    assert(!chrome_find(WK_UPDATE) && !strcmp(g.update.version, "9.8.7"));
    assert(ui_click(w->hwnd, w, x, y, r.right, r.bottom) == ID_DOWNLOAD);

    /* Drive download notifications without fetching or installing a release. */
    assert(update_begin(&g.update, 0, 1));
    ui_update_progress(42);
    ShowWindow(w->hwnd, SW_HIDE);
    open_about();
    UpdateWindow(w->hwnd);
    assert(g.update.phase == UV_DOWNLOADING && g.update.percent == 42);
    assert(!ui_click(w->hwnd, w, x, y, r.right, r.bottom));
    ui_update_progress(100);
    assert(g.update.phase == UV_INSTALLING);
    ui_update_event(UV_APPLY_FAILED, "test: simulated update failure");
    UpdateWindow(w->hwnd);
    assert(update_error_key(&g.update) && item_y(w, ID_DOWNLOAD) == y - 5);
    ShowWindow(w->hwnd, SW_HIDE);
    net_update_check(1);
    finish_check(UV_AVAILABLE);
    Win *offer = &g.wins[WK_UPDATE];
    assert(IsWindowVisible(offer->hwnd));
    ui_command(offer->hwnd, offer, ID_LATER);
    assert(!IsWindowVisible(offer->hwnd));
    open_about();
    assert(g.update.phase == UV_IDLE && !g.update.version[0]);
    DestroyWindow(offer->hwnd);
    DestroyWindow(w->hwnd);
    test_release = NULL;
    puts("Win32: About current, offline, missing asset, inline offer, progress, retry and launch dialog OK");
}

static void check_service_actions(int state, int install, int remove) {
    Win *w = &g.wins[WK_SET];
    g.service_state = state;
    redraw_all();
    UpdateWindow(w->hwnd);
    int found_install = 0, found_remove = 0, found_upgrade = 0;
    for (int i = 0; i < w->nitems; i++) {
        if (w->items[i].id == ID_UPGRADE_SERVICE) found_upgrade++;
        if (w->items[i].id == ID_INSTALL) found_install++;
        if (w->items[i].id == ID_REMOVE_SERVICE) found_remove++;
    }
    assert(found_upgrade == (state == SVC_LEGACY && !g.held && !g.service_busy));
    assert(found_install == install && found_remove == remove);
}

static void test_service_settings(void) {
    open_settings();
    g.wins[WK_SET].tab = 1;
    check_service_actions(SVC_UNKNOWN, 0, 0);
    check_service_actions(SVC_ABSENT, 1, 0);
    check_service_actions(SVC_LOCAL, 0, 1);
    check_service_actions(SVC_PORTABLE, 0, 1);
    check_service_actions(SVC_MIGRATE, 1, 1);
    check_service_actions(SVC_LEGACY, 0, 0);
    check_service_actions(SVC_OTHER, 0, 0);
    check_service_actions(SVC_UNAVAILABLE, 0, 0);
    g.held = 1;
    check_service_actions(SVC_LEGACY, 0, 0);
    check_service_actions(SVC_PORTABLE, 0, 0);
    g.held = 0;
    g.service_busy = 1;
    check_service_actions(SVC_ABSENT, 0, 0);
    g.service_busy = 0;
    g.update.phase = UV_INSTALLING;
    check_service_actions(SVC_LOCAL, 0, 0);
    g.update.phase = UV_IDLE;
    DestroyWindow(g.wins[WK_SET].hwnd);
    puts("Win32: install, migrate and remove service in Settings, ownership and busy states OK");
}

static void test_layout(void) {
    tray_click(WM_RBUTTONUP);
    tray_click(WM_CONTEXTMENU);
    HWND popup = chrome_find(WK_MENU);
    assert(popup && IsWindowVisible(popup));
    MSG esc = {.hwnd = popup, .message = WM_KEYDOWN, .wParam = VK_ESCAPE};
    assert(chrome_key(&esc) && !IsWindowVisible(popup));
    tray_click(WM_LBUTTONUP);
    tray_click(WM_LBUTTONDBLCLK);
    tray_click(WM_LBUTTONUP);
    tray_click(NIN_SELECT);
    tray_click_timer();
    Win *main = &g.wins[WK_MAIN];
    assert(IsWindowVisible(main->hwnd) && !IsWindowVisible(chrome_find(WK_FLY)));
    tray_click(WM_LBUTTONDOWN);
    tray_click(WM_LBUTTONUP);
    tray_click_timer();
    assert(IsWindowVisible(chrome_find(WK_FLY)));
    pop_close();
    g.nprof = LOFT_PROFILES;
    g.prefs.multi = 1;
    g.active = 0;
    for (int i = 0; i < g.nprof; i++) snprintf(g.prof[i].name, LOFT_NAME, "Office %d", i);
    /* A failed portable TUN start offers installation on all three surfaces.
       Inspect the buttons without requesting elevation on the runner. */
    g.prof[0].tun = 1;
    g.sess[0] = (Sess){.used = 1, .phase = PH_ERR, .profile = 0, .id = 1, .failed = 1};
    g.need_svc = 1;
    redraw_status();
    UpdateWindow(main->hwnd);
    assert(item_y(main, ID_INSTALL) > 0);
    fly_toggle();
    UpdateWindow(g.wins[WK_FLY].hwnd);
    assert(item_y(&g.wins[WK_FLY], ID_INSTALL) > 0);
    pop_close();
    menu_popup();
    UpdateWindow(g.wins[WK_MENU].hwnd);
    assert(g.wins[WK_MENU].items[0].id == ID_INSTALL);
    pop_close();
    g.need_svc = 0;
    g.prof[0].tun = 0;
    puts("Win32: portable TUN service prompt in main window, flyout and tray OK");
    for (int i = 0; i < LOFT_SESS; i++)
        g.sess[i] = (Sess){.used = 1, .phase = PH_ON, .profile = i, .id = i + 1};
    redraw_status();
    UpdateWindow(main->hwnd);
    assert(main->limit > 0);
    RECT r;
    GetClientRect(main->hwnd, &r);
    int footer = item_y(main, ID_SETTINGS);
    assert(footer > 0 && footer < r.bottom);
    chrome_scroll(main, main->limit);
    UpdateWindow(main->hwnd);
    int y = item_y(main, ID_PROF + LOFT_PROFILES - 1);
    assert(y > main->top && y < main->bottom && item_y(main, ID_SETTINGS) == footer);
    assert(ui_click(main->hwnd, main, 25, y + 3, r.right, r.bottom) == ID_PROF + LOFT_PROFILES - 1);
    MSG key = {.hwnd = main->hwnd, .message = WM_KEYDOWN, .wParam = VK_HOME};
    assert(chrome_key(&key) && main->focus == ID_CONNECT);
    assert(main->scroll < main->limit);
    key.wParam = VK_TAB;
    assert(chrome_key(&key) && main->focus == ID_STOP_ALL);
    menu_popup();
    Win *menu = &g.wins[WK_MENU];
    UpdateWindow(menu->hwnd);
    int cy = item_y(menu, ID_CONNECT) + 5;
    SendMessageW(menu->hwnd, WM_LBUTTONDOWN, MK_LBUTTON, MAKELPARAM(20, cy));
    g.active = 1;
    SendMessageW(menu->hwnd, WM_LBUTTONUP, 0, MAKELPARAM(20, cy));
    assert(session_count() == LOFT_SESS);
    ui_command(menu->hwnd, menu, ID_CONNECT);
    assert(session_count() == LOFT_SESS - 1 && g.sess[1].user_stop);
    ui_command(menu->hwnd, menu, ID_STOP_ALL);
    assert(!session_count());
    list_popup(main->hwnd);
    Win *list = &g.wins[WK_LIST];
    UpdateWindow(list->hwnd);
    assert(item_y(list, ID_PROF + LOFT_PROFILES - 1) > 0);
    pop_close();
    loft_routes_default(&g.routes);
    g.routes.ns = LOFT_SETS;
    for (int i = 0; i < LOFT_SETS; i++) strcpy(g.routes.sets[i].zone, g.routes.zones[0].id);
    open_routes();
    Win *routes = &g.wins[WK_ROUTES];
    chrome_scroll(routes, routes->limit);
    UpdateWindow(routes->hwnd);
    assert(item_y(routes, ID_SET_ROW + LOFT_SETS - 1) < routes->bottom);
    assert(IsWindowVisible(routes->ed[0]) && IsWindowVisible(routes->ed[1]));
}

static void test_endpoints(void) {
    WSADATA data;
    assert(!WSAStartup(MAKEWORD(2, 2), &data));
    SvcJob job = {0};
    TunnelConfig cfg = {0};
    strcpy(job.url, "https://private@192.0.2.1:8443/path?key=private");
    strcpy(job.edge, "https://192.0.2.1:443/");
    assert(svc_endpoints(&cfg, &job));
    assert(cfg.count == 1 && cfg.routes[0].ip == 0xc0000201U && cfg.routes[0].via == TC_SERVER);
    assert(!strcmp(job.ips.node, "192.0.2.1") && !strcmp(job.ips.node, job.ips.edge));
    assert(!strstr(job.diagnostic, "private"));
    memset(&cfg, 0, sizeof cfg);
    strcpy(job.edge, "https://192.0.2.2?query");
    assert(svc_endpoints(&cfg, &job) && cfg.count == 2 && !strcmp(job.ips.edge, "192.0.2.2"));
    job.url[0] = 0;
    assert(!svc_endpoints(&cfg, &job) && job.retryable);
    WSACleanup();
    puts("Windows DNS: service routes and desktop IPv4 lists agree");
}

/* The Go test owns both loopback listeners and disconnects the server
   after a SOCKS echo. Use the real window procedure, child job and retry
   timer. The only test inputs are the local port and private store path. */
extern WNDPROC test_message_proc(void);

static int test_reconnect(int port, const wchar_t *root) {
    wchar_t stop[MAX_PATH];
    assert(port > 0 && port <= 65535 && wcslen(root) < MAX_PATH - 12);
    wcscpy(test_store, root);
    path_join(stop, MAX_PATH, root, L"stop");
    SetWindowLongPtrW(g.msg, GWLP_WNDPROC, (LONG_PTR)test_message_proc());
    g.active = 0;
    g.nprof = 1;
    g.prefs.ext_ip = 0;
    g.prefs.reconnect = 1;
    LoftProfile *p = &g.prof[0];
    loft_profile_clear(p);
    p->tun = 0;
    strcpy(p->id, "loopback");
    strcpy(p->kind, "ws");
    strcpy(p->socks, "127.0.0.1:0");
    snprintf(p->url, sizeof p->url, "wss://127.0.0.1:%d", port);
    assert(key_save(p->id, "test-token-please-change"));
    p->has_key = 1;
    SetTimer(g.msg, T_STATUS, 3000, NULL);
    session_connect(0);
    int logged = 0, connections = 0;
    DWORD start = GetTickCount(), disconnected = 0;
    uint32_t previous = 0;
    while (GetTickCount() - start < 45000) {
        MSG msg;
        while (PeekMessageW(&msg, NULL, 0, 0, PM_REMOVE)) DispatchMessageW(&msg);
        while (logged < g.nj) puts(g.journal[logged++ % LOFT_JOURNAL]);
        Sess *s = session_primary();
        if (s && s->phase == PH_ON && s->id != previous) {
            assert(!disconnected && ++connections <= 2);
            previous = s->id;
            printf("Session %d ready, attempt %u\n", connections, (unsigned)s->id);
        }
        if (!disconnected && GetFileAttributesW(stop) != INVALID_FILE_ATTRIBUTES) {
            assert(connections == 2 && s && s->phase == PH_ON);
            session_disconnect_active();
            disconnected = GetTickCount();
        }
        if (disconnected && GetTickCount() - disconnected > 2500) {
            assert(!session_count() && !g.sess[0].proc);
            puts("Manual disconnect did not schedule another retry");
            return 0;
        }
        MsgWaitForMultipleObjects(0, NULL, FALSE, 50, QS_ALLINPUT);
    }
    puts("Timed out waiting for two Windows sessions");
    return 1;
}

/* The Go test drives a real update transaction in a temporary directory.
   The test desktop uses a private store and never registers associations. */
static int update_desktop(int argc, wchar_t **argv) {
    wchar_t fail[MAX_PATH];
    assert(layout_join(fail, test_store, L"fail-once"));
    if (argc == 1) {
        /* Fail after consuming the snapshot, before advertising readiness.
           Rollback must rearm it for the old binary. */
        if (GetFileAttributesW(fail) != INVALID_FILE_ATTRIBUTES) {
            SessionSnapshot snapshot;
            if (!resume_take(&snapshot) || !snapshot.id[0][0] || !snapshot.id[1][0]) return 2;
            assert(DeleteFileW(fail));
            return 1;
        }
        ready = 1;
        return wWinMain(GetModuleHandleW(NULL), NULL, NULL, SW_SHOWNORMAL);
    }
    if (argc == 5 && !wcscmp(argv[1], L"--test-apply")) {
        int rollback = GetFileAttributesW(fail) != INVALID_FILE_ATTRIBUTES;
        DWORD pid = wcstoul(argv[4], NULL, 10);
        assert(pid && !service_owned(argv[2]));
        InstallResult result = install_run(LOFT_UPDATE, argv[2], argv[3], pid, 1, 0);
        printf("Desktop transaction result=%d expected=%d\n", result, rollback ? INSTALL_LAUNCH : INSTALL_OK);
        return result != (rollback ? INSTALL_LAUNCH : INSTALL_OK);
    }
    if (argc == 3 && !wcscmp(argv[1], L"--test-close")) {
        int closed = 0;
        return !install_close_client(argv[2], 0, &closed) || !closed;
    }
    if (argc != 5 || wcscmp(argv[1], L"--test-origin")) return 2;
    WSADATA data;
    assert(WSAStartup(MAKEWORD(2, 2), &data) == 0);
    g.inst = GetModuleHandleW(NULL);
    WNDCLASSW cls = {.lpfnWndProc=test_message_proc(), .hInstance=g.inst, .lpszClassName=L"LoftMsg"};
    assert(RegisterClassW(&cls));
    g.msg = CreateWindowW(cls.lpszClassName, L"Loft", WS_POPUP, 0, 0, 0, 0, NULL, NULL, g.inst, NULL);
    assert(g.msg);
    app_boot();
    assert(!g.nprof);
    g.prefs.ext_ip = g.prefs.auto_connect = g.prefs.update_check = 0;
    g.prefs.multi = g.prefs.diag = 1;
    for (int i = 0; i < 2; i++) {
        LoftParsed p = {0};
        loft_profile_clear(&p.p);
        p.p.tun = 0;
        snprintf(p.p.name, sizeof p.p.name, "loopback-%d", i);
        strcpy(p.p.kind, "ws");
        snprintf(p.p.url, sizeof p.p.url, "wss://127.0.0.1:%d", _wtoi(argv[2]));
        snprintf(p.p.socks, sizeof p.p.socks, "127.0.0.1:%d", _wtoi(argv[3+i]));
        strcpy(p.key, "test-token-please-change");
        assert(store_add_parsed(&p) == i);
        session_connect(i);
    }
    HANDLE map = resume_begin();
    assert(map);
    g.update.phase = UV_INSTALLING;
    MSG msg;
    while (GetMessageW(&msg, NULL, 0, 0) > 0) DispatchMessageW(&msg);
    CloseHandle(map);
    return 0;
}

static void test_update_handoff(void) {
    SessionSnapshot saved;
    HANDLE gui = resume_begin();
    assert(gui && !resume_begin());
    HANDLE observer = OpenFileMappingW(FILE_MAP_WRITE, FALSE, LOFT_RESUME_MAP);
    assert(observer);
    g.nprof = 1;
    strcpy(g.prof[0].id, "test-resume");
    g.sess[3] = (Sess){.used=1, .profile=0, .phase=PH_ON, .owns_tun=1};
    assert(resume_publish());
    CloseHandle(gui);
    g.nprof = 0;
    memset(&g.prof[0], 0, sizeof g.prof[0]);
    memset(&g.sess[3], 0, sizeof g.sess[3]);
    assert(!resume_take(&saved));

    wchar_t exe[MAX_PATH];
    DWORD n = GetModuleFileNameW(NULL, exe, MAX_PATH);
    assert(n && n < MAX_PATH);
    /* A failed launch can be followed by a rollback to the old client.
       Only one copy may consume the snapshot per launch. */
    for (int attempt = 0; attempt < 2; attempt++) {
        LONG *gate = MapViewOfFile(observer, FILE_MAP_WRITE, 0, 0, sizeof *gate);
        assert(gate && InterlockedExchange(gate, 1) == 0);
        UnmapViewOfFile(gate);
        wchar_t command[] = L"test-tray.exe --test-resume";
        STARTUPINFOW si = {.cb=sizeof si};
        PROCESS_INFORMATION pi;
        assert(CreateProcessW(exe, command, NULL, NULL, FALSE, 0, NULL, NULL, &si, &pi));
        CloseHandle(pi.hThread);
        assert(WaitForSingleObject(pi.hProcess, 15000) == WAIT_OBJECT_0);
        DWORD status;
        assert(GetExitCodeProcess(pi.hProcess, &status) && !status);
        CloseHandle(pi.hProcess);
        assert(!resume_take(&saved));
    }
    CloseHandle(observer);
    assert(!resume_take(&saved));
    puts("update: one-shot DPAPI handoff across processes and rollback OK");
}

int wmain(int argc, wchar_t **argv) {
    DWORD len = GetEnvironmentVariableW(L"LOFT_TEST_UPDATE_STORE", test_store, MAX_PATH);
    if (len) {
        assert(len < MAX_PATH && GetEnvironmentVariableW(L"GITHUB_ACTIONS", NULL, 0));
        return update_desktop(argc, argv);
    }
    if (argc == 2 && !wcscmp(argv[1], L"--test-resume")) {
        SessionSnapshot saved;
        return !(resume_take(&saved) && saved.tun == 4 && !strcmp(saved.id[3], "test-resume") &&
                 !resume_take(&saved));
    }
    setvbuf(stdout, NULL, _IONBF, 0);
    if (argc == 1) test_update_handoff();
    test_endpoints();
    Win unrelated = {.kind = WK_MENU};
    g.inst = GetModuleHandleW(NULL);
    g.dpi = 96;
    g.active = -1;
    loft_prefs_default(&g.prefs);
    app_load_lang();
    assert(loft_lang_available(0) && !strcmp(loft_t("upd_check"), "Check for updates"));
    fonts_make();
    brushes_make();

    /* A non-Loft window may use GWLP_USERDATA for its own purposes. */
    g.msg = CreateWindowW(L"STATIC", L"", 0, 0, 0, 0, 0, HWND_MESSAGE, NULL, g.inst, NULL);
    if (argc >= 2 && !wcscmp(argv[1], L"--appearance")) {
        assert(g.msg && loft_lang_available(loft_lang_index("ru")));
        loft_l10n_set("ru");
        ULONG_PTR encoder = 0;
        if (argc == 3) {
            shot_dir = argv[2];
            GdiplusStartupInput input = {0};
            input.GdiplusVersion = 1;
            assert(GdiplusStartup(&encoder, &input, NULL) == Ok);
        }
        g.nprof = 1;
        g.active = 0;
        strcpy(g.prof[0].name, "Office");
        g.prefs.split = 1;
        g.service_state = SVC_ABSENT;
        loft_routes_default(&g.routes);
        test_preferences_dpi(1);
        g.prefs.native_ui = 1;
        chrome_theme();
        test_preferences_dpi(1);
        if (encoder) GdiplusShutdown(encoder);
        DestroyWindow(g.msg);
        loft_l10n_reset();
        fonts_free();
        return 0;
    }
    if (argc == 4 && !wcscmp(argv[1], L"--reconnect"))
        return test_reconnect(_wtoi(argv[2]), argv[3]);
    assert(g.msg);
    SetWindowLongPtrW(g.msg, GWLP_USERDATA, (LONG_PTR)&unrelated);
    assert(GetWindowLongPtrW(g.msg, GWLP_USERDATA) == (LONG_PTR)&unrelated);
    assert(!chrome_win(g.msg) && !chrome_win(NULL));
    for (int i = 0; i < 3; i++) {
        menu_popup();
        HWND menu = chrome_find(WK_MENU);
        assert(menu && IsWindowVisible(menu) && chrome_win(menu)->kind == WK_MENU);
        UpdateWindow(menu);
        list_popup(menu);
        HWND list = chrome_find(WK_LIST);
        assert(list && IsWindowVisible(list) && chrome_win(list)->kind == WK_LIST);
        KillTimer(g.msg, T_FOCUS);
        SendMessageW(menu, WM_ACTIVATE, WA_INACTIVE, (LPARAM)list);
        assert(!KillTimer(g.msg, T_FOCUS));
        SendMessageW(list, WM_ACTIVATE, WA_INACTIVE, (LPARAM)g.msg);
        assert(KillTimer(g.msg, T_FOCUS));
        pop_close();
        assert(!IsWindowVisible(menu) && !IsWindowVisible(list));
        if (i == 1) {
            assert(DestroyWindow(menu));
            assert(!chrome_find(WK_MENU) && !chrome_win(menu));
        }
    }
    DestroyWindow(chrome_find(WK_LIST));
    DestroyWindow(chrome_find(WK_MENU));
    puts("Win32: popup focus, reopen and window lifetime OK");
    test_icons();
    puts("Win32: classic icons at 16/20/24/28/32 px and simulated shell recovery OK");
    test_shell();
    test_preferences_dpi(0);
    test_profiles();
    puts("Win32: DPAPI, profile rename, failed key write rollback and settings reset OK");
    test_about();
    test_service_settings();
    test_layout();
    for (int i = WK_MAIN; i < WK_COUNT; i++) if (chrome_find(i)) DestroyWindow(chrome_find(i));
    for (int i = 0; i < 3; i++) if (g.icon[i]) DestroyIcon(g.icon[i]);
    DestroyWindow(g.msg);
    loft_l10n_reset();
    fonts_free();
    puts("tray: focus, icons, recovery, clicks, profiles, rollback, defaults and scrolling OK");
    return 0;
}
