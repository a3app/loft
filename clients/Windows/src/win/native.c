/* Standard Windows presentation. The layout in ui.c supplies positions and
   values. Windows owns the controls, input, menus and scrollbars. */
#include "native.h"
#include <math.h>
#include <uxtheme.h>

typedef struct NativeView {
    int busy, manual, label, line, moved;
    HWND last;
    HWND pressed;
    HWND tabs, page, tips;
    int in_page, tab_width, tab_height;
    HFONT field_font;
    int line_height, edit_pad[8];
    HICON mark, heart;
    int mark_size, mark_light, heart_unit;
    int count;
    struct {
        HWND hwnd;
        RECT rect;
        HFONT font;
        wchar_t *hint;
        int used;
    } children[96]; /* Variable-length data goes into list views. */
} NativeView;

HFONT native_font(HFONT f) {
    return f == g.f_mono ? f : g.f_system ? g.f_system : g.f_ui;
}

DWORD native_style(int kind) {
    return WS_CLIPCHILDREN | WS_CLIPSIBLINGS |
           (pop_kind(kind) ? WS_POPUP | WS_BORDER : WS_OVERLAPPEDWINDOW);
}

static int font_height(HWND h, HFONT font) {
    HDC dc = GetDC(h);
    if (!dc) return 0;
    HGDIOBJ old = SelectObject(dc, font);
    TEXTMETRICW tm = {0};
    GetTextMetricsW(dc, &tm);
    SelectObject(dc, old);
    ReleaseDC(h, dc);
    return tm.tmHeight;
}

/* A single-line EDIT ignores EM_SETRECT. Center its client area inside
   the real Windows edge so text, selection and caret move together. */
static LRESULT CALLBACK edit_proc(HWND ed, UINT msg, WPARAM wp, LPARAM lp, UINT_PTR id, DWORD_PTR data) {
    NativeView *v = (NativeView *)data;
    if (msg == WM_NCDESTROY) RemoveWindowSubclass(ed, edit_proc, id);
    LRESULT result = DefSubclassProc(ed, msg, wp, lp);
    if (msg == WM_NCCALCSIZE) {
        RECT *r = wp ? &((NCCALCSIZE_PARAMS *)lp)->rgrc[0] : (RECT *)lp;
        int pad = v->line_height ? max(0, (r->bottom - r->top - v->line_height) / 2) : 0;
        v->edit_pad[id] = pad;
        r->top += pad;
        r->bottom -= pad;
    } else if (msg == WM_NCHITTEST && result == HTBORDER) {
        /* Clicking the space above or below the text still focuses it. */
        return HTCLIENT;
    } else if (msg == WM_NCPAINT || (msg == WM_PRINT && (lp & PRF_NONCLIENT))) {
        int pad = v->edit_pad[id];
        if (!pad) return result;
        RECT frame, client;
        GetWindowRect(ed, &frame);
        GetClientRect(ed, &client);
        MapWindowPoints(ed, NULL, (POINT *)&client, 2);
        OffsetRect(&client, -frame.left, -frame.top);
        HDC dc = msg == WM_PRINT ? (HDC)wp : GetWindowDC(ed);
        if (dc) {
            HBRUSH bg = GetSysColorBrush(IsWindowEnabled(ed) ? COLOR_WINDOW : COLOR_BTNFACE);
            RECT band = {client.left, client.top - pad, client.right, client.top};
            FillRect(dc, &band, bg);
            OffsetRect(&band, 0, client.bottom - band.top);
            FillRect(dc, &band, bg);
            if (msg == WM_NCPAINT) ReleaseDC(ed, dc);
        }
    }
    return result;
}

static void edit_style(Win *w, int enable) {
    for (int i = 0; i < 8; i++) {
        HWND ed = w->ed[i];
        if (!IsWindow(ed)) continue;
        LONG_PTR ex = GetWindowLongPtrW(ed, GWL_EXSTYLE);
        SetWindowLongPtrW(ed, GWL_EXSTYLE, enable ? ex | WS_EX_CLIENTEDGE : ex & ~WS_EX_CLIENTEDGE);
        if (w->kind == WK_JOURNAL) {
            LONG_PTR style = GetWindowLongPtrW(ed, GWL_STYLE);
            SetWindowLongPtrW(ed, GWL_STYLE, enable ? style | WS_TABSTOP : style & ~WS_TABSTOP);
        } else if (enable) {
            SetWindowSubclass(ed, edit_proc, i, (DWORD_PTR)w->native);
        } else {
            RemoveWindowSubclass(ed, edit_proc, i);
        }
        HFONT font = w->kind == WK_JOURNAL ? g.f_mono : enable ? native_font(NULL) : g.f_ui;
        SendMessageW(ed, WM_SETFONT, (WPARAM)font, TRUE);
        if (!enable && w->kind != WK_JOURNAL)
            SendMessageW(ed, EM_SETMARGINS, EC_LEFTMARGIN | EC_RIGHTMARGIN, MAKELPARAM(EC_USEFONTINFO, EC_USEFONTINFO));
        SetWindowPos(ed, NULL, 0, 0, 0, 0, SWP_FRAMECHANGED | SWP_NOZORDER | SWP_NOACTIVATE | SWP_NOMOVE | SWP_NOSIZE);
    }
}

/* A modeless child dialog supplies clipping, tab traversal and the native
   tab background. Keep commands and preference changes in the owner. */
static INT_PTR CALLBACK page_proc(HWND page, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_INITDIALOG) EnableThemeDialogTexture(page, ETDT_ENABLETAB);
    if (msg == WM_DRAWITEM || msg == WM_MEASUREITEM) {
        LRESULT result = SendMessageW(GetParent(page), msg, wp, lp);
        SetWindowLongPtrW(page, DWLP_MSGRESULT, result);
        return TRUE;
    }
    if (msg == WM_COMMAND || msg == WM_MOUSEWHEEL) {
        SendMessageW(GetParent(page), msg, wp, lp);
        return TRUE;
    }
    return FALSE;
}

