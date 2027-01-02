/* Windows client GUI: Loft and system windows (main window, flyout,
   popups, settings and so on). Registers the window class, places windows,
   handles painting, hit tests and the custom close button, and hands layout
   and clicks to ui.c. Drawing primitives live in draw.c. */
#include "native.h"

/* hot_hw/hot_on remember which window has the mouse over its close button,
   so it is drawn highlighted. cls_ok says the window class is registered. */
static HWND hot_hw;
static int hot_on;
static int cls_ok;

/* chrome_close_hot reports whether hwnd's close button is under the mouse. */
int chrome_close_hot(HWND hwnd) { return hot_hw == hwnd && hot_on; }

/* chrome_set_close_hot records the window whose close button is highlighted. */
void chrome_set_close_hot(HWND hwnd, int on) {
    hot_hw = hwnd;
    hot_on = on;
}

/* WM_ACTIVATE and GetForegroundWindow can name Explorer or another app.
   Only handles registered by our window procedure have a Win record. */
Win *chrome_win(HWND hwnd) {
    if (!hwnd) return NULL;
    for (int kind = WK_MAIN; kind < WK_COUNT; kind++)
        if (g.wins[kind].hwnd == hwnd) return &g.wins[kind];
    return NULL;
}

/* is_pop reports whether a window kind is a popup (flyout, menus, lists):
   no title bar, closes when it loses focus. */
static int is_pop(int kind) { return pop_kind(kind); }

/* round_hwnd clips the window to a rounded rectangle (16 px corners at 96 DPI). */
static void round_hwnd(HWND hwnd) {
    RECT rc;
    if (g.prefs.native_ui) { SetWindowRgn(hwnd, NULL, TRUE); return; }
    int rad = sc(16);
    GetWindowRect(hwnd, &rc);
    HRGN region = CreateRoundRectRgn(0, 0, (rc.right - rc.left) + 1, (rc.bottom - rc.top) + 1, rad, rad);
    if (region && !SetWindowRgn(hwnd, region, TRUE)) DeleteObject(region);
}

static void free_buffer(Win *w);

/* Keep handles, input buffers and selection intact across a style switch. */
void chrome_theme(void) {
    draw_init();
    int previous = g.dpi;
    pop_close();
    for (int kind = WK_MAIN; kind < WK_COUNT; kind++) {
        Win *w = &g.wins[kind];
        if (!w->hwnd) continue;
        dpi_select(w->dpi);
        draw_stop_motion(w);
        if (kind == WK_MENU || kind == WK_LIST || kind == WK_LANG) {
            if (g.prefs.native_ui) free_buffer(w);
            continue;
        }
        w->fitting = 1;
        if (IsZoomed(w->hwnd)) ShowWindow(w->hwnd, SW_RESTORE);
        if (GetCapture() == w->hwnd) ReleaseCapture();
        if (g.prefs.native_ui) {
            free_buffer(w);
            native_attach(w);
            SetWindowRgn(w->hwnd, NULL, FALSE);
        } else {
            native_detach(w);
            SetWindowTextW(w->hwnd, L"Loft");
        }
        w->scroll = w->wheel = w->focus = w->limit = 0;
        LONG_PTR state = GetWindowLongPtrW(w->hwnd, GWL_STYLE) & (WS_VISIBLE | WS_DISABLED | WS_MINIMIZE);
        DWORD style = g.prefs.native_ui ? native_style(kind) : WS_POPUP | WS_CLIPCHILDREN | WS_CLIPSIBLINGS;
        SetWindowLongPtrW(w->hwnd, GWL_STYLE, state | style);
        SetWindowPos(w->hwnd, NULL, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER |
                     SWP_NOACTIVATE | SWP_FRAMECHANGED);
        if (kind == WK_JOURNAL) journal_theme(w);
        w->fitting = 0;
        if (IsWindowVisible(w->hwnd)) chrome_fit(w);
        if (!IsIconic(w->hwnd)) round_hwnd(w->hwnd);
        RedrawWindow(w->hwnd, NULL, NULL, RDW_INVALIDATE | RDW_ALLCHILDREN | RDW_FRAME);
    }
    dpi_select(previous);
}

void chrome_work(HMONITOR monitor, RECT *work) {
#ifdef LOFT_UI_TEST
    extern RECT test_work_area;
    if (!IsRectEmpty(&test_work_area)) { *work = test_work_area; return; }
#endif
    MONITORINFO mi = {0};
    mi.cbSize = sizeof mi;
    if (GetMonitorInfoW(monitor, &mi)) *work = mi.rcWork;
    else if (!SystemParametersInfoW(SPI_GETWORKAREA, 0, work, 0))
        SetRect(work, 0, 0, GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN));
}

