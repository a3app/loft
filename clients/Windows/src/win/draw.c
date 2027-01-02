/* Windows client GUI: drawing primitives (text, fills, lines, buttons, toggles,
   rows). The same layout code in ui.c runs in paint mode to draw and in hit
   mode to find which control is under the mouse, so the two can never
   disagree. chrome.c switches the mode. */
#include "native.h"
#include <gdiplus.h>

/* State of the current pass. mode: 0 = paint into pdc, 1 = hit test at
   (hx, hy) and remember the first control id found in hid, 2 = measure only
   (bottom grows to the lowest edge drawn, giving the content height).
   chrome.c starts paint passes; ui.c starts hit and measure passes. */
static HDC pdc;
static HWND phwnd;
static int mode, hx, hy, hid, bottom;
static Win *view;
static int height, fixed, saved;

int draw_mode(void) { return mode; }
int draw_offset(void) { return mode == 2 || !view ? 0 : view->scroll; }

static void span(int y, int h);

/* Use the Windows 7 GDI+ flat API for antialiased geometry. Keep text in
   GDI for ClearType. Never hold a Graphics across a GDI call on its DC. */
static ULONG_PTR token;
static int animate, switch_index;
static HDC measure_dc;

void draw_init(void) {
    if (g.prefs.native_ui) {
        draw_shutdown();
        animate = 0;
        return;
    }
    BOOL enabled = TRUE;
    GdiplusStartupInput input = {0};
    input.GdiplusVersion = 1;
    if (!token && GdiplusStartup(&token, &input, NULL) != Ok) token = 0;
    SystemParametersInfoW(SPI_GETCLIENTAREAANIMATION, 0, &enabled, 0);
    animate = enabled && !GetSystemMetrics(SM_REMOTESESSION);
}

void draw_shutdown(void) {
    if (token) GdiplusShutdown(token);
    token = 0;
}

void draw_stop_motion(Win *w) {
    if (w->switch_timer) KillTimer(w->hwnd, T_SWITCH);
    w->switch_timer = 0;
    memset(w->switches, 0, sizeof w->switches);
}

static ARGB argb(COLORREF c) {
    return 0xff000000u | ((unsigned)GetRValue(c) << 16) | (GetGValue(c) << 8) | GetBValue(c);
}

/* Radius and coordinates are already scaled. The body clip excludes the
   title and pinned footer even when a row is only partially visible. */
static void plate(int x, int y, int w, int h, int radius, COLORREF fill, COLORREF edge) {
    RECT bounds = {x, y, x + w, y + h}, clip;
    if (mode || !pdc || w < 1 || h < 1 || !RectVisible(pdc, &bounds)) return;
    int d = min(2 * radius, min(w, h));
    GpGraphics *gc = NULL;
    GpPath *path = NULL;
    GpSolidFill *brush = NULL;
    GpPen *pen = NULL;
    int ok = 0;
    if (token && d > 1 && GetClipBox(pdc, &clip) > NULLREGION &&
        GdipCreateFromHDC(pdc, &gc) == Ok &&
        GdipSetClipRectI(gc, clip.left, clip.top, clip.right - clip.left, clip.bottom - clip.top, CombineModeIntersect) == Ok &&
        GdipCreatePath(FillModeWinding, &path) == Ok) {
        GdipSetSmoothingMode(gc, SmoothingModeAntiAlias);
        REAL r = (REAL)(d - 1);
        GdipAddPathArc(path, x, y, r, r, 180, 90);
        GdipAddPathArc(path, x + w - d, y, r, r, 270, 90);
        GdipAddPathArc(path, x + w - d, y + h - d, r, r, 0, 90);
        GdipAddPathArc(path, x, y + h - d, r, r, 90, 90);
        GdipClosePathFigure(path);
        ok = fill == CLR_INVALID || (GdipCreateSolidFill(argb(fill), &brush) == Ok &&
             GdipFillPath(gc, (GpBrush *)brush, path) == Ok);
        if (edge != CLR_INVALID && GdipCreatePen1(argb(edge), 1, UnitPixel, &pen) == Ok)
            GdipDrawPath(gc, pen, path);
    }
    if (pen) GdipDeletePen(pen);
    if (brush) GdipDeleteBrush((GpBrush *)brush);
    if (path) GdipDeletePath(path);
    if (gc) GdipDeleteGraphics(gc);
    if (ok) return;
    HGDIOBJ oldb = SelectObject(pdc, GetStockObject(fill == CLR_INVALID ? NULL_BRUSH : DC_BRUSH));
    HGDIOBJ oldp = SelectObject(pdc, GetStockObject(edge == CLR_INVALID ? NULL_PEN : DC_PEN));
    SetDCBrushColor(pdc, fill);
    SetDCPenColor(pdc, edge);
    RoundRect(pdc, x, y, x + w, y + h, d, d);
    SelectObject(pdc, oldp);
    SelectObject(pdc, oldb);
}