static int create_settings(Win *w) {
    NativeView *v = w->native;
    _Alignas(DWORD) static const struct {
        DLGTEMPLATE form;
        WORD menu, cls, title;
    } page = {.form = {.style = WS_CHILD | WS_CLIPSIBLINGS | WS_CLIPCHILDREN | DS_CONTROL,
                       .dwExtendedStyle = WS_EX_CONTROLPARENT}};
    v->tabs = CreateWindowExW(0, WC_TABCONTROLW, L"",
                              WS_CHILD | WS_TABSTOP | WS_CLIPSIBLINGS | TCS_FIXEDWIDTH,
                              0, 0, sc(520), sc(400), w->hwnd, (HMENU)(INT_PTR)NATIVE_TABS, g.inst, NULL);
    v->page = CreateDialogIndirectParamW(g.inst, &page.form, w->hwnd, page_proc, 0);
    if (!v->tabs || !v->page) return 0;
    SetWindowLongPtrW(v->page, GWLP_ID, NATIVE_PAGE);
    /* The page sits above the tab's display area in the sibling Z order.
       Keep the tab last so Tab from the strip wraps into the first field. */
    SetWindowPos(v->tabs, HWND_BOTTOM, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE);
    for (int i = 0; i < 2; i++) {
        ShowWindow(w->ed[i], SW_HIDE);
        SetParent(w->ed[i], v->page);
    }
    return 1;
}

void native_attach(Win *w) {
    if (w->native) return;
    w->native = calloc(1, sizeof *w->native);
    if (!w->native) return;
    if (w->kind == WK_SET && !create_settings(w)) {
        native_detach(w);
        return;
    }
    edit_style(w, 1);
    w->nitems = w->nchoices = w->hot = w->pressed = w->dragging = 0;
}

void native_detach(Win *w) {
    NativeView *v = w->native;
    if (!v) return;
    w->native = NULL;
    if (v->tips) DestroyWindow(v->tips);
    if (v->page) {
        for (int i = 0; i < 2; i++) {
            if (GetParent(w->ed[i]) != v->page) continue;
            ShowWindow(w->ed[i], SW_HIDE);
            SetParent(w->ed[i], w->hwnd);
        }
    }
    for (int i = 0; i < v->count; i++) {
        HWND h = v->children[i].hwnd;
        free(v->children[i].hint);
        if (!IsWindow(h)) continue;
        int id = GetDlgCtrlID(h);
        if (id < 710 || id >= 718) DestroyWindow(h);
    }
    if (v->mark) DestroyIcon(v->mark);
    if (v->heart) DestroyIcon(v->heart);
    if (v->page) DestroyWindow(v->page);
    if (v->tabs) DestroyWindow(v->tabs);
    edit_style(w, 0);
    free(v);
}

/* Never recreate live controls for a counter update. Keep the actual tab
   order in sync with the visual order, including edits created by ui_create. */
static HWND control(Win *w, int id, const wchar_t *cls, DWORD style, DWORD ex,
                    int x, int y, int width, int height, HFONT font) {
    NativeView *v = w->native;
    if (!v || !v->busy) return NULL;
    HWND parent = v->in_page ? v->page : w->hwnd;
    HWND h = GetDlgItem(parent, id);
    int i = 0;
    while (i < v->count && v->children[i].hwnd != h) i++;
    if (i == v->count) {
        if (i == (int)ARRAYSIZE(v->children)) return NULL;
        if (!h && cls)
            h = CreateWindowExW(ex, cls, L"", WS_CHILD | style, 0, 0, 0, 0, parent,
                                (HMENU)(INT_PTR)id, g.inst, NULL);
        if (!h) return NULL;
        v->children[i].hwnd = h;
        v->children[i].font = NULL;
        v->children[i].hint = NULL;
        SetRectEmpty(&v->children[i].rect);
        v->count++;
    }
    v->children[i].used = 1;
    font = native_font(font);
    UINT flags = SWP_NOACTIVATE;
    if (v->children[i].font != font) {
        v->children[i].font = font;
        SendMessageW(h, WM_SETFONT, (WPARAM)font, TRUE);
        if (!cls && w->kind != WK_JOURNAL) {
            int pad = sc(6);
            SendMessageW(h, EM_SETMARGINS, EC_LEFTMARGIN | EC_RIGHTMARGIN, MAKELPARAM(pad, pad));
            flags |= SWP_FRAMECHANGED;
        }
    }
    RECT r = {x, y, x + max(1, width), y + height};
    if (GetWindow(h, GW_HWNDPREV) == v->last) flags |= SWP_NOZORDER;
    if (EqualRect(&r, &v->children[i].rect)) flags |= SWP_NOMOVE | SWP_NOSIZE;
    else if (w->kind == WK_SET) {
        /* During a scroll, the next child can still occupy this rectangle.
           Copying its pixels leaves pieces of other rows on Win7 over RDP. */
        flags |= SWP_NOCOPYBITS | SWP_NOREDRAW;
        v->moved = 1;
    }
    if (!(GetWindowLongW(h, GWL_STYLE) & WS_VISIBLE)) flags |= SWP_SHOWWINDOW;
    if (flags != (SWP_NOACTIVATE | SWP_NOZORDER | SWP_NOMOVE | SWP_NOSIZE))
        SetWindowPos(h, v->last, x, y, r.right - x, height, flags);
    v->children[i].rect = r;
    v->last = h;
    return h;
}

static void caption(HWND h, const char *label, int escape) {
    wchar_t text[1024], old[1024] = {0};
    if (!h) return;
    widen(label, text, ARRAYSIZE(text));
    if (escape) {
        for (size_t i = 0; text[i]; i++) {
            if (text[i] != '&' || wcslen(text) + 1 >= ARRAYSIZE(text)) continue;
            memmove(text + i + 1, text + i, (wcslen(text + i) + 1) * sizeof *text);
            i++;
        }
    }
    GetWindowTextW(h, old, ARRAYSIZE(old));
    if (wcscmp(old, text)) SetWindowTextW(h, text);
}