/* Layout is measured at the window's DPI. Cap the viewport, never the data. */
void chrome_fit(Win *w) {
    if (!w || !w->hwnd || w->fitting || IsIconic(w->hwnd)) return;
    w->fitting = 1;
    int prev = g.dpi;
    RECT rect, work;
    GetWindowRect(w->hwnd, &rect);
    HMONITOR mon = MonitorFromWindow(w->anchor ? w->anchor : w->hwnd, MONITOR_DEFAULTTONEAREST);
    if (w->kind == WK_MENU) {
        POINT p = {w->menu_x, w->menu_y};
        mon = MonitorFromPoint(p, MONITOR_DEFAULTTONEAREST);
    } else if (w->kind == WK_FLY) {
        HWND taskbar = FindWindowW(L"Shell_TrayWnd", NULL);
        mon = MonitorFromWindow(taskbar, MONITOR_DEFAULTTOPRIMARY);
    }
    chrome_work(mon, &work);
    dpi_select(w->dpi);
    if (w->native) {
        native_fit(w, work);
        dpi_select(prev);
        w->fitting = 0;
        return;
    }
    int width = min(sc(w->width), work.right - work.left - 8);
    int available = work.bottom - work.top - 8;
    int full = w->kind == WK_JOURNAL ? sc(w->height) : ui_fit_height(w, width, available);
    int desired = full;
    if (!is_pop(w->kind)) {
        if (w->kind == WK_MAIN) desired = max(sc(256), min(full, sc(720)));
        else if (w->kind == WK_ROUTES) desired = max(sc(380), min(full, sc(700)));
        else if (w->kind == WK_SET || w->kind == WK_EDIT || w->kind == WK_FIRST)
            desired = max(sc(256), full);
        else desired = max(sc(w->height), full);
    }
    int height = min(desired, available);
    w->limit = w->kind == WK_JOURNAL ? 0 : max(0, full - height);
    w->scroll = min(w->scroll, w->limit);
    if (is_pop(w->kind)) {
        popup_place(w, width, height);
    } else {
        int x = max(work.left, min(rect.left, work.right - width));
        int y = max(work.top, min(rect.top, work.bottom - height));
        if (rect.left != x || rect.top != y || rect.right - x != width || rect.bottom - y != height)
            SetWindowPos(w->hwnd, NULL, x, y, width, height, SWP_NOZORDER | SWP_NOACTIVATE);
    }
    dpi_select(prev);
    w->fitting = 0;
}

static void refresh_window(int kind) {
    Win *w = &g.wins[kind];
    if (!w->hwnd || !IsWindowVisible(w->hwnd) || IsIconic(w->hwnd)) return;
    chrome_fit(w);
    InvalidateRect(w->hwnd, NULL, FALSE);
}

/* Pure counter updates do not change layout, menus or shell state. */
void redraw_rates(void) {
    for (int kind = WK_MAIN; kind <= WK_FLY; kind++) {
        HWND h = chrome_find(kind);
        if (!h || !IsWindowVisible(h) || IsIconic(h)) continue;
        if (g.wins[kind].native) native_sync(&g.wins[kind]);
        else InvalidateRect(h, NULL, FALSE);
    }
}

void redraw_status(void) {
    refresh_window(WK_MAIN);
    refresh_window(WK_FLY);
    refresh_window(WK_LIST);
    refresh_window(WK_MENU);
    if (g.wins[WK_SET].tab == 1) refresh_window(WK_SET);
}

void redraw_all(void) {
    for (int i = WK_MAIN; i < WK_COUNT; i++) refresh_window(i);
}

void chrome_scroll(Win *w, int delta) {
    int pos = max(0, min(w->limit, w->scroll + delta));
    if (pos == w->scroll) return;
    w->scroll = pos;
    w->hot = 0;
    if (w->native) {
        SetScrollPos(w->hwnd, SB_VERT, pos, TRUE);
        native_sync(w);
    }
    InvalidateRect(w->hwnd, NULL, FALSE);
}

static void scroll_to(Win *w, int y) {
    int track = max(1, w->bottom - w->top);
    int thumb = max(sc(16), MulDiv(track, track, track + w->limit));
    int pos = MulDiv(y - w->top - thumb / 2, w->limit, max(1, track - thumb));
    chrome_scroll(w, pos - w->scroll);
}

