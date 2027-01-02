/* Windows client GUI: the layout and command handling of every window kind
   (main, flyout, menu, settings, edit, routes, journal, about, update, first
   run). Layouts use Loft drawing or native Windows controls; commands call
   into session.c and store.c.
   Each layout_* function is immediate-mode: it is run again for every paint,
   every click (to find the control under the mouse) and every size
   measurement, so drawing and hit areas always agree. ui_button style codes
   used here: 1 primary (lamp), 0 plain field, 2 quiet link, 3 left-aligned
   row, 7 selected row. Per-window state lives in Win.tab and Win.extra[]. */
#include "native.h"

/* kinds lists the protocol kinds the edit window cycles through with its
   "Protocol" button. The first six are loft transports; sstp, vless and
   trojan are other protocols that loft-core also speaks. */
static const char *kinds[] = {"get", "ws", "h2", "quic", "h3", "l3", "sstp", "vless", "trojan", "loft-vless", "loft-trojan", "loft-ss"};

/* show_wnd brings a window to the front, restoring it if it is minimized. */
static void show_wnd(HWND h) {
    if (!h) return;
    if (IsIconic(h)) ShowWindow(h, SW_RESTORE);
    chrome_fit(chrome_win(h));
    ShowWindow(h, SW_SHOW);
    InvalidateRect(h, NULL, FALSE);
    SetForegroundWindow(h);
}

/* pname returns the display name of profile i: its name, or its id when the
   name is empty. */
static const char *pname(int i) {
    if (i < 0 || i >= g.nprof) return "";
    return g.prof[i].name[0] ? g.prof[i].name : g.prof[i].id;
}

static const char *running_name(const Sess *s) {
    return *s->running_name ? s->running_name : pname(s->profile);
}

void offer_reconnect(int profile) {
    Sess *s = session_for(profile);
    if (!s || s->user_stop || s->want_spawn ||
        (s->phase != PH_ON && s->phase != PH_CONNECTING)) return;
    uint32_t attempt = s->id;
    s->profile_changed = 1;
    wchar_t text[512], name[LOFT_NAME], message[768];
    widen(pname(profile), name, ARRAYSIZE(name));
    widen(loft_t("profile.reconnect"), text, ARRAYSIZE(text));
    swprintf(message, ARRAYSIZE(message), L"%ls\n\n%ls", name, text);
    if (MessageBoxW(GetActiveWindow(), message, L"Loft", MB_YESNO | MB_ICONQUESTION | MB_DEFBUTTON2) == IDYES)
        session_reconnect(profile, attempt);
    redraw_all();
    tray_update();
}

/* ed_get reads the text of an edit box as trimmed UTF-8. */
static int ed_get(HWND ed, char *d, int n) {
    wchar_t w[1024];
    if (!d || n <= 0 || !ed) return 0;
    d[0] = 0;
    w[0] = 0;
    GetWindowTextW(ed, w, 1024);
    int ok = !w[0] || narrow(w, d, n);
    SecureZeroMemory(w, sizeof w);
    loft_trim(d);
    return ok;
}

/* ed_set puts UTF-8 text into an edit box (NULL means empty). */
static void ed_set(HWND ed, const char *s) {
    wchar_t w[1024];
    if (!ed) return;
    widen(s ? s : "", w, 1024);
    SetWindowTextW(ed, w);
}

/* make_edit creates a shared single-line edit box. secret masks the
   input for keys. Text is checked again against the UTF-8 field capacity. */
static HWND make_edit(HWND parent, int id, int secret) {
    DWORD st = WS_CHILD | ES_AUTOHSCROLL | WS_TABSTOP;
    HWND ed;
    if (secret) st |= ES_PASSWORD;
    ed = CreateWindowExW(0, L"EDIT", L"", st, 0, 0, 0, 0, parent, (HMENU)(INT_PTR)id, g.inst, NULL);
    if (!ed) return NULL;
    SendMessageW(ed, WM_SETFONT, (WPARAM)g.f_ui, TRUE);
    SendMessageW(ed, EM_SETLIMITTEXT, 1023, 0);
    return ed;
}

/* move_ed places an edit box and shows or hides it. The layout functions
   call it on every pass, so it only touches the window when something has
   actually changed, to avoid flicker. */
static void move_ed(HWND ed, int x, int y, int w, int h, int show) {
    RECT r;
    if (!ed || draw_mode() != 0) return;
    Win *owner = chrome_win(GetAncestor(ed, GA_ROOT));
    if (owner && owner->native) {
        if (show) native_edit(owner, ed, x, y, w, h);
        return;
    }
    if (show && owner) {
        draw_item(ID_NATIVE + GetDlgCtrlID(ed) - 710, x, y, w, h);
        if (y < owner->top || y + h > owner->bottom) show = 0;
    }
    if (w < 1) w = 1;
    if (h < 1) h = 1;
    GetWindowRect(ed, &r);
    MapWindowPoints(NULL, GetParent(ed), (POINT *)&r, 2);
    if (r.left != x || r.top != y || (r.right - r.left) != w || (r.bottom - r.top) != h)
        SetWindowPos(ed, NULL, x, y, w, h, SWP_NOZORDER | SWP_NOACTIVATE);
    if (show && !IsWindowVisible(ed)) ShowWindow(ed, SW_SHOW);
    if (!show && IsWindowVisible(ed)) ShowWindow(ed, SW_HIDE);
}

/* phase_name returns the translated label for a session phase (PH_*). */
static const char *phase_name(int ph) {
    if (ph == PH_ON) return loft_t("pill_on");
    if (ph == PH_CONNECTING) return loft_t("connecting");
    if (ph == PH_ERR) return loft_t("err");
    if (ph == PH_HELD) return loft_t("route.held");
    return loft_t("pill_off");
}

/* action_name returns the label of the main connect button for the current
   overall phase: Disconnect, Cancel, Retry or Connect. */
static const char *action_name(void) {
    Sess *s = session_primary();
    int ph = s ? s->phase : PH_OFF;
    if (ph == PH_ON) return loft_t("disconnect");
    if (ph == PH_CONNECTING) return loft_t("cancel");
    if (ph == PH_ERR && (g.active < 0 || s->profile == g.active)) return loft_t("retry");
    return loft_t("connect");
}

static void rate_row(int x, int *y, int width, const Sess *s) {
    char rate[144];
    loft_format_rates(rate, sizeof rate, s->up, s->down, g.prefs.rate_bits);
    ui_text(x, *y, width, sc(16), rate, C_STONE, g.f_small,
            DT_LEFT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS);
    *y += sc(18);
}

/* fmt_up formats how long the session has been up as m:ss. Empty unless the
   session is on. */
static void fmt_up(char *d, int n, Sess *s) {
    unsigned sec;
    if (!d || n <= 0) return;
    d[0] = 0;
    if (!s || !s->up_since || s->phase != PH_ON || session_phase() == PH_HELD) return;
    sec = (GetTickCount() - s->up_since) / 1000u;
    snprintf(d, (size_t)n, "%u:%02u", sec / 60u, sec % 60u);
}

/* row_kv draws one "label ... value" info row (label from a translation key)
   and moves *y down past it. */
static void row_kv(int x, int *y, int w, const char *key, const char *val) {
    int h = sc(28);
    ui_text(x, *y, w / 2 - sc(4), h, loft_t(key), C_MUTE, g.f_small, DT_LEFT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS);
    ui_text(x + w / 2, *y, w / 2, h, val ? val : "", C_SNOW, g.f_ui, DT_RIGHT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS);
    *y += h;
}

/* field lays out a labelled text field: the caption, then the edit box
   moved into place under it. Moves *y down past the field. */
static void field(HWND ed, int x, int *y, int w, const char *label) {
    int caption = max(sc(18), ui_wrap_height(label, w, g.f_small));
    ui_text(x, *y, w, caption, label, C_MUTE, g.f_small, DT_LEFT | DT_WORDBREAK);
    *y += caption + sc(2);
    ui_field(ed, x, *y, w, sc(34));
    if (g.prefs.native_ui) move_ed(ed, x, *y + sc(2), w, sc(26), 1);
    else move_ed(ed, x + sc(10), *y + sc(7), w - 2 * sc(10), sc(20), 1);
    *y += sc(44);
}

/* copy_utf puts UTF-8 text on the Windows clipboard as Unicode text. */
static void copy_utf(HWND owner, const char *s) {
    int nw;
    HGLOBAL mem;
    wchar_t *w;
    if (!s) return;
    nw = MultiByteToWideChar(CP_UTF8, 0, s, -1, NULL, 0);
    if (nw <= 0) return;
    mem = GlobalAlloc(GMEM_MOVEABLE, (SIZE_T)nw * sizeof(wchar_t));
    if (!mem) return;
    w = (wchar_t *)GlobalLock(mem);
    if (!w) {
        GlobalFree(mem);
        return;
    }
    MultiByteToWideChar(CP_UTF8, 0, s, -1, w, nw);
    GlobalUnlock(mem);
    if (!OpenClipboard(owner)) {
        GlobalFree(mem);
        return;
    }
    EmptyClipboard();
    if (!SetClipboardData(CF_UNICODETEXT, mem)) GlobalFree(mem);
    CloseClipboard();
}

/* Let translated descriptions wrap to their actual height, including
   high-DPI displays with a work area narrower than the design width. */
static void paragraph(int x, int *y, int width, const char *text, COLORREF ink, HFONT font, unsigned align) {
    int h = ui_wrap_height(text, width, font);
    ui_text(x, *y, width, h, text, ink, font, align | DT_WORDBREAK);
    *y += h + sc(10);
}

/* layout_status draws the status block shared by the main window and the
   tray flyout: the connection name, phase and uptime, traffic, the connect
   button, the hold and service notices, the connection picker row, the info
   rows (external IP, overlay address, front, route, SOCKS) and, in multi
   mode, one row per other session. Moves *y down past the block. */