static int focused(int id) {
    return view && view->focus == id && GetFocus() == view->hwnd;
}

static int pressed(int id) {
    return view && view->pressed == id && view->hot == id;
}

static void highlight(int id, int x, int y, int w, int h) {
    if (!view || mode || !pdc) return;
    if (focused(id) || view->hot == id)
        plate(x, y, w, h, sc(7), pressed(id) ? C_SLATE : view->hot == id ? C_EDGE : CLR_INVALID,
              focused(id) ? C_LAMP : CLR_INVALID);
}

/* The hit area is wider than the visible thumb. */
void ui_journal_scroll(Win *w) {
    RECT thumb;
    if (!pdc || !journal_thumb(w, &thumb)) return;
    int hot = w->hot == HIT_JOURNAL_SCROLL;
    int width = sc(hot || w->dragging ? 7 : 5);
    int x = (thumb.left + thumb.right - width) / 2;
    plate(x, thumb.top, width, thumb.bottom - thumb.top, (width + 1) / 2,
          w->dragging ? C_LAMP : hot ? C_STONE : C_MUTE, CLR_INVALID);
}

void ui_field(HWND ed, int x, int y, int w, int h) {
    span(y, h);
    if (mode || !pdc) return;
    int focus = ed && GetFocus() == ed;
    plate(x, y, w, h, sc(9), C_FIELD, focus ? C_LAMP : C_SLATE);
}

/* Use the very same font, wrapping and width for measure, hit and paint. */
static int measure_text(const char *text, int width, HFONT font, unsigned format) {
    if (!text || !*text) return 0;
    if (!pdc && !measure_dc) measure_dc = GetDC(NULL);
    HDC dc = pdc ? pdc : measure_dc;
    if (!dc) return sc(20);
    wchar_t buf[768];
    widen(text, buf, ARRAYSIZE(buf));
    RECT r = {0, 0, max(1, width), 0};
    HFONT old = SelectObject(dc, g.prefs.native_ui ? native_font(font) : font);
    DrawTextW(dc, buf, -1, &r, DT_CALCRECT | format | DT_NOPREFIX);
    SelectObject(dc, old);
    if (!view && measure_dc) { ReleaseDC(NULL, measure_dc); measure_dc = NULL; }
    return format == DT_SINGLELINE ? r.right : r.bottom;
}

int ui_wrap_height(const char *text, int width, HFONT font) {
    return measure_text(text, width, font, DT_WORDBREAK);
}

int ui_text_width(const char *text, HFONT font) {
    return measure_text(text, 0, font, DT_SINGLELINE);
}

void draw_view(Win *w, int width, int hh) {
    view = w;
    height = hh;
    fixed = saved = 0;
    if (mode == 2) { w->footer = 0; return; }
    if (g.prefs.native_ui) {
        w->top = 0;
        w->bottom = hh;
        return;
    }
    fixed = w->kind == WK_SET;
    w->top = pop_kind(w->kind) ? 0 : sc(32);
    w->bottom = max(w->top + sc(48), hh - w->footer);
    if (mode == 0) {
        w->nitems = w->nchoices = 0;
        switch_index = 0;
        SetRectEmpty(&w->switch_dirty);
    }
    if (!w->top) draw_body(width, 0);
}

/* The scroll bar, clip, hit tests and keyboard navigation all start below
   the last fixed control. Only the body gets the scroll offset. */