static int popup_key(Win *w, int key) {
    if (!w || !is_pop(w->kind)) return 0;
    if (w->kind == WK_MENU && w->showing_languages && (key == VK_LEFT || key == VK_ESCAPE))
        menu_languages(w, 0);
    else if (w->kind == WK_MENU && key == VK_RIGHT && w->focus == ID_LANG)
        menu_languages(w, 1);
    else if (key == VK_ESCAPE) pop_close();
    else return 0;
    return 1;
}

/* Follow visual order, including native edit children. Keep text editing
   keys native and bring a scrolled target into view before giving it focus. */
int chrome_key(MSG *msg) {
    if (msg->message != WM_KEYDOWN) return 0;
    Win *w = chrome_win(msg->hwnd);
    int child = !w;
    if (child) w = chrome_win(GetAncestor(msg->hwnd, GA_ROOT));
    if (!w) return 0;
    if (w->native) return native_key(w, msg);
    int key = (int)msg->wParam;
    if (popup_key(w, key)) return 1;
    if (w->kind == WK_JOURNAL && key == VK_ESCAPE) { chrome_hide(w->hwnd); return 1; }
    if (child && key != VK_TAB) return 0;
    if (key == VK_PRIOR || key == VK_NEXT) {
        if (w->kind == WK_JOURNAL)
            SendMessageW(w->ed[0], EM_SCROLL, key == VK_NEXT ? SB_PAGEDOWN : SB_PAGEUP, 0);
        else {
            int page = w->bottom - w->top;
            if (w->kind == WK_SET) {
                /* Overlap by one row so a clipped preference is visible on the next page. */
                int row = 0;
                for (int i = 0; i < w->nitems; ++i)
                    if (!w->items[i].fixed) row = max(row, w->items[i].h);
                page = max(page / 2, page - row);
            }
            chrome_scroll(w, (key == VK_NEXT ? 1 : -1) * page);
        }
        return 1;
    }
    if (key != VK_TAB && key != VK_UP && key != VK_DOWN && key != VK_LEFT &&
        key != VK_RIGHT && key != VK_RETURN && key != VK_SPACE && key != VK_HOME && key != VK_END) return 0;
    UpdateWindow(w->hwnd);
    if (!w->nitems) return 0;
    int current = child ? ID_NATIVE + GetDlgCtrlID(msg->hwnd) - 710 : w->focus;
    int i = 0, n = w->nitems;
    while (i < n && w->items[i].id != current) i++;
    if (key == VK_RETURN || key == VK_SPACE) {
        if (i < n && current < ID_NATIVE && !(msg->lParam & (1L << 30)) &&
            (w->items[i].fixed || (w->items[i].y >= w->top && w->items[i].y + w->items[i].h <= w->bottom)))
            ui_command(w->hwnd, w, current);
        return 1;
    }
    int back = key == VK_UP || key == VK_LEFT || (key == VK_TAB && GetKeyState(VK_SHIFT) < 0);
    if (key == VK_HOME) i = 0;
    else if (key == VK_END) i = n - 1;
    else if (i == n) i = back ? n - 1 : 0;
    else i = (i + (back ? n - 1 : 1)) % n;
    int id = w->items[i].id;
    if (!w->items[i].fixed) {
        int y = w->items[i].y, h = w->items[i].h;
        if (y < w->top) chrome_scroll(w, y - w->top);
        else if (y + h > w->bottom) chrome_scroll(w, y + h - w->bottom);
    }
    w->focus = id;
    InvalidateRect(w->hwnd, NULL, FALSE);
    UpdateWindow(w->hwnd);
    SetFocus(id >= ID_NATIVE ? w->ed[id - ID_NATIVE] : w->hwnd);
    return 1;
}

/* place_center sizes hwnd to w x h and centres it in the primary work area. */
void place_center(HWND hwnd, int w, int h) {
    RECT work;
    int x, y;
    SystemParametersInfoW(SPI_GETWORKAREA, 0, &work, 0);
    x = work.left + ((work.right - work.left) - w) / 2;
    y = work.top + ((work.bottom - work.top) - h) / 2;
    SetWindowPos(hwnd, HWND_TOP, x, y, w, h, SWP_NOACTIVATE);
}

/* place_fly puts a popup next to the tray icon. It finds which screen edge the
   taskbar is on from where the icon sits (bottom by default) and opens the
   popup on the inner side of it, kept 4 px inside the work area. If Windows
   cannot report the icon position, a spot near the bottom-right corner is
   assumed. */