void native_text(Win *w, int x, int y, int width, int height, const char *label, unsigned fmt, HFONT font) {
    DWORD style = SS_NOPREFIX | (fmt & DT_CENTER ? SS_CENTER : fmt & DT_RIGHT ? SS_RIGHT : SS_LEFT);
    if (fmt & DT_SINGLELINE) style |= SS_CENTERIMAGE | SS_ENDELLIPSIS;
    HWND h = control(w, 2000 + w->native->label++, WC_STATICW, style, 0, x, y, width, height, font);
    if (!h) return;
    /* A notice appearing above the status rows can shift a static's index. */
    LONG old = GetWindowLongW(h, GWL_STYLE);
    if ((old & 0xffff) != (LONG)style) {
        SetWindowLongW(h, GWL_STYLE, (old & ~0xffff) | style);
        InvalidateRect(h, NULL, TRUE);
    }
    caption(h, label, 0);
}

void native_line(Win *w, int x, int y, int width) {
    control(w, 3000 + w->native->line++, WC_STATICW, SS_ETCHEDHORZ, 0, x, y, width, 2, NULL);
}

/* The 96-unit Loft mark, with the roof, walls and lamp on one axis.
   Integrate horizontal coverage on subpixel rows so fractional DPI keeps
   both slopes smooth and the same width. Only the About icon uses this. */
static double arc_inset(double radius, double distance) {
    if (distance <= 0) return 0;
    return radius - sqrt(max(0.0, radius * radius - distance * distance));
}

static void mark_span(double *row, int size, double left, double right) {
    for (int x = max(0, (int)left); x < size && x < right; x++)
        row[x] += min(x + 1.0, right) - max((double)x, left);
}

static void mark_row(double *body, double *lamp, int size, double axis, double scale, double y) {
    if (y < 6 || y >= 90) return;
    double left = -20, right = 20;
    if (y < 29.52) {
        /* Round the peak with an arc tangent to the two straight slopes. */
        const double slope = (29.52 - 6) / 20, radius = 0.96;
        const double norm = sqrt(1 + slope * slope), cy = 6 + radius * norm;
        if (y < cy - radius) return;
        right = y < cy - radius / norm ? radius - arc_inset(radius, cy - y) : (y - 6) / slope;
        left = -right;
    } else if (y < 68.16) {
        right += arc_inset(4.4, y - 63.76);
    } else {
        double bottom = arc_inset(3.84, y - 86.16);
        left += bottom;
        right = 50.4 - bottom - arc_inset(3.2, 71.36 - y);
    }
    mark_span(body, size, axis + left * scale, axis + right * scale);
    if (y >= 36.24 && y < 58.08) {
        double half = (8.8 - arc_inset(2.56, fabs(y - 47.16) - 8.36)) * scale;
        mark_span(lamp, size, axis - half, axis + half);
    }
}

static HICON scaled_mark(int size, COLORREF ink) {
    if (size <= 0 || size > 1024) return NULL;
    enum { samples = 16 };
    double scale = size / 96.0;
    /* Snap the shared axis to a pixel centre or boundary for mirror symmetry. */
    double axis = floor(2 * 37.6 * scale + 0.5) / 2;
    int stride = (size + 15) / 16 * 2;
    BYTE *bits = calloc(size, stride);
    double *row = calloc(2 * size, sizeof *row);
    BITMAPINFO bi = {0};
    bi.bmiHeader = (BITMAPINFOHEADER){.biSize = sizeof(BITMAPINFOHEADER), .biWidth = size,
        .biHeight = -size, .biPlanes = 1, .biBitCount = 32};
    DWORD *pixels = NULL;
    HBITMAP color = CreateDIBSection(NULL, &bi, DIB_RGB_COLORS, (void **)&pixels, NULL, 0);
    HICON icon = NULL;
    if (bits && row && color) {
        for (int y = 0; y < size; y++) {
            memset(row, 0, 2 * size * sizeof *row);
            for (int j = 0; j < samples; j++)
                mark_row(row, row + size, size, axis, scale, (y + (j + 0.5) / samples) / scale);
            for (int x = 0; x < size; x++) {
                /* Premultiplied BGRA, plus the classic RDP transparency mask. */
                double lamp = row[size + x] / samples, body = row[x] / samples - lamp;
                DWORD a = (DWORD)(255 * (lamp + body) + 0.5);
                DWORD r = (DWORD)(GetRValue(ink) * body + GetRValue(C_LAMP) * lamp + 0.5);
                DWORD gch = (DWORD)(GetGValue(ink) * body + GetGValue(C_LAMP) * lamp + 0.5);
                DWORD b = (DWORD)(GetBValue(ink) * body + GetBValue(C_LAMP) * lamp + 0.5);
                pixels[y * size + x] = (a << 24) | (r << 16) | (gch << 8) | b;
                if (!a) bits[y * stride + x / 8] |= (BYTE)(0x80 >> (x % 8));
            }
        }
        HBITMAP mask = CreateBitmap(size, size, 1, 1, bits);
        ICONINFO ii = {TRUE, 0, 0, mask, color};
        if (mask) {
            icon = CreateIconIndirect(&ii);
            DeleteObject(mask);
        }
    }
    if (color) DeleteObject(color);
    free(row);
    free(bits);
    return icon;
}

/* About uses the transparent mark, independent of the shared application
   icon used by the title bar. Keep each image for the lifetime of its DPI. */
void native_icon(Win *w, int x, int y, int size) {
    HWND h = control(w, NATIVE_ICON, WC_STATICW, SS_ICON | SS_CENTERIMAGE, 0, x, y, size, size, NULL);
    NativeView *v = w->native;
    COLORREF bg = GetSysColor(COLOR_BTNFACE);
    int light = 299 * GetRValue(bg) + 587 * GetGValue(bg) + 114 * GetBValue(bg) < 128000;
    if (!h || (v->mark && v->mark_size == size && v->mark_light == light)) return;
    HICON icon = scaled_mark(size, light ? C_SNOW : C_INK);
    if (!icon) return;
    SendMessageW(h, STM_SETICON, (WPARAM)icon, 0);
    if (v->mark) DestroyIcon(v->mark);
    v->mark = icon;
    v->mark_size = size;
    v->mark_light = light;
}