int draw_body(int width, int y) {
    if (mode == 2 || g.prefs.native_ui) return y;
    fixed = 0;
    view->top = y;
    if (!mode && pdc) {
        if (view->limit > 0) {
            int track = max(1, view->bottom - y);
            int thumb = min(track, max(sc(16), MulDiv(track, track, track + view->limit)));
            int pos = y + MulDiv(view->scroll, track - thumb, view->limit);
            plate(width - sc(6), pos, sc(4), thumb, sc(2), C_MUTE, CLR_INVALID);
        }
        saved = SaveDC(pdc);
        IntersectClipRect(pdc, 0, y, 32767, view->bottom);
    }
    return y - draw_offset();
}

int draw_footer(int y, int space) {
    if (mode == 2) {
        view->footer = space;
        bottom = max(bottom, y + space - sc(10));
        return y;
    }
    if (g.prefs.native_ui) return y;
    if (saved) RestoreDC(pdc, saved);
    saved = 0;
    fixed = 1;
    return view->limit ? height - space : y;
}

void draw_end(void) {
    if (measure_dc) { ReleaseDC(NULL, measure_dc); measure_dc = NULL; }
    if (!mode && view && view->switch_timer && IsRectEmpty(&view->switch_dirty)) {
        KillTimer(view->hwnd, T_SWITCH);
        view->switch_timer = 0;
    }
    if (saved) RestoreDC(pdc, saved);
    saved = fixed = 0;
    pdc = NULL;
    view = NULL;
}

void draw_item(int id, int x, int y, int width, int h) {
    if (mode != 0 || !view || view->nitems >= (int)ARRAYSIZE(view->items)) return;
    int i = view->nitems++;
    view->items[i].id = id;
    view->items[i].x = x;
    view->items[i].w = width;
    view->items[i].y = y;
    view->items[i].h = h;
    view->items[i].fixed = fixed;
}

/* Mouse motion only needs the painted layout. A click still revalidates
   the live layout and the session identity before dispatching a command. */
int draw_hover(const Win *w, int x, int y) {
    for (int i = 0; i < w->nitems; i++) {
        if (w->items[i].id >= ID_NATIVE) continue;
        if (!w->items[i].fixed && (y < w->top || y >= w->bottom)) continue;
        if (x >= w->items[i].x && x < w->items[i].x + w->items[i].w &&
            y >= w->items[i].y && y < w->items[i].y + w->items[i].h)
            return w->items[i].id;
    }
    return 0;
}

static int in_body(void) {
    return fixed || !view || (hy >= view->top && hy < view->bottom);
}

/* paint_begin starts a paint pass of window hwnd into device context dc. */
void paint_begin(HWND hwnd, HDC dc) {
    phwnd = hwnd;
    pdc = dc;
    mode = 0;
    bottom = 0;
    hid = 0;
}

/* hit_begin starts a hit-test pass for a click at x, y; nothing is drawn. */
void hit_begin(int x, int y) {
    mode = 1;
    hx = x;
    hy = y;
    hid = 0;
    pdc = NULL;
}

/* draw_set_mode starts a pass in mode m with nothing drawn and no hit yet. */
void draw_set_mode(int m) {
    mode = m;
    bottom = 0;
    pdc = NULL;
    hid = 0;
}

/* draw_bottom returns the lowest y reached in this pass (used to size windows). */
int draw_bottom(void) { return bottom; }

/* hit_id returns the id of the control under the click, or 0. */
int hit_id(void) { return hid; }

/* span records that something occupies rows y to y+h. */
static void span(int y, int h) {
    if (y + h > bottom) bottom = y + h;
}

/* inside reports whether the hit-test point lies in the rectangle. */
static int inside(int x, int y, int w, int h) {
    return hx >= x && hy >= y && hx < x + w && hy < y + h;
}

/* text_w draws wide text in the box with DrawText flags fmt. & is shown as
   is (DT_NOPREFIX) rather than marking a keyboard shortcut. */
static void text_w(int x, int y, int w, int h, const wchar_t *s, COLORREF c, HFONT f, unsigned fmt) {
    RECT r;
    HFONT old;
    if (!s) s = L"";
    span(y, h);
    if (mode != 0 || !pdc) return;
    SetBkMode(pdc, TRANSPARENT);
    SetTextColor(pdc, c);
    old = (HFONT)SelectObject(pdc, f ? f : g.f_ui);
    r.left = x;
    r.top = y;
    r.right = x + w;
    r.bottom = y + h;
    DrawTextW(pdc, s, -1, &r, fmt | DT_NOPREFIX);
    SelectObject(pdc, old);
}