static void layout_status(int x, int *y, int w, int compact) {
    Sess *s = session_primary();
    char line[256], up[32];
    int ph = session_phase();
    int i;
    const char *shown = (s && s->profile >= 0) ? running_name(s) : (g.active >= 0 ? pname(g.active) : loft_t("pop_off"));
    if (ph == PH_ON) snprintf(line, sizeof line, "%s · %s", loft_t("profile.online"), shown);
    else loft_strlcpy(line, sizeof line, shown);
    ui_text(x, *y, w, sc(28), line, C_SNOW, g.f_title, DT_LEFT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS);
    *y += sc(28);
    fmt_up(up, (int)sizeof up, s);
    snprintf(line, sizeof line, "%s%s%s", phase_name(ph), up[0] ? "  " : "", up);
    ui_text(x, *y, w, sc(18), line, (ph == PH_ERR || ph == PH_HELD) ? C_ERR : (ph == PH_ON ? C_OK : C_STONE), g.f_small, DT_LEFT | DT_VCENTER | DT_SINGLELINE);
    *y += sc(22);
    if (s && (s->phase == PH_ON || s->phase == PH_CONNECTING)) rate_row(x, y, w, s);
    *y += sc(8);
    if (s && s->profile_changed && (ph == PH_ON || ph == PH_CONNECTING))
        paragraph(x, y, w, loft_t("profile.pending"), C_STONE, g.f_small, DT_LEFT);
    Sess *install = session_needs_service();
    if (install && install == s)
        ui_button(ID_INSTALL, x, *y, w, sc(36), loft_t(g.service_state == SVC_MIGRATE ? "svc.move" : "svc.install"), 1);
    else ui_button(ID_CONNECT, x, *y, w, sc(36), action_name(), 1);
    if (session_count() > 1) {
        *y += sc(42);
        ui_button(ID_STOP_ALL, x, *y, w, sc(32), loft_t("stop.all"), 0);
    }
    *y += sc(46);
    /* "Reset routes" is offered while hold keeps the network closed. */
    if (ph == PH_HELD || g.held) {
        ui_button(ID_RESET, x, *y, w, sc(28), loft_t("route.reset"), 0);
        *y += sc(32);
        paragraph(x, y, w, loft_t("held.note"), C_ERR, g.f_small, DT_LEFT);
    }
#ifdef LOFT_STORE
    if (g.active >= 0 && g.active < g.nprof && g.prof[g.active].tun) {
        paragraph(x, y, w, loft_t("store.tun"), C_STONE, g.f_small, DT_LEFT);
    }
#else
    if (install) {
        paragraph(x, y, w, loft_t(g.service_state == SVC_MIGRATE ? "svc.move_need" : "svc.need"), C_STONE, g.f_small, DT_LEFT);
        if (install != s) {
            ui_button(ID_INSTALL, x, *y, w, sc(28), loft_t(g.service_state == SVC_MIGRATE ? "svc.move" : "svc.install"), 0);
            *y += sc(34);
        }
    }
#endif
    /* Info rows; simple mode hides the technical ones. */
    int other = s && s->profile != g.active && g.active >= 0 && !session_for(g.active);
    snprintf(line, sizeof line, "%s    %s", loft_t(g.active >= 0 ? "profile.selected" : "profile.pick"), g.active >= 0 ? pname(g.active) : "");
    int action = other ? sc(108) : 0;
    ui_button(ID_CONN_ROW, x, *y, w - action, sc(32), line, 3);
    if (other) ui_button(ID_SELECTED, x + w - action, *y, action, sc(32), loft_t("connect"), 0);
    *y += sc(38);
    ui_line(x, *y - sc(3), w);
    if (g.prefs.ext_ip) {
        const char *v = "";
        if (s && s->ext_ip[0]) v = s->ext_ip;
        else if (s && s->ext_busy) v = "...";
        row_kv(x, y, w, s && !s->owns_tun ? "ext.socks" : "ext.windows", v);
    }
    if (!g.prefs.simple) {
        row_kv(x, y, w, "overlay", (s && s->overlay[0]) ? s->overlay : "");
        row_kv(x, y, w, "front", (s && s->front[0]) ? s->front : "");
        const char *mode = g.prefs.defroute ? (g.prefs.split ? "route.except" : "route.full")
                                             : (g.prefs.split ? "route.selected" : "route.overlay");
        if (!s || s->phase == PH_OFF || s->phase == PH_ERR) mode = "pref.off";
        else if (!s->owns_tun && !s->want_tun) mode = "socks";
        else if (s->routed && !s->primary) mode = "route.overlay";
        if (session_edit_pending()) mode = "route.pending";
        row_kv(x, y, w, "route", loft_t(mode));
    }
    row_kv(x, y, w, "socks", session_socks_label(s));
    /* Other sessions get clickable rows with ids ID_SESSION + slot (see ui_command). */
    if (compact) {
        for (i = 0; i < LOFT_SESS; i++) {
            if (!g.sess[i].used || g.sess[i].profile < 0 || !g.sess[i].phase || &g.sess[i] == s) continue;
            snprintf(line, sizeof line, "%s   %s   %s", loft_t(g.sess[i].phase == PH_ERR ? "retry" :
                     g.sess[i].phase == PH_CONNECTING ? "cancel" : "disconnect"),
                     g.sess[i].owns_tun || g.sess[i].want_tun ? "TUN" : "SOCKS", running_name(&g.sess[i]));
            ui_button(ID_SESSION + i, x, *y, w, sc(24), line, 3);
            *y += sc(26);
            if (g.sess[i].phase == PH_ON) rate_row(x, y, w, &g.sess[i]);
        }
    }
}

/* layout_fly draws the tray flyout: the status block and an
   Open / Settings / Quit footer. */
static void layout_fly(int ww) {
    int x = sc(18);
    int y = sc(16) - draw_offset();
    int w = ww - 2 * x;
    int tw;
    layout_status(x, &y, w, 1);
    y = draw_footer(y, sc(50));
    y += sc(6);
    ui_line(x, y, w);
    y += sc(8);
    tw = w / 3;
    ui_button(ID_OPEN, x, y, tw, sc(26), loft_t("open"), 2);
    ui_button(ID_SETTINGS, x + tw, y, tw, sc(26), loft_t("settings"), 2);
    ui_button(ID_QUIT, x + 2 * tw, y, tw, sc(26), loft_t("quit"), 2);
}

static void menu_divider(int ww, int *y) {
    ui_line(sc(8), *y + sc(6), ww - 2 * sc(8));
    *y += sc(14);
}

/* The tray uses one popup for both pages. Settings has its own picker. */
static void layout_lang(int ww, int in_menu) {
    int y = sc(8) - draw_offset();
    if (in_menu) {
        ui_menu_row(ID_MENU_BACK, ww, &y, loft_t("back"), MENU_BACK);
        menu_divider(ww, &y);
    }
    int cur = loft_lang_index(loft_l10n_lang());
    for (int i = 0; i < LOFT_LANGS; i++) {
        if (!loft_lang_available(i)) continue;
        ui_menu_row(ID_LANGI + i, ww, &y, loft_lang_native(i), i == cur ? MENU_CHECK : MENU_PLAIN);
    }
}

static const char *profile_action(const Sess *s) {
    return loft_t(!s ? "connect" : s->phase == PH_ON ? "disconnect" :
                  s->phase == PH_CONNECTING ? "cancel" : "retry");
}

static void append_entry(HMENU menu, int id, const char *label, int checked, HMENU sub) {
    wchar_t text[512], escaped[1024];
    widen(label, text, ARRAYSIZE(text));
    int n = 0;
    for (int i = 0; text[i]; i++) {
        if (text[i] == '&') escaped[n++] = '&';
        escaped[n++] = text[i] < 32 ? ' ' : text[i];
    }
    escaped[n] = 0;
    if (!AppendMenuW(menu, MF_STRING | (checked ? MF_CHECKED : 0) | (sub ? MF_POPUP : 0),
                     sub ? (UINT_PTR)sub : (UINT_PTR)id, escaped) && sub) DestroyMenu(sub);
}

static HMENU profile_menu(void) {
    HMENU menu = CreatePopupMenu();
    if (!menu) return NULL;
    for (int i = 0; i < g.nprof; i++) {
        HMENU actions = CreatePopupMenu();
        if (!actions) continue;
        append_entry(actions, ID_PROF + i, loft_t("profile.pick"), g.active == i, NULL);
        append_entry(actions, ID_RUN + i, profile_action(session_for(i)), 0, NULL);
        append_entry(actions, ID_EDIT_ROW + i, loft_t("edit"), 0, NULL);
        append_entry(menu, 0, pname(i), g.active == i, actions);
    }
    if (g.nprof) AppendMenuW(menu, MF_SEPARATOR, 0, NULL);
    append_entry(menu, ID_IMPORT, loft_t("import"), 0, NULL);
    append_entry(menu, ID_ADD, loft_t("conn.add"), 0, NULL);
    return menu;
}

static void menu_entry(HMENU menu, int id, int ww, int *y, const char *label, MenuMark mark) {
    if (!menu) {
        if (id) ui_menu_row(id, ww, y, label, mark);
        else menu_divider(ww, y);
        return;
    }
    if (!id) { AppendMenuW(menu, MF_SEPARATOR, 0, NULL); return; }
    HMENU sub = NULL;
    if (id == ID_CONN_ROW) sub = profile_menu();
    if (id == ID_LANG) {
        sub = CreatePopupMenu();
        int cur = loft_lang_index(loft_l10n_lang());
        if (sub) for (int i = 0; i < LOFT_LANGS; i++) {
            if (loft_lang_available(i)) append_entry(sub, ID_LANGI + i, loft_lang_native(i), i == cur, NULL);
        }
    }
    if (mark != MENU_NEXT || sub) append_entry(menu, id, label, mark == MENU_CHECK, sub);
}

/* Both presentations use the same commands, ordering and service state. */
static void layout_menu(int ww, HMENU menu) {
    int y = sc(8) - draw_offset();
    char lab[200];
    const char *nm = g.active >= 0 ? pname(g.active) : "";
    Sess *s = session_primary();
    if (s && s->profile >= 0 && (s->phase != PH_ERR || g.active < 0)) nm = running_name(s);
    Sess *install = session_needs_service();
    if (!install || install != s) {
        snprintf(lab, sizeof lab, "%s   %s", action_name(), nm);
        menu_entry(menu, ID_CONNECT, ww, &y, lab, MENU_PLAIN);
    }
    if (install) {
        snprintf(lab, sizeof lab, "%s   %s", loft_t(g.service_state == SVC_MIGRATE ? "svc.move" : "svc.install"), pname(install->profile));
        menu_entry(menu, ID_INSTALL, ww, &y, lab, MENU_PLAIN);
    }
    if (session_count() > 1) menu_entry(menu, ID_STOP_ALL, ww, &y, loft_t("stop.all"), MENU_PLAIN);
    menu_entry(menu, ID_CONN_ROW, ww, &y, loft_t("conns"), MENU_NEXT);
    menu_entry(menu, 0, ww, &y, NULL, MENU_PLAIN);
    menu_entry(menu, ID_OPEN, ww, &y, loft_t("open"), MENU_PLAIN);
    menu_entry(menu, ID_SETTINGS, ww, &y, loft_t("settings"), MENU_PLAIN);
    menu_entry(menu, ID_SPLIT_GO, ww, &y, loft_t("split"), g.prefs.split ? MENU_CHECK : MENU_PLAIN);
    menu_entry(menu, ID_ROUTES, ww, &y, loft_t("nav.split"), MENU_PLAIN);
    menu_entry(menu, ID_JOURNAL, ww, &y, loft_t("journal"), MENU_PLAIN);
    menu_entry(menu, 0, ww, &y, NULL, MENU_PLAIN);
    menu_entry(menu, ID_LANG, ww, &y, loft_t("menu_lang"), MENU_NEXT);
    menu_entry(menu, ID_ABOUT, ww, &y, loft_t("menu_about"), MENU_PLAIN);
    menu_entry(menu, 0, ww, &y, NULL, MENU_PLAIN);
    menu_entry(menu, ID_QUIT, ww, &y, loft_t("menu_quit"), MENU_PLAIN);
}