void native_heart(Win *w, int x, int y, int unit) {
    int width = 7 * unit, height = 6 * unit;
    HWND h = control(w, NATIVE_HEART, WC_STATICW, SS_ICON | SS_CENTERIMAGE, 0, x, y, width, height, NULL);
    NativeView *v = w->native;
    if (!h || (v->heart && v->heart_unit == unit)) return;
    HDC screen = GetDC(NULL);
    if (!screen) return;
    HDC dc = CreateCompatibleDC(screen);
    HBITMAP color = CreateCompatibleBitmap(screen, width, height);
    HBITMAP mask = CreateBitmap(width, height, 1, 1, NULL);
    ReleaseDC(NULL, screen);
    if (dc && color && mask) {
        /* Classic AND/XOR mask also works on low-colour RDP desktops. */
        HGDIOBJ old = SelectObject(dc, color);
        PatBlt(dc, 0, 0, width, height, BLACKNESS);
        paint_heart(dc, 0, 0, unit, g.br_lamp);
        SelectObject(dc, mask);
        PatBlt(dc, 0, 0, width, height, WHITENESS);
        paint_heart(dc, 0, 0, unit, GetStockObject(BLACK_BRUSH));
        SelectObject(dc, old);
        ICONINFO ii = {TRUE, 0, 0, mask, color};
        HICON icon = CreateIconIndirect(&ii);
        if (icon) {
            SendMessageW(h, STM_SETICON, (WPARAM)icon, 0);
            if (v->heart) DestroyIcon(v->heart);
            v->heart = icon;
            v->heart_unit = unit;
        }
    }
    if (dc) DeleteDC(dc);
    if (mask) DeleteObject(mask);
    if (color) DeleteObject(color);
}

void native_progress(Win *w, int x, int y, int width, int percent) {
    HWND h = control(w, NATIVE_PROGRESS, PROGRESS_CLASSW, 0, 0, x, y, width, sc(12), NULL);
    if (h) SendMessageW(h, PBM_SETPOS, percent, 0);
}

void native_edit(Win *w, HWND ed, int x, int y, int width, int height) {
    control(w, GetDlgCtrlID(ed), NULL, 0, 0, x, y, width, height, w->kind == WK_JOURNAL ? g.f_mono : NULL);
}

static LRESULT CALLBACK button_proc(HWND h, UINT msg, WPARAM wp, LPARAM lp, UINT_PTR id, DWORD_PTR data) {
    Win *w = (Win *)data;
    if (msg == WM_NCDESTROY) RemoveWindowSubclass(h, button_proc, id);
    if (w->native && (msg == WM_LBUTTONDOWN || msg == WM_LBUTTONDBLCLK || (msg == WM_KEYDOWN && wp == VK_SPACE))) {
        w->native->pressed = h;
        chrome_same_target(w, GetDlgCtrlID(h), 1);
    }
    LRESULT result = DefSubclassProc(h, msg, wp, lp);
    if (w->native && w->native->pressed == h && (msg == WM_LBUTTONUP || msg == WM_KEYUP || msg == WM_CANCELMODE))
        w->native->pressed = NULL;
    return result;
}

void native_button(Win *w, int id, int x, int y, int width, int height, const char *label, int check) {
    DWORD style = WS_TABSTOP | BS_MULTILINE | (check < 0 ? BS_PUSHBUTTON : BS_AUTOCHECKBOX);
    HWND h = control(w, id, WC_BUTTONW, style, 0, x, y, width, height, NULL);
    if (!h) return;
    SetWindowSubclass(h, button_proc, 1, (DWORD_PTR)w);
    caption(h, label, 1);
    if (check >= 0 && SendMessageW(h, BM_GETCHECK, 0, 0) != check)
        SendMessageW(h, BM_SETCHECK, check ? BST_CHECKED : BST_UNCHECKED, 0);
}

static void prepare_tabs(Win *w, int width) {
    static const char *tabs[] = {"set_gen", "route", "set_client"};
    NativeView *v = w->native;
    HWND h = v->tabs;
    HFONT font = native_font(NULL);
    if ((HFONT)SendMessageW(h, WM_GETFONT, 0, 0) != font)
        SendMessageW(h, WM_SETFONT, (WPARAM)font, TRUE);
    int tw = max(1, (width - sc(28)) / 3), th = sc(24);
    if (v->tab_width != tw || v->tab_height != th) {
        TabCtrl_SetItemSize(h, tw, th);
        v->tab_width = tw;
        v->tab_height = th;
    }
    for (int i = 0; i < 3; i++) {
        wchar_t label[128], old[128];
        TCITEMW item = {0};
        item.mask = TCIF_TEXT;
        item.pszText = old;
        item.cchTextMax = ARRAYSIZE(old);
        widen(loft_t(tabs[i]), label, ARRAYSIZE(label));
        int exists = TabCtrl_GetItem(h, i, &item);
        if (exists && !wcscmp(label, old)) continue;
        item.pszText = label;
        if (exists) TabCtrl_SetItem(h, i, &item);
        else TabCtrl_InsertItem(h, i, &item);
    }
    if (TabCtrl_GetCurSel(h) != w->tab) TabCtrl_SetCurSel(h, w->tab);
}

static void position_settings(Win *w, HWND h, RECT r) {
    RECT prev;
    GetWindowRect(h, &prev);
    MapWindowPoints(NULL, w->hwnd, (POINT *)&prev, 2);
    if (EqualRect(&prev, &r) && (GetWindowLongW(h, GWL_STYLE) & WS_VISIBLE)) return;
    SetWindowPos(h, NULL, r.left, r.top, r.right - r.left, r.bottom - r.top,
                 SWP_NOZORDER | SWP_NOACTIVATE | SWP_SHOWWINDOW | SWP_NOCOPYBITS | SWP_NOREDRAW);
    w->native->moved = 1;
}

