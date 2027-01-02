/* Windows client GUI: the notification-area (tray) icon and its popups.
   Loads embedded PNG icons or draws a fallback, follows the light
   or dark taskbar, sets the tooltip, and opens the flyout, menu, connection
   list and language list. */
#include "native.h"

#ifdef LOFT_UI_TEST
BOOL test_notify(DWORD op, NOTIFYICONDATAW *data);
#define Shell_NotifyIconW test_notify
#endif

/* Aero and Classic have no SystemUsesLightTheme. Use an outlined copper
   mark there so it remains legible over both glass and solid taskbars. */
enum { CLASSIC, DARK, LIGHT };
static int theme, size_px, blinking;

static int taskbar_theme(void) {
    DWORD v = 0, n = sizeof v;
    if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize",
                     L"SystemUsesLightTheme", RRF_RT_REG_DWORD, NULL, &v, &n) != ERROR_SUCCESS)
        return CLASSIC;
    return v ? LIGHT : DARK;
}

/* Pixel-hinted L and roof from docs/brand/generate.py (PIX16), with a
   contrasting window, even while offline. The AND mask uses word-aligned
   rows and matches the alpha channel for non-composited desktops. */
static int mark_pixel(int x, int y) {
    if (y < 1 || y > 12 || x < 4 || x > 14) return 0;
    if (y >= 10) return 1;
    if (x > 11 || x < 8 - y || x > 7 + y) return 0;
    return x >= 6 && x < 10 && y >= 4 && y < 8 ? 2 : 1;
}

HICON tray_classic_icon(int px, int state) {
    static const DWORD window[] = {0xff30251e, 0xffffe27a, 0xffe22f36};
    if (px < 16 || px > 32 || state < 0 || state > 2) return NULL;
    BITMAPINFO bi = {0};
    bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
    bi.bmiHeader.biWidth = px;
    bi.bmiHeader.biHeight = -px;
    bi.bmiHeader.biPlanes = 1;
    bi.bmiHeader.biBitCount = 32;
    DWORD *pixels = NULL;
    HBITMAP color = CreateDIBSection(NULL, &bi, DIB_RGB_COLORS, (void **)&pixels, NULL, 0);
    if (!color) return NULL;
    BYTE bits[32 * 4] = {0};
    int stride = (px + 15) / 16 * 2;
    for (int y = 0; y < px; y++) {
        for (int x = 0; x < px; x++) {
            /* Centre the outlined bounds within the notification slot. */
            int u = (x * 16 + 8) / px + 1, v = (y * 16 + 8) / px - 1;
            int k = mark_pixel(u, v);
            DWORD c = 0;
            if (k == 2) c = window[state];
            else if (k) c = 0xffd88b45;
            else if (mark_pixel(u-1,v) || mark_pixel(u+1,v) ||
                     mark_pixel(u,v-1) || mark_pixel(u,v+1)) c = 0xff37251a;
            else bits[y * stride + x / 8] |= (BYTE)(0x80 >> (x % 8));
            pixels[y * px + x] = c;
        }
    }
    HBITMAP mask = CreateBitmap(px, px, 1, 1, bits);
    ICONINFO ii = {TRUE, 0, 0, mask, color};
    HICON icon = mask ? CreateIconIndirect(&ii) : NULL;
    if (mask) DeleteObject(mask);
    DeleteObject(color);
    return icon;
}

/* icon_px picks the tray icon size for the screen DPI (16 px at 100%). */
static int icon_px(void) {
    int dpi = dpi_window(FindWindowW(L"Shell_TrayWnd", NULL));
    if (dpi >= 192) return 32;
    if (dpi >= 144) return 24;
    if (dpi >= 120) return 20;
    return 16;
}

/* Choose an exact raster for this theme, state and DPI. Each returned
   HICON is owned by the caller, just like the fallback drawn above. */
static HICON tray_resource(int px, int state) {
    static const wchar_t *const states[] = {L"OFF", L"ON", L"ERR"};
    wchar_t name[48];
    DWORD size;
    const BYTE *png;
    swprintf(name, 48, L"IDR_%ls_%ls_%d", theme == LIGHT ? L"LIGHT" : L"DARK", states[state], px);
    png = app_resource(name, &size);
    if (!png) return NULL;
    return CreateIconFromResourceEx((PBYTE)png, size, TRUE, 0x00030000, px, px, LR_DEFAULTCOLOR);
}