void place_fly(HWND hwnd, int w, int h) {
    NOTIFYICONIDENTIFIER id;
    RECT ir, work = {0, 0, GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN)};
    MONITORINFO mi;
    HMONITOR mon;
    int x, y, edge;
    memset(&id, 0, sizeof id);
    id.cbSize = sizeof id;
    id.hWnd = g.msg;
    id.uID = 1;
    if (Shell_NotifyIconGetRect(&id, &ir) != S_OK) {
        ir.left = GetSystemMetrics(SM_CXSCREEN) - 48;
        ir.right = ir.left + 24;
        ir.top = GetSystemMetrics(SM_CYSCREEN) - 48;
        ir.bottom = ir.top + 24;
    }
    mon = MonitorFromRect(&ir, MONITOR_DEFAULTTONEAREST);
    mi.cbSize = sizeof mi;
    if (GetMonitorInfoW(mon, &mi)) work = mi.rcWork;
    else SystemParametersInfoW(SPI_GETWORKAREA, 0, &work, 0);
    edge = ABE_BOTTOM;
    if (ir.bottom <= work.top + 8) edge = ABE_TOP;
    else if (ir.left <= work.left + 8 && ir.right < work.left + (work.right - work.left) / 3) edge = ABE_LEFT;
    else if (ir.right >= work.right - 8 && ir.left > work.right - (work.right - work.left) / 3) edge = ABE_RIGHT;
    x = ir.right - w;
    y = ir.top - h - 4;
    if (edge == ABE_TOP) y = ir.bottom + 4;
    else if (edge == ABE_LEFT) {
        x = ir.right + 4;
        y = ir.bottom - h;
    } else if (edge == ABE_RIGHT) {
        x = ir.left - w - 4;
        y = ir.bottom - h;
    }
    w = min(w, work.right - work.left - 8);
    h = min(h, work.bottom - work.top - 8);
    if (x < work.left + 4) x = work.left + 4;
    if (y < work.top + 4) y = work.top + 4;
    if (x + w > work.right - 4) x = work.right - w - 4;
    if (y + h > work.bottom - 4) y = work.bottom - h - 4;
    SetWindowPos(hwnd, HWND_TOPMOST, x, y, w, h, SWP_NOACTIVATE);
}

/* chrome_hide closes a window the way the close button does: it saves the
   edit fields first (ui_capture), then hides it. The window object stays so
   it reopens with its state. With taskbar mode "always" a normal window is
   minimised instead, so it stays on the taskbar. */
void chrome_hide(HWND hwnd) {
    Win *w = chrome_win(hwnd);
    if (!w) {
        ShowWindow(hwnd, SW_HIDE);
        return;
    }
    if (!ui_capture(w)) return;
    if (!is_pop(w->kind) && loft_streq(g.prefs.taskbar, "always")) {
        ShowWindow(hwnd, SW_MINIMIZE);
        return;
    }
    if (w->kind == WK_EDIT && w->ed[3]) SetWindowTextW(w->ed[3], L"");
    ShowWindow(hwnd, SW_HIDE);
}

/* chrome_taskbar applies the taskbar setting to open non-popup windows:
   "never" makes them tool windows (no taskbar button), otherwise app windows. */
void chrome_taskbar(void) {
    int i;
    int tool = loft_streq(g.prefs.taskbar, "never");
    LONG_PTR ex = tool ? (WS_EX_TOOLWINDOW) : (WS_EX_APPWINDOW);
    for (i = WK_MAIN; i < WK_COUNT; i++) {
        HWND hwnd = g.wins[i].hwnd;
        if (!hwnd || is_pop(i)) continue;
        LONG_PTR current = GetWindowLongPtrW(hwnd, GWL_EXSTYLE);
        SetWindowLongPtrW(hwnd, GWL_EXSTYLE, (current & ~(WS_EX_APPWINDOW | WS_EX_TOOLWINDOW)) | ex);
        SetWindowPos(hwnd, NULL, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE | SWP_FRAMECHANGED);
    }
}

static void free_buffer(Win *w) {
    if (!w || !w->buffer) return;
    SelectObject(w->buffer, w->original);
    DeleteObject(w->bitmap);
    DeleteDC(w->buffer);
    w->buffer = NULL;
}