HMENU native_menu(int profiles) {
    if (profiles) return profile_menu();
    HMENU menu = CreatePopupMenu();
    if (menu) layout_menu(0, menu);
    return menu;
}

/* Selection never launches a process. Each profile has its own explicit
   start/stop action and editor, independently of the primary session. */
static void profile_rows(Win *w, int x, int *y, int width, const Sess *primary) {
    HWND list = NULL;
    if (g.prefs.native_ui && g.nprof) {
        int h = sc(8 + 22 * min(6, max(2, g.nprof)));
        if (!draw_mode()) list = native_list(w, NATIVE_PROFILES, x, *y, width, h);
        *y += h + sc(6);
    }
    int edit = min(sc(78), width / 4), action = min(sc(112), width / 3);
    for (int i = 0; i < g.nprof; i++) {
        Sess *s = session_for(i);
        const char *action_label = profile_action(s);
        int name = width - edit - action;
        char label[256];
        if (s && (s->phase == PH_ON || s->phase == PH_CONNECTING))
            snprintf(label, sizeof label, "%s%s · %s", s->profile_changed ? loft_t("profile.previous") :
                     s->phase == PH_ON ? loft_t("profile.online") : loft_t("connecting"),
                     !g.prefs.multi ? "" : s->primary ? " · TUN ★" :
                     s->owns_tun || s->want_tun ? " · TUN" : " · SOCKS", pname(i));
        else loft_strlcpy(label, sizeof label, pname(i));
        if (g.prefs.native_ui) {
            char rate[144] = "";
            if (primary && s && s != primary && s->phase == PH_ON)
                loft_format_rates(rate, sizeof rate, s->up, s->down, g.prefs.rate_bits);
            native_row(list, i, ID_PROF + i, label, rate);
            continue;
        }
        ui_button(ID_PROF + i, x, *y, name, sc(32), label, g.active == i ? 7 : 3);
        ui_button(ID_RUN + i, x + name, *y, action, sc(32), action_label, s ? 0 : 2);
        ui_button(ID_EDIT_ROW + i, x + name + action, *y, edit, sc(32), loft_t("edit"), 2);
        *y += sc(36);
        /* The main window already shows the primary rate above the list.
           Keep the standalone profile picker compact. */
        if (primary && s && s != primary && s->phase == PH_ON) rate_row(x, y, width, s);
    }
    if (g.prefs.native_ui && g.nprof) {
        native_rows_end(list, g.nprof, g.active);
        if (g.active >= 0 && g.active < g.nprof) {
            int half = (width - sc(8)) / 2;
            ui_button(ID_RUN + g.active, x, *y, half, sc(26), profile_action(session_for(g.active)), 0);
            ui_button(ID_EDIT_ROW + g.active, x + width - half, *y, half, sc(26), loft_t("edit"), 0);
            *y += sc(34);
        }
    }
}

static void layout_list(int ww) {
    int x = sc(8), y = sc(8) - draw_offset(), w = ww - sc(16);
    profile_rows(NULL, x, &y, w, NULL);
    if (g.nprof == 0) {
        paragraph(x, &y, w, loft_t("import.body"), C_MUTE, g.f_small, DT_LEFT);
    }
    y = draw_footer(y, sc(42));
    y += sc(4);
    ui_button(ID_IMPORT, x, y, w / 2, sc(28), loft_t("import"), 2);
    ui_button(ID_ADD, x + w / 2, y, w / 2, sc(28), loft_t("conn.add"), 2);
}

/* layout_main draws the main window: title bar, status block, the profile
   list (hidden in simple mode) with Import / Add, and a footer with
   Journal, Split routing and Settings. */
static void layout_main(HWND hwnd, Win *w, int ww, int hh) {
    int x = sc(22);
    int y = ui_bar(ww, 1) + sc(12);
    int bw = ww - 2 * x;
    (void)hwnd;
    (void)w;
    (void)hh;
    layout_status(x, &y, bw, g.prefs.simple);
    if (!g.prefs.simple) {
        y += sc(8);
        ui_line(x, y, bw);
        y += sc(8);
        profile_rows(w, x, &y, bw, session_primary());
        y = draw_footer(y, sc(84));
        ui_button(ID_IMPORT, x, y, bw / 2 - sc(4), sc(26), loft_t("import"), 2);
        ui_button(ID_ADD, x + bw / 2 + sc(4), y, bw / 2 - sc(4), sc(26), loft_t("conn.add"), 2);
        y += sc(34);
    }
    if (g.prefs.simple) y = draw_footer(y, sc(50));
    y += sc(6);
    ui_line(x, y, bw);
    y += sc(8);
    ui_button(ID_JOURNAL, x, y, bw / 3, sc(26), loft_t("journal"), 2);
    ui_button(ID_ROUTES, x + bw / 3, y, bw / 3, sc(26), loft_t("nav.split"), 2);
    ui_button(ID_SETTINGS, x + 2 * bw / 3, y, bw / 3, sc(26), loft_t("settings"), 2);
}

/* toggle_row draws a switch with title and subtitle and moves *y past it. */
static void toggle_row(int id, int x, int *y, int w, int on, const char *title, const char *sub) {
    *y += ui_toggle(id, x, *y, w, on, title, sub);
}

static const char *const dock_modes[] = {"always", "window", "never"};
static const char *const dock_names[] = {"dock_always", "dock_window", "dock_never"};
static int dock_index(void) {
    for (int i = 0; i < 3; i++)
        if (loft_streq(g.prefs.taskbar, dock_modes[i])) return i;
    return 1;
}

static const char *const modes[] = {"dns.system", "dns.server", "dns.custom"};

static const char *option_label(int id, int i) {
    if (id == ID_APPEARANCE) return i ? loft_t("appearance.system") : "Loft";
    if (id == ID_KIND) return kinds[i];
    if (id == ID_DOCK) return loft_t(dock_names[i]);
    if (id == ID_LANG) return loft_lang_native(i);
    if (id == ID_DNS_MODE) return loft_t(modes[i]);
    return loft_t(i ? "u_kbit" : "u_kb");
}

static int selected_option(Win *owner, int id) {
    if (id == ID_APPEARANCE) return g.prefs.native_ui;
    if (id == ID_KIND && owner) return owner->extra[1];
    if (id == ID_DOCK) return dock_index();
    if (id == ID_LANG) return loft_lang_index(loft_l10n_lang());
    if (id == ID_DNS_MODE && owner) return owner->extra[3];
    return g.prefs.rate_bits;
}

void ui_combo(Win *w, int id, int x, int y, int width) {
    HWND combo = native_combo(w, id, x, y, width);
    int count = id == ID_LANG ? LOFT_LANGS : id == ID_KIND ? (int)ARRAYSIZE(kinds) : id == ID_DOCK || id == ID_DNS_MODE ? 3 : 2;
    int rows = 0;
    for (int i = 0; i < count; i++) {
        if (id == ID_LANG && !loft_lang_available(i)) continue;
        native_option(combo, rows++, i, option_label(id, i));
    }
    native_options_end(combo, rows, selected_option(w, id));
}

/* Reuse the language popup for other selectors, with the same checkmark
   column, keyboard navigation and placement beside the source field. */
static void layout_choices(Win *w, int ww) {
    int id = w->extra[0], y = sc(8) - draw_offset();
    if (id == ID_LANG) { layout_lang(ww, 0); return; }
    Win *owner = chrome_win(w->anchor);
    int count = id == ID_KIND ? (int)ARRAYSIZE(kinds) : id == ID_DOCK ? 3 : 2;
    int selected = selected_option(owner, id);
    for (int i = 0; i < count; i++)
        ui_menu_row(ID_OPTION + i, ww, &y, option_label(id, i), selected == i ? MENU_CHECK : MENU_PLAIN);
}

#ifndef LOFT_STORE
static int service_settings(int x, int y, int width) {
    int state = g.service_state;
    int install = state == SVC_ABSENT || state == SVC_MIGRATE;
    int upgrade = state == SVC_LEGACY;
    int remove = service_managed(state);
    int in_use = session_count() || g.held || g.service_in_use;
    const char *status = state == SVC_ABSENT ? "svc.need" :
                         state == SVC_MIGRATE ? "svc.move_need" :
                         upgrade ? "svc.legacy" :
                         state == SVC_OTHER ? "svc.other" :
                         state == SVC_UNKNOWN ? "svc.checking" :
                         remove ? "svc.installed" : "svc.unavailable";
    if (g.service_busy) status = "svc.busy";
    else if (update_busy(&g.update)) status = "svc.updating";
    else if ((remove || upgrade) && in_use) status = "svc.disconnect";
    else if (g.service_failed) status = "svc.failed";
    ui_line(x, y, width);
    y += sc(10);
    ui_text(x, y, width, sc(22), loft_t("svc.title"), C_SNOW, g.f_med, DT_LEFT | DT_SINGLELINE);
    y += sc(22);
    paragraph(x, &y, width, loft_t(status), g.service_failed ? C_ERR : C_STONE, g.f_small, DT_LEFT);
    if (g.service_busy || update_busy(&g.update) || ((remove || upgrade) && in_use) || (!install && !remove && !upgrade)) return y;
    if (upgrade) ui_button(ID_UPGRADE_SERVICE, x, y, width, sc(30), loft_t("svc.upgrade"), 1);
    int bw = install && remove ? (width - sc(8)) / 2 : width;
    if (install)
        ui_button(ID_INSTALL, x, y, bw, sc(30), loft_t(state == SVC_MIGRATE ? "svc.move" : "svc.install"), 0);
    if (remove)
        ui_button(ID_REMOVE_SERVICE, x + width - bw, y, bw, sc(30), loft_t("svc.remove"), 0);
    return y + sc(38);
}
#endif

static void settings_field(Win *w, int i, int x, int *y, int width, const char *label) {
    if (g.prefs.native_ui && w->compact_rows == 2) {
        int caption = min(width / 2, sc(168));
        int text = ui_wrap_height(label, caption, g.f_small), field_h = sc(26);
        int h = max(field_h, text);
        ui_text(x, *y + (h - text) / 2, caption, text, label, C_MUTE, g.f_small, DT_LEFT | DT_WORDBREAK);
        move_ed(w->ed[i], x + caption + sc(8), *y + (h - field_h) / 2, width - caption - sc(8), field_h, 1);
        *y += h + sc(6);
    } else field(w->ed[i], x, y, width, label);
}

/* settings_rows lays out the three settings pages: general
   (start with Windows, taskbar, simple mode, units, language, updates,
   file associations), route (default route, failover, hold, split routing)
   and client (auto-connect, reconnect, multi mode, shared SOCKS and its
   port, external IP lookup). The two edit boxes belong to the client tab
   and are hidden on the others. */
