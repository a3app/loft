/* Windows client GUI entry point (wWinMain). Applies a pending self-update,
   keeps a single running instance (a second launch forwards its command line),
   creates the hidden message window, boots the app and runs the message loop.
   The message window routes tray, status, update and timer messages to the
   other src/win files. */
#include "common.h"
#ifndef LOFT_STORE
#include "update.h"
#endif

#include <wchar.h>

/* NOTIFYICON_VERSION reports mouse releases and keyboard activation
   separately. Ignore the final release of a double click. */
static int pending, skip_up;
static DWORD click_ms, context_ms;
static UINT context_event;

static void cancel_click(void) {
    KillTimer(g.msg, T_CLICK);
    pending = 0;
}

void tray_click_timer(void) {
    if (!pending) return;
    cancel_click();
    fly_toggle();
}

void tray_click(UINT msg) {
    DWORD now = GetTickCount();
    if (msg == WM_RBUTTONUP || msg == WM_CONTEXTMENU) {
        cancel_click();
        skip_up = 0;
        /* Some Explorer versions deliver both notifications for one click. */
        if (context_event && context_event != msg && now - context_ms < 100) {
            context_event = 0;
            return;
        }
        context_ms = now;
        context_event = msg;
        menu_popup();
    } else if (msg == WM_LBUTTONDBLCLK || msg == NIN_KEYSELECT) {
        cancel_click();
        skip_up = msg == WM_LBUTTONDBLCLK;
        click_ms = now;
        pop_close();
        open_main();
    } else if (msg == WM_LBUTTONDOWN) {
        skip_up = 0;
    } else if (msg == WM_LBUTTONUP) {
        if (skip_up) { skip_up = 0; return; }
        if (pending && now - click_ms <= GetDoubleClickTime()) {
            cancel_click();
            pop_close();
            open_main();
        } else {
            click_ms = now;
            pending = 1;
            if (!SetTimer(g.msg, T_CLICK, GetDoubleClickTime(), NULL)) tray_click_timer();
        }
    }
}

/* handle_cmd acts on a command line: every argument except --tray is a .loft
   file or a share link to import. other is 1 when the line came from a second
   launch of loft.exe; then the main window is shown if nothing was imported.
   On our own start-up, a first run with no profiles opens the welcome window,
   --tray starts with no window, and otherwise the main window opens. */
static int handle_cmd(const wchar_t *cmd, int other) {
    int argc = 0, i, tray = 0, opened = 0;
    wchar_t **argv;
    if (!cmd) cmd = L"";
    argv = CommandLineToArgvW(cmd, &argc);
    if (!argv) return 1;
    for (i = 1; i < argc; i++) {
        if (wcscmp(argv[i], L"--tray") == 0) tray = 1;
        else {
            import_path(argv[i]);
            SecureZeroMemory(argv[i], wcslen(argv[i])*sizeof(wchar_t));
            opened = 1;
        }
    }
    LocalFree(argv);
    if (other) {
        if (!opened) open_main();
        return opened;
    }
    if (!opened) {
        if (!tray && !g.prefs.first_done && g.nprof == 0) open_first();
        else if (!tray) open_main();
    } else if (!tray && !chrome_find(WK_MAIN)) open_main();
    return opened;
}

/* quit_app starts an orderly exit: closes popups and destroys the message
   window, whose WM_DESTROY runs app_shutdown and ends the message loop. */
void quit_app(void) {
    if (g.quit) return;
    g.quit = 1;
    pop_close();
    if (g.msg) DestroyWindow(g.msg);
}

/* msg_proc is the window procedure of the hidden message window. It is the
   hub where events from other threads and from Windows arrive on the GUI
   thread: tray icon clicks, timers, status lines from loft-core, process exit,
   external IP, update results, service replies for the tunnel, pulled route
   lists and command lines from second launches. Strings passed in lp were
   malloc'd by the sender and are freed here. */