/* Use the actual common control's metrics for Classic, visual styles and
   each DPI. Only the dialog inside the frame scrolls on very small screens. */
RECT native_settings_page(Win *w, int width, int height) {
    NativeView *v = w->native;
    int margin = sc(w->compact_rows == 2 ? 4 : w->compact_rows ? 6 : 10);
    int footer = margin * 2 + sc(w->compact_rows ? 24 : 28);
    RECT frame = {margin, margin, width - margin, height - footer};
    RECT page = {0, 0, frame.right - frame.left, frame.bottom - frame.top};
    if (v && v->tabs) {
        if (!draw_mode()) position_settings(w, v->tabs, frame);
        TabCtrl_AdjustRect(v->tabs, FALSE, &page);
    } else {
        page.top += sc(30);
    }
    OffsetRect(&page, frame.left, frame.top);
    if (!draw_mode()) {
        position_settings(w, v->page, page);
        v->in_page = 1;
        w->top = page.top;
        w->bottom = page.bottom;
    }
    return page;
}

void native_settings_footer(Win *w, int width, int height, RECT page, int content) {
    if (draw_mode()) {
        draw_footer(content, page.top + height - page.bottom);
        return;
    }
    NativeView *v = w->native;
    v->in_page = 0;
    v->last = v->page;
    int gap = sc(w->compact_rows == 2 ? 4 : w->compact_rows ? 6 : 10);
    int bh = sc(w->compact_rows ? 24 : 28), bw = (width - 4 * gap) / 3;
    int y = height - gap - bh;
    native_button(w, ID_DEFAULTS, gap, y, bw, bh, loft_t("defaults"), -1);
    native_button(w, ID_JOURNAL, (width - bw) / 2, y, bw, bh, loft_t("journal"), -1);
    native_button(w, ID_ABOUT, width - gap - bw, y, bw, bh, loft_t("about"), -1);
}

/* At the shortest usable height keep every setting visible and expose the
   secondary descriptions through the system tooltip control. */
void native_hint(Win *w, int id, const char *text) {
    NativeView *v = w->native;
    HWND h = GetDlgItem(v->page, id);
    if (!h || !text || !*text) return;
    int i = 0;
    while (i < v->count && v->children[i].hwnd != h) i++;
    if (i == v->count) return;
    if (!v->tips) {
        v->tips = CreateWindowExW(WS_EX_TOPMOST, TOOLTIPS_CLASSW, NULL,
                                  WS_POPUP | TTS_ALWAYSTIP | TTS_NOPREFIX, 0, 0, 0, 0,
                                  w->hwnd, NULL, g.inst, NULL);
        if (!v->tips) return;
    }
    SendMessageW(v->tips, TTM_SETMAXTIPWIDTH, 0, sc(360));
    wchar_t label[768];
    widen(text, label, ARRAYSIZE(label));
    if (v->children[i].hint && !wcscmp(label, v->children[i].hint)) return;
    TOOLINFOW tool = {.cbSize = sizeof tool, .uFlags = TTF_IDISHWND | TTF_SUBCLASS,
                      .hwnd = v->page, .uId = (UINT_PTR)h, .lpszText = _wcsdup(label)};
    if (!tool.lpszText) return;
    SendMessageW(v->tips, v->children[i].hint ? TTM_UPDATETIPTEXTW : TTM_ADDTOOLW, 0, (LPARAM)&tool);
    free(v->children[i].hint);
    v->children[i].hint = tool.lpszText;
}

/* The native drop-down list has no text margin API. Only lay out the
   strings here. Windows still handles the frame, arrow, list and input. */
int native_combo_item(UINT msg, LPARAM lp) {
    if (msg == WM_MEASUREITEM) {
        MEASUREITEMSTRUCT *item = (MEASUREITEMSTRUCT *)lp;
        if (item->CtlType != ODT_COMBOBOX) return FALSE;
        item->itemHeight = sc(20);
        return TRUE;
    }
    DRAWITEMSTRUCT *item = (DRAWITEMSTRUCT *)lp;
    if (item->CtlType != ODT_COMBOBOX) return FALSE;
    HWND h = item->hwndItem;
    HDC dc = item->hDC;
    int saved = SaveDC(dc);
    if (!saved) return FALSE;
    int disabled = item->itemState & (ODS_DISABLED | ODS_GRAYED);
    int selected = !disabled && (item->itemState & ODS_SELECTED);
    int bg = disabled ? COLOR_BTNFACE : selected ? COLOR_HIGHLIGHT : COLOR_WINDOW;
    int fg = disabled ? COLOR_GRAYTEXT : selected ? COLOR_HIGHLIGHTTEXT : COLOR_WINDOWTEXT;
    FillRect(dc, &item->rcItem, GetSysColorBrush(bg));
    if (item->itemID != (UINT)-1) {
        wchar_t text[512];
        int len = ComboBox_GetLBTextLen(h, item->itemID);
        if (len > 0 && len < (int)ARRAYSIZE(text) && ComboBox_GetLBText(h, item->itemID, text) != CB_ERR) {
            RECT r = item->rcItem;
            InflateRect(&r, -sc(6), 0);
            SelectObject(dc, (HFONT)SendMessageW(h, WM_GETFONT, 0, 0));
            SetBkMode(dc, TRANSPARENT);
            SetTextColor(dc, GetSysColor(fg));
            DrawTextW(dc, text, -1, &r, DT_SINGLELINE | DT_VCENTER | DT_NOPREFIX | DT_END_ELLIPSIS);
        }
    }
    if ((item->itemState & (ODS_FOCUS | ODS_NOFOCUSRECT)) == ODS_FOCUS)
        DrawFocusRect(dc, &item->rcItem);
    RestoreDC(dc, saved);
    return TRUE;
}