static int settings_rows(Win *w, int x, int y, int bw) {
    if (w->tab == 0) {
#ifndef LOFT_STORE
        toggle_row(ID_LOGIN, x, &y, bw, g.prefs.login, loft_t("login"), loft_t("login_d"));
#endif
        y += ui_choice(ID_DOCK, x, y, bw, loft_t("dock"), loft_t("dock_d"), loft_t(dock_names[dock_index()]));
        y += ui_choice(ID_APPEARANCE, x, y, bw, loft_t("appearance"), loft_t("appearance.d"),
                       g.prefs.native_ui ? loft_t("appearance.system") : "Loft");
        toggle_row(ID_SIMPLE, x, &y, bw, g.prefs.simple, loft_t("simple"), loft_t("simple_d"));
        y += ui_choice(ID_RATE, x, y, bw, loft_t("rate_unit"), loft_t("rate_unit_d"),
                       loft_t(g.prefs.rate_bits ? "u_kbit" : "u_kb"));
        y += ui_choice(ID_LANG, x, y, bw, loft_t("lang"), loft_t("lang_d"),
                       loft_lang_native(loft_lang_index(loft_l10n_lang())));
#ifndef LOFT_STORE
        toggle_row(ID_UPD, x, &y, bw, g.prefs.update_check, loft_t("upd_launch"), loft_t("upd_launch_d"));
#endif
        toggle_row(ID_DIAG, x, &y, bw, g.prefs.diag, loft_t("diag"), loft_t("diag_d"));
#ifndef LOFT_STORE
        toggle_row(ID_ASSOC_F, x, &y, bw, g.prefs.assoc_file, loft_t("assoc_file"), loft_t("assoc_file_d"));
        toggle_row(ID_ASSOC_L, x, &y, bw, g.prefs.assoc_link, loft_t("assoc_link"), loft_t("assoc_link_d"));
#endif
        move_ed(w->ed[0], 0, 0, 1, 1, 0);
        move_ed(w->ed[1], 0, 0, 1, 1, 0);
    } else if (w->tab == 1) {
        toggle_row(ID_DEFROUTE, x, &y, bw, g.prefs.defroute, loft_t("default_route"), loft_t("default_route_d"));
        toggle_row(ID_FAILOVER, x, &y, bw, g.prefs.failover, loft_t("failover"), loft_t("failover_d"));
        toggle_row(ID_HOLD, x, &y, bw, g.prefs.hold, loft_t("hold"), loft_t("hold_d"));
        toggle_row(ID_SPLIT_GO, x, &y, bw, g.prefs.split, loft_t("split"), loft_t("split_d"));
        int tight = g.prefs.native_ui && w->compact_rows == 2;
        y += sc(tight ? 4 : 10);
        ui_button(ID_ROUTES, x, y, bw, sc(tight ? 26 : 32), loft_t("nav.split"), 0);
        y += sc(tight ? 30 : 42);
#ifndef LOFT_STORE
        y = service_settings(x, y, bw);
#endif
        move_ed(w->ed[0], 0, 0, 1, 1, 0);
        move_ed(w->ed[1], 0, 0, 1, 1, 0);
    } else {
        toggle_row(ID_AUTO, x, &y, bw, g.prefs.auto_connect, loft_t("auto"), loft_t("auto_d"));
        toggle_row(ID_RECONN, x, &y, bw, g.prefs.reconnect, loft_t("reconnect"), loft_t("reconnect_d"));
        toggle_row(ID_MULTI, x, &y, bw, g.prefs.multi, loft_t("multi"), loft_t("multi_d"));
        toggle_row(ID_SOCKSHR, x, &y, bw, g.prefs.socks_share, loft_t("socks_share"), loft_t("socks_share_d"));
        y += sc(8);
        settings_field(w, 0, x, &y, bw, loft_t("socks_port"));
        toggle_row(ID_EXTIP, x, &y, bw, g.prefs.ext_ip, loft_t("ext_ip"), loft_t("ext_ip_d"));
        y += sc(8);
        settings_field(w, 1, x, &y, bw, loft_t("ext_ip_url"));
    }
    return y;
}

static void layout_settings(Win *w, int ww, int hh) {
    if (g.prefs.native_ui) {
        RECT page = native_settings_page(w, ww, hh);
        int pad = sc(w->compact_rows ? 6 : 12);
        int y = settings_rows(w, pad, pad - draw_offset(), max(1, page.right - page.left - 2 * pad));
        native_settings_footer(w, ww, hh, page, y + pad);
        return;
    }
    int x = sc(22);
    int y = ui_bar(ww, 1) + sc(14);
    int bw = ww - 2 * x;
    int reset = min(bw / 2, sc(128));
    ui_text(x, y, bw - reset - sc(8), sc(30), loft_t("settings"), C_SNOW, g.f_title,
            DT_LEFT | DT_VCENTER | DT_SINGLELINE | DT_END_ELLIPSIS);
    ui_button(ID_DEFAULTS, x + bw - reset, y, reset, sc(30), loft_t("defaults"), 0);
    y += sc(44);
    const char *tabs[] = {"set_gen", "route", "set_client"};
    int gap = sc(6);
    for (int i = 0; i < 3; i++) {
        int left = (bw + gap) * i / 3;
        int right = (bw + gap) * (i + 1) / 3 - gap;
        ui_button(ID_TAB0 + i, x + left, y, right - left, sc(32), loft_t(tabs[i]), w->tab == i);
    }
    y = settings_rows(w, x, draw_body(ww, y + sc(42)), bw);
    y = draw_footer(y, sc(50)) + sc(8);
    ui_button(ID_JOURNAL, x, y, bw / 2, sc(32), loft_t("journal"), 2);
    ui_button(ID_ABOUT, x + bw / 2, y, bw / 2, sc(32), loft_t("about"), 2);
}

/* layout_edit draws the profile editor. Window state: extra[0] is the
   profile index (-1 for a new one), extra[1] the index into kinds, extra[2]
   the TUN switch. Edit boxes 0-7 hold name, URL, path, key, SOCKS, DNS,
   SNI and user. */
static void layout_edit(HWND hwnd, Win *w, int ww, int hh) {
    int x = sc(22);
    int y = ui_bar(ww, 1) + sc(8);
    int bw = ww - 2 * x;
    int ki = w->extra[1];
    (void)hwnd;
    (void)hh;
    if (ki < 0 || ki >= (int)ARRAYSIZE(kinds)) ki = 0;
    field(w->ed[0], x, &y, bw, loft_t("name"));
    field(w->ed[1], x, &y, bw, loft_t("url"));
    field(w->ed[2], x, &y, bw, loft_t("path"));
    field(w->ed[3], x, &y, bw, loft_t("key"));
    y += ui_choice(ID_KIND, x, y, bw, loft_t("proto"), NULL, kinds[ki]);
#ifdef LOFT_STORE
    w->extra[2] = 0;
    int message = ui_wrap_height(loft_t("store.tun"), bw, g.f_small);
    ui_text(x, y, bw, message, loft_t("store.tun"), C_STONE, g.f_small, DT_LEFT | DT_WORDBREAK);
    y += message;
#else
    y += ui_toggle(ID_TUN, x, y, bw, w->extra[2] ? 1 : 0, loft_t("edit.tun"), loft_t("edit.tun.d"));
#endif
    y += sc(8);
    field(w->ed[4], x, &y, bw, loft_t("socks"));
    if (g.prefs.native_ui) {
        if (!draw_mode()) ui_combo(w, ID_DNS_MODE, x, y, bw);
    } else ui_button(ID_DNS_MODE, x, y, bw, sc(32), loft_t(modes[w->extra[3]]), 0);
    y += sc(38);
    if (w->extra[3] == 2) field(w->ed[5], x, &y, bw, loft_t("dns.addresses"));
    else move_ed(w->ed[5], 0, 0, 0, 0, 0);
    paragraph(x, &y, bw, loft_t("dns.next"), C_MUTE, g.f_small, DT_LEFT);
    field(w->ed[6], x, &y, bw, loft_t("edit.vless.sni"));
    field(w->ed[7], x, &y, bw, loft_t("sstp_user"));
    y = draw_footer(y, sc(w->extra[0] >= 0 ? 72 : 40));
    ui_button(ID_SAVE, x, y, w->extra[0] >= 0 ? bw / 2 - sc(4) : bw, sc(30), loft_t("save"), 1);
    if (w->extra[0] >= 0) ui_button(ID_DELETE, x + bw / 2 + sc(4), y, bw / 2 - sc(4), sc(30), loft_t("delete"), 0);
    y += sc(36);
    if (w->extra[0] >= 0) ui_button(ID_EXPORT, x, y, bw, sc(26), loft_t("export"), 2);
}

/* layout_first draws the first-run window: name, URL and key fields, an
   Import button and Continue. */
static void layout_first(HWND hwnd, Win *w, int ww, int hh) {
    int x = sc(22);
    int y = ui_bar(ww, 1) + sc(16);
    int bw = ww - 2 * x;
    (void)hwnd;
    (void)hh;
    ui_text(x, y, bw, sc(24), loft_t("key.title"), C_SNOW, g.f_semi, DT_LEFT | DT_SINGLELINE);
    y += sc(28);
    paragraph(x, &y, bw, loft_t("key.body"), C_STONE, g.f_ui, DT_LEFT);
    field(w->ed[0], x, &y, bw, loft_t("name"));
    field(w->ed[1], x, &y, bw, loft_t("url"));
    field(w->ed[2], x, &y, bw, loft_t("key"));
    paragraph(x, &y, bw, loft_t("key.hint"), C_MUTE, g.f_small, DT_LEFT);
    ui_button(ID_IMPORT, x, y, bw, sc(28), loft_t("import.pick"), 0);
    y += sc(36);
    ui_button(ID_CONT, x, y, bw, sc(32), loft_t("continue"), 1);
}

/* Both windows use the same operation. A busy action is a label, so it
   drops out of both hit testing and the keyboard navigation order. */
static int update_action(Win *w, int x, int y, int width) {
    char label[256];
    const char *error = update_error_key(&g.update);
    update_label(&g.update, label, sizeof label);
    if (g.service_busy && g.update.version[0]) {
        ui_text(x, y, width, sc(36), loft_t("svc.busy"), C_STONE, g.f_small, DT_CENTER | DT_VCENTER | DT_SINGLELINE);
    } else if (update_busy(&g.update)) {
        int progress = g.update.phase == UV_DOWNLOADING && g.update.percent >= 0;
        if (g.prefs.native_ui && progress) {
            ui_text(x, y, width, sc(22), label, C_PAPER, g.f_med, DT_CENTER | DT_SINGLELINE);
            if (!draw_mode()) native_progress(w, x, y + sc(24), width, g.update.percent);
        } else {
            ui_field(NULL, x, y, width, sc(36));
            ui_text(x, y, width, sc(36), label, C_PAPER, g.f_med, DT_CENTER | DT_VCENTER | DT_SINGLELINE);
            if (progress)
                ui_fill(x + sc(10), y + sc(32), MulDiv(width - sc(20), g.update.percent, 100), sc(2), g.br_lamp);
        }
    } else {
        int install = g.update.version[0] != 0;
        ui_button(install ? ID_DOWNLOAD : ID_CHECK_UPDATE, x, y, width, sc(36), label, install ? 1 : 0);
    }
    int bottom = y + sc(36);
    if (error) {
        int h = ui_wrap_height(loft_t(error), width, g.f_small);
        ui_text(x, y + sc(40), width, h, loft_t(error), C_ERR, g.f_small, DT_CENTER | DT_WORDBREAK);
        bottom = y + sc(40) + h;
    }
    return bottom;
}