static void tip_set(void) {
    wchar_t label[96], name[LOFT_NAME];
    Sess *s = session_primary();
    int ph = session_phase();
    const char *key = ph == PH_ON ? "pill_on" : ph == PH_CONNECTING ? "connecting" :
                      ph == PH_ERR ? "err" : ph == PH_HELD ? "route.held" : "pop_off";
    widen(loft_t(key), label, 96);
    name[0] = 0;
    if (s && s->profile >= 0 && s->profile < g.nprof && ph != PH_HELD) {
        const LoftProfile *p = &g.prof[s->profile];
        widen(*s->running_name ? s->running_name : (p->name[0] ? p->name : p->id), name, LOFT_NAME);
    }
    wchar_t line[256];
    swprintf(line, 256, L"Loft \x2014 %ls%ls%ls", label, name[0] ? L" " : L"", name);
    lstrcpynW(g.nid.szTip, line, 128);
}

/* icon_which picks the icon for the current state: on, off, or error/held.
   While connecting it alternates between on and off (g.blink), so the icon
   blinks. */
static int icon_which(void) {
    int ph = session_phase();
    if (ph == PH_ON) return 1;
    if (ph == PH_CONNECTING) return g.blink ? 1 : 0;
    if (ph == PH_ERR || ph == PH_HELD) return 2;
    return 0;
}

static void icons_load(void) {
    size_px = icon_px();
    theme = taskbar_theme();
    for (int i = 0; i < 3; i++) {
        HICON next = theme == CLASSIC ? NULL : tray_resource(size_px, i);
        if (!next) next = tray_classic_icon(size_px, i);
        if (next) {
            if (g.icon[i]) DestroyIcon(g.icon[i]);
            g.icon[i] = next;
        }
    }
}

static void tray_retry(void) {
    g.tray_on = 0;
    KillTimer(g.msg, T_BLINK);
    blinking = 0;
    if (!g.quit) SetTimer(g.msg, T_TRAY, 2000, NULL);
}

void tray_restore(void) {
    if (g.quit) return;
    KillTimer(g.msg, T_TRAY);
    memset(&g.nid, 0, sizeof g.nid);
    g.nid.cbSize = NOTIFYICONDATAW_V3_SIZE;
    g.nid.hWnd = g.msg;
    g.nid.uID = 1;
    g.nid.uFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP;
    g.nid.uCallbackMessage = WM_LOFT_TRAY;
    g.nid.hIcon = g.icon[icon_which()];
    tip_set();
    /* A failed modify may leave the original registration intact. */
    if (!Shell_NotifyIconW(NIM_ADD, &g.nid) && !Shell_NotifyIconW(NIM_MODIFY, &g.nid)) {
        tray_retry();
        return;
    }
    g.tray_on = 1;
    g.nid.uVersion = NOTIFYICON_VERSION;
    Shell_NotifyIconW(NIM_SETVERSION, &g.nid);
    tray_update();
}

void tray_init(void) {
    g.taskbar_created = RegisterWindowMessageW(L"TaskbarCreated");
    icons_load();
    tray_restore();
}

void tray_update(void) {
    if (!g.tray_on || g.quit) return;
    int connecting = session_phase() == PH_CONNECTING;
    if (connecting != blinking) {
        blinking = connecting;
        g.blink = 0;
        if (connecting) SetTimer(g.msg, T_BLINK, 450, NULL);
        else KillTimer(g.msg, T_BLINK);
    }
    HICON icon = g.icon[icon_which()];
    wchar_t before[128];
    lstrcpynW(before, g.nid.szTip, 128);
    tip_set();
    if (icon == g.nid.hIcon && !wcscmp(before, g.nid.szTip)) return;
    g.nid.uFlags = NIF_ICON | NIF_TIP;
    g.nid.hIcon = icon;
    if (!Shell_NotifyIconW(NIM_MODIFY, &g.nid)) tray_retry();
}

void tray_theme(void) {
    if (taskbar_theme() == theme && size_px == icon_px()) return;
    icons_load();
    g.nid.hIcon = NULL;
    tray_update();
}

