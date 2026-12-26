/* Exercise real Win32 popups without loading user settings or starting Loft. */
#include "common.h"
#include <assert.h>

int wmain(void) {
    Win unrelated = {.kind = WK_MENU};
    g.inst = GetModuleHandleW(NULL);
    g.dpi = 96;
    g.active = -1;
    loft_prefs_default(&g.prefs);
    fonts_make();
    brushes_make();

    /* A non-Loft window may use GWLP_USERDATA for its own purposes. */
    g.msg = CreateWindowW(L"STATIC", L"", 0, 0, 0, 0, 0, HWND_MESSAGE, NULL, g.inst, NULL);
    assert(g.msg);
    SetWindowLongPtrW(g.msg, GWLP_USERDATA, (LONG_PTR)&unrelated);
    assert(GetWindowLongPtrW(g.msg, GWLP_USERDATA) == (LONG_PTR)&unrelated);
    assert(!chrome_win(g.msg) && !chrome_win(NULL));
    for (int i = 0; i < 3; i++) {
        menu_popup();
        HWND menu = chrome_find(WK_MENU);
        assert(menu && IsWindowVisible(menu) && chrome_win(menu)->kind == WK_MENU);
        UpdateWindow(menu);
        lang_popup(menu);
        HWND lang = chrome_find(WK_LANG);
        assert(lang && IsWindowVisible(lang) && chrome_win(lang)->kind == WK_LANG);
        KillTimer(g.msg, T_FOCUS);
        SendMessageW(menu, WM_ACTIVATE, WA_INACTIVE, (LPARAM)lang);
        assert(!KillTimer(g.msg, T_FOCUS));
        SendMessageW(lang, WM_ACTIVATE, WA_INACTIVE, (LPARAM)g.msg);
        assert(KillTimer(g.msg, T_FOCUS));
        pop_close();
        assert(!IsWindowVisible(menu) && !IsWindowVisible(lang));
        if (i == 1) {
            assert(DestroyWindow(menu));
            assert(!chrome_find(WK_MENU) && !chrome_win(menu));
        }
    }
    DestroyWindow(chrome_find(WK_LANG));
    DestroyWindow(chrome_find(WK_MENU));
    DestroyWindow(g.msg);
    fonts_free();
    puts("tray menu: focus, reopen and window lifetime OK");
    return 0;
}
