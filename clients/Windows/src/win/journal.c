/* Both themes use the same read-only EDIT for wrapping, selection and keys.
   Loft paints a thumb beside it. Windows uses the edit's own scrollbar. */
#include "common.h"
#include <commctrl.h>

static int top_line(HWND ed) {
    return (int)SendMessageW(ed, EM_GETFIRSTVISIBLELINE, 0, 0);
}

static int scroll_range(Win *w) {
    int lines = (int)SendMessageW(w->ed[0], EM_GETLINECOUNT, 0, 0);
    return max(0, lines - w->journal_page);
}

static void scroll_line(Win *w, int line) {
    HWND ed = w->ed[0];
    int last = scroll_range(w);
    int delta = max(0, min(line, last)) - top_line(ed);
    if (delta) SendMessageW(ed, EM_LINESCROLL, 0, delta);
}

/* Anchor by UTF-16 offset, since wrapping changes the visual line numbers. */
static int anchor(Win *w, int selected) {
    int top = top_line(w->ed[0]);
    if (!selected && top >= scroll_range(w)) return -1;
    return (int)SendMessageW(w->ed[0], EM_LINEINDEX, top, 0);
}

static void restore(Win *w, int pos) {
    int line = pos < 0 ? scroll_range(w) : (int)SendMessageW(w->ed[0], EM_LINEFROMCHAR, pos, 0);
    scroll_line(w, line);
}

static int visible_lines(HWND ed) {
    RECT rect = {0};
    TEXTMETRICW tm = {0};
    SendMessageW(ed, EM_GETRECT, 0, (LPARAM)&rect);
    HDC dc = GetDC(ed);
    if (!dc) return 1;
    HFONT old = SelectObject(dc, (HFONT)SendMessageW(ed, WM_GETFONT, 0, 0));
    GetTextMetricsW(dc, &tm);
    SelectObject(dc, old);
    ReleaseDC(ed, dc);
    return max(1, (rect.bottom - rect.top) / max(1, tm.tmHeight));
}

static LRESULT CALLBACK journal_edit(HWND ed, UINT msg, WPARAM wp, LPARAM lp, UINT_PTR id, DWORD_PTR data) {
    Win *w = (Win *)data;
    if (msg == WM_NCDESTROY) RemoveWindowSubclass(ed, journal_edit, id);
    if (msg == WM_MOUSEWHEEL && !g.prefs.native_ui) {
        journal_wheel(w, wp);
        return 0;
    }
    if (msg == WM_SIZE || msg == WM_SETFONT) {
        int pos = anchor(w, 0);
        LRESULT r = DefSubclassProc(ed, msg, wp, lp);
        w->journal_page = visible_lines(ed);
        restore(w, pos);
        return r;
    }
    /* Selection dragging and keyboard navigation also move the viewport. */
    if (!g.prefs.native_ui && (msg == WM_KEYDOWN || msg == EM_SCROLL || msg == EM_LINESCROLL ||
        msg == EM_SCROLLCARET || msg == WM_VSCROLL || msg == WM_TIMER ||
        (msg == WM_MOUSEMOVE && (wp & MK_LBUTTON)))) {
        int top = top_line(ed);
        LRESULT r = DefSubclassProc(ed, msg, wp, lp);
        if (top != top_line(ed)) InvalidateRect(w->hwnd, &w->journal_track, FALSE);
        return r;
    }
    return DefSubclassProc(ed, msg, wp, lp);
}

void journal_create(Win *w) {
    DWORD style = WS_CHILD | ES_MULTILINE | ES_READONLY | ES_AUTOVSCROLL | ES_NOHIDESEL;
    if (g.prefs.native_ui) style |= WS_VSCROLL;
    HWND ed = CreateWindowExW(0, L"EDIT", L"", style, 0, 0, 0, 0, w->hwnd,
                              (HMENU)(INT_PTR)710, g.inst, NULL);
    w->ed[0] = ed;
    if (!ed) return;
    SetWindowSubclass(ed, journal_edit, 1, (DWORD_PTR)w);
    SendMessageW(ed, WM_SETFONT, (WPARAM)g.f_mono, TRUE);
    SendMessageW(ed, EM_SETLIMITTEXT, LOFT_JOURNAL * 244, 0);
}

void journal_theme(Win *w) {
    if (!w->ed[0]) return;
    w->wheel = 0;
    SetRectEmpty(&w->journal_track);
    ShowScrollBar(w->ed[0], SB_VERT, g.prefs.native_ui);
}

int journal_thumb(Win *w, RECT *thumb) {
    if (!w->ed[0] || g.prefs.native_ui || IsRectEmpty(&w->journal_track)) return 0;
    int last = scroll_range(w);
    if (!last) return 0;
    *thumb = w->journal_track;
    int height = thumb->bottom - thumb->top;
    int size = MulDiv(height, w->journal_page, last + w->journal_page);
    size = min(height, max(sc(24), size));
    int top = top_line(w->ed[0]);
    thumb->top += MulDiv(height - size, min(top, last), last);
    thumb->bottom = thumb->top + size;
    return 1;
}

void journal_scroll(Win *w, int y, int down) {
    RECT thumb;
    if (!journal_thumb(w, &thumb)) return;
    if (down) {
        if (y < thumb.top || y >= thumb.bottom) {
            scroll_line(w, top_line(w->ed[0]) + (y < thumb.top ? -1 : 1) * w->journal_page);
        } else w->dragging = 1 + y - thumb.top;
        return;
    }
    int travel = (w->journal_track.bottom - w->journal_track.top) - (thumb.bottom - thumb.top);
    int offset = y - w->journal_track.top - (w->dragging - 1);
    if (travel > 0) scroll_line(w, MulDiv(max(0, min(offset, travel)), scroll_range(w), travel));
}