/* Match the Mac HeartView grid. Whole device pixels keep the heart crisp
   even at fractional scaling and on Windows 7 without an emoji font. */
static void about_credit(int ww, int y) {
    const char *left = "Made with love", *right = "by A³";
    int a = ui_text_width(left, g.f_small), b = ui_text_width(right, g.f_small);
    int h = sc(20), gap = sc(4), box = sc(12);
    int x = (ww - a - b - box - 2 * gap) / 2;
    unsigned align = DT_VCENTER | DT_SINGLELINE;
    ui_text(x, y, a, h, left, C_MUTE, g.f_small, align);
    x += a + gap;
    ui_text(x + box + gap, y, b, h, right, C_MUTE, g.f_small, align);
    int u = max(1, min(box / 7, sc(10) / 6));
    x += (box - 7 * u) / 2;
    /* Most of the gold sits above the midpoint of the six-cell box.
       Lower the grid by one cell to centre its visual weight on the text. */
    y += (h - 6 * u) / 2 + u;
    ui_heart(x, y, u);
}

/* AboutWindow.swift uses a 360 x 420 body below the title bar. Keep
   Windows' extra protocol row and let narrow windows and translations grow. */
static void layout_about(Win *w, int ww) {
    (void)w; /* The Store build omits update_action. */
    static const char *names[] = {"about.loft", "about.sstp", "about.vless", "about.trojan"};
    static const char *values[] = {"about.loft.v", "about.sstp.v", "about.vless.v", "about.trojan.v"};
    int top = ui_bar(ww, 1), x = sc(28), bw = ww - 2 * x;
    unsigned center = DT_CENTER | DT_VCENTER | DT_SINGLELINE;
    ui_app_icon((ww - sc(72)) / 2, top + sc(8), sc(72));
    ui_text(x, top + sc(84), bw, sc(28), "loft", C_SNOW, g.f_title, center);
    ui_text(x, top + sc(112), bw, sc(18), LOFT_VERSION, C_MUTE, g.f_med, center);
    ui_text(x, top + sc(132), bw, sc(16), loft_t("protos"), C_MUTE, g.f_small, center);

    int pad = sc(16), gap = sc(10), y = top + sc(150);
    int space = ww - 2 * pad - gap;
    int longest = ui_text_width(loft_t(values[0]), g.f_mono);
    int key = max(sc(52), min(sc(70), space - longest));
    int value = max(1, space - key);
    for (unsigned i = 0; i < ARRAYSIZE(names); i++) {
        const char *text = loft_t(values[i]);
        int h = ui_wrap_height(text, value, g.f_mono);
        ui_text(pad, y, key, sc(18), loft_t(names[i]), C_MUTE, g.f_med, DT_RIGHT | DT_SINGLELINE);
        ui_text(pad + key + gap, y, value, h, text, C_SNOW, g.f_mono, DT_LEFT | DT_WORDBREAK);
        y += max(sc(18), h);
    }
    const char *blurb = loft_t("blurb");
    int lines = ui_wrap_height(blurb, bw, g.f_ui);
    y += sc(6);
    ui_text(x, y, bw, lines, blurb, C_STONE, g.f_ui, DT_CENTER | DT_WORDBREAK);
    y += max(sc(48), lines);
#ifndef LOFT_STORE
    int bottom = update_action(w, x, y + sc(37), bw);
    y = max(y + sc(110), bottom + sc(4));
#else
    y += sc(14);
#endif
    about_credit(ww, y);
}

/* Only the automatic check at launch may present this offer. */
static void layout_update(Win *w, int ww) {
    int x = sc(24), y = ui_bar(ww, 1) + sc(18), bw = ww - 2 * x;
    ui_text(x, y, bw, sc(24), loft_t("upd_offer_title"), C_SNOW, g.f_semi, DT_CENTER | DT_SINGLELINE);
    y += sc(34);
    paragraph(x, &y, bw, loft_t("upd_offer_body"), C_STONE, g.f_ui, DT_CENTER);
    int bottom = update_action(w, x, y, bw);
    y = max(y + sc(76), bottom + sc(4));
    if (update_busy(&g.update)) return;
    ui_button(ID_LATER, x, y, bw, sc(26), loft_t("upd_later"), 2);
    y += sc(34);
    ui_toggle(ID_QUIET, x, y, bw, !g.prefs.update_check, loft_t("upd_quiet"), loft_t("upd_quiet_d"));
}

static void repaint_update(void) {
    int kinds[] = {WK_ABOUT, WK_UPDATE, WK_SET};
    for (int i = 0; i < 3; i++) {
        HWND h = chrome_find(kinds[i]);
        if (!h || !IsWindowVisible(h)) continue;
        Win *w = chrome_win(h);
        if (w->native || (kinds[i] != WK_SET && g.update.phase != UV_DOWNLOADING)) chrome_fit(w);
        if (!w->native) InvalidateRect(h, NULL, FALSE);
        if (g.update.phase == UV_RELAUNCH) UpdateWindow(h);
    }
}

void ui_update_event(UpdatePhase phase, const char *detail) {
    if (detail && phase != UV_AVAILABLE) journal_add(detail);
    int launch = g.prefs.update_check && !IsWindowVisible(chrome_find(WK_ABOUT));
    if (update_result(&g.update, phase, detail, launch)) open_update();
    repaint_update();
}

void ui_update_progress(int percent) {
    if (g.update.phase != UV_DOWNLOADING || percent < -1 || percent > 100) return;
    if (percent == 100) g.update.phase = UV_INSTALLING;
    g.update.percent = percent;
    repaint_update();
}

/* Equal widths and gaps, with any spare pixels in the outer margins. */
static void layout_journal(Win *w, int ww, int hh) {
    int y = ui_bar(ww, 1) + sc(8), x = sc(12), inset = sc(10);
    int gap = sc(8), bh = sc(32), bottom = hh - x - bh;
    int width = ww - 2 * x;
    int cols = width < sc(500) ? 2 : 4;
    int row = cols == 2 ? bottom - bh - gap : bottom;
    int bw = (width - (cols - 1) * gap) / cols;
    int left = (ww - cols * bw - (cols - 1) * gap) / 2;
    int eh = max(sc(40), row - y - sc(12));
    int gutter = sc(20);
    ui_field(w->ed[0], x, y, width, eh);
    if (g.prefs.native_ui) move_ed(w->ed[0], x, y, width, eh, 1);
    else {
        move_ed(w->ed[0], x + inset, y + inset, width - inset - gutter, eh - 2 * inset, 1);
        if (!draw_mode()) {
            SetRect(&w->journal_track, ww - x - gutter, y + inset, ww - x - sc(2), y + eh - inset);
            ui_journal_scroll(w);
        }
    }
    static const struct { int id; const char *label; } actions[] = {
        {ID_JOURNAL_COPY, "copy"}, {ID_EXPORT, "export"},
        {ID_DELETE, "clear_log"}, {ID_JOURNAL_CLOSE, "win.close"}
    };
    for (int i = 0; i < (int)ARRAYSIZE(actions); i++) {
        int bx = left + (i % cols) * (bw + gap);
        int by = row + (i / cols) * (bh + gap);
        ui_button(actions[i].id, bx, by, bw, bh, loft_t(actions[i].label), actions[i].id == ID_JOURNAL_CLOSE);
    }
}

/* layout_routes draws the split-routing editor. A zone is a named group of
   address sets with one default direction (through the tunnel or direct);
   a set is one named CIDR. The window shows the zone tabs, the direction
   button, a "pull" button when the zone has a repository URL, the zone's
   sets (ids ID_SET_ROW + set index), and fields to add a set. Window
   state: extra[0] is the selected zone, extra[1] the selected set. */
static void layout_routes(HWND hwnd, Win *w, int ww, int hh) {
    int x = sc(22);
    int y = ui_bar(ww, 1) + sc(14);
    int bw = ww - 2 * x;
    int zi = w->extra[0];
    int i;
    (void)hwnd;
    (void)hh;
    if (g.routes_invalid || session_edit_pending()) {
        paragraph(x, &y, bw, loft_t(g.routes_invalid ? "routes.load_failed" : "route.pending"), C_STONE, g.f_small, DT_LEFT);
    }
    if (zi < 0 || zi >= g.routes.nz) zi = 0;
    w->extra[0] = zi;
    if (g.prefs.native_ui && g.routes.nz) {
        if (!draw_mode()) {
            HWND combo = native_combo(w, NATIVE_ZONES, x, y, bw);
            for (i = 0; i < g.routes.nz; i++)
                native_option(combo, i, i, g.routes.zones[i].name[0] ? g.routes.zones[i].name : g.routes.zones[i].id);
            native_options_end(combo, g.routes.nz, zi);
        }
        y += sc(34);
    } else for (i = 0; i < g.routes.nz; i++) {
        ui_button(ID_ZONE + i, x, y, bw, sc(32), g.routes.zones[i].name[0] ? g.routes.zones[i].name : g.routes.zones[i].id, i == zi ? 1 : 0);
        y += sc(38);
    }
    if (g.routes.nz > 0) {
        ui_button(ID_DIR, x, y, bw, sc(26), loft_t(g.routes.zones[zi].def_via ? "split.via" : "split.bypass"), 0);
        y += sc(30);
        if (g.routes.zones[zi].repo[0]) {
            ui_text(x, y, bw, sc(16), g.routes.zones[zi].repo, C_MUTE, g.f_small, DT_LEFT | DT_SINGLELINE | DT_END_ELLIPSIS);
            y += sc(18);
            ui_button(ID_PULL, x, y, bw, sc(24), loft_t("split.repo.pull"), 2);
            y += sc(28);
        }
    }
    HWND sets = NULL;
    int count = 0, selected = -1;
    if (g.prefs.native_ui) {
        if (!draw_mode()) sets = native_list(w, NATIVE_SETS, x, y, bw, sc(190));
        y += sc(194);
    }
    for (i = 0; g.routes.nz > 0 && i < g.routes.ns; i++) {
        char lab[160];
        if (!loft_streq(g.routes.sets[i].zone, g.routes.zones[zi].id)) continue;
        const LoftSet *item = &g.routes.sets[i];
        snprintf(lab, sizeof lab, "%s%s  %s", !strcmp(item->src, "ignore") ? "− " :
                 !strcmp(item->src, "repo") ? "↓ " : "", item->name, item->cidr);
        if (g.prefs.native_ui) {
            if (w->extra[1] == i) selected = count;
            native_row(sets, count++, ID_SET_ROW + i, lab, NULL);
            continue;
        }
        ui_button(ID_SET_ROW + i, x, y, bw, sc(28), lab, w->extra[1] == i ? 7 : 3);
        y += sc(30);
    }
    native_rows_end(sets, count, selected);
    y += sc(6);
    field(w->ed[0], x, &y, bw, loft_t("split.add.name"));
    field(w->ed[1], x, &y, bw, loft_t("split.add.net"));
    y = draw_footer(y, sc(70));
    ui_button(ID_ADD, x, y, bw / 2 - sc(4), sc(28), loft_t("split.add.go"), 1);
    ui_button(ID_DELETE, x + bw / 2 + sc(4), y, bw / 2 - sc(4), sc(28), loft_t("split.del"), 0);
    y += sc(34);
    ui_button(ID_BAT, x, y, bw, sc(26), loft_t("split.import.title"), 2);
}