static HDC back_buffer(Win *w, HDC dc, int width, int height) {
    if (!w || !width || !height) return dc;
    if (w->buffer && w->bw == width && w->bh == height) return w->buffer;
    free_buffer(w);
    HDC mem = CreateCompatibleDC(dc);
    if (!mem) return dc;
    w->bitmap = CreateCompatibleBitmap(dc, width, height);
    if (!w->bitmap) { DeleteDC(mem); return dc; }
    w->original = SelectObject(mem, w->bitmap);
    w->bw = width;
    w->bh = height;
    return w->buffer = mem;
}

/* Cancel a click if the same rectangle now represents a different action. */
int chrome_same_target(Win *w, int id, int remember) {
    Sess *s = NULL;
    if (id == ID_CONNECT || id == ID_RESET) s = session_primary();
    else if (id >= ID_SESSION && id < ID_SESSION + LOFT_SESS) s = &g.sess[id - ID_SESSION];
    else if (id >= ID_RUN && id < ID_RUN + LOFT_PROFILES) s = session_for(id - ID_RUN);
    int profile = s ? s->profile : g.active, phase = s ? s->phase : PH_OFF;
    uint32_t attempt = s ? s->id : 0;
    if (remember) {
        w->press_id = attempt;
        w->press_phase = phase;
        w->press_profile = profile;
        return 1;
    }
    return w->press_id == attempt && w->press_phase == phase && w->press_profile == profile;
}

/* Keep shared lifecycle, DPI, drop handling and commands in one procedure.
   System windows delegate their non-client area and input to Windows. */