/* text_u is text_w for UTF-8 text. */
static void text_u(int x, int y, int w, int h, const char *s, COLORREF c, HFONT f, unsigned fmt) {
    wchar_t buf[768];
    widen(s ? s : "", buf, 768);
    text_w(x, y, w, h, buf, c, f, fmt);
}

/* ui_text draws UTF-8 text s; colour c, font f (NULL = UI font). */
void ui_text(int x, int y, int w, int h, const char *s, COLORREF c, HFONT f, unsigned fmt) {
    if (g.prefs.native_ui) {
        span(y, h);
        if (!mode) native_text(view, x, y, w, h, s, fmt, f);
        return;
    }
    text_u(x, y, w, h, s, c, f, fmt);
}

/* ui_text_key draws the translated text of a language-pack key. */
void ui_text_key(int x, int y, int w, int h, const char *key, COLORREF c, HFONT f, unsigned fmt) {
    ui_text(x, y, w, h, loft_t(key), c, f, fmt);
}

/* ui_fill fills a rectangle with brush b. */
void ui_fill(int x, int y, int w, int h, HBRUSH b) {
    RECT r;
    span(y, h);
    if (mode != 0 || !pdc || !b || w <= 0 || h <= 0) return;
    r.left = x;
    r.top = y;
    r.right = x + w;
    r.bottom = y + h;
    FillRect(pdc, &r, b);
}

/* ui_line draws a 1 px horizontal divider in the edge colour. */
void ui_line(int x, int y, int w) {
    HPEN old;
    span(y, 1);
    if (!mode && g.prefs.native_ui) { native_line(view, x, y, w); return; }
    if (mode != 0 || !pdc) return;
    old = (HPEN)SelectObject(pdc, g.pen_edge);
    MoveToEx(pdc, x, y, NULL);
    LineTo(pdc, x + w, y);
    SelectObject(pdc, old);
}

/* The same six rectangles supply the visible heart and its Win32 mask. */
void paint_heart(HDC dc, int x, int y, int u, HBRUSH brush) {
    static const RECT cells[] = {
        {1, 0, 3, 1}, {4, 0, 6, 1}, {0, 1, 7, 3},
        {1, 3, 6, 4}, {2, 4, 5, 5}, {3, 5, 4, 6}
    };
    for (unsigned i = 0; i < ARRAYSIZE(cells); i++) {
        RECT r = {x + cells[i].left * u, y + cells[i].top * u,
                  x + cells[i].right * u, y + cells[i].bottom * u};
        FillRect(dc, &r, brush);
    }
}

void ui_heart(int x, int y, int unit) {
    span(y, 6 * unit);
    if (mode) return;
    if (g.prefs.native_ui) native_heart(view, x, y, unit);
    else if (pdc) paint_heart(pdc, x, y, unit, g.br_lamp);
}

void ui_app_icon(int x, int y, int size) {
    span(y, size);
    if (!mode && g.prefs.native_ui) { native_icon(view, x, y, size); return; }
    if (mode != 0 || !pdc) return;
    HICON icon = LoadImageW(g.inst, MAKEINTRESOURCEW(1), IMAGE_ICON, size, size, LR_SHARED);
    if (icon) DrawIconEx(pdc, x, y, icon, size, size, 0, NULL, DI_NORMAL);
}

/* ui_bar draws the custom title bar across width ww: sign, the word Loft,
   and with buttons set the minimise and close buttons (close turns red under
   the mouse). In hit mode it reports HIT_MIN or HIT_CLOSE. Returns the bar
   height. */
