/* Windows client GUI: the notification-area (tray) icon and its popups.
   Loads embedded PNG icons or draws a fallback, follows the light
   or dark taskbar, sets the tooltip, and opens the flyout, menu, connection
   list and language list. */
#include "common.h"

/* Light taskbar (Windows 10+): ink body. Dark taskbar and Windows 7: snow body. */
static int light;

/* taskbar_light reads the Windows 10+ "SystemUsesLightTheme" setting.
   Missing (Windows 7) counts as a dark taskbar. */
static int taskbar_light(void) {
    DWORD v = 0, n = sizeof v;
    if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize",
                     L"SystemUsesLightTheme", RRF_RT_REG_DWORD, NULL, &v, &n) != ERROR_SUCCESS)
        return 0;
    return v != 0;
}

/* icon_dib draws the fallback tray icon in code when the PNGs are missing:
   the Loft sign (a block with a window) px pixels square, with a transparent
   margin. The body colour follows the taskbar (dark sign on a light taskbar);
   the window is plain for state 0, lamp yellow for 1 (connected) and red for
   2 (error). */
static HICON icon_dib(int px, int state) {
    BITMAPINFO bi;
    HDC dc, mem;
    HBITMAP color;
    HBITMAP mask;
    DWORD *pix;
    unsigned char *mbit;
    ICONINFO ii;
    HICON ic = NULL;
    int x, y, s = px;
    int br = light ? 0x1A : 0xF3, bg = light ? 0x17 : 0xED, bb = light ? 0x14 : 0xE4;
    int lr = br, lg = bg, lb = bb;
    if (s < 16) s = 16;
    if (state == 1) {
        lr = 0xE8;
        lg = 0xB8;
        lb = 0x4A;
    } else if (state == 2) {
        lr = 0xE2;
        lg = 0x4B;
        lb = 0x4B;
    }
    memset(&bi, 0, sizeof bi);
    bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
    bi.bmiHeader.biWidth = s;
    bi.bmiHeader.biHeight = -s;
    bi.bmiHeader.biPlanes = 1;
    bi.bmiHeader.biBitCount = 32;
    bi.bmiHeader.biCompression = BI_RGB;
    dc = GetDC(NULL);
    mem = CreateCompatibleDC(dc);
    color = CreateDIBSection(mem, &bi, DIB_RGB_COLORS, (void **)&pix, NULL, 0);
    if (!color || !pix) {
        if (color) DeleteObject(color);
        DeleteDC(mem);
        ReleaseDC(NULL, dc);
        return NULL;
    }
    for (y = 0; y < s; y++) {
        for (x = 0; x < s; x++) {
            int m = s / 8;
            int body, lamp, r = 0, g = 0, b = 0, a = 0;
            int x0, y0, x1, y1;
            if (m < 1) m = 1;
            body = x >= m && y >= m && x < s - m && y < s - m;
            x0 = s * 3 / 8;
            y0 = s * 5 / 16;
            x1 = x0 + s / 4;
            y1 = y0 + s / 5;
            if (x1 <= x0) x1 = x0 + 2;
            if (y1 <= y0) y1 = y0 + 2;
            lamp = x >= x0 && x < x1 && y >= y0 && y < y1;
            if (lamp) {
                r = lr;
                g = lg;
                b = lb;
                a = 255;
            } else if (body) {
                r = br;
                g = bg;
                b = bb;
                a = 255;
            }
            pix[y * s + x] = ((DWORD)a << 24) | ((DWORD)r << 16) | ((DWORD)g << 8) | (DWORD)b;
        }
    }
    mbit = (unsigned char *)calloc((size_t)((s * s + 7) / 8), 1);
    mask = CreateBitmap(s, s, 1, 1, mbit);
    free(mbit);
    memset(&ii, 0, sizeof ii);
    ii.fIcon = TRUE;
    ii.hbmColor = color;
    ii.hbmMask = mask;
    ic = CreateIconIndirect(&ii);
    DeleteObject(color);
    if (mask) DeleteObject(mask);
    DeleteDC(mem);
    ReleaseDC(NULL, dc);
    return ic;
}

/* icon_px picks the tray icon size for the screen DPI (16 px at 100%). */
static int icon_px(void) {
    if (g.dpi >= 192) return 32;
    if (g.dpi >= 144) return 24;
    if (g.dpi >= 120) return 20;
    return 16;
}