HWND native_combo(Win *w, int id, int x, int y, int width) {
    DWORD style = WS_TABSTOP | CBS_DROPDOWNLIST | CBS_OWNERDRAWFIXED | CBS_HASSTRINGS | WS_VSCROLL;
    HWND h = control(w, id, WC_COMBOBOXW, style, 0, x, y, width, sc(232), NULL);
    if (!h) return NULL;
    int height = max(sc(20), w->native->line_height + sc(2));
    if (SendMessageW(h, CB_GETITEMHEIGHT, (WPARAM)-1, 0) != height)
        SendMessageW(h, CB_SETITEMHEIGHT, (WPARAM)-1, height);
    if (SendMessageW(h, CB_GETITEMHEIGHT, 0, 0) != height)
        SendMessageW(h, CB_SETITEMHEIGHT, 0, height);
    return h;
}

void native_option(HWND combo, int row, int value, const char *label) {
    wchar_t text[512], old[512];
    if (!combo) return;
    widen(label, text, ARRAYSIZE(text));
    int len = ComboBox_GetLBTextLen(combo, row);
    if (len >= 0) {
        if (len < (int)ARRAYSIZE(old) && ComboBox_GetLBText(combo, row, old) != CB_ERR &&
            !wcscmp(text, old) && ComboBox_GetItemData(combo, row) == value) return;
        ComboBox_DeleteString(combo, row);
    }
    if (ComboBox_InsertString(combo, row, text) == row) ComboBox_SetItemData(combo, row, value);
}

void native_options_end(HWND combo, int count, int selected) {
    if (!combo) return;
    while (ComboBox_GetCount(combo) > count) ComboBox_DeleteString(combo, count);
    if (ComboBox_GetDroppedState(combo)) return;
    int row = -1;
    for (int i = 0; i < count; i++) if (ComboBox_GetItemData(combo, i) == selected) row = i;
    if (ComboBox_GetCurSel(combo) != row) ComboBox_SetCurSel(combo, row);
}

HWND native_list(Win *w, int id, int x, int y, int width, int height) {
    DWORD style = WS_TABSTOP | LVS_REPORT | LVS_NOCOLUMNHEADER | LVS_SINGLESEL | LVS_SHOWSELALWAYS;
    HWND list = control(w, id, WC_LISTVIEWW, style, WS_EX_CLIENTEDGE, x, y, width, height, NULL);
    if (!list) return NULL;
    int profiles = id == NATIVE_PROFILES;
    if (Header_GetItemCount(ListView_GetHeader(list)) == 0) {
        ListView_SetExtendedListViewStyle(list, LVS_EX_FULLROWSELECT | LVS_EX_DOUBLEBUFFER | LVS_EX_LABELTIP);
        LVCOLUMNW col = {0};
        col.mask = LVCF_WIDTH;
        ListView_InsertColumn(list, 0, &col);
        if (profiles) ListView_InsertColumn(list, 1, &col);
    }
    int usable = max(1, width - GetSystemMetrics(SM_CXVSCROLL) - sc(8));
    int rates = profiles && session_count() > 1 ? min(sc(182), usable / 2) : 0;
    if (ListView_GetColumnWidth(list, 0) != usable - rates) ListView_SetColumnWidth(list, 0, usable - rates);
    if (profiles && ListView_GetColumnWidth(list, 1) != rates) ListView_SetColumnWidth(list, 1, rates);
    return list;
}

void native_row(HWND list, int row, int command, const char *text, const char *rate) {
    if (!list) return;
    wchar_t label[512], old[512] = {0};
    widen(text, label, ARRAYSIZE(label));
    LVITEMW item = {0};
    item.iItem = row;
    item.mask = LVIF_TEXT | LVIF_PARAM;
    item.pszText = old;
    item.cchTextMax = ARRAYSIZE(old);
    int exists = ListView_GetItem(list, &item);
    if (!exists || item.lParam != command || !item.pszText || wcscmp(item.pszText, label)) {
        item.lParam = command;
        item.pszText = label;
        if (exists) ListView_SetItem(list, &item);
        else ListView_InsertItem(list, &item);
    }
    if (rate) {
        widen(rate, label, ARRAYSIZE(label));
        ListView_GetItemText(list, row, 1, old, ARRAYSIZE(old));
        if (wcscmp(old, label)) ListView_SetItemText(list, row, 1, label);
    }
}

void native_rows_end(HWND list, int count, int selection) {
    if (!list) return;
    while (ListView_GetItemCount(list) > count) ListView_DeleteItem(list, count);
    if (ListView_GetNextItem(list, -1, LVNI_SELECTED) == selection) return;
    ListView_SetItemState(list, -1, 0, LVIS_SELECTED | LVIS_FOCUSED);
    if (selection >= 0) {
        ListView_SetItemState(list, selection, LVIS_SELECTED | LVIS_FOCUSED, LVIS_SELECTED | LVIS_FOCUSED);
        ListView_EnsureVisible(list, selection, FALSE);
    }
}

static void window_caption(Win *w) {
    const char *key = NULL;
    switch (w->kind) {
    case WK_SET: key = "settings"; break;
    case WK_JOURNAL: key = "journal"; break;
    case WK_ROUTES: key = "nav.split"; break;
    case WK_EDIT: key = w->extra[0] < 0 ? "conn.add" : "edit"; break;
    case WK_ABOUT: key = "about"; break;
    case WK_UPDATE:
        /* This localized title already includes the application name. */
        caption(w->hwnd, loft_t("upd_offer_title"), 0);
        return;
    case WK_FIRST: key = "key.title"; break;
    default: return;
    }
    char title[384];
    snprintf(title, sizeof title, "%s — Loft", loft_t(key));
    caption(w->hwnd, title, 0);
}