/* ui_create makes the native edit boxes a window kind needs, right after
   chrome.c creates the window. Ids start at 710. The settings window is
   filled with the current SOCKS port and external IP URL. */
void ui_create(HWND hwnd, Win *w) {
    int i;
    if (!w) return;
    if (w->kind == WK_EDIT) {
        for (i = 0; i < 8; i++) w->ed[i] = make_edit(hwnd, 710 + i, i == 3);
    } else if (w->kind == WK_FIRST) {
        for (i = 0; i < 3; i++) w->ed[i] = make_edit(hwnd, 710 + i, i == 2);
    } else if (w->kind == WK_SET) {
        char port[16];
        w->ed[0] = make_edit(hwnd, 710, 0);
        w->ed[1] = make_edit(hwnd, 711, 0);
        snprintf(port, sizeof port, "%d", g.prefs.socks_port > 0 ? g.prefs.socks_port : 1080);
        ed_set(w->ed[0], port);
        ed_set(w->ed[1], g.prefs.ext_ip_url);
    } else if (w->kind == WK_JOURNAL) {
        journal_create(w);
    } else if (w->kind == WK_ROUTES) {
        w->ed[0] = make_edit(hwnd, 710, 0);
        w->ed[1] = make_edit(hwnd, 711, 0);
        w->extra[0] = 0;
        w->extra[1] = -1;
    }
}

/* ui_layout runs the layout function for the window's kind. The same call
   paints, hit-tests or measures, depending on the mode set in draw.c. */
void ui_layout(HWND hwnd, Win *w, int ww, int hh) {
    if (!w || ww <= 0 || (g.prefs.native_ui && !draw_mode() && !w->native)) return;
    draw_view(w, ww, hh);
    switch (w->kind) {
    case WK_MAIN: layout_main(hwnd, w, ww, hh); break;
    case WK_FLY: layout_fly(ww); break;
    case WK_LIST: layout_list(ww); break;
    case WK_MENU:
        if (w->showing_languages) layout_lang(ww, 1);
        else layout_menu(ww, NULL);
        break;
    case WK_LANG: layout_choices(w, ww); break;
    case WK_SET: layout_settings(w, ww, hh); break;
    case WK_EDIT: layout_edit(hwnd, w, ww, hh); break;
    case WK_ABOUT: layout_about(w, ww); break;
    case WK_JOURNAL: layout_journal(w, ww, hh); break;
    case WK_ROUTES: layout_routes(hwnd, w, ww, hh); break;
    case WK_UPDATE: layout_update(w, ww); break;
    case WK_FIRST: layout_first(hwnd, w, ww, hh); break;
    default: break;
    }
    draw_end();
}

/* ui_measure runs the layout in measure mode and returns the content
   height plus a margin, so popups can be sized to fit. */
int ui_measure(Win *w, int ww) {
    int b;
    draw_set_mode(2);
    ui_layout(NULL, w, ww, 800);
    b = draw_bottom();
    draw_set_mode(0);
    return b + sc(w->kind == WK_ABOUT ? 14 : 10);
}

/* Try smaller margins before scrolling. Always start at normal spacing when
   changing tabs, language, DPI or monitor. */
int ui_fit_height(Win *w, int width, int available) {
    w->compact_rows = 0;
    int full = ui_measure(w, width);
    if (w->kind == WK_SET && !g.prefs.native_ui && full > available) {
        w->compact_rows = 1;
        full = ui_measure(w, width);
    }
    return full;
}

/* ui_click runs the layout in hit mode and returns the id of the control
   under (x, y), or 0. */
int ui_click(HWND hwnd, Win *w, int x, int y, int ww, int hh) {
    int id;
    hit_begin(x, y);
    ui_layout(hwnd, w, ww, hh);
    id = hit_id();
    draw_set_mode(0);
    return id;
}

void ui_error(HWND owner, const char *key) {
    wchar_t text[512];
    const char *msg = loft_t(key);
    journal_add(msg);
    widen(msg, text, 512);
    MessageBoxW(owner, text, L"Loft", MB_OK | MB_ICONWARNING);
}

static int commit_prefs(HWND owner, LoftPrefs previous) {
    if (store_save_prefs()) return 1;
    g.prefs = previous;
    ui_error(owner, "save.error");
    return 0;
}

/* Validate once on a command or close. Losing focus while showing a
   warning must not re-enter this function. */
int ui_capture(Win *w) {
    char port[16], url[LOFT_URL];
    if (!w || w->kind != WK_SET || w->tab != 2 || g.quit) return 1;
    if (!ed_get(w->ed[0], port, sizeof port) || !ed_get(w->ed[1], url, sizeof url)) {
        ui_error(w->hwnd, "field.long");
        return 0;
    }
    long n = strtol(port, NULL, 10);
    int prefix = loft_starts(url, "https://") ? 8 : loft_starts(url, "http://") ? 7 : 0;
    if (n <= 0 || n > 65535 || port[strspn(port, "0123456789")] ||
        !prefix || !url[prefix] || url[prefix] == '/' || strpbrk(url, " \t\r\n")) {
        ui_error(w->hwnd, "settings.invalid");
        return 0;
    }
    if (g.prefs.socks_port == n && loft_streq(g.prefs.ext_ip_url, url)) return 1;
    LoftPrefs prev = g.prefs;
    g.prefs.socks_port = (int)n;
    loft_strlcpy(g.prefs.ext_ip_url, sizeof g.prefs.ext_ip_url, url);
    return commit_prefs(w->hwnd, prev);
}

void ui_choose(Win *owner, int id, int index) {
    if (!owner || index < 0 || selected_option(owner, id) == index) return;
    if (owner->kind == WK_EDIT && id == ID_KIND && index >= 0 && index < (int)ARRAYSIZE(kinds)) {
        owner->extra[1] = index;
    } else if (owner->kind == WK_SET) {
        LoftPrefs prev = g.prefs;
        if (id == ID_DOCK && index < 3)
            loft_strlcpy(g.prefs.taskbar, sizeof g.prefs.taskbar, dock_modes[index]);
        else if (id == ID_RATE && index < 2) g.prefs.rate_bits = index;
        else if (id == ID_APPEARANCE && index < 2) g.prefs.native_ui = index;
        else return;
        if (!commit_prefs(owner->hwnd, prev)) return;
        if (id == ID_DOCK) chrome_taskbar();
        if (prev.native_ui != g.prefs.native_ui) chrome_theme();
    }
    redraw_all();
}

static void run_profile(int profile) {
    Sess *s = session_for(profile);
    if (s && (s->phase == PH_ON || s->phase == PH_CONNECTING))
        session_disconnect_slot((int)(s - g.sess));
    else if (profile >= 0) session_connect(profile);
    else if (g.nprof) list_popup(chrome_find(WK_MAIN));
    else open_edit(-1);
}

static void do_connect(void) {
    Sess *s = session_primary();
    if (s && (s->phase == PH_ON || s->phase == PH_CONNECTING)) session_disconnect_active();
    else run_profile(g.active >= 0 || !s ? g.active : s->profile);
}

/* drop_profile deletes profile i after a confirmation. Its sessions are
   stopped and detached, and sessions of later profiles have their index
   shifted down to match the shorter list. */
static void drop_profile(HWND owner, int i) {
    wchar_t msg[256], title[64];
    int s;
    if (i < 0 || i >= g.nprof) return;
    widen(loft_t("delete"), title, 64);
    widen(pname(i), msg, 256);
    if (MessageBoxW(owner, msg, title, MB_OKCANCEL | MB_ICONWARNING) != IDOK) return;
    LoftProfile removed = g.prof[i];
    if (!store_delete_profile(i)) { ui_error(owner, "save.error"); return; }
    for (s = 0; s < LOFT_SESS; s++) {
        if (!g.sess[s].used) continue;
        if (g.sess[s].profile == i) {
            session_disconnect_slot(s);
            g.sess[s].profile = -1;
        } else if (g.sess[s].profile > i) g.sess[s].profile--;
    }
    session_profile_changed(&removed, TC_FORGET);
    SetWindowTextW(g.wins[WK_EDIT].ed[3], L"");
    ShowWindow(owner, SW_HIDE);
}

/* Stage edits outside g.prof. The welcome form uses the same validation
   and persistence as the editor, with only three fields. */
static int save_edit(Win *w) {
    int first = w->kind == WK_FIRST;
    int idx = first ? -1 : w->extra[0];
    int ki = first ? 0 : w->extra[1];
    if (idx >= g.nprof || ki < 0 || ki >= (int)ARRAYSIZE(kinds)) return 0;
    LoftParsed ps = {0};
    LoftProfile *p = &ps.p;
    if (idx < 0) loft_profile_clear(p);
    else *p = g.prof[idx];
    int key_field = first ? 2 : 3;
    const char *error = NULL;
    if (!ed_get(w->ed[0], p->name, sizeof p->name) ||
        !ed_get(w->ed[1], p->url, sizeof p->url) ||
        !ed_get(w->ed[key_field], ps.key, sizeof ps.key) ||
        (!first && (!ed_get(w->ed[2], p->path, sizeof p->path) ||
                    !ed_get(w->ed[4], p->socks, sizeof p->socks) ||
                    !ed_get(w->ed[5], p->dns, sizeof p->dns) ||
                    !ed_get(w->ed[6], p->sni, sizeof p->sni) ||
                    !ed_get(w->ed[7], p->user, sizeof p->user)))) error = "field.long";
    else if (!p->url[0]) error = "need_key";
    else if (idx < 0 && g.nprof == LOFT_PROFILES) error = "profiles.full";
    if (!error && !first) {
        p->dns_system = w->extra[3] != 0;
        if (w->extra[3] == 2) {
            char normalized[sizeof p->dns];
            if (tc_dns(normalized, sizeof normalized, p->dns) != 1 || !*normalized)
                error = "dns.invalid";
            else loft_strlcpy(p->dns, sizeof p->dns, normalized);
        } else if (p->dns_system) p->dns[0] = 0;
        if (!p->dns[0]) p->dns_replace = 0;
    }
    if (!error) {
        if (!p->name[0]) loft_strlcpy(p->name, sizeof p->name, "Loft");
        if (!p->socks[0] && idx < 0) loft_strlcpy(p->socks, sizeof p->socks, "auto");
        if (!loft_streq(p->kind, kinds[ki])) {
            p->fronts[0] = p->ws_path[0] = p->h2_path[0] = p->h3_path[0] = 0;
            p->quic = loft_streq(kinds[ki], "quic");
        }
        loft_strlcpy(p->kind, sizeof p->kind, kinds[ki]);
        if (loft_streq(p->kind, "ws")) loft_strlcpy(p->ws_path, sizeof p->ws_path, p->path);
        if (loft_streq(p->kind, "h2")) loft_strlcpy(p->h2_path, sizeof p->h2_path, p->path);
        if (loft_streq(p->kind, "h3")) loft_strlcpy(p->h3_path, sizeof p->h3_path, p->path);
        p->tun = first || w->extra[2];
        if (!loft_normalize(&ps)) error = "profile.invalid";
        else if (!ps.key[0] && (idx < 0 || !g.prof[idx].has_key)) error = "need_key";
    }
    int updated_key = idx >= 0 && *ps.key;
    int renamed = idx >= 0 && !loft_streq(g.prof[idx].name, ps.p.name);
    if (!error) {
        if (idx < 0) idx = store_add_parsed(&ps);
        else if (!store_update_profile(idx, &ps)) idx = -1;
        if (idx < 0) error = "save.error";
    }
    loft_wipe(ps.key, sizeof ps.key);
    if (error) { ui_error(w->hwnd, error); return 0; }
    ed_set(w->ed[key_field], "");
    w->extra[0] = idx;
    if (renamed) session_profile_changed(&g.prof[idx], TC_RENAME);
    if (updated_key) offer_reconnect(idx);
    tray_update();
    return 1;
}