static LRESULT handle_window(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    Win *w = chrome_win(hwnd);
    switch (msg) {
    case WM_CREATE: {
        CREATESTRUCTW *cs = (CREATESTRUCTW *)lp;
        w = (Win *)cs->lpCreateParams;
        if (!w || w->hwnd) return -1;
        w->hwnd = hwnd;
        w->dpi = dpi_window(hwnd);
        dpi_select(w->dpi);
        ui_create(hwnd, w);
        if (g.prefs.native_ui) {
            native_attach(w);
            if (!w->native) return -1;
        }
        if (w->kind == WK_MAIN || w->kind == WK_FIRST || w->kind == WK_EDIT) DragAcceptFiles(hwnd, TRUE);
        return 0;
    }
    case 0x02E0: /* WM_DPICHANGED on Windows 8.1+ */
        if (w && lp && HIWORD(wp)) {
            RECT *rc = (RECT *)lp;
            w->dpi = HIWORD(wp);
            dpi_select(w->dpi);
            HFONT font = w->kind == WK_JOURNAL ? g.f_mono : w->native ? native_font(NULL) : g.f_ui;
            for (int i = 0; i < 8; i++) if (w->ed[i])
                SendMessageW(w->ed[i], WM_SETFONT, (WPARAM)font, TRUE);
            SetWindowPos(hwnd, NULL, rc->left, rc->top, rc->right - rc->left, rc->bottom - rc->top,
                         SWP_NOZORDER | SWP_NOACTIVATE);
            PostMessageW(hwnd, WM_LOFT_SHOW, 0, 0);
        }
        return 0;
    case WM_LOFT_CHOICE:
        if (w && w->native && wp == ID_APPEARANCE) native_select(w, (int)wp, (int)lp);
        return 0;
    case WM_LOFT_SHOW:
        if (IsWindowVisible(hwnd)) chrome_fit(w);
        InvalidateRect(hwnd, NULL, FALSE);
        return 0;
    case WM_GETMINMAXINFO:
        if (w && w->native && !is_pop(w->kind)) {
            MINMAXINFO *limits = (MINMAXINFO *)lp;
            RECT work;
            chrome_work(MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST), &work);
            limits->ptMinTrackSize.x = min(sc(min(400, w->width)), work.right - work.left);
            limits->ptMinTrackSize.y = min(sc(240), work.bottom - work.top);
            return 0;
        }
        break;
    case WM_SIZING:
        if (w) native_sizing(w);
        break;
    case WM_VSCROLL:
        if (w && w->native && !lp) { native_scroll(w, LOWORD(wp)); return 0; }
        break;
    case WM_EXITSIZEMOVE:
        chrome_fit(w);
        return 0;
    case WM_SIZE:
        if (w && w->native) {
            if (wp != SIZE_MINIMIZED && !w->fitting) native_resize(w);
            break;
        }
        if (wp != SIZE_MINIMIZED) {
            round_hwnd(hwnd);
            if (w && wp == SIZE_RESTORED && !w->fitting && IsWindowVisible(hwnd))
                PostMessageW(hwnd, WM_LOFT_SHOW, 0, 0);
        }
        return 0;
    case WM_ERASEBKGND:
        if (w && w->native) {
            RECT rc;
            GetClientRect(hwnd, &rc);
            FillRect((HDC)wp, &rc, GetSysColorBrush(COLOR_BTNFACE));
        }
        return 1;
    /* Paint into a memory bitmap: background, the window's content (ui_layout
       draws and lays out in one pass), a 1 px edge, then copy to the screen. */
    case WM_PAINT: {
        PAINTSTRUCT ps;
        HDC dc, mem;
        RECT rc;
        int ww, hh;
        HBRUSH bg;
        HPEN pen;
        if (w && w->native) {
            dc = BeginPaint(hwnd, &ps);
            FillRect(dc, &ps.rcPaint, GetSysColorBrush(COLOR_BTNFACE));
            EndPaint(hwnd, &ps);
            return 0;
        }
        dc = BeginPaint(hwnd, &ps);
        GetClientRect(hwnd, &rc);
        ww = rc.right;
        hh = rc.bottom;
        mem = back_buffer(w, dc, ww, hh);
        /* Skip expensive off-clip paths during a switch animation. */
        int save = mem != dc ? SaveDC(mem) : 0;
        if (save) IntersectClipRect(mem, ps.rcPaint.left, ps.rcPaint.top, ps.rcPaint.right, ps.rcPaint.bottom);
        bg = (w && is_pop(w->kind)) ? g.br_fly : g.br_ink;
        FillRect(mem, &rc, bg ? bg : g.br_ink);
        paint_begin(hwnd, mem);
        if (w) ui_layout(hwnd, w, ww, hh);
        pen = SelectObject(mem, g.pen_edge);
        SelectObject(mem, GetStockObject(NULL_BRUSH));
        RoundRect(mem, 0, 0, ww, hh, sc(16), sc(16));
        SelectObject(mem, pen);
        if (save) RestoreDC(mem, save);
        if (mem != dc) {
            RECT paint = ps.rcPaint;
            BitBlt(dc, paint.left, paint.top, paint.right - paint.left, paint.bottom - paint.top,
                   mem, paint.left, paint.top, SRCCOPY);
        }
        EndPaint(hwnd, &ps);
        return 0;
    }
    case WM_DRAWITEM:
    case WM_MEASUREITEM:
        if (w && w->native && lp && native_combo_item(msg, lp)) return TRUE;
        break;
    case WM_CTLCOLOREDIT:
    case WM_CTLCOLORSTATIC: {
        HDC dc = (HDC)wp;
        if (w && w->native) return DefWindowProcW(hwnd, msg, wp, lp);
        SetTextColor(dc, C_SNOW);
        SetBkColor(dc, C_FIELD);
        return (LRESULT)g.br_field;
    }
    case WM_SYSCOLORCHANGE:
    case WM_THEMECHANGED:
    case WM_SETTINGCHANGE:
        if (w) {
            draw_init();
            draw_stop_motion(w);
            if (w->native) PostMessageW(hwnd, WM_LOFT_SHOW, 0, 0);
            RedrawWindow(hwnd, NULL, NULL, RDW_INVALIDATE | RDW_ALLCHILDREN);
        }
        break;
    case WM_TIMER:
        if (w && wp == T_SWITCH && w->switch_timer) {
            if (IsWindowVisible(hwnd) && !IsIconic(hwnd)) InvalidateRect(hwnd, &w->switch_dirty, FALSE);
            else draw_stop_motion(w);
            return 0;
        }
        break;
    case WM_SHOWWINDOW:
        if (w && !wp) draw_stop_motion(w);
        break;
    case WM_SETFOCUS:
    case WM_KILLFOCUS:
        InvalidateRect(hwnd, NULL, FALSE);
        break;
    case WM_MOUSEWHEEL:
        if (w && w->kind == WK_JOURNAL) { journal_wheel(w, wp); return 0; }
        if (w && w->limit) {
            w->wheel += GET_WHEEL_DELTA_WPARAM(wp);
            int steps = w->wheel / WHEEL_DELTA;
            w->wheel %= WHEEL_DELTA;
            int step = w->kind == WK_SET && !w->native ? min(sc(50), (w->bottom - w->top) / 2) : sc(72);
            chrome_scroll(w, -steps * step);
            return 0;
        }
        break;
    case WM_MOUSEMOVE: {
        if (w && w->native) break;
        int x = GET_X_LPARAM(lp);
        int y = GET_Y_LPARAM(lp);
        RECT rc;
        int ww, on;
        TRACKMOUSEEVENT ev;
        GetClientRect(hwnd, &rc);
        ww = rc.right;
        if (w && w->dragging) {
            if (w->kind == WK_JOURNAL) journal_scroll(w, y, 0);
            else scroll_to(w, y);
            return 0;
        }
        if (w) {
            int hot = draw_hover(w, x, y);
            if (w->kind == WK_JOURNAL && PtInRect(&w->journal_track, (POINT){x, y}))
                hot = HIT_JOURNAL_SCROLL;
            if (!is_pop(w->kind) && y >= 0 && y < sc(32) && x >= ww - sc(92) && x < ww)
                hot = x < ww - sc(46) ? HIT_MIN : HIT_CLOSE;
            if (hot != w->hot) { w->hot = hot; InvalidateRect(hwnd, NULL, FALSE); }
        }
        on = w && !is_pop(w->kind) && y < sc(32) && x >= ww - sc(46);
        if (on != chrome_close_hot(hwnd)) {
            chrome_set_close_hot(on ? hwnd : NULL, on);
            InvalidateRect(hwnd, NULL, FALSE);
        }
        ev.cbSize = sizeof ev;
        ev.dwFlags = TME_LEAVE;
        ev.hwndTrack = hwnd;
        ev.dwHoverTime = 0;
        TrackMouseEvent(&ev);
        return 0;
    }
    case WM_MOUSELEAVE:
        if (w && w->native) break;
        if (w && w->hot) { w->hot = 0; InvalidateRect(hwnd, NULL, FALSE); }
        if (hot_hw == hwnd) {
            hot_hw = NULL;
            hot_on = 0;
            InvalidateRect(hwnd, NULL, FALSE);
        }
        return 0;
    case WM_CAPTURECHANGED:
    case WM_CANCELMODE:
        if (w && w->native) break;
        if (w && (w->pressed || w->dragging)) {
            w->pressed = w->dragging = 0;
            InvalidateRect(hwnd, NULL, FALSE);
        }
        return 0;
    case WM_LBUTTONDBLCLK:
    case WM_LBUTTONDOWN:
        if (w && w->native) break;
        if (w) {
            int x = GET_X_LPARAM(lp);
            int y = GET_Y_LPARAM(lp);
            RECT rc;
            GetClientRect(hwnd, &rc);
            if (!is_pop(w->kind) && y < sc(32) && x < rc.right - sc(92)) {
                ReleaseCapture();
                SendMessageW(hwnd, WM_NCLBUTTONDOWN, HTCAPTION, 0);
                return 0;
            }
            SetFocus(hwnd);
            w->focus = 0;
            SetCapture(hwnd);
            if (w->kind == WK_JOURNAL && PtInRect(&w->journal_track, (POINT){x, y})) {
                journal_scroll(w, y, 1);
            } else if (w->limit && x >= rc.right - sc(8) && y >= w->top && y < w->bottom) {
                w->dragging = 1;
                scroll_to(w, y);
            } else {
                w->hot = w->pressed = ui_click(hwnd, w, x, y, rc.right, rc.bottom);
                chrome_same_target(w, w->pressed, 1);
            }
            InvalidateRect(hwnd, NULL, FALSE);
        }
        return 0;
    case WM_LBUTTONUP:
        if (w && w->native) break;
        if (w) {
            RECT rc;
            int id;
            GetClientRect(hwnd, &rc);
            id = ui_click(hwnd, w, GET_X_LPARAM(lp), GET_Y_LPARAM(lp), rc.right, rc.bottom);
            int accepted = id && id == w->pressed && !w->dragging && chrome_same_target(w, id, 0);
            w->pressed = w->dragging = 0;
            if (GetCapture() == hwnd) ReleaseCapture();
            InvalidateRect(hwnd, NULL, FALSE);
            if (!accepted) return 0;
            if (id == HIT_MIN) ShowWindow(hwnd, SW_MINIMIZE);
            else if (id == HIT_CLOSE) chrome_hide(hwnd);
            else if (id) ui_command(hwnd, w, id);
        }
        return 0;
    case WM_KEYDOWN:
        if (popup_key(w, (int)wp)) return 0;
        break;
    /* A popup that lost focus to a non-popup window closes shortly after, via
       the T_FOCUS timer in main.c, so moving between our popups does not close
       them. */
    case WM_ACTIVATE:
        if (LOWORD(wp) == WA_INACTIVE && w && is_pop(w->kind)) {
            HWND other = (HWND)lp;
            Win *o = chrome_win(other);
            if (!o || !is_pop(o->kind)) SetTimer(g.msg, T_FOCUS, 80, NULL);
        }
        if (w && w->native) break;
        return 0;
    case WM_NOTIFY:
        if (w && w->native) native_notify(w, (NMHDR *)lp);
        break;
    case WM_COMMAND:
        if (w && w->native) {
            native_command(w, (HWND)lp, HIWORD(wp));
            return 0;
        }
        if (w && (HIWORD(wp) == EN_SETFOCUS || HIWORD(wp) == EN_KILLFOCUS)) {
            if (HIWORD(wp) == EN_SETFOCUS) w->focus = 0;
            InvalidateRect(hwnd, NULL, FALSE);
        }
        return 0;
    case WM_DROPFILES: {
        HDROP drop = (HDROP)wp;
        UINT i, n = DragQueryFileW(drop, 0xFFFFFFFF, NULL, 0);
        for (i = 0; i < n; i++) {
            wchar_t path[MAX_PATH];
            if (DragQueryFileW(drop, i, path, MAX_PATH)) import_path(path);
        }
        DragFinish(drop);
        return 0;
    }
    case WM_CLOSE:
        chrome_hide(hwnd);
        return 0;
    case WM_DESTROY:
        DragAcceptFiles(hwnd, FALSE);
        return 0;
    case WM_NCDESTROY:
        if (w) { draw_stop_motion(w); native_detach(w); }
        free_buffer(w);
        if (w) w->hwnd = NULL;
        break;
    default:
        break;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

static LRESULT CALLBACK wnd_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    Win *w = chrome_win(hwnd);
    int previous = g.dpi;
    if (w) dpi_select(w->dpi);
    LRESULT result = handle_window(hwnd, msg, wp, lp);
    dpi_select(previous);
    return result;
}