/* This is called on data or geometry changes, never during WM_PAINT. */
void native_sync(Win *w) {
    NativeView *v = w->native;
    if (!v || !g.prefs.native_ui || v->busy || IsIconic(w->hwnd)) return;
    RECT rc;
    GetClientRect(w->hwnd, &rc);
    if (rc.right <= 0 || rc.bottom <= 0) return;
    v->busy = 1;
    int previous = g.dpi;
    dpi_select(w->dpi);
    if (w->ed[0] && w->kind != WK_JOURNAL && v->field_font != native_font(NULL)) {
        v->field_font = native_font(NULL);
        v->line_height = font_height(w->hwnd, v->field_font);
    }
    window_caption(w);
    if (v->tips && w->compact_rows != 2) {
        DestroyWindow(v->tips);
        v->tips = NULL;
        for (int i = 0; i < v->count; i++) {
            free(v->children[i].hint);
            v->children[i].hint = NULL;
        }
    }
    v->last = NULL;
    v->label = v->line = v->moved = 0;
    for (int i = 0; i < v->count; i++) v->children[i].used = 0;
    ui_layout(w->hwnd, w, rc.right, rc.bottom);
    for (int i = v->count - 1; i >= 0; i--) {
        if (v->children[i].used) continue;
        HWND h = v->children[i].hwnd;
        int id = GetDlgCtrlID(h);
        if (v->children[i].hint) {
            TOOLINFOW tool = {.cbSize = sizeof tool, .uFlags = TTF_IDISHWND,
                              .hwnd = v->page, .uId = (UINT_PTR)h};
            SendMessageW(v->tips, TTM_DELTOOLW, 0, (LPARAM)&tool);
            free(v->children[i].hint);
        }
        if (v->pressed == h) v->pressed = NULL;
        if (GetFocus() == h) SetFocus(w->hwnd);
        if (id >= 710 && id < 718) ShowWindow(h, SW_HIDE);
        else DestroyWindow(h);
        v->children[i] = v->children[--v->count];
    }
    /* WS_CLIPCHILDREN excludes controls from a parent-only repaint. Queue
       one repaint after positioning, including the native edit borders. */
    if (v->moved)
        RedrawWindow(w->hwnd, &rc, NULL, RDW_INVALIDATE | RDW_ERASE | RDW_FRAME | RDW_ALLCHILDREN);
    dpi_select(previous);
    v->busy = 0;
}

/* Keep the frame still across tab changes. Try all pages at the same
   density, retaining the active page's own range for manual resizing. */
static int form_height(Win *w, int width, int available, int all_pages) {
    if (w->kind != WK_SET) return ui_measure(w, width);
    prepare_tabs(w, width);
    int active = w->tab, full, selected = 0;
    for (w->compact_rows = 0; ; w->compact_rows++) {
        full = 0;
        for (int tab = 0; tab < 3; tab++) {
            w->tab = tab;
            int height = ui_measure(w, width);
            if (tab == active) selected = height;
            full = max(full, height);
        }
        w->tab = active;
        if (full <= available || w->compact_rows == 2) break;
    }
    return all_pages ? full : selected;
}

/* The client can grow a non-client scrollbar. Measure its narrower layout
   once more, keeping the outer size stable and the whole form reachable. */
void native_resize(Win *w) {
    if (!w->native || IsIconic(w->hwnd)) return;
    int fitting = w->fitting;
    w->fitting = 1;
    RECT rc;
    GetClientRect(w->hwnd, &rc);
    int width = rc.right;
    if (GetWindowLongW(w->hwnd, GWL_STYLE) & WS_VSCROLL) width += GetSystemMetrics(SM_CXVSCROLL);
    int full = w->kind == WK_JOURNAL ? rc.bottom : form_height(w, width, rc.bottom, 0);
    if (full > rc.bottom) full = form_height(w, max(1, width - GetSystemMetrics(SM_CXVSCROLL)), rc.bottom, 0);
    w->limit = max(0, full - rc.bottom);
    w->scroll = min(w->scroll, w->limit);
    int page = w->kind == WK_SET ? max(1, rc.bottom - w->footer) : rc.bottom;
    SCROLLINFO si = {sizeof si, SIF_RANGE | SIF_PAGE | SIF_POS, 0, max(0, page + w->limit - 1), page, w->scroll, 0};
    SetScrollInfo(w->hwnd, SB_VERT, &si, TRUE);
    native_sync(w);
    w->fitting = fitting;
}

void native_sizing(Win *w) {
    if (w->native) w->native->manual = 1;
}

void native_fit(Win *w, RECT work) {
    if (!w->native) return;
    if (!w->native->manual && !IsZoomed(w->hwnd)) {
        RECT frame = {0}, r;
        DWORD style = GetWindowLongW(w->hwnd, GWL_STYLE) & ~WS_VSCROLL;
        DWORD ex = GetWindowLongW(w->hwnd, GWL_EXSTYLE);
        typedef BOOL (WINAPI *AdjustForDpi)(LPRECT, DWORD, BOOL, DWORD, UINT);
        AdjustForDpi adjust = (AdjustForDpi)(void *)GetProcAddress(GetModuleHandleW(L"user32.dll"), "AdjustWindowRectExForDpi");
        if (!adjust || !adjust(&frame, style, FALSE, ex, w->dpi)) AdjustWindowRectEx(&frame, style, FALSE, ex);
        int dx = frame.right - frame.left, dy = frame.bottom - frame.top;
        int width = min(sc(w->kind == WK_SET ? 540 : w->width), work.right - work.left - dx - 8);
        int available = work.bottom - work.top - dy - 8;
        int full = w->kind == WK_JOURNAL ? sc(w->height) : form_height(w, width, available, 1);
        int height = min(full, available) + dy;
        width += dx;
        GetWindowRect(w->hwnd, &r);
        if (pop_kind(w->kind)) popup_place(w, width, height);
        else {
            int x = max(work.left, min(r.left, work.right - width));
            int y = max(work.top, min(r.top, work.bottom - height));
            if (r.left != x || r.top != y || r.right - x != width || r.bottom - y != height)
                SetWindowPos(w->hwnd, NULL, x, y, width, height, SWP_NOZORDER | SWP_NOACTIVATE);
        }
    }
    native_resize(w);
}