int ui_bar(int ww, int buttons) {
    if (g.prefs.native_ui) return -draw_offset();
    int h = sc(32);
    int bw = sc(46);
    wchar_t title[32];
    span(0, h);
    if (buttons && mode == 1 && hid == 0) {
        if (inside(ww - bw, 0, bw, h)) hid = HIT_CLOSE;
        else if (inside(ww - 2 * bw, 0, bw, h)) hid = HIT_MIN;
    }
    if (mode != 0 || !pdc) return fixed ? h : h - draw_offset();
    ui_fill(0, 0, ww, h, g.br_ink2);
    ui_app_icon(sc(8), sc(8), sc(16));
    widen("Loft", title, 32);
    text_w(sc(32), 0, ww - sc(130), h, title, C_SNOW, g.f_semi, DT_LEFT | DT_VCENTER | DT_SINGLELINE);
    if (buttons) {
        RECT r;
        int hot = chrome_close_hot(phwnd);
        HFONT old = (HFONT)SelectObject(pdc, g.f_ui);
        SetBkMode(pdc, TRANSPARENT);
        if (hot) ui_fill(ww - bw, 0, bw, h, g.br_close);
        SetTextColor(pdc, hot ? C_SNOW : C_STONE);
        r.left = ww - bw;
        r.top = 0;
        r.right = ww;
        r.bottom = h;
        DrawTextW(pdc, L"\x00D7", -1, &r, DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX);
        SetTextColor(pdc, C_STONE);
        r.left = ww - 2 * bw;
        r.right = ww - bw;
        DrawTextW(pdc, L"\x2013", -1, &r, DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX);
        SelectObject(pdc, old);
    }
    return fixed ? h : draw_body(ww, h);
}

/* Keep marks separate from the text, including on systems without a
   checkmark glyph. The hit target includes both margins. */
void ui_menu_row(int id, int ww, int *y, const char *label, MenuMark mark) {
    int x = sc(8), w = ww - 2 * x, top = *y, h = sc(30);
    *y += sc(32);
    ui_hit_row(id, x, top, w, h);
    if (mode != 0 || !pdc) return;

    highlight(id, x, top, w, h);
    int left = sc(28), right = sc(mark == MENU_NEXT ? 26 : 8);
    text_u(x + left, top, w - left - right, h, label, C_SNOW, g.f_med,
            DT_LEFT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS);
    if (mark != MENU_PLAIN) {
        int cx = mark == MENU_NEXT ? x + w - sc(14) : x + sc(14);
        int cy = top + h / 2;
        HPEN pen = mark == MENU_CHECK ? g.pen_check : g.pen_menu;
        if (pen) {
            HPEN old = SelectObject(pdc, pen);
            if (mark == MENU_CHECK) {
                MoveToEx(pdc, cx - sc(5), cy, NULL);
                LineTo(pdc, cx - sc(2), cy + sc(3));
                LineTo(pdc, cx + sc(5), cy - sc(4));
            } else {
                int dir = mark == MENU_NEXT ? 1 : -1;
                int tip = cx + dir * sc(mark == MENU_NEXT ? 2 : 5);
                MoveToEx(pdc, tip - dir * sc(4), cy - sc(4), NULL);
                LineTo(pdc, tip, cy);
                LineTo(pdc, tip - dir * sc(4), cy + sc(4));
                if (mark == MENU_BACK) {
                    MoveToEx(pdc, tip, cy, NULL);
                    LineTo(pdc, cx + sc(6), cy);
                }
            }
            SelectObject(pdc, old);
        }
    }
}

/* 0 field, 1 primary, 2 quiet, 3 list, 4 destructive, 7 selected list.
   Use one hit target for every button, including the hover/focus border. */
int ui_button(int id, int x, int y, int w, int h, const char *label, int style) {
    if (g.prefs.native_ui) {
        span(y, h);
        if (!mode) native_button(view, id, x, y, w, h, label, -1);
        return id;
    }
    ui_hit_row(id, x, y, w, h);
    if (mode || !pdc) return id;
    COLORREF fg = C_SNOW;
    unsigned fmt = DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS;
    if (style == 0 || style == 1 || style == 4) {
        int hot = view && view->hot == id;
        COLORREF fill = pressed(id) ? C_SLATE : hot ? C_EDGE : C_FIELD;
        COLORREF edge = focused(id) ? C_LAMP : hot ? C_MUTE : C_SLATE;
        if (style == 1) {
            fill = pressed(id) ? C_COPPER : hot ? C_LAMPHI : C_LAMP;
            edge = focused(id) ? C_SNOW : fill;
            fg = C_INK;
        } else if (id == ID_CHECK_UPDATE) {
            fill = pressed(id) ? C_FIELD : hot ? C_EDGE : C_SLATE;
            edge = focused(id) ? C_LAMP : fill;
        } else if (style == 4) {
            fg = C_SNOW;
            fill = C_CLOSE;
        }
        plate(x, y, w, h, sc(9), fill, edge);
    } else {
        highlight(id, x, y, w, h);
        if (style == 2) fg = view && view->hot == id ? C_SNOW : C_STONE;
        else {
            if (style == 7) fg = C_LAMP;
            fmt = DT_LEFT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS;
        }
    }
    int pad = sc(8);
    int profile = id >= ID_PROF && id < ID_PROF + LOFT_PROFILES;
    int left = profile ? sc(24) : pad, right = id == ID_CONN_ROW ? sc(24) : pad;
    if (profile && style == 7) {
        text_w(x, y, left, h, L"\x2022", fg, g.f_semi, DT_CENTER | DT_VCENTER | DT_SINGLELINE);
    }
    if (id == ID_CONN_ROW) {
        text_w(x + w - right, y, right, h, L"\x203A", fg, g.f_semi, DT_CENTER | DT_VCENTER | DT_SINGLELINE);
    }
    text_u(x + left, y, max(1, w - left - right), h, label, fg, g.f_med, fmt);
    return id;
}