/* register_cls registers the "LoftWnd" class used by every window, once. */
static void register_cls(void) {
    WNDCLASSW wc;
    if (cls_ok) return;
    INITCOMMONCONTROLSEX cc = {sizeof cc, ICC_STANDARD_CLASSES | ICC_LISTVIEW_CLASSES |
                                         ICC_TAB_CLASSES | ICC_PROGRESS_CLASS};
    InitCommonControlsEx(&cc);
    memset(&wc, 0, sizeof wc);
    wc.lpfnWndProc = wnd_proc;
    wc.hInstance = g.inst;
    wc.lpszClassName = L"LoftWnd";
    wc.hCursor = LoadCursor(NULL, IDC_ARROW);
    wc.style = CS_DBLCLKS | CS_HREDRAW | CS_VREDRAW | CS_DROPSHADOW;
    wc.hIcon = LoadIconW(g.inst, MAKEINTRESOURCEW(1));
    cls_ok = RegisterClassW(&wc) != 0;
}

/* chrome_find returns the open window of this kind, or NULL. */
HWND chrome_find(int kind) {
    return kind >= WK_MAIN && kind < WK_COUNT ? g.wins[kind].hwnd : NULL;
}

/* chrome_open creates a new hidden window of the given kind, w x h pixels;
   h 0 means "as tall as the content" (ui_measure). The tray code positions
   each popup before showing it. Other windows are centred. */