/* Choose an exact raster for this theme, state and DPI. Each returned
   HICON is owned by the caller, just like the fallback drawn above. */
static HICON tray_resource(int px, int state) {
    static const wchar_t *const states[] = {L"OFF", L"ON", L"ERR"};
    wchar_t name[48];
    DWORD size;
    const BYTE *png;
    swprintf(name, 48, L"IDR_%ls_%ls_%d", light ? L"LIGHT" : L"DARK", states[state], px);
    png = app_resource(name, &size);
    if (!png) return NULL;
    return CreateIconFromResourceEx((PBYTE)png, size, TRUE, 0x00030000, px, px, LR_DEFAULTCOLOR);
}

/* tip_set writes the tray tooltip in the UI language: "Loft - Connected
   <profile name>" or "Loft - No active connections". */
static void tip_set(void) {
    wchar_t line[128], a[80], name[80];
    Sess *s = session_primary();
    const wchar_t *pfx = L"Loft \x2014 ";
    int i = 0, j = 0;
    name[0] = 0;
    if (s && s->phase == PH_ON && s->profile >= 0 && s->profile < g.nprof) {
        widen(loft_t("pill_on"), a, 80);
        widen(g.prof[s->profile].name[0] ? g.prof[s->profile].name : g.prof[s->profile].id, name, 80);
    } else {
        widen(loft_t("pop_off"), a, 80);
    }
    while (pfx[j] && i < 120) line[i++] = pfx[j++];
    j = 0;
    while (a[j] && i < 120) line[i++] = a[j++];
    if (name[0]) {
        if (i < 126) line[i++] = L' ';
        j = 0;
        while (name[j] && i < 127) line[i++] = name[j++];
    }
    line[i] = 0;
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

/* icons_load (re)loads the three tray icons (off, on, error) for the current
   DPI and taskbar colour, from resources or drawn by icon_dib. */
static void icons_load(void) {
    int i, px = icon_px();
    light = taskbar_light();
    for (i = 0; i < 3; i++) {
        if (g.icon[i]) DestroyIcon(g.icon[i]);
        g.icon[i] = tray_resource(px, i);
        if (!g.icon[i]) g.icon[i] = icon_dib(px, i);
    }
}

/* tray_init adds the icon to the notification area. Clicks arrive at the
   hidden message window as WM_LOFT_TRAY. A failed add leaves tray_on 0, and
   the other tray calls then do nothing. */
void tray_init(void) {
    icons_load();
    memset(&g.nid, 0, sizeof g.nid);
    g.nid.cbSize = NOTIFYICONDATAW_V3_SIZE;
    g.nid.hWnd = g.msg;
    g.nid.uID = 1;
    g.nid.uFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP;
    g.nid.uCallbackMessage = WM_LOFT_TRAY;
    g.nid.hIcon = g.icon[0] ? g.icon[0] : g.icon[1];
    tip_set();
    g.tray_on = Shell_NotifyIconW(NIM_ADD, &g.nid) ? 1 : 0;
    if (g.tray_on) {
        g.nid.uVersion = NOTIFYICON_VERSION;
        Shell_NotifyIconW(NIM_SETVERSION, &g.nid);
    }
}

/* tray_update refreshes icon and tooltip after a state change, and runs the
   blink timer only while a session is connecting. */
void tray_update(void) {
    if (!g.tray_on) return;
    g.nid.cbSize = NOTIFYICONDATAW_V3_SIZE;
    g.nid.uFlags = NIF_ICON | NIF_TIP;
    g.nid.hIcon = g.icon[icon_which()];
    if (!g.nid.hIcon) g.nid.hIcon = g.icon[0];
    tip_set();
    Shell_NotifyIconW(NIM_MODIFY, &g.nid);
    if (session_phase() == PH_CONNECTING) SetTimer(g.msg, T_BLINK, 450, NULL);
    else KillTimer(g.msg, T_BLINK);
}

/* The taskbar switched between light and dark: swap the icon set. */
void tray_theme(void) {
    if (taskbar_light() == light) return;
    icons_load();
    tray_update();
}

/* tray_remove deletes the tray icon on exit. */
void tray_remove(void) {
    if (!g.tray_on) return;
    g.nid.cbSize = NOTIFYICONDATAW_V3_SIZE;
    g.nid.uFlags = 0;
    Shell_NotifyIconW(NIM_DELETE, &g.nid);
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

/* fly_toggle opens the flyout (the small status panel shown by a left click
   on the tray icon) next to the icon, or closes it if it is open. */
void fly_toggle(void) {
    HWND h = chrome_find(WK_FLY);
    int w = sc(300), hh;
    if (h && IsWindowVisible(h)) {
        pop_close();
        return;
    }
    pop_close();
    if (!h) h = chrome_open(WK_FLY, w, 0);
    if (!h) return;
    hh = ui_measure(chrome_win(h), w);
    if (hh < sc(80)) hh = sc(80);
    place_fly(h, w, hh);
    show_pop(h);
}

/* menu_popup opens the tray menu (right click) at the mouse pointer, kept
   inside the work area. */
void menu_popup(void) {
    HWND h;
    POINT pt;
    MONITORINFO mi;
    RECT work = {0, 0, GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN)};
    int w = sc(260), hh;
    pop_close();
    h = chrome_find(WK_MENU);
    if (!h) h = chrome_open(WK_MENU, w, 0);
    if (!h) return;
    hh = ui_measure(chrome_win(h), w);
    if (!GetCursorPos(&pt)) {
        place_fly(h, w, hh);
        show_pop(h);
        return;
    }
    mi.cbSize = sizeof mi;
    if (GetMonitorInfoW(MonitorFromPoint(pt, MONITOR_DEFAULTTONEAREST), &mi)) work = mi.rcWork;
    else SystemParametersInfoW(SPI_GETWORKAREA, 0, &work, 0);
    if (pt.x + w > work.right) pt.x = work.right - w;
    if (pt.y + hh > work.bottom) pt.y = min(pt.y, work.bottom) - hh;
    if (pt.y < work.top) pt.y = work.top;
    if (pt.x < work.left) pt.x = work.left;
    SetWindowPos(h, HWND_TOPMOST, pt.x, pt.y, w, hh, SWP_NOACTIVATE);
    show_pop(h);
}

/* list_popup opens the connection list beside anchor (by default the flyout,
   else the menu): to its left, or to its right when there is no room. */
void list_popup(HWND anchor) {
    HWND h;
    RECT fr, work;
    int w = sc(240), hh, x, y;
    if (!anchor) anchor = chrome_find(WK_FLY);
    if (!anchor) anchor = chrome_find(WK_MENU);
    h = chrome_find(WK_LIST);
    if (!h) h = chrome_open(WK_LIST, w, 0);
    if (!h) return;
    hh = ui_measure(chrome_win(h), w);
    if (anchor) GetWindowRect(anchor, &fr);
    else fr.left = fr.right = fr.top = 80;
    SystemParametersInfoW(SPI_GETWORKAREA, 0, &work, 0);
    x = fr.left - w - 4;
    y = fr.top;
    if (x < work.left) x = fr.right + 4;
    if (y + hh > work.bottom) y = work.bottom - hh;
    if (y < work.top) y = work.top;
    SetWindowPos(h, HWND_TOPMOST, x, y, w, hh, SWP_NOACTIVATE);
    show_pop(h);
}

/* lang_popup opens the language list below anchor (or the mouse pointer),
   above it when there is no room below. */
void lang_popup(HWND anchor) {
    HWND h;
    RECT fr, work;
    int w = sc(180), hh, x, y;
    h = chrome_find(WK_LANG);
    if (!h) h = chrome_open(WK_LANG, w, 0);
    if (!h) return;
    hh = ui_measure(chrome_win(h), w);
    if (anchor) GetWindowRect(anchor, &fr);
    else {
        POINT pt;
        GetCursorPos(&pt);
        fr.left = fr.right = pt.x;
        fr.top = fr.bottom = pt.y;
    }
    SystemParametersInfoW(SPI_GETWORKAREA, 0, &work, 0);
    x = fr.left;
    y = fr.bottom + 4;
    if (y + hh > work.bottom) y = fr.top - hh - 4;
    if (x + w > work.right) x = work.right - w;
    if (x < work.left) x = work.left;
    if (y < work.top) y = work.top;
    SetWindowPos(h, HWND_TOPMOST, x, y, w, hh, SWP_NOACTIVATE);
    show_pop(h);
}