/* Retarget from the current position when a second click reverses a slide.
   A new window or a different page starts at its saved state. */
static int switch_position(int id, int on) {
    int target = on ? 1000 : 0;
    if (!animate || !view || !view->hwnd || switch_index >= (int)ARRAYSIZE(view->switches))
        return target;
    SwitchMotion *s = &view->switches[switch_index++];
    DWORD now = GetTickCount();
    if (s->id != id) *s = (SwitchMotion){id, target, target, now};
    DWORD elapsed = now - s->start;
    int pos = s->to;
    if (s->from != s->to && elapsed < 180) {
        double t = elapsed / 180.0;
        pos = s->from + (int)((s->to - s->from) * t * t * (3 - 2*t));
    }
    if (target != s->to) *s = (SwitchMotion){id, pos, target, now};
    if (pos == target) { s->from = target; return target; }
    if (!view->switch_timer) view->switch_timer = SetTimer(view->hwnd, T_SWITCH, 16, NULL) != 0;
    if (!view->switch_timer) { s->from = target; return target; }
    return pos;
}

static COLORREF track_color(int pos) {
    return RGB(GetRValue(C_SLATE) + MulDiv(pos, GetRValue(C_LAMP) - GetRValue(C_SLATE), 1000),
               GetGValue(C_SLATE) + MulDiv(pos, GetGValue(C_LAMP) - GetGValue(C_SLATE), 1000),
               GetBValue(C_SLATE) + MulDiv(pos, GetBValue(C_LAMP) - GetBValue(C_SLATE), 1000));
}

static void draw_switch(int id, int x, int y, int on) {
    int pos = switch_position(id, on);
    int w = sc(36), h = sc(22), inset = sc(2), d = h - 2 * inset;
    int knob = d + (pressed(id) ? sc(3) : 0);
    int dx = inset + MulDiv(w - 2 * inset - knob, pos, 1000);
    if (pos != (on ? 1000 : 0)) {
        RECT dirty = {x, max(y, view->top), x + w, min(y + h, view->bottom)};
        if (!IsRectEmpty(&dirty)) UnionRect(&view->switch_dirty, &view->switch_dirty, &dirty);
    }
    COLORREF fill = track_color(pos);
    plate(x, y, w, h, (h + 1) / 2, fill, fill);
    plate(x + dx, y + inset, knob, d, (d + 1) / 2, RGB(255,255,255), RGB(255,255,255));
}

static void draw_choice(int id, int x, int y, int w, const char *value) {
    int h = sc(32), cx = x + w - sc(14), cy = y + h / 2;
    int hot = view && view->hot == id;
    plate(x, y, w, h, sc(9), pressed(id) ? C_SLATE : hot ? C_EDGE : C_FIELD, hot ? C_MUTE : C_SLATE);
    ui_text(x + sc(10), y, w - sc(32), h, value, C_SNOW, g.f_med, DT_LEFT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS);
    HPEN old = SelectObject(pdc, g.pen_menu);
    MoveToEx(pdc, cx - sc(4), cy - sc(2), NULL);
    LineTo(pdc, cx, cy + sc(2));
    LineTo(pdc, cx + sc(4), cy - sc(2));
    SelectObject(pdc, old);
}