void tray_remove(void) {
    KillTimer(g.msg, T_TRAY);
    KillTimer(g.msg, T_BLINK);
    if (g.tray_on) Shell_NotifyIconW(NIM_DELETE, &g.nid);
    g.tray_on = 0;
}

/* pop_kind reports whether a window kind is a popup: the tray flyout, the
   connection list, the tray menu or the language list. */
int pop_kind(int kind) {
    return kind == WK_FLY || kind == WK_LIST || kind == WK_MENU || kind == WK_LANG;
}

/* pop_close hides every popup and stops the focus-watch timer. */
void pop_close(void) {
    int i;
    int kinds[4] = {WK_FLY, WK_LIST, WK_MENU, WK_LANG};
    for (i = 0; i < 4; i++) {
        HWND h = chrome_find(kinds[i]);
        if (h) ShowWindow(h, SW_HIDE);
    }
    if (g.msg) KillTimer(g.msg, T_FOCUS);
}

/* fly_close hides the flyout and the connection list opened from it. */
void fly_close(void) {
    HWND h = chrome_find(WK_FLY);
    HWND list = chrome_find(WK_LIST);
    if (h) ShowWindow(h, SW_HIDE);
    if (list) ShowWindow(list, SW_HIDE);
}

/* show_pop shows a popup, brings it to the front, and starts the focus-watch
   timer that closes popups once focus moves elsewhere. */
static void show_pop(HWND h) {
    if (!h) return;
    ShowWindow(h, SW_SHOW);
    SetForegroundWindow(h);
    if (g.msg) SetTimer(g.msg, T_FOCUS, 250, NULL);
}

/* Reposition a popup on its own monitor, including monitors with negative
   coordinates. Clamp both axes after choosing which side has more room. */
void popup_place(Win *w, int width, int height) {
    if (w->kind == WK_FLY) {
        place_fly(w->hwnd, width, height);
        return;
    }
    RECT anchor, work;
    if (!w->anchor || !GetWindowRect(w->anchor, &anchor)) {
        POINT p = {w->menu_x, w->menu_y};
        SetRect(&anchor, p.x, p.y, p.x + 1, p.y + 1);
    }
    if (w->kind == WK_LANG) {
        Win *owner = chrome_win(w->anchor);
        for (int i = 0; owner && i < owner->nchoices; i++) {
            if (owner->choices[i].id != w->extra[0]) continue;
            anchor = owner->choices[i].rect;
            MapWindowPoints(w->anchor, NULL, (POINT *)&anchor, 2);
            break;
        }
    }
    chrome_work(MonitorFromRect(&anchor, MONITOR_DEFAULTTONEAREST), &work);
    width = min(width, work.right - work.left);
    height = min(height, work.bottom - work.top);
    int x = anchor.left, y = anchor.top;
    /* A partial set of language packs makes the second page shorter.
       Keep the top left corner even when the menu opened above the tray. */
    if (w->kind == WK_MENU && w->showing_languages && GetWindowRect(w->hwnd, &anchor)) {
        x = anchor.left;
        y = anchor.top;
    } else if (w->kind == WK_LIST) {
        x = anchor.left - width - 4;
        if (x < work.left) x = anchor.right + 4;
    } else if (w->kind == WK_LANG) {
        x = anchor.right - width;
        y = anchor.bottom + sc(4);
        if (y + height > work.bottom && anchor.top - work.top > work.bottom - anchor.bottom)
            y = anchor.top - height - sc(4);
    } else if (y + height > work.bottom) y -= height;
    x = max(work.left, min(x, work.right - width));
    y = max(work.top, min(y, work.bottom - height));
    SetWindowPos(w->hwnd, HWND_TOPMOST, x, y, width, height, SWP_NOACTIVATE);
}

static void popup(int kind, int width, HWND anchor, int choice) {
    HWND h = chrome_open(kind, sc(width), 0);
    Win *w = chrome_win(h);
    if (!w) return;
    w->anchor = anchor;
    if (kind == WK_LANG) w->extra[0] = choice;
    if (kind == WK_MENU) {
        POINT pt = {0};
        GetCursorPos(&pt);
        w->menu_x = pt.x;
        w->menu_y = pt.y;
        w->showing_languages = w->menu_scroll = 0;
    }
    w->pressed = w->dragging = 0;
    w->scroll = w->wheel = w->focus = w->hot = 0;
    chrome_fit(w);
    show_pop(h);
    InvalidateRect(h, NULL, FALSE);
}