static LRESULT CALLBACK msg_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (g.taskbar_created && msg == g.taskbar_created) {
        cancel_click();
        pop_close();
        tray_theme();
        tray_restore();
        return 0;
    }
    switch (msg) {
    case WM_LOFT_TRAY:
        tray_click((UINT)lp);
        return 0;
    case WM_TIMER:
        if (wp == T_CLICK) tray_click_timer();
        else if (wp == T_TRAY) {
            tray_restore();
        } else if (wp == T_BLINK) {
            g.blink ^= 1;
            tray_update();
        } else if (wp == T_FOCUS) {
            HWND fg = GetForegroundWindow();
            Win *fw = chrome_win(fg);
            if (!fw || !pop_kind(fw->kind)) {
                KillTimer(hwnd, T_FOCUS);
                pop_close();
            }
        } else if (wp == T_STATUS) {
            session_service_poll();
        } else if (wp >= T_RETRY) {
            KillTimer(hwnd, wp);
            session_retry((int)wp - T_RETRY);
        }
        return 0;
    case WM_LOFT_STATUS: {
        char *line = (char *)lp;
        session_on_status((int)wp, line);
        free(line);
        return 0;
    }
    case WM_LOFT_EXIT:
        session_on_exit((int)wp);
        return 0;
    case WM_DISPLAYCHANGE:
    case WM_SETTINGCHANGE:
        tray_theme();
        redraw_all();
        return 0;
    case WM_LOFT_EXTIP: {
        char *ip = (char *)lp;
        session_extip((int)wp, ip ? ip : "");
        free(ip);
        return 0;
    }
    case WM_CLOSE:
        /* The prepared updater owns the restart. Do not quit just because
           the download reached 100 percent. */
        if (g.update.phase == UV_INSTALLING) {
#ifndef LOFT_STORE
            if (wp == GetCurrentProcessId() && !resume_publish()) {
                journal_add("update: cannot save active connections");
                return 0;
            }
#endif
            ui_update_event(UV_RELAUNCH, NULL);
        }
        quit_app();
        return 0;
    case WM_LOFT_PROGRESS:
        ui_update_progress((int)lp);
        return 0;
    case WM_LOFT_UPD:
        ui_update_event((UpdatePhase)wp, (const char *)lp);
        free((void *)lp);
        return 0;
    case WM_LOFT_TUN:
        session_service_done((const SvcJob *)lp);
        free((void *)lp);
        return 0;
    case WM_LOFT_PULL:
        routes_pulled((int)wp, (char *)lp);
        return 0;
    case WM_COPYDATA: {
        COPYDATASTRUCT *cd = (COPYDATASTRUCT *)lp;
        if (!cd || cd->dwData != 1 || !cd->lpData || cd->cbData < sizeof(wchar_t) ||
            cd->cbData > 32768 * sizeof(wchar_t) || cd->cbData % sizeof(wchar_t) ||
            ((const wchar_t *)cd->lpData)[cd->cbData / sizeof(wchar_t) - 1]) return FALSE;
        handle_cmd((const wchar_t *)cd->lpData, 1);
        return TRUE;
    }
    case WM_DESTROY:
        g.quit = 1;
        app_shutdown();
        PostQuitMessage(0);
        return 0;
    default:
        break;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

#ifdef LOFT_UI_TEST
WNDPROC test_message_proc(void) { return msg_proc; }
#endif

/* wWinMain is the program entry. Steps: apply a pending update when started
   as the updater; hand the command line to an already running copy and exit;
   otherwise create the hidden message window, load everything, set up the
   tray, process the command line, auto-connect if asked, and run the message
   loop until quit. */
int WINAPI wWinMain(HINSTANCE inst, HINSTANCE prev, LPWSTR cmdline, int show) {
    WNDCLASSW wc;
    MSG msg;
    HANDLE mx;
    WSADATA wsa;
    (void)prev;
    (void)cmdline;
    (void)show;
#ifndef LOFT_STORE
    /* Only the GitHub build hands a staged package to the installer. */
    int argc = 0;
    wchar_t **argv = CommandLineToArgvW(GetCommandLineW(), &argc);
    if (argv && argc == 5 && (!wcscmp(argv[1], L"--service-update") || !wcscmp(argv[1], L"--observe-update") ||
                              !wcscmp(argv[1], L"--observe-portable"))) {
        HANDLE pipe = (HANDLE)(ULONG_PTR)wcstoull(argv[2], NULL, 10);
        DWORD pid = wcstoul(argv[3], NULL, 10);
        int ok = !wcscmp(argv[1], L"--service-update") ? update_replace(pipe, pid, argv[4])
                                                       : update_observe(pipe, pid, argv[4], !wcscmp(argv[1], L"--observe-portable"));
        LocalFree(argv);
        return ok ? 0 : 1;
    }
    if (argv && argc == 5 && !wcscmp(argv[1], L"--apply-update")) {
        int ok = upd_apply(argv[2], wcstoul(argv[3], NULL, 10), argv[4]);
        LocalFree(argv);
        return ok ? 0 : 1;
    }
    if (argv) LocalFree(argv);
#endif
    /* 2. One copy per user session: the named mutex already exists, so pass
       our command line to the running copy via WM_COPYDATA and exit. */
    mx = CreateMutexW(NULL, TRUE, L"Local\\LoftClient");
    if (mx && GetLastError() == ERROR_ALREADY_EXISTS) {
        HWND h = FindWindowW(L"LoftMsg", L"Loft");
        wchar_t *line = GetCommandLineW();
        if (h && line) {
            COPYDATASTRUCT cd;
            cd.dwData = 1;
            cd.cbData = (DWORD)((wcslen(line) + 1) * sizeof(wchar_t));
            cd.lpData = line;
            SendMessageW(h, WM_COPYDATA, 0, (LPARAM)&cd);
        }
        CloseHandle(mx);
        return 0;
    }
    /* Claim before creating the message window: the updater can release
       the mapping as soon as the new window responds. */
    const SessionSnapshot *resume = NULL;
#ifndef LOFT_STORE
    SessionSnapshot saved;
    if (argc == 1 && resume_take(&saved)) resume = &saved;
#endif
    /* 3. First copy: create the hidden message window and boot. */
    g.inst = inst;
    dpi_init();
    WSAStartup(MAKEWORD(2, 2), &wsa);
    memset(&wc, 0, sizeof wc);
    wc.lpfnWndProc = msg_proc;
    wc.hInstance = inst;
    wc.lpszClassName = L"LoftMsg";
    RegisterClassW(&wc);
    g.msg = CreateWindowExW(WS_EX_TOOLWINDOW, L"LoftMsg", L"Loft", WS_POPUP, 0, 0, 0, 0, NULL, NULL, inst, NULL);
    app_boot();
#ifndef LOFT_STORE
    if (!g.prefs_invalid && !g.store_failed) {
        if (!assoc_apply(0)) journal_add(loft_t("store.registry"));
        if (!login_apply(0)) journal_add(loft_t("store.registry"));
    }
#endif
    /* 4. Tray, first-run flag, command line, auto-connect, update check. */
    tray_init();
    session_boot();
    if (g.nprof > 0 && !g.prefs.first_done) {
        g.prefs.first_done = 1;
        if (!store_save_prefs()) journal_add(loft_t("save.error"));
    }
    int importing = handle_cmd(GetCommandLineW(), 0);
    if (!importing) session_startup(resume);
#ifndef LOFT_STORE
    if (g.prefs.update_check) net_update_check(1);
#endif
    while (GetMessageW(&msg, NULL, 0, 0) > 0) {
        if (chrome_key(&msg)) continue;
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }
    if (mx) CloseHandle(mx);
    return 0;
}