void journal_wheel(Win *w, WPARAM wp) {
    UINT lines = 3;
    SystemParametersInfoW(SPI_GETWHEELSCROLLLINES, 0, &lines, 0);
    w->wheel += GET_WHEEL_DELTA_WPARAM(wp);
    int steps = w->wheel / WHEEL_DELTA;
    w->wheel %= WHEEL_DELTA;
    if (steps) scroll_line(w, top_line(w->ed[0]) - steps * (int)min(lines, (UINT)w->journal_page));
}

/* The ring may already have overwritten old entries. Remember the lengths
   inserted into the one journal edit, including CRLF but never soft wraps. */
void journal_sync(void) {
    static WORD lengths[LOFT_JOURNAL];
    Win *w = chrome_win(chrome_find(WK_JOURNAL));
    if (!w || !w->ed[0] || w->journal_seen == g.nj) return;
    HWND ed = w->ed[0];
    int first = max(0, g.nj - LOFT_JOURNAL), seen = w->journal_seen;
    DWORD a = 0, b = 0, cut = 0;
    SendMessageW(ed, EM_GETSEL, (WPARAM)&a, (LPARAM)&b);
    int pos = anchor(w, a != b);
    SendMessageW(ed, WM_SETREDRAW, FALSE, 0);
    SendMessageW(ed, EM_SETREADONLY, FALSE, 0);
    if (!g.nj || seen <= first) {
        SetWindowTextW(ed, L"");
        seen = first;
        pos = -1;
    } else {
        for (int i = max(0, seen - LOFT_JOURNAL); i < first; i++) cut += lengths[i % LOFT_JOURNAL];
        if (cut) {
            SendMessageW(ed, EM_SETSEL, 0, cut);
            SendMessageW(ed, EM_REPLACESEL, FALSE, (LPARAM)L"");
        }
    }
    int end = GetWindowTextLengthW(ed);
    SendMessageW(ed, EM_SETSEL, end, end);
    for (int i = seen; i < g.nj; i++) {
        wchar_t line[244];
        int n = widen(g.journal[i % LOFT_JOURNAL], line, 242);
        wcscpy(line + n, L"\r\n");
        lengths[i % LOFT_JOURNAL] = (WORD)(n + 2);
        SendMessageW(ed, EM_REPLACESEL, FALSE, (LPARAM)line);
    }
    SendMessageW(ed, EM_SETREADONLY, TRUE, 0);
    if (pos >= 0) {
        SendMessageW(ed, EM_SETSEL, a > cut ? a - cut : 0, b > cut ? b - cut : 0);
        pos = max(0, pos - (int)cut);
    }
    restore(w, pos);
    w->journal_seen = g.nj;
    SendMessageW(ed, WM_SETREDRAW, TRUE, 0);
    RedrawWindow(ed, NULL, NULL, RDW_INVALIDATE | RDW_FRAME);
    InvalidateRect(w->hwnd, &w->journal_track, FALSE);
}

/* journal_text joins the journal (the in-app log, a ring buffer of
   LOFT_JOURNAL lines in g.journal) into one CRLF-separated string, oldest
   line first. The caller frees the result. */
char *journal_text(void) {
    int count = g.nj < LOFT_JOURNAL ? g.nj : LOFT_JOURNAL;
    int start = g.nj < LOFT_JOURNAL ? 0 : g.nj % LOFT_JOURNAL;
    char *b;
    int i, o = 0;
    b = (char *)malloc((size_t)count * 242u + 1u);
    if (!b) return NULL;
    for (i = 0; i < count; i++) {
        const char *line = g.journal[(start + i) % LOFT_JOURNAL];
        int L = (int)strlen(line);
        memcpy(b + o, line, (size_t)L);
        o += L;
        b[o++] = '\r';
        b[o++] = '\n';
    }
    b[o] = 0;
    return b;
}

/* Save the snapshot taken before the modal dialog starts dispatching events. */
void journal_export(HWND owner, BOOL (WINAPI *choose)(OPENFILENAMEW *)) {
    char *text = journal_text();
    if (!text) { ui_error(owner, "save.error"); return; }
    SYSTEMTIME now;
    wchar_t path[MAX_PATH], title[128];
    GetLocalTime(&now);
    swprintf(path, MAX_PATH, L"Loft-journal-%04d%02d%02d-%02d%02d%02d.log",
             now.wYear, now.wMonth, now.wDay, now.wHour, now.wMinute, now.wSecond);
    widen(loft_t("export"), title, ARRAYSIZE(title));
    OPENFILENAMEW ofn = {0};
    ofn.lStructSize = sizeof ofn;
    ofn.hwndOwner = owner;
    ofn.lpstrTitle = title;
    ofn.lpstrFilter = L"*.log\0*.log\0*.txt\0*.txt\0";
    ofn.lpstrDefExt = L"log";
    ofn.lpstrFile = path;
    ofn.nMaxFile = ARRAYSIZE(path);
    ofn.Flags = OFN_OVERWRITEPROMPT | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR;
    if (choose(&ofn)) {
        if (!file_write(path, text)) ui_error(owner, "save.error");
    } else if (CommDlgExtendedError()) ui_error(owner, "save.error");
    free(text);
}