static void first_continue(HWND hwnd, Win *w) {
    if (!save_edit(w)) return;
    ShowWindow(hwnd, SW_HIDE);
    open_main();
}

static int commit_routes(HWND owner, const LoftRoutes *next) {
    const char *error = session_edit_routing(&g.prefs, next);
    if (error) { ui_error(owner, error); return 0; }
    /* Indices from the previous list may now belong to another zone. */
    Win *editor = &g.wins[WK_ROUTES];
    editor->extra[1] = -1;
    editor->focus = editor->pressed = 0;
    redraw_all();
    return 1;
}

static void delete_set(Win *w) {
    int idx = w->extra[1];
    if (idx < 0 || idx >= g.routes.ns || w->extra[0] < 0 || w->extra[0] >= g.routes.nz ||
        !loft_streq(g.routes.sets[idx].zone, g.routes.zones[w->extra[0]].id)) return;
    LoftRoutes next = g.routes;
    if (!strcmp(next.sets[idx].src, "repo")) {
        /* Keep a tombstone so the next refresh cannot undo a deletion. */
        loft_strlcpy(next.sets[idx].src, sizeof next.sets[idx].src, "ignore");
    } else {
        next.ns--;
        memmove(next.sets + idx, next.sets + idx + 1, (size_t)(next.ns - idx) * sizeof next.sets[0]);
        memset(&next.sets[next.ns], 0, sizeof next.sets[0]);
    }
    commit_routes(w->hwnd, &next);
}

/* Pull is the job for pull_worker: which zone to refresh and from what URL. */
typedef struct Pull {
    int zone;
    char url[512];
} Pull;

/* pull_worker downloads a zone's address list from its repository URL on a
   background thread and posts the body (NULL on failure) back as
   WM_LOFT_PULL. */
static DWORD WINAPI pull_worker(LPVOID arg) {
    Pull *p = (Pull *)arg;
    char *body = NULL;
    if (!http_get(p->url, &body, 20000)) {
        free(body);
        body = NULL;
    }
    if (!PostMessageW(g.msg, WM_LOFT_PULL, (WPARAM)p->zone, (LPARAM)body)) free(body);
    free(p);
    return 0;
}

void routes_pulled(int zone, char *body) {
    HWND owner = chrome_find(WK_ROUTES);
    LoftRoutes next = g.routes;
    if (!body) ui_error(owner, "err_no_reply");
    else if (zone < 0 || zone >= next.nz ||
             !loft_routes_import_bat(&next, next.zones[zone].id, body)) ui_error(owner, "routes.invalid");
    else commit_routes(owner, &next);
    free(body);
}

/* import_bat imports a .bat file of "route ADD" commands into the selected
   zone, replacing its earlier repository entries, then saves and re-applies
   routes. */
static void import_bat(HWND owner, Win *w) {
    wchar_t file[MAX_PATH];
    OPENFILENAMEW ofn;
    char *text;
    int zi;
    file[0] = 0;
    memset(&ofn, 0, sizeof ofn);
    ofn.lStructSize = sizeof ofn;
    ofn.hwndOwner = owner;
    ofn.lpstrFilter = L"bat\0*.bat\0All\0*.*\0";
    ofn.lpstrFile = file;
    ofn.nMaxFile = MAX_PATH;
    ofn.Flags = OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST;
    if (!GetOpenFileNameW(&ofn)) return;
    text = file_read(file);
    zi = w->extra[0];
    if (!text) ui_error(owner, "routes.invalid");
    else routes_pulled(zi, text);
}

/* defaults_apply resets prefs to defaults but keeps the language and the
   active profile and leaves first run marked as done, then re-applies the settings that
   touch Windows (file associations, start with Windows, taskbar). */
static void defaults_apply(Win *w) {
    LoftPrefs prev = g.prefs;
    if (session_edit_pending()) { ui_error(w->hwnd, "routes.busy"); return; }
    loft_prefs_default(&g.prefs);
    LoftPrefs route_defaults = g.prefs;
    g.prefs.defroute = prev.defroute;
    g.prefs.failover = prev.failover;
    g.prefs.split = prev.split;
    loft_strlcpy(g.prefs.lang, sizeof g.prefs.lang, prev.lang[0] ? prev.lang : "en");
    loft_strlcpy(g.prefs.active, sizeof g.prefs.active, prev.active);
    g.prefs.first_done = 1;
    if (!commit_prefs(w->hwnd, prev)) return;
    char port[16];
    snprintf(port, sizeof port, "%d", g.prefs.socks_port);
    ed_set(w->ed[0], port);
    ed_set(w->ed[1], g.prefs.ext_ip_url);
#ifndef LOFT_STORE
    int assoc_ok = assoc_apply(ID_DEFAULTS);
    if (!login_apply(ID_DEFAULTS) || !assoc_ok) ui_error(w->hwnd, "store.registry");
    if (prev.hold != g.prefs.hold || g.held) session_hold_changed();
#endif
    if (prev.split != route_defaults.split || prev.defroute != route_defaults.defroute ||
        prev.failover != route_defaults.failover) {
        const char *error = session_edit_routing(&route_defaults, NULL);
        if (error) ui_error(w->hwnd, error);
    }
    chrome_taskbar();
    if (prev.native_ui != g.prefs.native_ui) chrome_theme();
    loft_l10n_set(g.prefs.lang);
}

static void toggle_routes(HWND hwnd, int *setting) {
    LoftPrefs next = g.prefs;
    if (setting == &g.prefs.split) next.split = !next.split;
    else if (setting == &g.prefs.failover) next.failover = !next.failover;
    else next.defroute = !next.defroute;
    const char *error = session_edit_routing(&next, NULL);
    if (error) ui_error(hwnd, error);
}

/* ui_command performs the action of a clicked control in any window.
   Ranged ids are handled first (session rows, profiles, languages, zones,
   address sets), then the fixed ID_* commands. Most toggles flip one pref
   and save it; ones that change routing call session_apply_split. Ends by
   repainting the window and the tray icon. */