HWND chrome_open(int kind, int w, int h) {
    Win *wp;
    HWND hwnd;
    DWORD ex, style;
    int ww = w, hh = h;
    if (kind < WK_MAIN || kind >= WK_COUNT) return NULL;
    wp = &g.wins[kind];
    if (wp->hwnd) return wp->hwnd;
    register_cls();
    memset(wp, 0, sizeof *wp);
    wp->kind = kind;
    wp->width = MulDiv(w, 96, max(1, g.dpi));
    wp->height = MulDiv(h, 96, max(1, g.dpi));
    wp->extra[0] = -1;
    if (hh == 0) {
        hh = ui_measure(wp, ww);
        if (hh < sc(48)) hh = sc(48);
    }
    if (is_pop(kind)) ex = WS_EX_TOOLWINDOW | WS_EX_TOPMOST;
    else if (loft_streq(g.prefs.taskbar, "never")) ex = WS_EX_TOOLWINDOW;
    else ex = WS_EX_APPWINDOW;
    style = g.prefs.native_ui ? native_style(kind) : WS_POPUP | WS_CLIPCHILDREN | WS_CLIPSIBLINGS;
    hwnd = CreateWindowExW(ex, L"LoftWnd", L"Loft", style, 0, 0, ww, hh, NULL, NULL, g.inst, wp);
    if (hwnd && !is_pop(kind)) place_center(hwnd, ww, hh);
    return hwnd;
}