/* Both rows grow with translated text. Drawing, scrolling, keyboard order
   and hit-testing consume exactly the same measured height. */
static int preference(int id, int x, int y, int w, const char *title, const char *sub, const char *value, int on) {
    if (g.prefs.native_ui) {
        int compact = view && view->kind == WK_SET ? view->compact_rows : 0;
        int control = value ? min(sc(172), w / 2) : 0;
        int inset = value ? 0 : sc(22);
        int text = max(1, w - inset - (value ? control + sc(10) : 0));
        int label = ui_wrap_height(title, text, g.f_ui);
        int name = max(sc(compact ? 17 : 22), label);
        int note = compact != 2 && sub && *sub ? ui_wrap_height(sub, text, g.f_small) : 0;
        int h = compact ? max(value ? sc(24) : sc(17), name + note) + sc(compact == 2 ? 3 : 4)
                        : max(sc(28), name + note) + sc(10);
        span(y, h);
        if (!mode) {
            if (value) {
                /* Center the caption beside the selector, keeping room for
                   wrapped translations and the description underneath. */
                int offset = min((max(sc(24), name) - label) / 2, (h - label - note) / 2);
                native_text(view, x, y + offset, text, label, title, DT_WORDBREAK, g.f_ui);
                name = max(name, offset + label);
                ui_combo(view, id, x + w - control, y, control);
            } else native_button(view, id, x, y, w, name, title, on);
            if (note) native_text(view, x + inset, y + name, text, note, sub, DT_WORDBREAK, g.f_small);
            if (compact == 2) native_hint(view, id, sub);
        }
        return h;
    }
    int control = value ? min(sc(164), w / 2) : sc(36);
    int text = max(1, w - control - sc(12));
    int name = max(sc(20), ui_wrap_height(title, text, g.f_ui));
    int note = sub && *sub ? max(sc(16), ui_wrap_height(sub, text, g.f_small)) : 0;
    int compact = view && view->compact_rows;
    int h = max(sc(compact ? 50 : 56), name + note + 2 * sc(compact ? 7 : 10));
    int ch = sc(value ? 32 : 22);
    int cy = y + (h - ch) / 2;
    if (value && !mode && pdc && view && view->nchoices < (int)ARRAYSIZE(view->choices)) {
        int i = view->nchoices++;
        view->choices[i].id = id;
        SetRect(&view->choices[i].rect, x + w - control, cy, x + w, cy + ch);
    }
    if (mode != 2 && view && view->kind == WK_SET) {
        /* Keep the label and control together at both edges. Long translations
           can exceed the viewport, but the control must always fit in full. */
        int content = name + note > view->bottom - view->top ? ch : max(ch, name + note);
        int start = y + (h - content) / 2;
        if (start < view->top || start + content > view->bottom) {
            draw_item(id, x, y, 0, h);  /* Tab can reveal it, the mouse cannot hit it. */
            return h;
        }
    }
    ui_hit_row(id, x, y, w, h);
    if (!mode && pdc) {
        int top = y + (h - name - note) / 2;
        highlight(id, x - sc(6), y + sc(2), w + sc(12), h - sc(4));
        text_u(x, top, text, name, title, C_SNOW, g.f_ui, DT_LEFT | DT_WORDBREAK);
        if (note) text_u(x, top + name, text, note, sub, C_MUTE, g.f_small, DT_LEFT | DT_WORDBREAK);
        if (value) draw_choice(id, x + w - control, cy, control, value);
        else draw_switch(id, x + w - control, cy, on);
        ui_line(x, y + h - 1, w);
    }
    return h;
}

int ui_choice(int id, int x, int y, int w, const char *title, const char *sub, const char *value) {
    return preference(id, x, y, w, title, sub, value, 0);
}

int ui_toggle(int id, int x, int y, int w, int on, const char *title, const char *sub) {
    return preference(id, x, y, w, title, sub, NULL, on);
}

/* ui_hit_row makes a rectangle clickable as id without drawing anything, for
   rows whose look is drawn by other calls. */
int ui_hit_row(int id, int x, int y, int w, int h) {
    span(y, h);
    draw_item(id, x, y, w, h);
    if (mode == 1 && hid == 0 && in_body() && inside(x, y, w, h)) hid = id;
    return id;
}