void ui_command(HWND hwnd, Win *w, int id) {
    if (!w) return;
    if (id != ID_DEFAULTS && !ui_capture(w)) return;
    LoftPrefs prev = g.prefs;
    if (w->kind == WK_LANG && id >= ID_OPTION && id < ID_OPTION + 9) {
        pop_close();
        ui_choose(chrome_win(w->anchor), w->extra[0], id - ID_OPTION);
        return;
    }
    /* A session row in multi mode: retry a failed one, stop any other. */
    if (id >= ID_SESSION && id < ID_SESSION + LOFT_SESS) {
        int slot = id - ID_SESSION;
        if (g.sess[slot].phase == PH_ERR && g.sess[slot].profile >= 0) session_connect(g.sess[slot].profile);
        else session_disconnect_slot(slot);
        return;
    }
    if (id >= ID_PROF && id < ID_PROF + LOFT_PROFILES) {
        if (id - ID_PROF >= g.nprof) return;
        int previous = g.active;
        g.active = id - ID_PROF;
        if (!store_save_active()) {
            g.active = previous;
            g.prefs = prev;
            ui_error(hwnd, "save.error");
        }
        redraw_status();
        tray_update();
        pop_close();
        return;
    }
    if (id >= ID_RUN && id < ID_RUN + g.nprof) {
        pop_close();
        run_profile(id - ID_RUN);
        return;
    }
    if (id >= ID_EDIT_ROW && id < ID_EDIT_ROW + g.nprof) {
        pop_close();
        open_edit(id - ID_EDIT_ROW);
        return;
    }
    if (id == ID_STOP_ALL) {
        session_disconnect_all();
        pop_close();
        return;
    }
    if (id >= ID_LANGI && id < ID_LANGI + LOFT_LANGS) {
        if (!loft_lang_available(id - ID_LANGI)) return;
        loft_strlcpy(g.prefs.lang, sizeof g.prefs.lang, loft_lang_code(id - ID_LANGI));
        if (!commit_prefs(hwnd, prev)) return;
        loft_l10n_set(g.prefs.lang);
        tray_update();
        pop_close();
        redraw_all();
        return;
    }
    if (id >= ID_ZONE && id < ID_ZONE + LOFT_ZONES) {
        w->extra[0] = id - ID_ZONE;
        w->extra[1] = -1;
        chrome_fit(w);
        InvalidateRect(hwnd, NULL, FALSE);
        return;
    }
    if (id >= ID_SET_ROW && id < ID_SET_ROW + LOFT_SETS) {
        w->extra[1] = id - ID_SET_ROW;
        InvalidateRect(hwnd, NULL, FALSE);
        return;
    }
    switch (id) {
    case ID_CONNECT: do_connect(); pop_close(); return;
    case ID_SELECTED: pop_close(); session_connect(g.active); return;
    case ID_RESET: session_reset_routes(); break;
    case ID_OPEN: pop_close(); open_main(); break;
    case ID_SETTINGS: pop_close(); open_settings(); break;
    case ID_QUIT: quit_app(); return;
    case ID_IMPORT: pop_close(); import_dialog(pop_kind(w->kind) ? NULL : hwnd); break;
    case ID_JOURNAL_CLOSE: chrome_hide(hwnd); return;
    case ID_JOURNAL_COPY: {
        char *t = journal_text();
        copy_utf(hwnd, t);
        free(t);
        return;
    }
    case ID_EXPORT:
        if (w->kind == WK_JOURNAL) journal_export(hwnd, GetSaveFileNameW);
        else export_profile(hwnd, w->kind == WK_EDIT ? w->extra[0] : g.active);
        break;
    case ID_SAVE: if (save_edit(w)) ShowWindow(hwnd, SW_HIDE); break;
    case ID_DELETE:
        if (w->kind == WK_JOURNAL) {
            g.nj = 0;
            memset(g.journal, 0, sizeof g.journal);
            journal_sync();
        } else if (w->kind == WK_ROUTES) delete_set(w);
        else if (w->kind == WK_EDIT) {
            drop_profile(hwnd, w->extra[0]);
        }
        break;
    case ID_UPGRADE_SERVICE:
        if (w->kind == WK_SET && !update_busy(&g.update)) session_upgrade_service();
        return;
    case ID_REMOVE_SERVICE: {
        wchar_t msg[256];
        if (!service_managed(g.service_state) || g.service_busy || update_busy(&g.update)) return;
        if (session_count() || g.held || g.service_in_use) { ui_error(hwnd, "svc.disconnect"); return; }
        widen(loft_t("svc.confirm_remove"), msg, 256);
        if (MessageBoxW(hwnd, msg, L"Loft", MB_OKCANCEL | MB_ICONWARNING | MB_DEFBUTTON2) == IDOK)
            session_remove_service();
        return;
    }
    case ID_INSTALL:
        if (update_busy(&g.update) || g.service_busy) return;
        if (w->kind == WK_SET) session_install_service(1);
        else { pop_close(); session_install_service(0); }
        return;
    case ID_LATER:
        if (!update_busy(&g.update)) ShowWindow(hwnd, SW_HIDE);
        return;
#ifndef LOFT_STORE
    case ID_CHECK_UPDATE:
        if (w->kind == WK_ABOUT && !g.update.version[0]) net_update_check(0);
        repaint_update();
        return;
    case ID_DOWNLOAD:
        if (w->kind == WK_ABOUT || w->kind == WK_UPDATE) net_download();
        repaint_update();
        return;
#endif
    case ID_DEFAULTS: defaults_apply(w); break;
    case ID_ABOUT: pop_close(); open_about(); break;
    case ID_JOURNAL: pop_close(); open_journal(); break;
    case ID_ROUTES: pop_close(); open_routes(); break;
    case ID_SPLIT_GO: toggle_routes(hwnd, &g.prefs.split); break;
    case ID_ADD:
        if (w->kind == WK_ROUTES) {
            char name[64], cidr[80];
            int zi = w->extra[0];
            LoftRoutes next = g.routes;
            if (!ed_get(w->ed[0], name, sizeof name) || !ed_get(w->ed[1], cidr, sizeof cidr))
                ui_error(hwnd, "field.long");
            else if (zi < 0 || zi >= next.nz || !loft_routes_add(&next, next.zones[zi].id, name, cidr, "me"))
                ui_error(hwnd, "routes.invalid");
            else if (commit_routes(hwnd, &next)) {
                ed_set(w->ed[0], "");
                ed_set(w->ed[1], "");
            }
        } else {
            pop_close();
            open_edit(-1);
        }
        break;
    case ID_PULL: {
        Pull *p;
        int zi = w->extra[0];
        HANDLE th;
        if (zi < 0 || zi >= g.routes.nz || !g.routes.zones[zi].repo[0]) break;
        p = (Pull *)calloc(1, sizeof *p);
        if (!p) { ui_error(hwnd, "err_no_reply"); break; }
        p->zone = zi;
        loft_strlcpy(p->url, sizeof p->url, g.routes.zones[zi].repo);
        th = CreateThread(NULL, 0, pull_worker, p, 0, NULL);
        if (th) CloseHandle(th);
        else { free(p); ui_error(hwnd, "err_no_reply"); }
        break;
    }
    case ID_BAT: import_bat(hwnd, w); break;
    case ID_TAB0: case ID_TAB1: case ID_TAB2:
        w->scroll = 0;
        w->tab = id - ID_TAB0;
        if (w->tab == 1) session_service_refresh();
        break;
    case ID_LANG:
        if (w->kind == WK_MENU) { menu_languages(w, 1); return; }
        /* fall through */
    case ID_DOCK: case ID_RATE: case ID_KIND: case ID_APPEARANCE:
        choice_popup(hwnd, id);
        return;
    case ID_MENU_BACK: menu_languages(w, 0); return;
    case ID_DNS_MODE: w->extra[3] = (w->extra[3] + 1) % 3; break;
    case ID_TUN: w->extra[2] = w->extra[2] ? 0 : 1; break;
    case ID_CONT:
        if (w->kind == WK_FIRST) first_continue(hwnd, w);
        break;
    case ID_QUIET:
        if (update_busy(&g.update)) return;
        g.prefs.update_check = !g.prefs.update_check;
        if (!commit_prefs(hwnd, prev)) return;
        break;
    case ID_DIR:
        if (w->extra[0] >= 0 && w->extra[0] < g.routes.nz) {
            LoftRoutes next = g.routes;
            next.zones[w->extra[0]].def_via = !next.zones[w->extra[0]].def_via;
            commit_routes(hwnd, &next);
        }
        break;
    case ID_LOGIN:
        g.prefs.login = !g.prefs.login;
        if (!commit_prefs(hwnd, prev)) return;
        if (!login_apply(id)) {
            g.prefs = prev;
            if (!store_save_prefs()) journal_add(loft_t("save.error"));
            ui_error(hwnd, "store.registry");
        }
        break;
    case ID_SIMPLE: g.prefs.simple = !g.prefs.simple; commit_prefs(hwnd, prev); break;
    case ID_UPD: g.prefs.update_check = !g.prefs.update_check; commit_prefs(hwnd, prev); break;
    case ID_DIAG: g.prefs.diag = !g.prefs.diag; commit_prefs(hwnd, prev); break;
    case ID_ASSOC_F:
        g.prefs.assoc_file = !g.prefs.assoc_file;
        if (!commit_prefs(hwnd, prev)) return;
        if (!assoc_apply(id)) {
            g.prefs = prev;
            if (!store_save_prefs()) journal_add(loft_t("save.error"));
            ui_error(hwnd, "store.registry");
        }
        break;
    case ID_ASSOC_L:
        g.prefs.assoc_link = !g.prefs.assoc_link;
        if (!commit_prefs(hwnd, prev)) return;
        if (!assoc_apply(id)) {
            g.prefs = prev;
            if (!store_save_prefs()) journal_add(loft_t("save.error"));
            ui_error(hwnd, "store.registry");
        }
        break;
    case ID_DEFROUTE: toggle_routes(hwnd, &g.prefs.defroute); break;
    case ID_FAILOVER: toggle_routes(hwnd, &g.prefs.failover); break;
    case ID_HOLD:
        g.prefs.hold = !g.prefs.hold;
        if (commit_prefs(hwnd, prev)) session_hold_changed();
        break;
    case ID_AUTO: g.prefs.auto_connect = !g.prefs.auto_connect; commit_prefs(hwnd, prev); break;
    case ID_RECONN: g.prefs.reconnect = !g.prefs.reconnect; commit_prefs(hwnd, prev); break;
    case ID_MULTI: g.prefs.multi = !g.prefs.multi; commit_prefs(hwnd, prev); break;
    case ID_SOCKSHR: g.prefs.socks_share = !g.prefs.socks_share; commit_prefs(hwnd, prev); break;
    case ID_EXTIP: g.prefs.ext_ip = !g.prefs.ext_ip; commit_prefs(hwnd, prev); break;
    case ID_CONN_ROW: list_popup(hwnd); break;
    default: break;
    }
    redraw_all();
    tray_update();
}

/* open_main shows the main window, creating it if needed. The open_*
   functions below follow the same pattern for the other window kinds. */
void open_main(void) {
    HWND h = chrome_find(WK_MAIN);
    if (!h) h = chrome_open(WK_MAIN, sc(440), sc(592));
    show_wnd(h);
}

/* open_settings shows the settings window. */
void open_settings(void) {
    HWND h = chrome_find(WK_SET);
    if (!h) h = chrome_open(WK_SET, sc(480), sc(640));
    if (g.wins[WK_SET].tab == 1) session_service_refresh();
    show_wnd(h);
}

/* open_about shows the About window. */
void open_about(void) {
    HWND h = chrome_find(WK_ABOUT);
    HWND offer = chrome_find(WK_UPDATE);
    if (offer) ShowWindow(offer, SW_HIDE);
    update_about_open(&g.update);
    if (!h) h = chrome_open(WK_ABOUT, sc(ABOUT_WIDTH), 0);
    show_wnd(h);
}

/* open_journal shows the journal window with the current log. */
void open_journal(void) {
    HWND h = chrome_find(WK_JOURNAL);
    if (!h) h = chrome_open(WK_JOURNAL, sc(640), sc(512));
    if (!h) return;
    show_wnd(h);
    UpdateWindow(h);
    journal_sync();
}

/* open_routes shows the split-routing editor. */
void open_routes(void) {
    HWND h = chrome_find(WK_ROUTES);
    if (!h) h = chrome_open(WK_ROUTES, sc(480), sc(640));
    show_wnd(h);
}

/* open_edit opens the profile editor for a profile, or empty for a new one
   (profile -1, TUN on by default). The key box always starts empty because
   stored keys are never shown. */
void open_edit(int profile) {
    HWND h = chrome_find(WK_EDIT);
    Win *w;
    int ki = 0, i;
    if (!h) h = chrome_open(WK_EDIT, sc(440), sc(700));
    w = chrome_win(h);
    if (!w) return;
    w->scroll = w->focus = 0;
    w->extra[0] = profile;
    w->extra[1] = 0;
    w->extra[2] = 1;
    w->extra[3] = 1;
    if (profile >= 0 && profile < g.nprof) {
        LoftProfile *p = &g.prof[profile];
        for (i = 0; i < (int)ARRAYSIZE(kinds); i++)
            if (loft_streq(p->kind, kinds[i])) ki = i;
        w->extra[1] = ki;
        w->extra[2] = p->tun ? 1 : 0;
        w->extra[3] = !p->dns_system ? 0 : *p->dns ? 2 : 1;
        ed_set(w->ed[0], p->name);
        ed_set(w->ed[1], p->url);
        ed_set(w->ed[2], p->path);
        ed_set(w->ed[3], "");
        ed_set(w->ed[4], p->socks[0] ? p->socks : "off");
        ed_set(w->ed[5], p->dns);
        ed_set(w->ed[6], p->sni);
        ed_set(w->ed[7], p->user);
    } else {
        for (i = 0; i < 8; i++) ed_set(w->ed[i], "");
    }
    show_wnd(h);
    InvalidateRect(h, NULL, FALSE);
}

/* open_first shows the first-run window. */
void open_first(void) {
    HWND h = chrome_find(WK_FIRST);
    if (!h) h = chrome_open(WK_FIRST, sc(440), sc(552));
    show_wnd(h);
}

/* open_update shows the update offer window. */
void open_update(void) {
    HWND h = chrome_find(WK_UPDATE);
    if (!h) h = chrome_open(WK_UPDATE, sc(380), sc(308));
    show_wnd(h);
}