void fly_toggle(void) {
    int visible = IsWindowVisible(chrome_find(WK_FLY));
    pop_close();
    if (!visible) popup(WK_FLY, 340, NULL, 0);
}

/* TrackPopupMenuEx pumps messages. Revalidate the profile and connection
   before executing an action whose meaning could have changed meanwhile. */
void native_popup(HWND anchor, int profiles) {
    static int tracking;
    HWND owner = anchor ? anchor : g.msg;
    if (tracking || !owner) return;
    HMENU menu = native_menu(profiles);
    if (!menu) return;
    tracking = 1;
    Win *context = &g.wins[WK_MENU];
    context->kind = WK_MENU;
    chrome_same_target(context, ID_CONNECT, 1);
    struct { char profile[LOFT_ID]; uint32_t attempt; int phase; } before[LOFT_PROFILES];
    int count = g.nprof;
    for (int i = 0; i < count; i++) {
        Sess *s = session_for(i);
        loft_strlcpy(before[i].profile, sizeof before[i].profile, g.prof[i].id);
        before[i].attempt = s ? s->id : 0;
        before[i].phase = s ? s->phase : PH_OFF;
    }
    POINT pt = {0};
    HWND button = anchor ? GetDlgItem(anchor, ID_CONN_ROW) : NULL;
    if (button) {
        RECT r;
        GetWindowRect(button, &r);
        pt.x = r.left;
        pt.y = r.bottom;
    } else GetCursorPos(&pt);
    SetForegroundWindow(owner);
    int command = TrackPopupMenuEx(menu, TPM_RETURNCMD | TPM_RIGHTBUTTON | TPM_NONOTIFY,
                                   pt.x, pt.y, owner, NULL);
    PostMessageW(owner, WM_NULL, 0, 0);
    DestroyMenu(menu);
    tracking = 0;
    if (!command || g.quit || !g.prefs.native_ui) return;
    if (command == ID_CONNECT && !chrome_same_target(context, ID_CONNECT, 0)) return;
    int index = command >= ID_EDIT_ROW ? command - ID_EDIT_ROW :
                command >= ID_RUN ? command - ID_RUN :
                command >= ID_PROF && command < ID_PROF + LOFT_PROFILES ? command - ID_PROF : -1;
    if (index >= 0) {
        if (index >= count || index >= g.nprof || strcmp(before[index].profile, g.prof[index].id)) return;
        Sess *s = session_for(index);
        if (command == ID_RUN + index && (before[index].attempt != (s ? s->id : 0) ||
            before[index].phase != (s ? s->phase : PH_OFF))) return;
    }
    ui_command(owner, context, command);
}

void menu_popup(void) {
    pop_close();
    if (g.prefs.native_ui) native_popup(NULL, 0);
    else popup(WK_MENU, 300, NULL, 0);
}

void menu_languages(Win *menu, int show) {
    if (menu->kind != WK_MENU || menu->showing_languages == show) return;
    if (show) menu->menu_scroll = menu->scroll;
    menu->showing_languages = show;
    menu->scroll = show ? 0 : menu->menu_scroll;
    menu->wheel = menu->hot = menu->pressed = menu->dragging = 0;
    if (GetCapture() == menu->hwnd) ReleaseCapture();
    menu->focus = menu->focus ? (show ? ID_MENU_BACK : ID_LANG) : 0;
    chrome_fit(menu);
    InvalidateRect(menu->hwnd, NULL, FALSE);
}

void list_popup(HWND anchor) {
    if (g.prefs.native_ui) native_popup(anchor, 1);
    else popup(WK_LIST, 380, anchor, 0);
}
void choice_popup(HWND anchor, int id) {
    if (g.prefs.native_ui) {
        HWND page = GetDlgItem(anchor, NATIVE_PAGE);
        HWND combo = GetDlgItem(page ? page : anchor, id);
        if (combo) ComboBox_ShowDropdown(combo, TRUE);
    } else popup(WK_LANG, id == ID_DOCK ? 220 : 190, anchor, id);
}