void native_scroll(Win *w, int action) {
    SCROLLINFO si = {0};
    si.cbSize = sizeof si;
    si.fMask = SIF_ALL;
    if (!GetScrollInfo(w->hwnd, SB_VERT, &si)) return;
    int pos = w->scroll;
    switch (action) {
    case SB_TOP: pos = 0; break;
    case SB_BOTTOM: pos = w->limit; break;
    case SB_LINEUP: pos -= sc(24); break;
    case SB_LINEDOWN: pos += sc(24); break;
    case SB_PAGEUP: pos -= si.nPage; break;
    case SB_PAGEDOWN: pos += si.nPage; break;
    case SB_THUMBTRACK: case SB_THUMBPOSITION: pos = si.nTrackPos; break;
    default: return;
    }
    chrome_scroll(w, pos - w->scroll);
}

/* ID_CONNECT and ID_RESET overlap IDOK/IDCANCEL. Use the Windows tab
   order without translating Return or Escape into those commands. */
int native_key(Win *w, MSG *msg) {
    HWND h = msg->hwnd;
    int key = (int)msg->wParam;
    wchar_t cls[64];
    GetClassNameW(h, cls, ARRAYSIZE(cls));
    if (!lstrcmpiW(cls, WC_COMBOBOXW) && ComboBox_GetDroppedState(h) && key != VK_TAB) return 0;
    if (key == VK_ESCAPE) {
        if (pop_kind(w->kind)) pop_close();
        else chrome_hide(w->hwnd);
        return 1;
    }
    if (key == VK_TAB) {
        HWND next = GetNextDlgTabItem(w->hwnd, h == w->hwnd ? NULL : h, GetKeyState(VK_SHIFT) < 0);
        if (!next) return 0;
        RECT r, rc;
        HWND parent = GetParent(next);
        GetClientRect(parent, &rc);
        GetWindowRect(next, &r);
        MapWindowPoints(NULL, parent, (POINT *)&r, 2);
        int previous = g.dpi;
        dpi_select(w->dpi);
        if (r.top < 0) chrome_scroll(w, r.top - sc(4));
        else if (r.bottom > rc.bottom) chrome_scroll(w, r.bottom - rc.bottom + sc(4));
        dpi_select(previous);
        SendMessageW(w->hwnd, WM_CHANGEUISTATE, MAKEWPARAM(UIS_CLEAR, UISF_HIDEFOCUS), 0);
        SetFocus(next);
        return 1;
    }
    if (key == VK_RETURN && !lstrcmpiW(cls, WC_BUTTONW)) {
        if (!(msg->lParam & (1L << 30))) SendMessageW(h, BM_CLICK, 0, 0);
        return 1;
    }
    if ((key == VK_NEXT || key == VK_PRIOR) && (h == w->hwnd || !lstrcmpiW(cls, WC_BUTTONW))) {
        SendMessageW(w->hwnd, WM_VSCROLL, key == VK_NEXT ? SB_PAGEDOWN : SB_PAGEUP, 0);
        return 1;
    }
    return 0;
}

void native_select(Win *w, int id, int value) {
    if (!w->native || value < 0) return;
    if (id == ID_LANG) ui_command(w->hwnd, w, ID_LANGI + value);
    else if (id == NATIVE_ZONES) ui_command(w->hwnd, w, ID_ZONE + value);
    else if (id == ID_DNS_MODE) {
        if (value <= 2) w->extra[3] = value;
        chrome_fit(w);
    } else ui_choose(w, id, value);
    native_sync(w);
}

void native_command(Win *w, HWND child, int code) {
    NativeView *v = w->native;
    if (!v || v->busy || !child ||
        (GetParent(child) != w->hwnd && (!v->page || GetParent(child) != v->page))) return;
    int id = GetDlgCtrlID(child);
    if (code == CBN_SELCHANGE || code == CBN_SELENDOK) {
        if (code == CBN_SELCHANGE && ComboBox_GetDroppedState(child)) return;
        int row = ComboBox_GetCurSel(child);
        if (row < 0) return;
        int value = (int)ComboBox_GetItemData(child, row);
        /* Changing themes can destroy the combo itself. Unwind its window
           procedure before releasing the control. */
        if (id == ID_APPEARANCE) PostMessageW(w->hwnd, WM_LOFT_CHOICE, id, value);
        else native_select(w, id, value);
    } else if (code == BN_CLICKED && (id < 710 || id >= 718)) {
        if (v->pressed == child && !chrome_same_target(w, id, 0)) return;
        ui_command(w->hwnd, w, id);
        native_sync(w);
    }
}

void native_notify(Win *w, NMHDR *note) {
    if (!w->native || w->native->busy || !note) return;
    if (note->idFrom == NATIVE_TABS && note->code == TCN_SELCHANGE) {
        int tab = TabCtrl_GetCurSel(note->hwndFrom);
        if (tab >= 0 && tab < 3) ui_command(w->hwnd, w, ID_TAB0 + tab);
        native_sync(w);
    } else if ((note->idFrom == NATIVE_PROFILES || note->idFrom == NATIVE_SETS) &&
               note->code == LVN_ITEMCHANGED) {
        NMLISTVIEW *lv = (NMLISTVIEW *)note;
        if (!(lv->uChanged & LVIF_STATE) || !((lv->uNewState ^ lv->uOldState) & LVIS_SELECTED)) return;
        if (lv->uNewState & LVIS_SELECTED) {
            int command = (int)lv->lParam;
            if (note->idFrom == NATIVE_PROFILES && command >= ID_PROF && command < ID_PROF + g.nprof)
                ui_command(w->hwnd, w, command);
            if (note->idFrom == NATIVE_SETS && command >= ID_SET_ROW && command < ID_SET_ROW + g.routes.ns)
                ui_command(w->hwnd, w, command);
        } else if (note->idFrom == NATIVE_SETS && lv->lParam == ID_SET_ROW + w->extra[1]) {
            /* A click in the empty area must clear the deletion target too. */
            w->extra[1] = -1;
        }
    }
}
